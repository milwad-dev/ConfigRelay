package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"net"
	"net/url"
	"strings"

	"github.com/xtls/xray-core/proxy/vless/encryption"
	xhttp "github.com/xtls/xray-core/transport/internet/headers/http"
)

type tcpProfile struct {
	worker     bool
	serverName string
	header     *xhttp.Config
	encryption *encryption.ClientInstance
}

// Never include URL components in these diagnostics. Both CLI and GUI display them.
func parseTransport(u *url.URL) (tcpProfile, string) {
	return checkOptions{}.parseTransport(u)
}

const plaintextDisabled = "unencrypted VLESS disabled (enable Allow unencrypted VLESS or -allow-plaintext)"

func (o checkOptions) parseTransport(u *url.URL) (tcpProfile, string) {
	var p tcpProfile
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return p, "invalid transport options"
	}
	if transportName(u) != "tcp" || q.Get("security") == "reality" || q.Get("flow") != "" || q.Has("fp") || q.Has("alpn") || q.Has("pcs") || q.Has("pinSHA256") {
		_, reason := o.xrayConfig(u)
		return tcpProfile{worker: true}, reason
	}
	for name, values := range q {
		if len(values) != 1 {
			return p, "repeated transport option"
		}
		switch name {
		case "type", "security", "encryption", "sni", "flow", "headerType", "host", "path":
		default:
			return p, "unrecognized transport option"
		}
	}
	switch q.Get("type") {
	case "", "raw", "tcp":
	default:
		return p, "unsupported transport"
	}
	if q.Get("flow") != "" {
		return p, "unsupported VLESS flow"
	}
	switch q.Get("security") {
	case "tls":
		p.serverName = q.Get("sni")
		if p.serverName == "" {
			p.serverName = u.Hostname()
		}
		if !validHost(p.serverName) {
			return p, "invalid TLS server name"
		}
	case "none", "":
		if q.Get("sni") != "" {
			return p, "SNI requires TLS"
		}
	default:
		return p, "expected TLS or encrypted VLESS over TCP"
	}

	switch q.Get("headerType") {
	case "", "none":
		// Exporters sometimes retain a stale host on explicitly raw TCP.
		if (q.Has("host") && q.Get("headerType") != "none") || q.Has("path") {
			return p, "host and path require an HTTP header"
		}
	case "http":
		host := q.Get("host")
		if !validHost(host) {
			return p, "HTTP header requires one valid host"
		}
		path := q.Get("path")
		if path == "" {
			path = "/"
		}
		if !strings.HasPrefix(path, "/") || len(path) > 1024 || strings.ContainsAny(path, " \r\n\t") {
			return p, "invalid HTTP header path"
		}
		if _, err := url.ParseRequestURI(path); err != nil {
			return p, "invalid HTTP header path"
		}
		p.header = &xhttp.Config{
			Request:  &xhttp.RequestConfig{Uri: []string{path}, Header: []*xhttp.Header{{Name: "Host", Value: []string{host}}}},
			Response: &xhttp.ResponseConfig{},
		}
	default:
		return p, "unsupported TCP header"
	}

	enc := q.Get("encryption")
	if enc == "" || enc == "none" {
		if p.serverName == "" && !o.AllowPlaintext {
			return p, plaintextDisabled
		}
		return p, ""
	}

	client, reason := parseEncryption(enc)
	p.encryption = client
	return p, reason
}

func parseEncryption(enc string) (*encryption.ClientInstance, string) {
	fields := strings.SplitN(enc, ".", 4)
	if len(fields) != 4 || fields[0] != "mlkem768x25519plus" || fields[1] != "native" {
		return nil, "unsupported VLESS encryption"
	}
	var seconds uint32
	switch fields[2] {
	case "0rtt":
		seconds = 1
	case "1rtt":
	default:
		return nil, "unsupported VLESS encryption handshake"
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(fields[3])
	if err != nil || (len(key) != 32 && len(key) != 1184) || strings.ContainsAny(fields[3], "\r\n") {
		return nil, "invalid VLESS encryption key"
	}
	client := new(encryption.ClientInstance)
	if err := client.Init([][]byte{key}, 0, seconds, ""); err != nil {
		return nil, "invalid VLESS encryption key"
	}
	return client, ""
}

// Apply the same layers as Xray's TCP dialer and VLESS outbound. Each check
// owns its connection and handshake state, with no listener or on-disk config.
func (p tcpProfile) connect(ctx context.Context, conn net.Conn, roots *x509.CertPool) (net.Conn, error) {
	if p.serverName != "" {
		outer := tls.Client(conn, &tls.Config{ServerName: p.serverName, RootCAs: roots, MinVersion: tls.VersionTLS12})
		if err := outer.HandshakeContext(ctx); err != nil {
			return nil, classify(err, proxyTLSFailure)
		}
		conn = outer
	}
	if p.header != nil {
		auth, err := xhttp.NewAuthenticator(ctx, p.header)
		if err != nil {
			return nil, err
		}
		conn = auth.Client(conn)
	}
	if p.encryption != nil {
		return p.encryption.Handshake(conn)
	}

	return conn, nil
}
