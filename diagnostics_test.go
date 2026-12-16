package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSafeFailures(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want failure
	}{
		{&net.DNSError{Name: "private.invalid"}, dnsFailure},
		{&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, refusedFailure},
		{&tls.CertificateVerificationError{Err: errors.New("private")}, certificateFailure},
		{context.DeadlineExceeded, timeoutFailure},
		{proxyFailure, proxyFailure},
		{errors.New("private"), unknownFailure},
	} {
		if got := classify(tc.err, unknownFailure); got != tc.want || strings.Contains(got.Error(), "private") {
			t.Fatal("unsafe or incorrect failure code")
		}
	}
}

func TestProbeRetriesAndEndpoint(t *testing.T) {
	for _, endpoint := range []string{defaultProbe.host, alternateHost} {
		o := checkOptions{Reliability: true, Retries: 1, Endpoint: endpoint}
		calls := 0
		b, err := o.prepare(strings.NewReader(sampleLink))
		if err != nil {
			t.Fatal(err)
		}
		_, err = b.execute(t.Context(), 3*time.Second, 1, func(ctx context.Context, u *url.URL) error {
			if (ctx.Value(alternateEndpoint{}) == true) != (endpoint == alternateHost) {
				t.Error("wrong endpoint")
			}
			calls++
			switch calls {
			case 1:
				return context.DeadlineExceeded
			case 3:
				return statusFailure
			}
			return nil
		}, nil, 0)
		d := b.diagnostics()[0]
		if err != nil || calls != 4 || d.Retries != 1 || d.Probes != 3 || d.Successes != 2 || d.Status != "Passed" {
			t.Fatal("retries changed scheduled probe counts or retried a permanent failure")
		}
	}
	for _, o := range []checkOptions{{Retries: -1}, {Retries: 3}, {Endpoint: "http://example.org"}} {
		if o.valid() {
			t.Fatal("accepted invalid probe settings")
		}
	}
}

func TestRetryDeadline(t *testing.T) {
	start := time.Now()
	_, err := (checkOptions{Retries: 2}).run(t.Context(), strings.NewReader(sampleLink), 80*time.Millisecond, 1, func(ctx context.Context, _ *url.URL) error { <-ctx.Done(); return ctx.Err() }, nil)
	if err == nil || time.Since(start) > time.Second {
		t.Fatal("retry exceeded candidate budget")
	}
}

func TestDiagnosticReportSeparateFile(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input"), filepath.Join(dir, "out")
	if os.WriteFile(input, []byte(fixturePrefix+"private.invalid:443?type=private#private"), 0600) != nil {
		t.Fatal("fixture unavailable")
	}
	for _, path := range []string{input, output, "-"} {
		err := execute([]string{"check", "-input", input, "-output", output, "-report", path}, defaultProbe)
		if err == nil || !strings.Contains(err.Error(), "separate report") {
			t.Fatal("unsafe report target")
		}
	}
	report := filepath.Join(dir, "report")
	err := execute([]string{"check", "-input", input, "-output", output, "-report", report}, defaultProbe)
	data, e := os.ReadFile(report)
	if err == nil || e != nil || !strings.Contains(string(data), "Unsupported") || strings.Contains(string(data), "private") {
		t.Fatal("missing or unsafe unsupported report")
	}
}

func TestDesktopRetrySnapshot(t *testing.T) {
	d := fixtureDesktop()
	d.dir = t.TempDir()
	calls := map[string]int{}
	d.verify = func(_ context.Context, u *url.URL) error {
		calls[u.Port()]++
		if calls[u.Port()] == 1 {
			return errors.New("private error")
		}
		return nil
	}
	type response struct {
		Batch, Error string
		Diagnostics  []diagnostic
		Rows         []struct {
			Link    string
			History *linkHistory
		}
		Scores []sourceStat
	}
	run := func(s selection) response {
		t.Helper()
		body, _ := json.Marshal(s)
		w := httptest.NewRecorder()
		d.check(w, httptest.NewRequest("POST", "/api/check", strings.NewReader(string(body))))
		if strings.Contains(w.Body.String(), "private error") {
			t.Fatal("leaked raw error")
		}
		dec := json.NewDecoder(w.Body)
		var last response
		for dec.More() {
			last = response{}
			if dec.Decode(&last) != nil {
				t.Fatal("invalid response")
			}
		}
		return last
	}
	first := run(selection{checkOptions: checkOptions{HistoryDays: 7}, Groups: []string{sampleLink + "\n" + fixturePrefix + "example.org:8443?security=tls\n" + fixturePrefix + "example.org:8888?type=unknown"}, Timeout: 1, Concurrency: 1})
	if first.Batch == "" || len(first.Diagnostics) != 3 || len(first.Rows) != 0 || first.Diagnostics[2].Status != "Unsupported" {
		t.Fatal("expected failures and unsupported diagnostics")
	}
	second := run(selection{Batch: first.Batch, Retry: 1})
	if len(second.Rows) != 1 || second.Scores[0].Passed != 1 || second.Scores[0].Checked != 2 || calls["8443"] != 1 {
		t.Fatal("single retry changed other results")
	}
	if run(selection{Batch: first.Batch, Retry: -1}).Error == "" || run(selection{Batch: second.Batch, Retry: 1}).Error == "" {
		t.Fatal("accepted stale batch or passed ID")
	}
	final := run(selection{Batch: second.Batch, Retry: -1})
	for _, row := range final.Rows {
		if row.History == nil || row.History.Checks != 2 || row.History.Passed != 1 {
			t.Fatal("retry double-counted unchanged results")
		}
	}
	if len(final.Rows) != 2 || final.Scores[0].Score != 100 || final.Batch != "" || calls["443"] != 2 || calls["8443"] != 2 || len(calls) != 2 {
		t.Fatal("retry all lost previous results or repeated a check")
	}
}
