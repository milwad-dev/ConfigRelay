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
	last        *desktopBatch
	cache       sourceCache
	health      []sourceHealth
}

// Access is serialized by desktop.busy. Never send failed credentials to the UI.
type desktopBatch struct {
	token       string
	batch       *checkBatch
	scores      *sourceScores
	timeout     time.Duration
	concurrency int
}

type selection struct {
	collectionOptions
	Intervals  []int
	ForceFetch bool
	Retry      int
	Batch      string
	checkOptions
	Names                []string
	Extra                []string
	Links                string
	Groups               []string
	Timeout, Concurrency int
}

func (d *desktop) selected(s selection) ([]source, error) {
	if !s.validCollection() {
		return nil, errors.New("invalid Telegram limit or cache lifetime")
	}
	if !s.valid() {
		return nil, errors.New("invalid ranking, network profile, history retention, transport, endpoint or retry count")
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

	if len(s.Intervals) > 0 && len(s.Intervals) != len(sources) {
		return nil, errors.New("incorrect number of source intervals")
	}
	for i, n := range s.Intervals {
		if n < 0 || n > 10080 {
			return nil, errors.New("source interval must be 0-10080 minutes")
		}
		if n != 0 {
			sources[i].minutes = n
		}
	}
	if s.ForceFetch {
		for i := range sources {
			sources[i].minutes = 0
		}
	}
	return sources, nil
}

// Offer public channels as editable sources without disclosing file URLs.
func (d *desktop) defaultChannels() []savedSource {
	included := map[string]bool{}
	for _, src := range d.sources {
		if src.post == "" {
			included[strings.ToLower(src.channel)] = true
		}
	}
	channels := []savedSource{}
	for _, name := range []string{"FreakConfig", "ZibaNabz", "VmessProtocol", "v2rayngvpn"} {
		if !included[strings.ToLower(name)] {
			channels = append(channels, savedSource{Title: name, Address: "https://t.me/" + name, Selected: true})
		}
	}
	return channels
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
		case "GET /api/history", "PATCH /api/history", "DELETE /api/history":
			d.historyAPI(w, r)
		case "GET /api/defaults":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(d.defaultChannels())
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
	d.health = nil
	if len(sources) > 0 {
		data, health, err := s.collect(ctx, sources, d.transport, 15*time.Second, false, progress, scores, &d.cache)
		d.health = health
		// Local groups can still supply usable links during a complete network outage.
		if err != nil && (s.StrictSources || health == nil || ctx.Err() != nil || (s.Links == "" && len(s.Groups) == 0)) {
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
	var current desktopBatch
	if s.Retry != 0 {
		if d.last == nil || s.Batch != d.last.token || s.Retry < -1 {
			send(map[string]string{"error": "Results expired. Run a new check."})
			return
		}
		current = *d.last
		// Keep the previous snapshot intact if the user cancels this retry.
		copyBatch := *current.batch
		copyBatch.results = append([]result(nil), copyBatch.results...)
		current.batch = &copyBatch
		if s.Retry > 0 {
			found := false
			for _, r := range copyBatch.results {
				if r.id == s.Retry && !r.passed {
					found = true
					break
				}
			}
			if !found {
				send(map[string]string{"error": "Only failed links can be retried."})
				return
			}
		}
	} else {
		sources, err := d.selected(s)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		scores := newSourceScores(len(sources) + len(s.Groups))
		input, err := d.input(ctx, s, sources, func(i int) {
			send(map[string]int{"source": i + 1, "count": len(sources)})
		}, scores)
		if err != nil {
			send(map[string]any{"error": err.Error(), "health": d.health})
			return
		}
		s.historyDir = d.dir
		b, err := s.prepare(input)
		if err != nil {
			send(map[string]any{"error": err.Error(), "health": d.health})
			return
		}
		current = desktopBatch{batch: b, scores: scores, timeout: time.Duration(s.Timeout) * time.Second, concurrency: s.Concurrency}
	}
	b := current.batch
	type row struct {
		History               *linkHistory `json:",omitempty"`
		Host, Link, Transport string
		MS                    int64
		Successes             int
		Score                 int
		Sources               []int
	}
	_, err := b.execute(ctx, current.timeout, current.concurrency, d.verify, func(p checkProgress) {
		if p.Result == nil {
			event := map[string]any{"total": p.Total, "unsupported": p.Unsupported, "reasons": p.Reasons, "filtered": p.Filtered}
			if s.Retry == 0 {
				event["health"] = d.health
			}
			send(event)
		} else {
			send(map[string]bool{"passed": p.Result.passed})
		}
	}, s.Retry)
	if ctx.Err() != nil {
		return
	}
	scores := current.scores
	for i, stat := range scores.stats {
		scores.stats[i] = sourceStat{Found: stat.Found}
	}
	rows := make([]row, 0)
	for i := range b.results {
		r := &b.results[i]
		owners := scores.record(r)
		if r.passed {
			delete(b.hosts, r.id)
			rows = append(rows, row{r.history, r.proxy.Host, r.link, transportName(r.proxy), r.elapsed.Milliseconds(), r.successes, percent(r.successes, b.attempts()), owners})
		} else {
			b.hosts[r.id] = r.proxy.Host
		}
	}
	d.last = nil
	current.token = ""
	if len(rows) < len(b.results) {
		current.token = rand.Text()
		d.last = &current
	}
	event := map[string]any{
		"rows": rows, "scores": scores.stats, "diagnostics": b.diagnostics(), "hosts": b.hosts,
		"batch": current.token, "reliable": b.Reliability, "smart": b.Smart && b.historyWarning == "",
		"historyWarning": b.historyWarning, "network": b.Network,
	}
	if err != nil {
		event["error"] = err.Error()
	}
	send(event)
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
