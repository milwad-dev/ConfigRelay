package main

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/tls/cert"
	"github.com/xtls/xray-core/proxy/vless/encryption"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/splithttp"
	"github.com/xtls/xray-core/transport/internet/stat"
	xtls "github.com/xtls/xray-core/transport/internet/tls"
)

func TestEncryptedXHTTP(t *testing.T) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal("key generation failed")
	}
	var server encryption.ServerInstance
	if err := server.Init([][]byte{key.Bytes()}, 0, 0, 0, ""); err != nil {
		t.Fatal("server init failed")
	}
	defer server.Close()
	endpoint := httptest.NewTLSServer(nil)
	defer endpoint.Close()
	roots := x509.NewCertPool()
	roots.AddCert(endpoint.Certificate())
	probe := httpsProbe{"example.com", roots}

	certificate, hash := cert.MustGenerate(nil, cert.CommonName("front.example"))
	staticCert := xtls.ParseCertificate(certificate)
	staticCert.OneTimeLoading = true
	settings := &internet.MemoryStreamConfig{
		ProtocolName:     "splithttp",
		ProtocolSettings: &splithttp.Config{Host: "edge.example", Path: "/", Mode: "auto"},
		SecurityType:     "tls",
		SecuritySettings: &xtls.Config{Certificate: []*xtls.Certificate{staticCert}, NextProtocol: []string{"h2"}},
	}
	// Xray treats port zero as a Unix socket. Pick an ephemeral TCP port first.
	reserve, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserve.Addr().(*net.TCPAddr).Port
	reserve.Close()
	listener, err := splithttp.ListenXH(t.Context(), xnet.LocalHostIP, xnet.Port(port), settings, func(c stat.Connection) {
		go func() {
			defer c.Close()
			encrypted, err := server.Handshake(c, nil)
			if err != nil {
				t.Error("VLESS encryption handshake failed")
				return
			}
			header := make([]byte, 34)
			if _, err := io.ReadFull(encrypted, header); err != nil || string(header[23:]) != "example.com" {
				t.Error("incorrect tunnel destination")
				return
			}
			encrypted.Write([]byte{0, 0})
			inner := tls.Server(encrypted, endpoint.TLS)
			req, err := http.ReadRequest(bufio.NewReader(inner))
			if err != nil || req.RequestURI != "/generate_204" {
				t.Error("missing HTTPS check")
				return
			}
			io.WriteString(inner, "HTTP/1.1 204 No Content\r\n\r\n")
		}()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	public := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	pin := hex.EncodeToString(hash[:])
	link := fixturePrefix + listener.Addr().String() + "?encryption=mlkem768x25519plus.native.0rtt." + public + "&security=tls&sni=front.example&fp=firefox&alpn=h2&insecure=0&allowInsecure=0&pcs=" + pin + "&type=xhttp&host=edge.example&path=%2F&mode=auto#test"
	escaped := strings.Replace(link, "vless:", `vless\:`, 1) + `\`
	verify := func(ctx context.Context, u *url.URL) error {
		config, reason := xrayConfig(u)
		if reason != "" {
			t.Error(reason)
			return io.EOF
		}
		return probe.throughXray(ctx, config)
	}
	options := checkOptions{Transport: "xhttp"}
	got, err := options.run(t.Context(), strings.NewReader(escaped), 5*time.Second, 1, verify, nil)
	if err != nil || string(got) != link+"\n" {
		t.Fatal("encrypted XHTTP check failed", err)
	}
	wrong := strings.Replace(link, pin, strings.Repeat("0", 64), 1)
	u, _ := url.Parse(wrong)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if verify(ctx, u) == nil {
		t.Fatal("accepted incorrect certificate pin")
	}
}

func TestXHTTPValidation(t *testing.T) {
	base := fixturePrefix + "example.org:443?type=xhttp&security=tls"
	for _, extra := range []string{"&pcs=abc", "&pcs=" + strings.Repeat("z", 64), "&insecure=1", "&allowInsecure=true", "&mode=invalid", "&host=bad%0Ahost", "&encryption=mlkem768x25519plus.native.0rtt.invalid"} {
		u, _ := url.Parse(base + extra)
		if supported(u) {
			t.Error("accepted invalid XHTTP option")
		}
	}
	for _, mode := range []string{"auto", "packet-up", "stream-up", "stream-one"} {
		u, _ := url.Parse(base + "&mode=" + mode)
		profile, reason := parseTransport(u)
		if reason != "" || !profile.worker || transportName(u) != "xhttp" {
			t.Error("incorrect XHTTP profile", reason)
		}
	}
}
