package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"sync"
	"time"
)

func supported(u *url.URL) bool {
	_, reason := parseTransport(u)
	return reason == ""
}

type result struct {
	history             *linkHistory
	observed            bool
	id, probes, retries int
	failure             failure
	successes           int
	link                string
	proxy               *url.URL
	elapsed             time.Duration
	passed              bool
}

func check(input io.Reader, timeout time.Duration, concurrency int, verify func(context.Context, *url.URL) error) ([]byte, error) {
	return checkWithProgress(context.Background(), input, timeout, concurrency, verify, nil)
}

type checkProgress struct {
	Filtered           int
	Reasons            map[string]int
	Total, Unsupported int
	Result             *result
}

func checkWithProgress(parent context.Context, input io.Reader, timeout time.Duration, concurrency int, verify func(context.Context, *url.URL) error, progress func(checkProgress)) ([]byte, error) {
	return checkOptions{}.run(parent, input, timeout, concurrency, verify, progress)
}

type checkOptions struct {
	Smart          bool
	HistoryDays    int
	Network        string
	historyDir     string
	AllowPlaintext bool
	Reliability    bool
	Transport      string
	Endpoint       string
	Retries        int
}

func (o *checkOptions) flags(flags *flag.FlagSet) {
	flags.BoolVar(&o.Smart, "smart", false, "rank by pinned status and historical performance (enables history)")
	flags.IntVar(&o.HistoryDays, "history-days", 0, "retain network history for 1-365 days (default off, 30 with -smart)")
	flags.StringVar(&o.Network, "network", "", "local history profile name")
	flags.StringVar(&o.Endpoint, "endpoint", "", "HTTPS 204 endpoint: auto, connectivitycheck.gstatic.com or www.gstatic.com")
	flags.IntVar(&o.Retries, "retries", 0, "extra attempts per probe for transient failures (0-2)")
	flags.BoolVar(&o.Reliability, "reliability", false, "rank by success rate across three probes, then mean latency")
	flags.BoolVar(&o.AllowPlaintext, "allow-plaintext", false, "allow unencrypted VLESS (exposes credentials and destination)")
	flags.StringVar(&o.Transport, "transport", "", "limit checks to tcp, xhttp, ws, httpupgrade or grpc")
}

func (o checkOptions) valid() bool {
	if o.HistoryDays < 0 || o.HistoryDays > 365 || !validNetwork(o.Network) || o.Smart && o.Reliability {
		return false
	}
	if o.Retries < 0 || o.Retries > 2 {
		return false
	}
	switch o.Endpoint {
	case "", "auto", defaultProbe.host, alternateHost:
	default:
		return false
	}
	switch o.Transport {
	case "", "tcp", "ws", "grpc", "xhttp", "httpupgrade":
		return true
	}
	return false
}

func transportName(u *url.URL) string {
	switch u.Query().Get("type") {
	case "websocket", "ws":
		return "ws"
	case "httpupgrade":
		return "httpupgrade"
	case "grpc":
		return "grpc"
	case "xhttp", "splithttp":
		return "xhttp"
	default:
		return "tcp"
	}
}

// attempts counts scheduled probes, excluding automatic retries.
func (o checkOptions) attempts() int {
	if o.Reliability {
		return 3
	}

	return 1
}

func (o checkOptions) run(parent context.Context, input io.Reader, timeout time.Duration, concurrency int, verify func(context.Context, *url.URL) error, progress func(checkProgress)) ([]byte, error) {
	b, err := o.prepare(input)
	if err != nil {
		return nil, err
	}
	return b.execute(parent, timeout, concurrency, verify, progress, 0)
}

type checkBatch struct {
	historyWarning string
	checkOptions
	results  []result
	skipped  []diagnostic
	hosts    map[int]string
	filtered int
	reasons  map[string]int
}

func (b *checkBatch) diagnostics() []diagnostic {
	out := make([]diagnostic, 0, len(b.results)+len(b.skipped))
	for _, r := range b.results {
		out = append(out, r.diagnostic())
	}
	return append(out, b.skipped...)
}

func (o checkOptions) prepare(input io.Reader) (*checkBatch, error) {
	if o.Smart && o.Reliability {
		return nil, errors.New("choose either smart or reliability ranking")
	}
	if o.HistoryDays < 0 || o.HistoryDays > 365 || !validNetwork(o.Network) {
		return nil, errors.New("invalid history days or network name")
	}
	if o.Smart && o.HistoryDays == 0 {
		o.HistoryDays = 30
	}
	if o.Retries < 0 || o.Retries > 2 {
		return nil, errors.New("retries must be between 0 and 2")
	}
	if !o.valid() {
		return nil, errors.New("invalid transport or endpoint, see -help")
	}
	b := &checkBatch{checkOptions: o, hosts: map[int]string{}}
	links, err := readLinks(input)
	if err != nil {
		return nil, err
	}

	var results []result
	filtered := 0
	reasons := map[string]int{}
	for i, link := range links {
		u, _ := url.Parse(link) // Already validated by readLinks.
		if _, reason := o.parseTransport(u); reason != "" {
			reasons[reason]++
			transport := transportName(u)
			if kind := u.Query().Get("type"); transport == "tcp" && kind != "" && kind != "tcp" && kind != "raw" {
				transport = "unknown"
			}
			b.skipped = append(b.skipped, diagnostic{ID: i + 1, Status: "Unsupported", Transport: transport, Detail: reason})
			b.hosts[i+1] = u.Host
		} else if o.Transport != "" && transportName(u) != o.Transport {
			filtered++
		} else {
			results = append(results, result{id: i + 1, link: link, proxy: u})
		}
	}
	for reason, count := range reasons {
		fmt.Fprintf(os.Stderr, "%d unsupported: %s\n", count, reason)
	}

	b.results, b.filtered, b.reasons = results, filtered, reasons
	return b, nil
}

