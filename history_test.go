package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func historyFixture(t *testing.T, link string, ms int) result {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal("invalid fixture")
	}
	return result{proxy: u, link: link, passed: ms >= 0, elapsed: time.Duration(ms) * time.Millisecond}
}
func TestHistoryPersistence(t *testing.T) {
	dir := t.TempDir()
	link := sampleLink + "&sni=sensitive.example#private"
	now := time.Now()
	q := historyRequest{dir: dir, network: "Home", days: 30, now: now.Add(-8 * 24 * time.Hour)}
	add := func(ms int) *linkHistory {
		t.Helper()
		q.observations = []result{historyFixture(t, link, ms)}
		stats, err := q.run(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return stats[historyID(link)]
	}
	add(400)
	q.now = now.Add(-48 * time.Hour)
	add(-1)
	q.now = now.Add(-time.Hour)
	add(200)
	q.now = now
	h := add(300)
	if h.Checks != 4 || h.Streak != 2 || h.MeanMS != 300 || h.Day != 100 || h.Week != 67 || h.LastSuccess != now.UnixMilli() || len(h.Recent) != 4 || h.Recent[2] != -1 || h.Score <= 0 {
		t.Fatal("incorrect history metrics")
	}
	data, err := os.ReadFile(filepath.Join(dir, "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"11111111", "sensitive", "private", "vless://"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("credential data in history")
		}
	}
	q.observations = nil
	q.network = "work"
	if stats, err := q.run(t.Context()); err != nil || len(stats) != 0 {
		t.Fatal("networks mixed")
	}
	q.network = "home"
	q.now = now.Add(31 * 24 * time.Hour)
	if stats, err := q.run(t.Context()); err != nil || len(stats) != 0 {
		t.Fatal("expired rows retained")
	}
}

func TestSmartRankingAndHistoryAPI(t *testing.T) {
	dir := t.TempDir()
	other := fixturePrefix + "example.org:8443?security=tls"
	now := time.Now()
	q := historyRequest{dir: dir, network: "Home", now: now.Add(-time.Hour), days: 30}
	for range 4 {
		q.observations = append(q.observations, historyFixture(t, sampleLink, 350), historyFixture(t, other, -1))
	}
	if _, err := q.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	d := fixtureDesktop()
	d.dir = dir
	request := func(method, token, body string, code int) []linkHistory {
		t.Helper()
		req := httptest.NewRequest(method, "http://"+d.host+"/api/history?network=Home", strings.NewReader(body))
		req.Header.Set("X-Session", token)
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("history status %d, want %d", w.Code, code)
		}
		var entries []linkHistory
		if code == 200 && json.Unmarshal(w.Body.Bytes(), &entries) != nil {
			t.Fatal("invalid history response")
		}
		return entries
	}
	request("DELETE", "", "", 403)
	o := checkOptions{Smart: true, Network: "home", historyDir: dir}
	fails := false
	run := func() string {
		t.Helper()
		data, err := o.run(t.Context(), strings.NewReader(other+"\n"+sampleLink+"#new"), time.Second, 1, func(_ context.Context, u *url.URL) error {
			if u.Port() == "443" {
				time.Sleep(time.Millisecond)
			} else if fails {
				return errors.New("offline")
			}
			return nil
		}, nil)
		if err != nil {
			t.Fatal("rank failed")
		}
		return string(data)
	}
	if !strings.HasPrefix(run(), sampleLink) {
		t.Fatal("stability did not outweigh latency")
	}
	entries := request("PATCH", d.token, `{"ID":"`+historyID(other)+`","Pinned":true,"Favorite":true}`, 200)
	if len(entries) != 2 || !entries[0].Pinned || !entries[0].Favorite {
		t.Fatal("missing preferences")
	}
	if !strings.HasPrefix(run(), other) {
		t.Fatal("pin ignored")
	}
	fails = true
	if strings.Contains(run(), other) {
		t.Fatal("failed pin exported")
	}
	if len(request("DELETE", d.token, "", 200)) != 0 || len(request("GET", d.token, "", 200)) != 0 {
		t.Fatal("clear failed")
	}
}

func TestHistoryUnavailableAndDisabled(t *testing.T) {
	dir := t.TempDir()
	o := checkOptions{historyDir: dir}
	verify := func(context.Context, *url.URL) error { return nil }
	if _, err := o.run(t.Context(), strings.NewReader(sampleLink), time.Second, 1, verify, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "history.sqlite")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("disabled history created a database")
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	o.Smart = true
	b, err := o.prepare(strings.NewReader(sampleLink))
	if err != nil {
		t.Fatal(err)
	}
	data, err := b.execute(t.Context(), time.Second, 1, verify, nil, 0)
	if err != nil || b.historyWarning == "" || string(data) != sampleLink+"\n" {
		t.Fatal("history error lost verified output")
	}
	for _, bad := range []checkOptions{{HistoryDays: -1}, {HistoryDays: 366}, {Smart: true, Reliability: true}, {Network: sampleLink}} {
		if bad.valid() {
			t.Fatal("invalid history options accepted")
		}
	}
}
