package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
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

const fixturePrefix = "vless://11111111-1111-1111-1111-111111111111@"

func TestCheckCommand(t *testing.T) {
	certs := httptest.NewTLSServer(nil)
	defer certs.Close()
	roots := x509.NewCertPool()
	roots.AddCert(certs.Certificate())
	probe := httpsProbe{"example.com", roots}

	for _, tc := range []struct {
		name, response string
		pass           bool
	}{
		{"success", "HTTP/1.1 204 No Content\r\n\r\n", true},
		{"login page", "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n", false},
		{"redirect", "HTTP/1.1 302 Found\r\nLocation: /generate_204\r\nContent-Length: 0\r\n\r\n", false},
		{"malformed", "HTTP/1.1 204 No Content\r\nbad header\r\n\r\n", false},
		{"timeout", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := tls.Listen("tcp", "127.0.0.1:0", certs.TLS)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(4 * time.Second))
				expected := append([]byte{0}, bytes.Repeat([]byte{0x11}, 16)...)
				expected = append(expected, 0, 1, 1, 187, 2, 11)
				expected = append(expected, "example.com"...)
				got := make([]byte, len(expected))
				if _, err := io.ReadFull(conn, got); err != nil || !bytes.Equal(got, expected) {
					t.Error("invalid VLESS request")
					return
				}
				if tc.response == "" {
					io.Copy(io.Discard, conn)
					return
				}
				conn.Write([]byte{0, 2, 0, 0})
				inner := tls.Server(conn, certs.TLS)
				req, err := http.ReadRequest(bufio.NewReader(inner))
				if err != nil || req.Method != "GET" || req.Host != "example.com" || req.RequestURI != "/generate_204" {
					t.Error("missing or incorrect tunneled HTTPS request")
					return
				}
				io.WriteString(inner, tc.response)
			}()
			dir := t.TempDir()
			input, output := filepath.Join(dir, "input"), filepath.Join(dir, "output")
			link := fixturePrefix + listener.Addr().String() + "?security=tls&type=tcp&encryption=none&sni=example.com"
			if err := os.WriteFile(input, []byte(link+"#first\n"+link+"#second\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(output, []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}
			timeout := "2s"
			if tc.response == "" {
				timeout = "300ms"
			}
			start := time.Now()
			report := filepath.Join(dir, "diagnostics.json")
			err = execute([]string{"check", "-input", input, "-output", output, "-timeout", timeout, "-report", report}, probe)
			if time.Since(start) > 3*time.Second {
				t.Error("deadline exceeded")
			}
			listener.Close()
			<-done
			if (err == nil) != tc.pass {
				t.Fatal("unexpected command outcome", err)
			}
			raw, readErr := os.ReadFile(report)
			var diagnostics []diagnostic
			if readErr != nil || json.Unmarshal(raw, &diagnostics) != nil || len(diagnostics) != 1 || bytes.Contains(raw, []byte("11111111")) || bytes.Contains(raw, []byte("127.0.0.1")) {
				t.Fatal("missing or unsafe diagnostics")
			}
			d := diagnostics[0]
			if (d.Status == "Passed") != tc.pass || !tc.pass && d.Detail == "" {
				t.Fatal("incorrect diagnostic status")
			}
			if tc.name == "timeout" && d.Detail != timeoutFailure.Error() || tc.name == "redirect" && d.Detail != statusFailure.Error() {
				t.Fatal("incorrect timeout or HTTP diagnosis")
			}
			want := "previous"
			if tc.pass {
				want = link + "#first\n"
			}
			got, err := os.ReadFile(output)
			if err != nil || string(got) != want {
				t.Fatal("unexpected export", err)
			}
		})
	}
}

func TestRankingAndConcurrency(t *testing.T) {
	link := func(i int) string { return fmt.Sprintf("%sexample.org:%d?security=tls", fixturePrefix, i) }
	input := link(1) + "\n" + link(2) + "\n" + link(3) + "\n" + link(4) + "&type=unknown\n" + link(5) + "&flow=unknown\n"
	var active, calls atomic.Int32
	both := make(chan struct{})
	verify := func(ctx context.Context, u *url.URL) error {
		if active.Add(1) > 2 {
			t.Error("too many workers")
		}
		defer active.Add(-1)
		if calls.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-ctx.Done():
			return ctx.Err()
		}
		switch u.Port() {
		case "1":
			time.Sleep(50 * time.Millisecond)
		case "2":
		case "3":
			return io.EOF
		default:
			t.Error("unsupported link checked")
		}
		return nil
	}
	got, err := check(strings.NewReader(input), time.Second, 2, verify)
	if err != nil || calls.Load() != 3 || string(got) != link(2)+"\n"+link(1)+"\n" {
		t.Fatal("incorrect ranking or filtering", err)
	}
}

func TestReliabilityRanking(t *testing.T) {
	link := func(port string) string { return fixturePrefix + "example.org:" + port + "?security=tls" }
	input := strings.Join([]string{link("1"), link("2"), link("3"), link("4") + "&type=ws"}, "\n")
	calls := map[string]int{}
	verify := func(ctx context.Context, u *url.URL) error {
		port := u.Port()
		calls[port]++
		if (ctx.Value(alternateEndpoint{}) == true) != (calls[port] == 2) {
			t.Error("wrong endpoint sequence")
		}
		if port == "2" {
			time.Sleep(time.Millisecond)
		}
		if port == "1" && calls[port] == 2 || port == "3" && calls[port] > 1 {
			return io.EOF
		}
		return nil
	}
	options := checkOptions{Reliability: true, Transport: "tcp"}
	data, err := options.run(t.Context(), strings.NewReader(input), time.Second, 1, verify, func(p checkProgress) {
		if p.Result == nil && (p.Total != 3 || p.Filtered != 1 || p.Unsupported != 0) {
			t.Error("incorrect filtered totals")
		}
	})
	if err != nil || string(data) != link("2")+"\n"+link("1")+"\n" || len(calls) != 3 || calls["3"] != 3 {
		t.Fatal("incorrect reliability ranking")
	}
}
