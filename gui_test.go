package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func fixtureDesktop() *desktop {
	return &desktop{host: "127.0.0.1:19871", token: "fixture", sources: []source{{name: "primary", address: "https://example.org/private"}, {name: "backup", address: "https://example.org/other"}},
		transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != "/private" {
				return nil, errors.New("wrong source")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sampleLink + "#first"))}, nil
		}),
		verify: func(ctx context.Context, u *url.URL) error {
			switch u.Port() {
			case "443":
				return nil
			case "9999":
				<-ctx.Done()
				return ctx.Err()
			default:
				return errors.New("unavailable")
			}
		}}
}

func TestDesktop(t *testing.T) {
	d := fixtureDesktop()
	h := d.handler()
	request := func(method, path, token, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+d.host+path, strings.NewReader(body))
		r.Header.Set("X-Session", token)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/", "/app.js", "/style.css"} {
		if w := request("GET", path, "", "", ""); w.Code != 200 || w.Body.Len() == 0 {
			t.Fatal("missing embedded asset", path)
		}
	}
	if request("GET", "/api/sources", "", "", "").Code != 403 || request("POST", "/api/check", d.token, "https://other.example", "").Code != 403 {
		t.Fatal("unauthorized request accepted")
	}
	names := request("GET", "/api/sources", d.token, "", "")
	if strings.TrimSpace(names.Body.String()) != `["primary","backup"]` {
		t.Fatal("unexpected source metadata")
	}
	input := selection{Names: []string{"primary"}, Links: sampleLink + "#second\n" + fixturePrefix + "example.org:8443?security=tls\n" + fixturePrefix + "example.org:1234?type=ws", Concurrency: 2, Timeout: 2}
	body, _ := json.Marshal(input)
	w := request("POST", "/api/check", d.token, "http://"+d.host, string(body))
	if !w.Flushed || w.Code != 200 {
		t.Fatal("missing check stream")
	}
	type event struct {
		Source, Total, Unsupported int
		Passed                     *bool
		Rows                       []struct{ Link string }
	}
	var events []event
	decoder := json.NewDecoder(w.Body)
	for decoder.More() {
		events = append(events, event{})
		if decoder.Decode(&events[len(events)-1]) != nil {
			t.Fatal("malformed event")
		}
	}
	if len(events) != 5 || events[0].Source != 1 || events[1].Total != 2 || events[1].Unsupported != 1 || events[2].Passed == nil || events[3].Passed == nil || *events[2].Passed == *events[3].Passed || len(events[4].Rows) != 1 || events[4].Rows[0].Link != sampleLink+"#first" {
		t.Fatal("incorrect progress or export")
	}
}

func TestDesktopCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := checkWithProgress(ctx, strings.NewReader(sampleLink+"\n"+fixturePrefix+"example.org:9999?security=tls"), time.Minute, 1, func(ctx context.Context, _ *url.URL) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}, nil)
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled check returned data")
		}
	case <-time.After(time.Second):
		t.Fatal("cancel did not stop worker")
	}
}

func TestDefaultChannels(t *testing.T) {
	d := fixtureDesktop()
	channels := d.defaultChannels()
	if len(channels) != 4 {
		t.Fatal("expected four default channels")
	}
	for i, name := range []string{"FreakConfig", "ZibaNabz", "VmessProtocol", "v2rayngvpn"} {
		c := channels[i]
		if !c.Selected || c.Title != name || c.Address != "https://t.me/"+name {
			t.Fatal("incorrect default channel")
		}
	}
	sources, err := parseSources(strings.NewReader("one https://t.me/s/freakconfig/\ntwo https://t.me/ZibaNabz/12"))
	if err != nil {
		t.Fatal(err)
	}
	d.sources = sources
	if got := d.defaultChannels(); len(got) != 3 || got[0].Title != "ZibaNabz" {
		t.Fatal("channel and single post must be distinguished")
	}
}
