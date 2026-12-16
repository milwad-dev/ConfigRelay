package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxCollectionBytes = 32 << 20
const sourceWorkers = 4

type collectionOptions struct {
	TelegramLimit int
	CacheMinutes  int
	StrictSources bool
}

func (o *collectionOptions) flags(f *flag.FlagSet) {
	f.IntVar(&o.TelegramLimit, "telegram-limit", 10, "latest public Telegram messages (10, 25, 50, 100)")
	f.BoolVar(&o.StrictSources, "strict-sources", false, "require successful collection from all sources")
}
func (o collectionOptions) validCollection() bool {
	switch o.TelegramLimit {
	case 0, 10, 25, 50, 100:
	default:
		return false
	}
	return o.CacheMinutes >= 0 && o.CacheMinutes <= 10080
}

type sourceHealth struct {
	State, Error               string
	Last                       time.Time
	Links, Duplicates, Retries int
}

func (h sourceHealth) summary(i int) string {
	s := fmt.Sprintf("Source %d: %s, %d links, %d duplicates, %d retries", i+1, h.State, h.Links, h.Duplicates, h.Retries)
	if !h.Last.IsZero() {
		s += " · last success " + h.Last.Format(time.RFC3339)
	}
	if h.Error != "" {
		s += " · " + h.Error
	}
	return s
}

type transientSourceError struct{ message string }

func (e transientSourceError) Error() string { return e.message }

type sourceItem struct{ link, post string }
type sourceResult struct {
	items      []sourceItem
	health     sourceHealth
	bytes      int
	invalidate bool
}
type cacheKey struct {
	address string
	limit   int
}

// Owned by one serialized refresh loop. Never persist URLs or unverified links.
type sourceCache map[cacheKey]sourceResult

func (c sourceCache) store(key cacheKey, r sourceResult) {
	c[key] = r
	total := 0
	for _, entry := range c {
		total += entry.bytes
	}
	for len(c) > 64 || total > maxCollectionBytes {
		var oldest cacheKey
		for k, v := range c {
			if oldest.address == "" || v.health.Last.Before(c[oldest].health.Last) {
				oldest = k
			}
		}
		total -= c[oldest].bytes
		delete(c, oldest)
	}
}

// Retry transient requests within a single source deadline, including pagination.
func (r *sourceResult) page(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	for {
		body, err := fetch(ctx, client, address, maxSourceBytes-r.bytes)
		if err == nil {
			r.bytes += len(body)
			return body, nil
		}
		var temporary transientSourceError
		if !errors.As(err, &temporary) || r.health.Retries >= 2 {
			return nil, err
		}
		delay := 200 * time.Millisecond << r.health.Retries
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(delay):
		}
		r.health.Retries++
	}
}

func (r *sourceResult) read(ctx context.Context, client *http.Client, s source, limit int) error {
	add := func(link, origin string) {
		link = normalizeLink(link)
		if len(link) >= bufio.MaxScanTokenSize || strings.ContainsAny(link, "\r\n") || !valid(link) {
			return
		}
		r.items = append(r.items, sourceItem{link, strings.TrimPrefix(origin, s.name)})
	}
	if s.channel == "" {
		body, err := r.page(ctx, client, s.address)
		if err != nil {
			return err
		}
		subscription(body, func(link string) { add(link, s.name) })
	} else {
		posts := telegramPosts{}
		address := s.address
		var before uint64
		for page := 0; page < 10; page++ {
			body, err := r.page(ctx, client, address)
			if err != nil {
				if page > 0 {
					posts.links(s, limit, add)
					if len(r.items) > 0 {
						return fmt.Errorf("older Telegram messages unavailable: %w", err)
					}
				}
				return fmt.Errorf("Telegram preview: %w. Check access to t.me and your proxy settings", err)
			}
			oldest := posts.read(body, s)
			if s.post != "" || len(posts) >= limit || oldest <= 1 || before != 0 && oldest >= before {
				break
			}
			before = oldest
			address = fmt.Sprintf("%s?before=%d", s.address, before)
		}
		posts.links(s, limit, add)
	}
	if len(r.items) == 0 {
		return errors.New("no usable VLESS links")
	}
	return nil
}

// A scheduled hit skips the HTTP request. A cached hit follows a temporary
// failure and never advances the last successful fetch time.
func (o collectionOptions) loadOne(ctx context.Context, s source, client *http.Client, timeout time.Duration, old sourceResult) sourceResult {
	ttl := time.Duration(o.CacheMinutes) * time.Minute
	age := time.Since(old.health.Last)
	if len(old.items) > 0 && age >= 0 && age < time.Duration(s.minutes)*time.Minute && (ttl == 0 || age < ttl) {
		old.health.State = "Scheduled"
		old.health.Retries = 0
		return old
	}
	attempt, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var r sourceResult
	err := r.read(attempt, client, s, o.TelegramLimit)
	if err == nil {
		r.health.State = "Fresh"
		r.health.Last = time.Now()
	} else {
		r.health.State = "Failed"
		r.health.Last = old.health.Last
		r.health.Error = err.Error()
		var temporary transientSourceError
		r.invalidate = !errors.As(err, &temporary) || time.Since(old.health.Last) >= ttl
		if len(r.items) > 0 {
			// Keep the newer preview pages, but don't replace a complete cached window.
			r.health.State = "Partial"
			r.invalidate = false
		} else if !o.StrictSources && !r.invalidate && age >= 0 && len(old.items) > 0 {
			r.items = old.items
			r.bytes += old.bytes
			r.health.State = "Cached"
		}
	}
	r.health.Links = len(r.items)
	return r
}

func (o collectionOptions) load(ctx context.Context, sources []source, transport http.RoundTripper, timeout time.Duration, progress func(int), cache *sourceCache) ([]sourceResult, error) {
	if !o.validCollection() {
		return nil, errors.New("invalid Telegram limit or cache lifetime")
	}
	if o.TelegramLimit == 0 {
		o.TelegramLimit = telegramMessageLimit
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	telegram := telegramHTTPClient(client)
	if telegram != client {
		defer telegram.CloseIdleConnections()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var previous sourceCache
	if cache != nil {
		if *cache == nil {
			*cache = make(sourceCache)
		}
		previous = *cache
	}
	results := make([]sourceResult, len(sources))
	keys := make([]cacheKey, len(sources))
	var total atomic.Int64
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(sourceWorkers, len(sources)) {
		workers.Go(func() {
			for i := range jobs {
				s := sources[i]
				key := cacheKey{address: s.address}
				current := client
				if s.channel != "" {
					current = telegram
					key.limit = o.TelegramLimit
				}
				keys[i] = key
				r := o.loadOne(ctx, s, current, timeout, previous[key])
				if total.Add(int64(r.bytes)) > maxCollectionBytes {
					cancel()
					return
				}
				results[i] = r
			}
		})
	}
dispatch:
	for i := range sources {
		select {
		case <-ctx.Done():
			break dispatch
		case jobs <- i:
		}
		if progress != nil {
			progress(i)
		}
	}
	close(jobs)
	workers.Wait()
	if total.Load() > maxCollectionBytes {
		return nil, errors.New("combined responses exceed 32 MiB")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if cache != nil {
		for i, r := range results {
			if r.health.State == "Fresh" {
				if o.CacheMinutes == 0 && sources[i].minutes == 0 {
					r.items = nil
					r.bytes = 0
				}
				previous.store(keys[i], r)
			} else if r.invalidate && !r.health.Last.IsZero() {
				previous.store(keys[i], sourceResult{health: sourceHealth{Last: r.health.Last}})
			}
		}
	}
	return results, nil
}
