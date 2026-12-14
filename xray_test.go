package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/xtls/xray-core/proxy/vless/encryption"
)

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c bufferedConn) Read(data []byte) (int, error) { return c.reader.Read(data) }

func TestEncryptedHTTPCheck(t *testing.T) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal("key generation failed")
	}
	var server encryption.ServerInstance
	if err := server.Init([][]byte{key.Bytes()}, 0, 0, 0, ""); err != nil {
		t.Fatal("server init failed")
	}
	defer server.Close()
	certs := httptest.NewTLSServer(nil)
	defer certs.Close()
	roots := x509.NewCertPool()
	roots.AddCert(certs.Certificate())
	probe := httpsProbe{"example.com", roots}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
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
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		reader := bufio.NewReader(conn)
		head, err := http.ReadRequest(reader)
		if err != nil || head.Host != "header.example" || head.Method != "GET" || head.RequestURI != "/" {
			t.Error("incorrect HTTP header")
			return
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n"); err != nil {
			return
		}
		encrypted, err := server.Handshake(bufferedConn{conn, reader}, nil)
		if err != nil {
			t.Error("Xray handshake failed")
			return
		}
		expected := append([]byte{0}, bytes.Repeat([]byte{0x11}, 16)...)
		expected = append(expected, 0, 1, 1, 187, 2, 11)
		expected = append(expected, "example.com"...)
		got := make([]byte, len(expected))
		if _, err := io.ReadFull(encrypted, got); err != nil || !bytes.Equal(got, expected) {
			t.Error("invalid encrypted VLESS request")
			return
		}
		encrypted.Write([]byte{0, 0})
		inner := tls.Server(encrypted, certs.TLS)
		request, err := http.ReadRequest(bufio.NewReader(inner))
		if err != nil || request.Host != "example.com" || request.RequestURI != "/generate_204" {
			t.Error("missing HTTPS probe")
			return
		}
		io.WriteString(inner, "HTTP/1.1 204 No Content\r\n\r\n")
	}()
	public := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	link := fixturePrefix + listener.Addr().String() + "?encryption=mlkem768x25519plus.native.0rtt." + public + "&security=none&type=tcp&headerType=http&host=header.example#first"
	escaped := strings.NewReplacer("vless:", `vless\:`, ".", `\.`).Replace(link) + `\`
	output, err := check(strings.NewReader(escaped+"\n"+strings.Replace(link, "first", "second", 1)), 4*time.Second, 2, probe.verify)
	listener.Close()
	<-done
	if err != nil || string(output) != link+"\n" {
		t.Fatal("encrypted link did not pass and deduplicate")
	}
}

func TestTransportOptions(t *testing.T) {
	public := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))
	encrypted := "security=none&encryption=mlkem768x25519plus.native.1rtt." + public
	for _, tc := range []struct {
		options string
		ok      bool
	}{
		{encrypted, true}, {encrypted + "&headerType=http&host=header.example&path=%2Fprobe", true},
		{"security=none&encryption=none", false},
		{encrypted + "!", false}, {encrypted + "&security=tls", false},
		{encrypted + "&headerType=http&host=invalid%0D%0Ahost", false},
		{encrypted + "&headerType=http&host=header.example&path=%2F%0A", false},
		{encrypted + "&type=ws", false},
	} {
		u, err := url.Parse(fixturePrefix + "localhost:8086?" + tc.options)
		if err != nil || supported(u) != tc.ok {
			t.Fatal("incorrect Xray transport classification")
		}
	}
	if _, err := checkWithProgress(context.Background(), strings.NewReader(fixturePrefix+"localhost:8086?security=none"), time.Second, 1, nil, func(p checkProgress) {
		if len(p.Reasons) != 1 || p.Unsupported != 1 {
			t.Error("missing unsupported reason")
		}
	}); err == nil {
		t.Fatal("unexpected success")
	}
}
