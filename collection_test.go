package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sourceResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestPartialCollectionOrderAndConcurrency(t *testing.T) {
	var input strings.Builder
	for i := range 9 {
		fmt.Fprintf(&input, "feed%d https://example.org/%d?token=private\n", i, i)
	}
	sources, err := parseSources(strings.NewReader(input.String()))
	if err != nil {
		t.Fatal(err)
	}
	var active, peak atomic.Int32
	ready := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	transport := fixtureTransport(func(req *http.Request) (*http.Response, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for p := peak.Load(); n > p; p = peak.Load() {
			if peak.CompareAndSwap(p, n) {
				if n == sourceWorkers {
					close(ready)
				}
				break
			}
		}
		select {
		case <-ready:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
		if req.URL.Path == "/0" {
			return sourceResponse(403, ""), nil
		}
		if req.URL.Path == "/1" {
			time.Sleep(20 * time.Millisecond)
		}
		return sourceResponse(200, sampleLink+"#"+req.URL.Path), nil
	})
	scores := newSourceScores(len(sources))
	data, health, err := (collectionOptions{}).collect(ctx, sources, transport, time.Second, true, nil, scores, nil)
	if err != nil || peak.Load() != sourceWorkers || len(health) != 9 || health[0].State != "Failed" || health[0].Retries != 0 || health[1].State != "Fresh" || health[2].Duplicates != 1 {
		t.Fatal("unexpected concurrency or source outcomes")
	}
	if strings.Count(string(data), "# source ") != 8 || !strings.HasSuffix(string(data), sampleLink+"#/1\n") || scores.stats[8].Found != 1 {
		t.Fatal("completion order changed deduplication or ownership")
	}
	encoded, _ := json.Marshal(health)
	if strings.Contains(string(encoded), "private") || strings.Contains(string(encoded), "example.org") || strings.Contains(string(encoded), "vless:") {
		t.Fatal("source status exposed credentials")
	}
}

func TestSourceRetryAndCancellation(t *testing.T) {
	var calls atomic.Int32
	tr := fixtureTransport(func(*http.Request) (*http.Response, error) {
		if calls.Add(1) < 3 {
			return sourceResponse(503, ""), nil
		}
		return sourceResponse(200, sampleLink), nil
	})
	sources, _ := parseSources(strings.NewReader("feed https://example.org"))
	_, h, err := (collectionOptions{}).collect(t.Context(), sources, tr, 3*time.Second, false, nil, nil, nil)
	if err != nil || calls.Load() != 3 || h[0].Retries != 2 || h[0].State != "Fresh" {
		t.Fatal("transient source did not recover")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tr = func(*http.Request) (*http.Response, error) { cancel(); return sourceResponse(429, ""), nil }
	if _, _, err = (collectionOptions{}).collect(ctx, sources, tr, time.Minute, false, nil, nil, nil); err != context.Canceled {
		t.Fatal("cancellation lost during retry")
	}
}

func TestSourceCacheAndIntervals(t *testing.T) {
	sources, err := parseSources(strings.NewReader("feed https://example.org/secret 15"))
	if err != nil || sources[0].minutes != 15 {
		t.Fatal("invalid source interval")
	}
	code := 200
	var calls int
	tr := fixtureTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return sourceResponse(code, sampleLink), nil
	})
	var cache sourceCache
	o := collectionOptions{CacheMinutes: 30}
	run := func(state string) sourceHealth {
		t.Helper()
		data, h, err := o.collect(t.Context(), sources, tr, 100*time.Millisecond, false, nil, nil, &cache)
		if len(h) != 1 || h[0].State != state || (state == "Failed") != (err != nil) || (len(data) > 0) != (err == nil) {
			t.Fatalf("expected source state %s", state)
		}
		return h[0]
	}
	fresh := run("Fresh")
	code = 503
	if run("Scheduled").Last != fresh.Last || calls != 1 {
		t.Fatal("scheduled reuse fetched again")
	}
	sources[0].minutes = 0
	if run("Cached").Last != fresh.Last || calls != 2 {
		t.Fatal("cache fallback advanced timestamp")
	}
	o.StrictSources = true
	run("Failed")
	o.StrictSources = false
	for k, v := range cache {
		v.health.Last = time.Now().Add(-time.Hour)
		cache[k] = v
	}
	run("Failed")
	code = 200
	run("Fresh")
	code = 401
	run("Failed")
	code = 503
	run("Failed")
}

