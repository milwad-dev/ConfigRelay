package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func sampleProfile() profile {
	return profile{Minutes: 15, Timeout: 5, Concurrency: 2, checkOptions: checkOptions{Transport: "tcp", Reliability: true}, Sources: []savedSource{
		{Name: "primary", Selected: true}, {Address: "https://t.me/TestFeed", Title: "TestFeed"}, {Links: sampleLink + "#pasted", Selected: true},
	}}
}

func TestProfileAPI(t *testing.T) {
	d := fixtureDesktop()
	d.dir = t.TempDir()
	h := d.handler()
	request := func(method, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+d.host+"/api/settings", strings.NewReader(body))
		r.Header.Set("X-Session", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	p := sampleProfile()
	p.Auto = true
	p.collectionOptions = collectionOptions{TelegramLimit: 50, CacheMinutes: 120, StrictSources: true}
	p.Sources[0].Minutes = 45
	p.Resolved = map[string]string{"primary": "https://untrusted.example"}
	data, _ := json.Marshal(p)
	if request("PUT", "wrong", string(data)).Code != 403 || request("PUT", d.token, string(data)).Code != 204 {
		t.Fatal("settings authorization or save failed")
	}
	info, err := os.Stat(filepath.Join(d.dir, "settings.json"))
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatal("missing or non-private settings")
	}
	restored, err := loadProfile(d.dir)
	if err != nil || restored == nil || !restored.Auto || !restored.Reliability || restored.Minutes != 15 || restored.Resolved["primary"] != d.sources[0].address {
		t.Fatal("settings round trip failed")
	}
	s := restored.selection()
	if s.collectionOptions != p.collectionOptions || len(s.Intervals) != 1 || s.Intervals[0] != 45 || len(s.Extra) != 1 || s.Extra[0] != d.sources[0].address || s.Links != sampleLink+"#pasted" {
		t.Fatal("incorrect saved selection")
	}
	if _, err := serviceProfile(d.dir); err == nil {
		t.Fatal("service would duplicate window schedule")
	}
	if request("GET", "", "").Code != 403 || strings.Contains(request("GET", d.token, "").Body.String(), "private") {
		t.Fatal("named URL exposed")
	}
	p.Minutes = 0
	invalid, _ := json.Marshal(p)
	if request("PUT", d.token, string(invalid)).Code != 400 {
		t.Fatal("accepted invalid interval")
	}
	if restored, err := loadProfile(d.dir); err != nil || restored == nil || restored.Minutes != 15 {
		t.Fatal("invalid update replaced saved profile")
	}
	if request("DELETE", d.token, "").Code != 204 || strings.TrimSpace(request("GET", d.token, "").Body.String()) != "null" {
		t.Fatal("settings not cleared")
	}
}

func TestScheduledRefresh(t *testing.T) {
	d := fixtureDesktop()
	d.dir = t.TempDir()
	p := sampleProfile()
	p.Resolved = map[string]string{"primary": d.sources[0].address}
	f, err := openFeed(d.dir, "127.0.0.1:1234")
	if err != nil {
		t.Fatal(err)
	}
	n, err := d.refreshFeed(t.Context(), p, f)
	if err != nil || n != 1 {
		t.Fatal("initial refresh failed")
	}
	d.transport = fixtureTransport(func(*http.Request) (*http.Response, error) { return nil, io.EOF })
	if n, err = d.refreshFeed(t.Context(), p, f); err != nil || n != 1 || len(d.health) != 1 || d.health[0].State != "Failed" {
		t.Fatal("failed remote prevented local verification")
	}
	prior := f.payload.Load()
	p.StrictSources = true
	if _, err = d.refreshFeed(t.Context(), p, f); err == nil || f.payload.Load() != prior {
		t.Fatal("failed collection changed feed")
	}
	cached, err := os.ReadFile(f.cache)
	if err != nil || string(cached) != sampleLink+"#pasted\n" {
		t.Fatal("incorrect verified cache")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var calls int
	var end time.Time
	schedule(ctx, 10*time.Millisecond, func() {
		calls++
		if calls == 2 {
			if time.Since(end) < 10*time.Millisecond {
				t.Error("interval started before completion")
			}
			cancel()
		}
		time.Sleep(15 * time.Millisecond)
		end = time.Now()
	})
	if calls != 2 {
		t.Fatal("unexpected schedule count")
	}
}

func TestBackgroundControl(t *testing.T) {
	d := fixtureDesktop()
	d.dir = t.TempDir()
	p := sampleProfile()
	p.Resolved = map[string]string{"primary": d.sources[0].address}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.runService(ctx, p, l) }()
	request := func(action, key string) (int, serviceStatus) {
		req, _ := http.NewRequestWithContext(ctx, "POST", "http://"+l.Addr().String()+"/"+action, nil)
		req.Header.Set("X-Control", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal("control request failed")
		}
		defer resp.Body.Close()
		var state serviceStatus
		if resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&state) != nil {
			t.Fatal("invalid response")
		}
		return resp.StatusCode, state
	}
	if code, _ := request("stop", "wrong"); code != 404 {
		t.Fatal("unauthorized control allowed")
	}
	key, err := os.ReadFile(filepath.Join(d.dir, "background", "control"))
	if err != nil {
		t.Fatal(err)
	}
	for {
		code, state := request("status", string(key))
		if code != 200 || !state.Running || state.Failed {
			t.Fatal("unexpected status")
		}
		if state.Passed == 1 && !state.Next.IsZero() {
			if len(state.Health) != 1 || state.Health[0].State != "Fresh" || state.Health[0].Last.IsZero() {
				t.Fatal("missing background source health")
			}
			break
		}
		time.Sleep(time.Millisecond)
	}
	if code, _ := request("stop", string(key)); code != 200 {
		t.Fatal("stop failed")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("service did not stop")
	}
}
