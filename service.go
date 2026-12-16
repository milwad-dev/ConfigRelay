package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const serviceHost = "127.0.0.1:17891"

type serviceStatus struct {
	Health            []sourceHealth
	Running, Checking bool
	Last, Next        time.Time
	Passed            int
	Failed            bool
}

func serviceProfile(dir string) (*profile, error) {
	p, err := loadProfile(dir)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Auto {
		return nil, errors.New("save settings with window refresh off before starting the service")
	}
	if _, err := (&desktop{}).selected(p.selection()); err != nil {
		return nil, err
	}
	return p, nil
}

func (d *desktop) refreshFeed(ctx context.Context, p profile, f *feed) (int, error) {
	s := p.selection()
	s.historyDir = d.dir
	sources, err := d.selected(s)
	if err != nil {
		return 0, err
	}
	input, err := d.input(ctx, s, sources, nil, nil)
	if err != nil {
		return 0, err
	}
	data, err := s.run(ctx, input, time.Duration(s.Timeout)*time.Second, s.Concurrency, d.verify, nil)
	if err != nil {
		return 0, err
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err := writeAtomic(f.cache, data); err != nil {
		return 0, err
	}
	f.publish(data)
	return bytes.Count(data, []byte("\n")), nil
}

// Wait from completion so slow refreshes never overlap.
func schedule(ctx context.Context, delay time.Duration, refresh func()) {
	for ctx.Err() == nil {
		refresh()
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (d *desktop) runService(ctx context.Context, p profile, l net.Listener) error {
	dir := filepath.Join(d.dir, "background")
	f, err := openFeed(dir, l.Addr().String())
	if err != nil {
		return err
	}
	token := rand.Text()
	if err := writeAtomic(filepath.Join(dir, "control"), []byte(token)); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var status atomic.Pointer[serviceStatus]
	current := serviceStatus{Running: true, Checking: true}
	if data := f.payload.Load(); data != nil {
		if info, err := os.Stat(f.cache); err == nil {
			current.Last = info.ModTime()
		}
		if cached, err := os.ReadFile(f.cache); err == nil {
			current.Passed = bytes.Count(cached, []byte("\n"))
		}
	}
	status.Store(&current)
	server := &http.Server{MaxHeaderBytes: 32 << 10, ReadTimeout: 10 * time.Second, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || (r.URL.Path != "/status" && r.URL.Path != "/stop") {
				f.ServeHTTP(w, r)
				return
			}
			if r.Host != f.host || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Control")), []byte(token)) != 1 {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			json.NewEncoder(w).Encode(status.Load())
			if r.URL.Path == "/stop" {
				cancel()
			}
		})}
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(l); cancel() }()
	delay := time.Duration(p.Minutes) * time.Minute
	schedule(ctx, delay, func() {
		before := *status.Load()
		before.Checking = true
		before.Next = time.Time{}
		status.Store(&before)
		n, err := d.refreshFeed(ctx, p, f)
		after := before
		after.Health = d.health
		after.Checking = false
		after.Next = time.Now().Add(delay)
		after.Failed = err != nil
		if err == nil {
			after.Last = time.Now()
			after.Passed = n
		}
		status.Store(&after)
	})
	shutdown, finish := context.WithTimeout(context.Background(), 2*time.Second)
	defer finish()
	if err := server.Shutdown(shutdown); err != nil {
		server.Close()
	}
	if err := <-stopped; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func contactService(dir, action string) (serviceStatus, error) {
	var status serviceStatus
	file, err := os.Open(filepath.Join(dir, "background", "control"))
	if err != nil {
		return status, err
	}
	defer file.Close()
	key, err := io.ReadAll(io.LimitReader(file, 129))
	if err != nil || len(key) < 26 || len(key) > 128 {
		return status, errors.New("invalid service control token")
	}
	req, err := http.NewRequest("POST", "http://"+serviceHost+"/"+action, nil)
	if err != nil {
		return status, err
	}
	req.Header.Set("X-Control", string(key))
	client := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return status, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&status) != nil || !status.Running {
		return serviceStatus{}, errors.New("invalid service response")
	}
	return status, nil
}

func controlService(dir, action string) (serviceStatus, error) {
	stopped := serviceStatus{}
	status, err := contactService(dir, "status")
	switch action {
	case "status":
		if err != nil {
			return stopped, nil
		}
		return status, nil
	case "start":
		if err == nil {
			return status, nil
		}
		if _, err := serviceProfile(dir); err != nil {
			return stopped, err
		}
		exe, err := os.Executable()
		if err != nil {
			return stopped, errors.New("cannot locate ConfigRelay")
		}
		cmd := exec.Command(exe, "service", "run")
		detach(cmd)
		if cmd.Start() != nil {
			return stopped, errors.New("cannot launch background service")
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		for range 60 {
			select {
			case <-done:
				return stopped, errors.New("service exited during startup. Check settings and port 17891")
			case <-time.After(100 * time.Millisecond):
				if s, err := contactService(dir, "status"); err == nil {
					return s, nil
				}
			}
		}
		return stopped, errors.New("service startup timed out. Check service status")
	case "stop":
		if err != nil {
			return stopped, nil
		}
		if _, err := contactService(dir, "stop"); err != nil {
			return status, errors.New("could not stop service")
		}
		for range 60 {
			time.Sleep(100 * time.Millisecond)
			if _, err := contactService(dir, "status"); err != nil {
				return stopped, nil
			}
		}
		return status, errors.New("service is still stopping")
	default:
		return stopped, errors.New("unknown service action")
	}
}

func service(args []string, probe httpsProbe, transport http.RoundTripper) error {
	if len(args) != 1 {
		return errors.New("usage: configrelay service start|status|stop|run")
	}
	dir, err := profileDir()
	if err != nil {
		return err
	}
	if args[0] == "run" {
		p, err := serviceProfile(dir)
		if err != nil {
			return err
		}
		l, err := net.Listen("tcp4", serviceHost)
		if err != nil {
			return err
		}
		defer l.Close()
		d := desktop{dir: dir, verify: probe.verify, transport: transport}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return d.runService(ctx, *p, l)
	}
	status, err := controlService(dir, args[0])
	if err != nil {
		return err
	}
	if !status.Running {
		fmt.Fprintln(os.Stderr, "Service stopped.")
		return nil
	}
	fmt.Fprintf(os.Stderr, "Service running. Checking: %t. Last refresh failed: %t. Verified links: %d.\n", status.Checking, status.Failed, status.Passed)
	for i, h := range status.Health {
		fmt.Fprintln(os.Stderr, h.summary(i))
	}
	if !status.Next.IsZero() {
		fmt.Fprintln(os.Stderr, "Next refresh", status.Next.Format(time.RFC3339))
	}
	fmt.Fprintln(os.Stderr, "Private subscription URL file", filepath.Join(dir, "background", "subscription.url"))
	return nil
}

func (d *desktop) serviceAPI(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.URL.Path, "/api/service/")
	if action != "status" {
		if !d.busy.CompareAndSwap(false, true) {
			http.Error(w, "Check in progress.", 409)
			return
		}
		defer d.busy.Store(false)
	}
	state, err := controlService(d.dir, action)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if state.Running {
		address, err := os.ReadFile(filepath.Join(d.dir, "background", "subscription.url"))
		if err != nil {
			http.Error(w, "Subscription URL unavailable.", 500)
			return
		}
		json.NewEncoder(w).Encode(struct {
			serviceStatus
			URL string
		}{state, strings.TrimSpace(string(address))})
		return
	}
	json.NewEncoder(w).Encode(state)
}