// retry is zero for a fresh run, -1 for all failures or a single candidate ID.
func (b *checkBatch) execute(parent context.Context, timeout time.Duration, concurrency int, verify func(context.Context, *url.URL) error, progress func(checkProgress), retry int) ([]byte, error) {
	o := b.checkOptions
	parent = context.WithValue(parent, plaintextPermission{}, o.AllowPlaintext)
	attempts := o.attempts()
	results, filtered, reasons, unsupported := b.results, b.filtered, b.reasons, len(b.skipped)
	if filtered > 0 {
		fmt.Fprintf(os.Stderr, "%d excluded by transport filter.\n", filtered)
	}
	var report sync.Mutex
	notify := func(r *result) {
		if progress != nil {
			report.Lock()
			progress(checkProgress{Result: r})
			report.Unlock()
		}
	}
	if progress != nil {
		progress(checkProgress{Total: len(results), Unsupported: unsupported, Filtered: filtered, Reasons: reasons})
	}
	jobs := make(chan *result)
	var workers sync.WaitGroup
	for range min(concurrency, len(results)) {
		workers.Go(func() {
			for r := range jobs {
				if parent.Err() != nil {
					return
				}
				*r = result{observed: true, id: r.id, proxy: r.proxy, link: r.link}
				ctx, cancel := context.WithTimeout(parent, timeout)
				deadline, _ := ctx.Deadline()
				for i := range attempts {
					if ctx.Err() != nil {
						r.failure = timeoutFailure
						break
					}
					attempt, finish := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(attempts-i))
					if o.Endpoint == alternateHost || i == 1 && o.Endpoint != defaultProbe.host {
						attempt = context.WithValue(attempt, alternateEndpoint{}, true)
					}
					r.probes++
					o.probe(attempt, r, verify)
					finish()
				}
				r.passed = r.successes > attempts/2
				if r.passed {
					r.elapsed /= time.Duration(r.successes)
				}
				cancel()
				notify(r)
			}
		})
	}

dispatch:
	for i := range results {
		if retry != 0 && (results[i].passed || retry != -1 && results[i].id != retry) {
			results[i].observed = false
			notify(&results[i])
			continue
		}
		select {
		case jobs <- &results[i]:
		case <-parent.Done():
			break dispatch
		}
	}
	close(jobs)

	workers.Wait()
	if parent.Err() != nil {
		return nil, parent.Err()
	}

	b.historyWarning = ""
	if o.HistoryDays > 0 && len(results) > 0 {
		if err := b.recordHistory(parent); err != nil {
			if parent.Err() != nil {
				return nil, parent.Err()
			}
			b.historyWarning = "History unavailable. Using current check results only."
			fmt.Fprintln(os.Stderr, b.historyWarning)
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		if o.Smart {
			a, b := results[i], results[j]
			if a.passed != b.passed {
				return a.passed
			}
			if a.history != nil && b.history != nil {
				if a.history.Pinned != b.history.Pinned {
					return a.history.Pinned
				}
				if a.history.Score != b.history.Score {
					return a.history.Score > b.history.Score
				}
			} else if a.history != b.history {
				return a.history != nil
			}
		}
		if results[i].successes != results[j].successes {
			return results[i].successes > results[j].successes
		}
		if results[i].elapsed == results[j].elapsed {
			return results[i].id < results[j].id
		}
		return results[i].elapsed < results[j].elapsed
	})
	var output bytes.Buffer
	passed := 0
	for _, r := range results {
		if !r.passed {
			fmt.Fprintf(os.Stderr, "Link %d failed: %s\n", r.id, r.failure)
		} else {
			passed++
			fmt.Fprintln(&output, r.link)
			if o.Smart && r.history != nil {
				fmt.Fprintf(os.Stderr, "Rank %d: %s (score %d/100, %d checks, pinned %t)\n", passed, r.elapsed.Round(time.Microsecond), r.history.Score, r.history.Checks, r.history.Pinned)
			} else {
				fmt.Fprintf(os.Stderr, "Rank %d: %s (%d/%d passed, %d%%)\n", passed, r.elapsed.Round(time.Microsecond), r.successes, attempts, percent(r.successes, attempts))
			}
		}
	}
	fmt.Fprintf(os.Stderr, "%d passed, %d failed, %d unsupported.\n", passed, len(results)-passed, unsupported)
	if passed == 0 {
		return nil, errors.New("no VLESS links passed the check")
	}

	return output.Bytes(), nil
}
