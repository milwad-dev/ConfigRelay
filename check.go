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
	successes int
	link      string
	proxy     *url.URL
	elapsed   time.Duration
	passed    bool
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
	AllowPlaintext bool
	Reliability    bool
	Transport      string
}

func (o *checkOptions) flags(flags *flag.FlagSet) {
	flags.BoolVar(&o.Reliability, "reliability", false, "rank by success rate across three probes, then mean latency")
	flags.BoolVar(&o.AllowPlaintext, "allow-plaintext", false, "allow unencrypted VLESS (exposes credentials and destination)")
	flags.StringVar(&o.Transport, "transport", "", "limit checks to tcp, xhttp, ws, httpupgrade or grpc")
}
func (o checkOptions) valid() bool {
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

// attempts return how many attempts
func (o checkOptions) attempts() int {
	if o.Reliability {
		return 3
	}

	return 1
}

func (o checkOptions) run(parent context.Context, input io.Reader, timeout time.Duration, concurrency int, verify func(context.Context, *url.URL) error, progress func(checkProgress)) ([]byte, error) {
	if !o.valid() {
		return nil, errors.New("transport must be tcp, xhttp, ws, httpupgrade or grpc")
	}
	parent = context.WithValue(parent, plaintextPermission{}, o.AllowPlaintext)
	attempts := o.attempts()
	links, err := readLinks(input)
	if err != nil {
		return nil, err
	}

	var results []result
	filtered := 0
	reasons := map[string]int{}
	for _, link := range links {
		u, _ := url.Parse(link) // Already validated by readLinks.
		if _, reason := o.parseTransport(u); reason != "" {
			reasons[reason]++
		} else if o.Transport != "" && transportName(u) != o.Transport {
			filtered++
		} else {
			results = append(results, result{link: link, proxy: u})
		}
	}
	for reason, count := range reasons {
		fmt.Fprintf(os.Stderr, "%d unsupported: %s\n", count, reason)
	}

	unsupported := len(links) - len(results) - filtered
	if filtered > 0 {
		fmt.Fprintf(os.Stderr, "%d excluded by transport filter.\n", filtered)
	}
	var report sync.Mutex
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
				ctx, cancel := context.WithTimeout(parent, timeout)
				for i := range attempts {
					if ctx.Err() != nil {
						break
					}
					// Split the remaining candidate deadline between outstanding probes.
					deadline, _ := ctx.Deadline()
					attempt, finish := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(attempts-i))
					if i == 1 {
						attempt = context.WithValue(attempt, alternateEndpoint{}, true)
					}
					start := time.Now()
					err := verify(attempt, r.proxy)
					elapsed := time.Since(start)
					if err == nil && attempt.Err() == nil && time.Now().Before(deadline) {
						r.successes++
						r.elapsed += elapsed
					}
					finish()
				}
				r.passed = r.successes > attempts/2
				if r.passed {
					r.elapsed /= time.Duration(r.successes)
				}
				cancel()
				if progress != nil {
					report.Lock()
					progress(checkProgress{Result: r})
					report.Unlock()
				}
			}
		})
	}

dispatch:
	for i := range results {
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

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].successes != results[j].successes {
			return results[i].successes > results[j].successes
		}
		return results[i].elapsed < results[j].elapsed
	})
	var output bytes.Buffer
	passed := 0
	for _, r := range results {
		if r.passed {
			passed++
			fmt.Fprintln(&output, r.link)
			fmt.Fprintf(os.Stderr, "Rank %d: %s (%d/%d passed, %d%%)\n", passed, r.elapsed.Round(time.Microsecond), r.successes, attempts, percent(r.successes, attempts))
		}
	}
	fmt.Fprintf(os.Stderr, "%d passed, %d failed, %d unsupported.\n", passed, len(results)-passed, unsupported)
	if passed == 0 {
		return nil, errors.New("no VLESS links passed the check")
	}

	return output.Bytes(), nil
}
