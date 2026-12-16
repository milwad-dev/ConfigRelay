package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

type httpsProbe struct {
	host  string
	roots *x509.CertPool
}

var defaultProbe = httpsProbe{host: "connectivitycheck.gstatic.com"}

const alternateHost = "www.gstatic.com"

type alternateEndpoint struct{}
type plaintextPermission struct{}

// Read the VLESS response prefix lazily. The proxy may wait for the
// destination's TLS handshake before forwarding its first response.
type tunnel struct {
	net.Conn
	started bool
}

func (t *tunnel) Read(p []byte) (int, error) {
	if !t.started {
		var header [2]byte
		if _, err := io.ReadFull(t.Conn, header[:]); err != nil {
			return 0, classify(err, proxyFailure)
		}
		if header[0] != 0 {
			return 0, proxyFailure
		}
		if _, err := io.CopyN(io.Discard, t.Conn, int64(header[1])); err != nil {
			return 0, classify(err, proxyFailure)
		}
		t.started = true
	}

	return t.Conn.Read(p)
}

func (p httpsProbe) verify(ctx context.Context, u *url.URL) error {
	if ctx.Value(alternateEndpoint{}) == true && p.host == defaultProbe.host {
		p.host = alternateHost
	}
	options := checkOptions{AllowPlaintext: ctx.Value(plaintextPermission{}) == true}
	profile, reason := options.parseTransport(u)
	if reason != "" {
		return errors.New(reason)
	}
	if profile.worker {
		return p.worker(ctx, u, options.AllowPlaintext)
	}
	var dialer net.Dialer
	raw, err := dialer.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return classify(err, tcpFailure)
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()

	deadline, _ := ctx.Deadline()
	if err := raw.SetDeadline(deadline); err != nil {
		return classify(err, tcpFailure)
	}

	proxy, err := profile.connect(ctx, raw, p.roots)
	if err != nil {
		return classify(err, proxyFailure)
	}

	// VLESS v0, UUID, no addons, TCP, port 443, domain address.
	id, err := hex.DecodeString(strings.ReplaceAll(u.User.Username(), "-", ""))
	if err != nil {
		return classify(err, proxyFailure)
	}
	header := append([]byte{0}, id...)
	header = append(header, 0, 1, 0x01, 0xbb, 2, byte(len(p.host)))
	header = append(header, p.host...)
	if _, err := proxy.Write(header); err != nil {
		return classify(err, proxyFailure)
	}

	return p.request(ctx, &tunnel{Conn: proxy})
}

func (p httpsProbe) request(ctx context.Context, conn net.Conn) error {
	dest := tls.Client(conn, &tls.Config{ServerName: p.host, RootCAs: p.roots, MinVersion: tls.VersionTLS12})
	if err := dest.HandshakeContext(ctx); err != nil {
		return classify(err, destinationTLSFailure)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+p.host+"/generate_204", nil)
	if err != nil {
		return classify(err, httpFailure)
	}
	req.Close = true
	if err := req.Write(dest); err != nil {
		return classify(err, httpFailure)
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(dest, 64<<10)), req)
	if err != nil {
		return classify(err, httpFailure)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Content-Length") != "" && resp.Header.Get("Content-Length") != "0" || len(resp.TransferEncoding) > 0 {
		return statusFailure
	}

	return nil
}
