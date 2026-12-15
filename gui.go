package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed desktop
var desktopFiles embed.FS

type desktop struct {
	dir         string
	host, token string
	sources     []source
	transport   http.RoundTripper
	verify      func(context.Context, *url.URL) error
	busy        atomic.Bool
}

type selection struct {
	checkOptions
	Names                []string
	Extra                []string
	Links                string
	Groups               []string
	Timeout, Concurrency int
}

func (d *desktop) selected(s selection) ([]source, error) {
	if !s.valid() {
		return nil, errors.New("invalid transport filter")
	}
	if s.Timeout < 1 || s.Timeout > 120 || s.Concurrency < 1 || s.Concurrency > 128 || len(s.Names)+len(s.Extra)+len(s.Groups) > 64 {
		return nil, errors.New("invalid check settings or too many sources")
	}
	var sources []source
	seen := map[string]bool{}
	for _, name := range s.Names {
		for _, src := range d.sources {
			if src.name == name && !seen[name] {
				sources = append(sources, src)
				seen[name] = true
				break
			}
		}
	}
	if len(sources) != len(s.Names) {
		return nil, errors.New("unknown or repeated source")
	}
	for i, address := range s.Extra {
		if len(strings.Fields(address)) != 1 || strings.ContainsAny(address, "\r\n") {
			return nil, errors.New("enter one HTTPS URL per source")
		}
		extra, err := parseSources(strings.NewReader(fmt.Sprintf("added-%d %s", i+1, address)))
		if err != nil {
			return nil, errors.New("invalid HTTPS subscription or public Telegram URL")
		}
		sources = append(sources, extra[0])
	}
	if len(sources) == 0 && len(s.Groups) == 0 && strings.TrimSpace(s.Links) == "" {
		return nil, errors.New("select a source or add VLESS links")
	}

	return sources, nil
}

