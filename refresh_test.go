package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

const sampleLink = fixturePrefix + "example.org:443?security=tls&type=tcp"

func TestTelegramLatestMessages(t *testing.T) {
	var page strings.Builder
	for _, id := range []int{101, 100, 99, 98, 97, 96, 95, 94, 93, 92, 91, 100} {
		fmt.Fprintf(&page, "<div data-post='TestFeed/%d'>", id)
		if id != 99 {
			fmt.Fprintf(&page, "<div class='tgme_widget_message_text'>%s#%d", sampleLink, id)
			if id == 100 {
				fmt.Fprintf(&page, "<br>%s#extra", sampleLink)
			}
			page.WriteString("</div>")
		}
		page.WriteString("</div>")
	}
	page.WriteString("<div data-post='OtherFeed/102'></div>")
	for _, tc := range []struct{ post, want string }{
		{"", "92 93 94 95 96 97 98 100 extra 101"},
		{"91", "91"},
	} {
		var labels []string
		telegramLinks([]byte(page.String()), source{channel: "testfeed", post: tc.post}, func(link, origin string) {
			_, label, _ := strings.Cut(link, "#")
			labels = append(labels, label)
		})
		if strings.Join(labels, " ") != tc.want {
			t.Error("incorrect latest-message selection")
		}
	}
}

func TestRefresh(t *testing.T) {
	second := fixturePrefix + "example.org:8443"
	escaped := strings.ReplaceAll(sampleLink, "&", "&amp;")
	preview := "<div data-post='TestFeed/41'><div class='tgme_widget_message_text'>" + second + "#wrong</div></div>" +
		"<div data-post='TestFeed/42'><div class='tgme_widget_message_text js-message_text'>" +
		"<code>" + escaped + "#later</code><br><a href='" + second + "#post'>open</a></div></div>"
	transport := fixtureTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.String() {
		case "https://example.org/private?token=hidden":
			body = "# comment\ninvalid\n" + sampleLink + "#first\n"
		case "https://example.org/base64":
			body = base64.StdEncoding.EncodeToString([]byte(sampleLink + "#other\n"))
		case "https://t.me/s/TestFeed/42":
			body = preview
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	input := "# sources\nprimary https://example.org/private?token=hidden\nbackup https://example.org/base64\nposts https://t.me/TestFeed/42\n"
	plain := sampleLink + "#first\n" + second + "#post\n"
	annotated := "# source primary\n# source backup\n# source posts https://t.me/TestFeed/42\n" + sampleLink + "#first\n# source posts https://t.me/TestFeed/42\n" + second + "#post\n"
	for _, withOrigins := range []bool{true, false} {
		got, err := refresh(strings.NewReader(input), transport, time.Second, withOrigins)
		want := plain
		if withOrigins {
			want = annotated
		}
		if err != nil || string(got) != want {
			t.Fatal("unexpected links or provenance", err)
		}
		offline, err := collect(strings.NewReader(string(got)))
		if err != nil || string(offline) != plain {
			t.Fatal("offline import failed")
		}
	}
}

func TestStrictRefreshPreservesSnapshot(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			io.WriteString(w, sampleLink)
		case "/empty":
			io.WriteString(w, "no links")
		case "/large":
			io.WriteString(w, sampleLink+"\n"+strings.Repeat("x", maxSourceBytes))
		case "/redirect":
			http.Redirect(w, r, "/ok", 302)
		case "/slow":
			<-r.Context().Done()
		default:
			w.WriteHeader(503)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "sources"), filepath.Join(dir, "collected")
	runRefresh := func(extra string) error {
		t.Helper()
		name := "primary"
		if extra != "" {
			name = "changed"
		}
		if err := os.WriteFile(input, []byte(name+" "+server.URL+"/ok\n"+extra), 0600); err != nil {
			t.Fatal(err)
		}
		return executeWithTransport([]string{"refresh", "-strict-sources", "-input", input, "-output", output, "-timeout", "500ms"}, defaultProbe, server.Client().Transport)
	}
	if err := runRefresh(""); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"empty", "large", "redirect", "slow", "failure"} {
		if err := runRefresh("other " + server.URL + "/" + path + "?token=hidden"); err == nil || strings.Contains(err.Error(), "hidden") {
			t.Fatal("missing or unsafe error", path)
		}
		data, err := os.ReadFile(output)
		if err != nil || string(data) != "# source primary\n"+sampleLink+"\n" {
			t.Fatal("snapshot changed", path)
		}
	}
}

func TestSourceValidation(t *testing.T) {
	for _, input := range []string{"# empty", "one http://example.org", "one https://t.me/+invite", "one https://example.org\none https://example.net", "one https://user:secret@example.org"} {
		if _, err := parseSources(strings.NewReader(input)); err == nil {
			t.Fatal("invalid source accepted")
		}
	}
	sources, err := parseSources(strings.NewReader("feed https://t.me/TestFeed"))
	if err != nil || sources[0].address != "https://t.me/s/TestFeed" {
		t.Fatal("channel preview URL incorrect")
	}
}

func TestLocalTelegramProxy(t *testing.T) {
	const secure = "  HTTPSEnable : 1\n  HTTPSProxy : 127.0.0.1\n  HTTPSPort : 10808\n"
	const socks = "SOCKSEnable : 1\nSOCKSProxy : ::1\nSOCKSPort : 1080\n"
	for _, tc := range []struct{ settings, want string }{
		{secure + socks, "http://127.0.0.1:10808"},
		{socks, "socks5://[::1]:1080"},
		{strings.Replace(secure, "Enable : 1", "Enable : 0", 1), ""},
		{strings.Replace(secure, "10808", "65536", 1), ""},
		{strings.Replace(secure, "127.0.0.1", "remote.example", 1), ""},
	} {
		if got := localTelegramProxy(tc.settings); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestTelegramTimeout(t *testing.T) {
	transport := fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://t.me/s/TestFeed" {
			t.Fatal("wrong preview URL")
		}
		return nil, context.DeadlineExceeded
	})
	_, err := refresh(strings.NewReader("feed https://t.me/TestFeed"), transport, time.Second, false)
	if err == nil || !strings.Contains(err.Error(), "Telegram preview: source request timed out") || strings.Contains(err.Error(), "TestFeed") {
		t.Fatal("missing or unsafe Telegram timeout diagnostic")
	}
}
