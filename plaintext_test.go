package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestPlaintextOptIn(t *testing.T) {
	opt := checkOptions{AllowPlaintext: true}
	for _, query := range []string{
		"type=tcp&security=&headerType=none&host=unused.example&encryption=none",
		"type=ws&security=none&path=%2F",
		"type=httpupgrade&security=&host=edge.example&sni=unused.example&path=%2F",
	} {
		u, _ := url.Parse(fixturePrefix + "localhost:8080?" + query)
		if _, reason := parseTransport(u); reason != plaintextDisabled {
			t.Error("missing plaintext warning")
		}
		if _, reason := opt.parseTransport(u); reason != "" {
			t.Error(reason)
		}
	}
	for _, query := range []string{"type=ws&security=none&pcs=bad", "type=httpupgrade&security=none&fp=chrome", "type=ws&security=tls&allowInsecure=1", "type=tcp&security=unknown", "type=ws&security=tls&security=none", "type=httpupgrade&security=tls;invalid", "type=grpc&security=none"} {
		u, _ := url.Parse(fixturePrefix + "localhost:8080?" + query)
		if _, reason := opt.parseTransport(u); reason == "" {
			t.Error("accepted invalid security settings")
		}
	}
	u, _ := url.Parse(fixturePrefix + "localhost:443?type=httpupgrade&security=tls")
	if !supported(u) || transportName(u) != "httpupgrade" {
		t.Error("TLS HTTPUpgrade should be enabled by default")
	}
}

func TestPlaintextTunnels(t *testing.T) {
	target := httptest.NewTLSServer(nil)
	defer target.Close()
	roots := x509.NewCertPool()
	roots.AddCert(target.Certificate())
	probe := httpsProbe{"example.com", roots}
	for _, network := range []string{"tcp", "ws", "httpupgrade"} {
		t.Run(network, func(t *testing.T) {
			tunnel := func(conn net.Conn) {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(4 * time.Second))
				header := make([]byte, 34)
				if _, err := io.ReadFull(conn, header); err != nil || string(header[23:]) != "example.com" {
					t.Error("incorrect VLESS destination")
					return
				}
				conn.Write([]byte{0, 0})
				inner := tls.Server(conn, target.TLS)
				req, err := http.ReadRequest(bufio.NewReader(inner))
				if err != nil || req.RequestURI != "/generate_204" {
					t.Error("missing HTTPS probe")
					return
				}
				io.WriteString(inner, "HTTP/1.1 204 No Content\r\n\r\n")
				// Closing the outer transport immediately can interrupt the
				// response while Xray still has it queued for delivery.
				io.Copy(io.Discard, inner)
			}
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			link := fixturePrefix + listener.Addr().String() + "?type=" + network + "&security=none&encryption=none"
			if network == "tcp" {
				go func() {
					if conn, err := listener.Accept(); err == nil {
						tunnel(conn)
					}
				}()
			} else {
				link += "&host=edge.example&path=%2Frelay"
				server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Host != "edge.example" || r.URL.Path != "/relay" || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
						t.Error("invalid upgrade request")
						return
					}
					if network == "ws" {
						websocket.Server{Handler: func(ws *websocket.Conn) { ws.PayloadType = websocket.BinaryFrame; tunnel(ws) }}.ServeHTTP(w, r)
						return
					}
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error("hijack failed")
						return
					}
					io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
					tunnel(conn)
				})}
				go server.Serve(listener)
				defer server.Close()
			}
			opt := checkOptions{Transport: network, AllowPlaintext: true}
			verify := func(ctx context.Context, u *url.URL) error {
				if network == "tcp" {
					return probe.verify(ctx, u)
				}
				cfg, reason := (checkOptions{AllowPlaintext: ctx.Value(plaintextPermission{}) == true}).xrayConfig(u)
				if reason != "" {
					t.Error(reason)
					return io.EOF
				}
				return probe.throughXray(ctx, cfg)
			}
			got, err := opt.run(t.Context(), strings.NewReader(link), 5*time.Second, 1, verify, nil)
			if err != nil || string(got) != link+"\n" {
				t.Fatal("plaintext tunnel check failed", err)
			}
		})
	}
}
