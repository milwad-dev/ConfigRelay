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
			return 0, err
		}
		if header[0] != 0 {
			return 0, errors.New("unexpected VLESS version")
		}
		if _, err := io.CopyN(io.Discard, t.Conn, int64(header[1])); err != nil {
			return 0, err
		}
		t.started = true
	}

	return t.Conn.Read(p)
}

func (p httpsProbe) verify(ctx context.Context, u *url.URL) error {
	var dialer net.Dialer
	raw, err := dialer.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return err
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()

	deadline, _ := ctx.Deadline()
	if err := raw.SetDeadline(deadline); err != nil {
		return err
	}

	sni := u.Query().Get("sni")
	if sni == "" {
		sni = u.Hostname()
	}

	proxy := tls.Client(raw, &tls.Config{ServerName: sni, RootCAs: p.roots, MinVersion: tls.VersionTLS12})
	if err := proxy.HandshakeContext(ctx); err != nil {
		return err
	}

	// VLESS v0, UUID, no addons, TCP, port 443, domain address.
	id, err := hex.DecodeString(strings.ReplaceAll(u.User.Username(), "-", ""))
	if err != nil {
		return err
	}
	header := append([]byte{0}, id...)
	header = append(header, 0, 1, 0x01, 0xbb, 2, byte(len(p.host)))
	header = append(header, p.host...)
	if _, err := proxy.Write(header); err != nil {
		return err
	}

	dest := tls.Client(&tunnel{Conn: proxy}, &tls.Config{ServerName: p.host, RootCAs: p.roots, MinVersion: tls.VersionTLS12})
	if err := dest.HandshakeContext(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+p.host+"/generate_204", nil)
	if err != nil {
		return err
	}
	req.Close = true
	if err := req.Write(dest); err != nil {
		return err
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(dest, 64<<10)), req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Content-Length") != "" && resp.Header.Get("Content-Length") != "0" || len(resp.TransferEncoding) > 0 {
		return errors.New("expected HTTP 204 No Content")
	}

	return nil
}
