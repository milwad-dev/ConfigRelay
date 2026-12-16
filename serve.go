package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type feed struct {
	host, path, cache string
	payload           atomic.Pointer[string]
}

func openFeed(dir, host string) (*feed, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}

	file := filepath.Join(dir, "subscription.url")
	address, err := os.ReadFile(file)
	path := "/" + rand.Text()
	if err == nil {
		u, err := url.Parse(strings.TrimSpace(string(address)))
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || len(u.Path) < 27 || strings.ContainsAny(u.Path[1:], "/?#\r\n ") {
			return nil, errors.New("invalid saved subscription URL")
		}
		path = u.Path
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	f := &feed{host: host, path: path, cache: filepath.Join(dir, "verified.txt")}
	data, err := os.ReadFile(f.cache)
	if err == nil {
		links, err := readLinks(bytes.NewReader(data))
		if err == nil && strings.Join(links, "\n")+"\n" == string(data) {
			f.publish(data)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := writeAtomic(file, []byte("http://"+host+path+"\n")); err != nil {
		return nil, err
	}

	return f, nil
}

func (f *feed) publish(data []byte) {
	encoded := base64.StdEncoding.EncodeToString(data)
	f.payload.Store(&encoded)
}

func (f *feed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Host != f.host || subtle.ConstantTimeCompare([]byte(r.URL.Path), []byte(f.path)) != 1 {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	data := f.payload.Load()
	if data == nil {
		http.Error(w, "no verified links available", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(*data)))
	if r.Method == http.MethodGet {
		io.WriteString(w, *data)
	}
}

type pipeline struct {
	collection             collectionOptions
	cache                  sourceCache
	options                checkOptions
	input                  string
	transport              http.RoundTripper
	verify                 func(context.Context, *url.URL) error
	sourceTimeout, timeout time.Duration
	concurrency            int
}

func (p *pipeline) update(f *feed) error {
	file, err := os.Open(p.input)
	if err != nil {
		return err
	}

	links, err := p.collection.refresh(file, p.transport, p.sourceTimeout, false, &p.cache)
	file.Close()
	if err != nil {
		return err
	}

	data, err := p.options.run(context.Background(), bytes.NewReader(links), p.timeout, p.concurrency, p.verify, nil)
	if err != nil {
		return err
	}
	if err := writeAtomic(f.cache, data); err != nil {
		return err
	}
	f.publish(data)

	return nil
}

// Schedule from completion so slow checks never overlap.
func (p pipeline) run(f *feed, interval time.Duration, stopped <-chan error) error {
	for {
		if err := p.update(f); err != nil {
			fmt.Fprintln(os.Stderr, "Subscription unchanged:", err)
		} else {
			fmt.Fprintln(os.Stderr, "Verified subscription updated.")
		}
		select {
		case err := <-stopped:
			return err
		case <-time.After(interval):
		}
	}
}

func serve(args []string, probe httpsProbe, transport http.RoundTripper) error {
	flags := flag.NewFlagSet("configrelay serve", flag.ContinueOnError)
	p := pipeline{transport: transport, verify: probe.verify}
	p.options.flags(flags)
	p.collection.flags(flags)
	flags.IntVar(&p.collection.CacheMinutes, "cache-minutes", 180, "maximum fallback cache age in minutes (0 disables fallback)")
	flags.StringVar(&p.input, "input", "sources.txt", "source list to reread each cycle")
	flags.DurationVar(&p.sourceTimeout, "source-timeout", 15*time.Second, "deadline per source")
	flags.DurationVar(&p.timeout, "timeout", 10*time.Second, "deadline per link")
	flags.IntVar(&p.concurrency, "concurrency", 4, "maximum parallel checks (1-128)")
	port := flags.Int("port", 17890, "loopback subscription port")
	interval := flags.Duration("interval", time.Hour, "delay between refreshes")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !p.collection.validCollection() || p.collection.TelegramLimit == 0 || !p.options.valid() || flags.NArg() != 0 || *port < 1 || *port > 65535 || *interval <= 0 || p.timeout <= 0 || p.sourceTimeout <= 0 || p.concurrency < 1 || p.concurrency > 128 {
		return errors.New("invalid serve options, see configrelay serve -help")
	}
	if p.input == "-" {
		return errors.New("serve requires a reusable source file")
	}

	info, err := os.Stat(p.input)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular source file")
	}
	const dir = ".configrelay"
	for _, name := range []string{"subscription.url", "verified.txt"} {
		if dest, err := os.Stat(filepath.Join(dir, name)); err == nil && os.SameFile(info, dest) {
			return errors.New("choose a separate input file")
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(*port))
	if err != nil {
		return err
	}
	defer listener.Close()

	f, err := openFeed(dir, listener.Addr().String())
	if err != nil {
		return err
	}

	server := &http.Server{Handler: f, MaxHeaderBytes: 32 << 10, ReadTimeout: 10 * time.Second, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second}
	defer server.Close()

	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()
	fmt.Fprintln(os.Stderr, "Private subscription URL saved in .configrelay/subscription.url")

	return p.run(f, *interval, stopped)
}
