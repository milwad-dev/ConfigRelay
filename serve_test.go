package main

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSubscriptionRefresh(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	host := server.Listener.Addr().String()
	f, err := openFeed(dir, host)
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = f
	server.Start()
	address, err := os.ReadFile(filepath.Join(dir, "subscription.url"))
	if err != nil || strings.TrimSpace(string(address)) != server.URL+f.path {
		t.Fatal("missing client URL")
	}
	endpoint := strings.TrimSpace(string(address))
	get := func(method, address, host string, status int) string {
		t.Helper()
		req, err := http.NewRequest(method, address, nil)
		if err != nil {
			t.Fatal("bad request")
		}
		if host != "" {
			req.Host = host
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal("subscription request failed")
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("unexpected subscription response", resp.StatusCode)
		}
		return string(data)
	}
	get("GET", endpoint, "", 503)
	sourceFile := filepath.Join(dir, "sources")
	if err := os.WriteFile(sourceFile, []byte("test https://example.org/list"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	next := strings.Replace(sampleLink, "443", "8443", 1)
	bad := strings.Replace(sampleLink, "443", "9999", 1)
	p := pipeline{input: sourceFile, sourceTimeout: time.Second, timeout: time.Second, concurrency: 2,
		transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
			body := sampleLink + "\n" + bad
			switch calls.Add(1) {
			case 1:
			case 2:
				return nil, errors.New("source offline")
			case 3:
				body = bad
			default:
				body = next
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}),
		verify: func(_ context.Context, u *url.URL) error {
			if u.Port() == "9999" {
				return errors.New("unreachable")
			}
			return nil
		}}
	for i := range 3 {
		err := p.update(f)
		if (err == nil) != (i == 0) {
			t.Fatal("wrong refresh result", i)
		}
		if get("GET", endpoint, "", 200) != base64.StdEncoding.EncodeToString([]byte(sampleLink+"\n")) {
			t.Fatal("incorrect subscription after refresh", i)
		}
	}
	get("GET", server.URL+"/wrong", "", 404)
	get("GET", endpoint, "other.example", 404)
	get("POST", endpoint, "", 405)
	if get("HEAD", endpoint, "", 200) != "" {
		t.Fatal("HEAD returned data")
	}
	restored, err := openFeed(dir, host)
	if err != nil || restored.path != f.path || restored.payload.Load() == nil || *restored.payload.Load() != *f.payload.Load() {
		t.Fatal("restart lost last good subscription")
	}
	stopped := make(chan error, 1)
	done := make(chan error, 1)
	go func() { done <- p.run(f, 20*time.Millisecond, stopped) }()
	defer func() { stopped <- nil; <-done }()
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 5 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if calls.Load() < 5 || get("GET", endpoint, "", 200) != base64.StdEncoding.EncodeToString([]byte(next+"\n")) {
		t.Fatal("automatic refresh failed")
	}
}

func TestServeFlags(t *testing.T) {
	for _, args := range [][]string{{"-port", "0"}, {"-interval", "0s"}, {"-concurrency", "129"}, {"-input", "-"}, {"-timeout", "0s"}, {"-source-timeout", "-1s"}} {
		if serve(args, defaultProbe, nil) == nil {
			t.Fatal("accepted invalid flags")
		}
	}
}
