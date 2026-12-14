package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"sync"
	"time"
)

func supported(u *url.URL) bool {
	q := u.Query()
	if q.Get("security") != "tls" {
		return false
	}

	for key, values := range q {
		if len(values) != 1 {
			return false
		}

		value := values[0]
		switch key {
		case "security":
		case "sni":
			if value != "" && !validHost(value) {
				return false
			}
		case "type":
			if value != "" && value != "tcp" && value != "raw" {
				return false
			}
		case "encryption", "headerType":
			if value != "" && value != "none" {
				return false
			}
		case "flow":
			if value != "" {
				return false
			}
		default:
			return false
		}
	}

	return true
}

type result struct {
	link    string
	proxy   *url.URL
	elapsed time.Duration
	passed  bool
}

func check(input io.Reader, timeout time.Duration, concurrency int, verify func(context.Context, *url.URL) error) ([]byte, error) {
	return checkWithProgress(context.Background(), input, timeout, concurrency, verify, nil)
}

type checkProgress struct {
	Total, Unsupported int
	Result             *result
}

func checkWithProgress(parent context.Context, input io.Reader, timeout time.Duration, concurrency int, verify func(context.Context, *url.URL) error, progress func(checkProgress)) ([]byte, error) {
	links, err := readLinks(input)
	if err != nil {
		return nil, err
	}

	var results []result
	for _, link := range links {
		u, _ := url.Parse(link) // Already validated by readLinks.
		if supported(u) {
			results = append(results, result{link: link, proxy: u})
		}
	}

	var report sync.Mutex
	if progress != nil {
		progress(checkProgress{Total: len(results), Unsupported: len(links) - len(results)})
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
				start := time.Now()
				err := verify(ctx, r.proxy)
				r.elapsed = time.Since(start)
				r.passed = err == nil && ctx.Err() == nil && r.elapsed < timeout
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

	sort.SliceStable(results, func(i, j int) bool { return results[i].elapsed < results[j].elapsed })
	var output bytes.Buffer
	passed := 0
	for _, r := range results {
		if r.passed {
			passed++
			fmt.Fprintln(&output, r.link)
			fmt.Fprintf(os.Stderr, "Rank %d: %s\n", passed, r.elapsed.Round(time.Microsecond))
		}
	}
	fmt.Fprintf(os.Stderr, "%d passed, %d failed, %d unsupported.\n", passed, len(results)-passed, len(links)-len(results))
	if passed == 0 {
		return nil, errors.New("no VLESS links passed the check")
	}

	return output.Bytes(), nil
}
