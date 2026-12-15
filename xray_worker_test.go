package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/proxyman"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	xtls "github.com/xtls/xray-core/transport/internet/tls"
	"golang.org/x/net/websocket"
)

func TestXrayWebSocket(t *testing.T) {
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = websocket.Server{Handler: func(ws *websocket.Conn) {
		if ws.Request().URL.Path != "/relay" || ws.Request().Host != "edge.example" {
			t.Error("wrong WebSocket request")
			return
		}
		ws.PayloadType = websocket.BinaryFrame
		ws.SetDeadline(time.Now().Add(4 * time.Second))
		header := make([]byte, 34)
		if _, err := io.ReadFull(ws, header); err != nil || string(header[23:]) != "example.com" {
			t.Error("missing VLESS header")
			return
		}
		ws.Write([]byte{0, 0})
		inner := tls.Server(ws, server.TLS)
		req, err := http.ReadRequest(bufio.NewReader(inner))
		if err != nil || req.URL.Path != "/generate_204" {
			t.Error("missing HTTPS probe")
			return
		}
		io.WriteString(inner, "HTTP/1.1 204 No Content\r\n\r\n")
		// Let Xray finish forwarding the response before the WebSocket
		// handler closes the outer connection. The fixture deadline bounds this.
		io.Copy(io.Discard, inner)
	}}
	server.StartTLS()
	defer server.Close()
	u, _ := url.Parse(fixturePrefix + server.Listener.Addr().String() + "?type=ws&security=tls&host=edge.example&path=%2Frelay&sni=example.com")
	config, reason := xrayConfig(u)
	if reason != "" {
		t.Fatal(reason)
	}
	// Trust the fixture certificate only for this local Xray instance.
	sender, _ := config.Outbound[0].SenderSettings.GetInstance()
	stream := sender.(*proxyman.SenderConfig).StreamSettings
	security, _ := stream.SecuritySettings[0].GetInstance()
	security.(*xtls.Config).Certificate = []*xtls.Certificate{{Usage: xtls.Certificate_AUTHORITY_VERIFY, Certificate: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}}
	stream.SecuritySettings[0] = serial.ToTypedMessage(security)
	config.Outbound[0].SenderSettings = serial.ToTypedMessage(sender)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	probe := httpsProbe{"example.com", roots}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := probe.throughXray(ctx, config); err != nil {
		t.Fatalf("WebSocket test failed (%T)", err)
	}
}

func TestXrayProfiles(t *testing.T) {
	pbk := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	for _, options := range []string{"type=grpc&security=tls&serviceName=test&mode=multi", "security=tls&flow=xtls-rprx-vision", "security=reality&sni=example.org&flow=xtls-rprx-vision&sid=aa&pbk=" + pbk} {
		u, _ := url.Parse(fixturePrefix + "localhost:443?" + options)
		cfg, reason := xrayConfig(u)
		if reason != "" || len(cfg.Inbound) != 0 || len(cfg.Outbound) != 1 {
			t.Fatal("unexpected outbound profile")
		}
		instance, err := core.New(cfg)
		if err != nil {
			t.Fatalf("profile initialization error (%T)", err)
		}
		instance.Close()
	}
	for _, options := range []string{"type=ws&security=none", "security=reality&sni=example.com&pbk=bad", "type=grpc&security=tls&flow=xtls-rprx-vision", "type=ws&security=tls&allowInsecure=1"} {
		u, _ := url.Parse(fixturePrefix + "localhost:443?" + options)
		if supported(u) {
			t.Error("invalid profile accepted")
		}
	}
}

func TestChannelProfiles(t *testing.T) {
	key := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	encrypted := "encryption=mlkem768x25519plus.native.0rtt." + key
	reality := "security=reality&sni=front.example&pbk=" + key
	ws := "type=ws&security=tls&pcs=" + strings.Repeat("ab", 32)
	xhttp := "type=xhttp&security=tls&mode=auto&extra="
	for _, tc := range []struct {
		query string
		want  bool
	}{
		{reality + "&type=xhttp&mode=auto&path=%2F", true},
		{reality + "&type=tcp&headerType=none&host=unused.example&flow=xtls-rprx-vision&" + encrypted, true},
		{reality + "&type=tcp&headerType=http&host=other.example", false},
		{"type=tcp&security=&headerType=http&host=front.example&" + encrypted, true},
		{"type=tcp&security=&encryption=none", false},
		{ws + "&pinSHA256=" + strings.Repeat("AB", 32), true},
		{ws + "&pinSHA256=" + strings.Repeat("aa", 32), false},
		{xhttp + url.QueryEscape(`{"mode":"auto","xPaddingBytes":"100-1000"}`), true},
		{xhttp + url.QueryEscape(`{"mode":"packet-up"}`), false},
		{xhttp + url.QueryEscape(`{"xPaddingBytes":"1-99999"}`), false},
		{xhttp + url.QueryEscape(`{"downloadSettings":{}}`), false},
	} {
		u, _ := url.Parse(fixturePrefix + "localhost:443?" + tc.query)
		profile, reason := parseTransport(u)
		if (reason == "") != tc.want {
			t.Errorf("unexpected support for %s profile (%s)", transportName(u), reason)
			continue
		}
		if tc.want && profile.worker {
			cfg, _ := xrayConfig(u)
			instance, err := core.New(cfg)
			if err != nil {
				t.Fatalf("profile initialization error (%T)", err)
			}
			instance.Close()
		}
	}
}