func TestTelegramPreviewPages(t *testing.T) {
	sources, _ := parseSources(strings.NewReader("feed https://t.me/TestFeed"))
	for _, limit := range []int{10, 25, 50, 100} {
		calls := 0
		tr := fixtureTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host != "t.me" || req.URL.Path != "/s/TestFeed" {
				t.Error("wrong Telegram path")
			}
			high := 150 - 20*calls
			if calls > 0 && req.URL.Query().Get("before") != fmt.Sprint(high+1) {
				t.Error("wrong pagination cursor")
			}
			calls++
			var page strings.Builder
			for id := high; id > high-20; id-- {
				fmt.Fprintf(&page, "<div data-post='TestFeed/%d'>", id)
				if id != 149 {
					fmt.Fprintf(&page, "<div class='tgme_widget_message_text'>%sexample.org:%d</div>", fixturePrefix, id)
				}
				page.WriteString("</div>")
			}
			return sourceResponse(200, page.String()), nil
		})
		o := collectionOptions{TelegramLimit: limit}
		data, h, err := o.collect(t.Context(), sources, tr, 2*time.Second, true, nil, nil, nil)
		if err != nil || h[0].Links != limit-1 || calls != (limit+19)/20 || !strings.Contains(string(data), fmt.Sprintf("# source feed https://t.me/TestFeed/%d\n", 151-limit)) {
			t.Fatalf("incorrect Telegram window of %d messages", limit)
		}
	}
}
func TestAllSourcesFailPreservesExport(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "sources"), filepath.Join(dir, "output")
	if os.WriteFile(input, []byte("feed https://example.org/private"), 0600) != nil || os.WriteFile(output, []byte("previous"), 0600) != nil {
		t.Fatal("fixture setup failed")
	}
	tr := fixtureTransport(func(*http.Request) (*http.Response, error) { return sourceResponse(404, ""), nil })
	err := executeWithTransport([]string{"refresh", "-input", input, "-output", output}, defaultProbe, tr)
	data, _ := os.ReadFile(output)
	if err == nil || strings.Contains(err.Error(), "private") || string(data) != "previous" {
		t.Fatal("all-failed refresh changed export or leaked URL")
	}
}

func TestPartialTelegramWindow(t *testing.T) {
	sources, _ := parseSources(strings.NewReader("feed https://t.me/TestFeed"))
	tr := fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.RawQuery != "" {
			return sourceResponse(503, ""), nil
		}
		return sourceResponse(200, "<div data-post='TestFeed/100'><div class='tgme_widget_message_text'>"+sampleLink+"</div></div>"), nil
	})
	for _, strict := range []bool{false, true} {
		o := collectionOptions{TelegramLimit: 25, StrictSources: strict}
		data, h, err := o.collect(t.Context(), sources, tr, 100*time.Millisecond, false, nil, nil, nil)
		if (err != nil) != strict || h[0].State != "Partial" || (!strict && string(data) != sampleLink+"\n") {
			t.Fatal("incorrect incomplete preview handling")
		}
	}
}

func TestSourceOptionValidation(t *testing.T) {
	for _, value := range []string{"-1", "12", "101", "0"} {
		if execute([]string{"refresh", "-telegram-limit", value, "-input", "-"}, defaultProbe) == nil {
			t.Fatal("invalid Telegram limit accepted")
		}
	}
	for _, value := range []string{"-1", "0", "10081", "invalid"} {
		if _, err := parseSources(strings.NewReader("feed https://example.org " + value)); err == nil {
			t.Fatal("invalid fetch interval accepted")
		}
	}
}