func (d *desktop) handler() http.Handler {
	root, _ := fs.Sub(desktopFiles, "desktop")
	assets := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != d.host {
			http.NotFound(w, r)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			assets.ServeHTTP(w, r)
			return
		}
		if d.token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Session")), []byte(d.token)) != 1 || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+d.host) {
			http.Error(w, "Session expired. Reopen ConfigRelay.", 403)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/version", "POST /api/update/check", "POST /api/update/install":
			d.updateAPI(w, r)
		case "GET /api/settings", "PUT /api/settings", "DELETE /api/settings":
			d.settings(w, r)
		case "POST /api/service/status", "POST /api/service/start", "POST /api/service/stop":
			d.serviceAPI(w, r)
		case "GET /api/sources":
			names := make([]string, 0, len(d.sources))
			for _, src := range d.sources {
				names = append(names, src.name)
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(names)
		case "POST /api/check":
			d.check(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func (d *desktop) input(ctx context.Context, s selection, sources []source, progress func(int), scores *sourceScores) (io.Reader, error) {
	var input bytes.Buffer
	if len(sources) > 0 {
		data, err := collectSources(ctx, sources, d.transport, 15*time.Second, false, progress, scores)
		if err != nil {
			return nil, err
		}
		input.Write(data)
	}
	input.WriteString(s.Links)
	for i, group := range s.Groups {
		for line := range strings.SplitSeq(group, "\n") {
			link := normalizeLink(strings.TrimSpace(line))
			if valid(link) {
				scores.add(len(sources)+i, linkKey(link))
			}
		}
		input.WriteByte('\n')
		input.WriteString(group)
	}

	return &input, nil
}

func (d *desktop) check(w http.ResponseWriter, r *http.Request) {
	if !d.busy.CompareAndSwap(false, true) {
		http.Error(w, "A check is already running.", 409)
		return
	}
	defer d.busy.Store(false)
	var s selection
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&s) != nil {
		http.Error(w, "Invalid input or request exceeds 8 MiB.", 400)
		return
	}
	sources, err := d.selected(s)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	controller := http.NewResponseController(w)
	send := func(event any) {
		if enc.Encode(event) != nil || controller.Flush() != nil {
			cancel()
		}
	}
	scores := newSourceScores(len(sources) + len(s.Groups))
	input, err := d.input(ctx, s, sources, func(i int) {
		send(map[string]int{"source": i + 1, "count": len(sources)})
	}, scores)
	if err != nil {
		send(map[string]string{"error": err.Error()})
		return
	}
	type row struct {
		Host, Link, Transport string
		MS                    int64
		Successes             int
		Score                 int
		Sources               []int
	}
	byLink := map[string]row{}
	data, err := s.run(ctx, input, time.Duration(s.Timeout)*time.Second, s.Concurrency, d.verify, func(p checkProgress) {
		if p.Result == nil {
			send(map[string]any{"total": p.Total, "unsupported": p.Unsupported, "reasons": p.Reasons, "filtered": p.Filtered})
			return
		}
		result := p.Result
		owners := scores.record(result)
		if result.passed {
			byLink[result.link] = row{result.proxy.Host, result.link, transportName(result.proxy), result.elapsed.Milliseconds(), result.successes, percent(result.successes, s.attempts()), owners}
		}
		send(map[string]bool{"passed": result.passed})
	})
	if err != nil {
		send(map[string]any{"error": err.Error(), "scores": scores.stats})
		return
	}
	rows := make([]row, 0, len(byLink))
	for link := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		rows = append(rows, byLink[link])
	}
	send(map[string]any{"rows": rows, "scores": scores.stats})
}

func launchDesktop(address string) error {
	var commands [][]string
	switch runtime.GOOS {
	case "darwin":
		commands = [][]string{{"open", "-na", "Google Chrome", "--args", "--app=" + address}, {"open", address}}
	case "windows":
		for _, key := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
			if dir := os.Getenv(key); dir != "" {
				commands = append(commands, []string{filepath.Join(dir, "Microsoft", "Edge", "Application", "msedge.exe"), "--app=" + address})
			}
		}
		commands = append(commands, []string{"rundll32.exe", "url.dll,FileProtocolHandler", address})
	default:
		for _, browser := range []string{"google-chrome", "chromium", "chromium-browser"} {
			commands = append(commands, []string{browser, "--app=" + address})
		}
		commands = append(commands, []string{"xdg-open", address})
	}
	for _, args := range commands {
		cmd := exec.Command(args[0], args[1:]...)
		if args[0] == "open" {
			if cmd.Run() == nil {
				return nil
			}
			continue
		}
		if cmd.Start() == nil {
			go cmd.Wait()
			return nil
		}
	}

	return errors.New("could not launch a desktop browser")
}

func gui(args []string, probe httpsProbe, transport http.RoundTripper) error {
	flags := flag.NewFlagSet("configrelay gui", flag.ContinueOnError)
	file := flags.String("input", "sources.txt", "optional source list")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("see configrelay gui -help")
	}
	return openDesktop(*file, probe, transport, func(server *http.Server, l net.Listener, address string) error {
		if err := launchDesktop(address); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "ConfigRelay is running locally. Press Ctrl+C to stop.")
		return server.Serve(l)
	})
}

func openDesktop(file string, probe httpsProbe, transport http.RoundTripper, start func(*http.Server, net.Listener, string) error) error {
	var input io.Reader = os.Stdin
	if file != "-" {
		f, err := os.Open(file)
		if err == nil {
			defer f.Close()
			input = f
		} else if file == "sources.txt" && errors.Is(err, os.ErrNotExist) {
			input = nil
		} else {
			return err
		}
	}
	dir, err := profileDir()
	if err != nil {
		return err
	}
	d := desktop{dir: dir, token: rand.Text(), transport: transport, verify: probe.verify}
	if input != nil {
		sources, err := parseSources(input)
		if err != nil {
			return err
		}
		d.sources = sources
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer l.Close()
	d.host = l.Addr().String()
	server := http.Server{Handler: d.handler(), MaxHeaderBytes: 32 << 10, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	return start(&server, l, "http://"+d.host+"/#"+d.token)
}
