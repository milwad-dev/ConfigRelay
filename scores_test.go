package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSourceReliability(t *testing.T) {
	d := fixtureDesktop()
	calls := 0
	d.verify = func(ctx context.Context, u *url.URL) error {
		calls++
		if u.Port() != "443" || ctx.Value(alternateEndpoint{}) == true {
			return io.EOF
		}
		return nil
	}
	failed := fixturePrefix + "example.org:8443?security=tls"
	group := strings.Join([]string{sampleLink + "#second", sampleLink, failed, failed + "&type=ws", fixturePrefix + "example.org:1234?type=unknown"}, "\n")
	s := selection{Names: []string{"primary"}, Groups: []string{group, failed}, Timeout: 3, Concurrency: 1, checkOptions: checkOptions{Reliability: true, Transport: "tcp"}}
	type event struct {
		Scores []sourceStat
		Rows   []struct {
			Score   int
			Sources []int
		}
		Error string
	}
	run := func() event {
		body, _ := json.Marshal(s)
		w := httptest.NewRecorder()
		d.check(w, httptest.NewRequest("POST", "/api/check", strings.NewReader(string(body))))
		dec := json.NewDecoder(w.Body)
		var last event
		for dec.More() {
			last = event{}
			if dec.Decode(&last) != nil {
				t.Fatal("invalid progress")
			}
		}
		return last
	}
	last := run()
	if calls != 6 || len(last.Scores) != 3 || last.Scores[0] != (sourceStat{1, 1, 1, 100}) || last.Scores[1] != (sourceStat{4, 2, 1, 50}) || last.Scores[2] != (sourceStat{1, 1, 0, 0}) {
		t.Fatal("incorrect source counts or duplicate probes")
	}
	if len(last.Rows) != 1 || last.Rows[0].Score != 67 || len(last.Rows[0].Sources) != 2 || last.Rows[0].Sources[0] != 0 || last.Rows[0].Sources[1] != 1 {
		t.Fatal("incorrect link reliability or attribution")
	}
	s.Names = nil
	s.Groups = []string{failed}
	last = run()
	if last.Error == "" || len(last.Scores) != 1 || last.Scores[0].Checked != 1 || last.Scores[0].Score != 0 {
		t.Fatal("missing score for failed run")
	}
}

func TestScoreSourceLimit(t *testing.T) {
	s := newSourceScores(64)
	s.add(63, "test")
	s.add(63, "test")
	s.record(&result{link: "test", passed: true})
	if s.stats[63] != (sourceStat{1, 1, 1, 100}) {
		t.Fatal("last source not counted")
	}
	if _, err := fixtureDesktop().selected(selection{Timeout: 1, Concurrency: 1, Groups: make([]string, 65)}); err == nil {
		t.Fatal("accepted too many sources")
	}
}
