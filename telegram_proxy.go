package main

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
)

// Go's default HTTP transport reads environment variables but macOS apps
// launched from Finder usually get their proxy settings from System Settings.
func telegramHTTPClient(client *http.Client) *http.Client {
	if runtime.GOOS != "darwin" || client.Transport != http.DefaultTransport {
		return client
	}
	base, ok := client.Transport.(*http.Transport)
	env := httpproxy.FromEnvironment()
	if !ok || env.HTTPSProxy != "" {
		return client
	}
	transport := base.Clone()
	transport.Proxy = func(req *http.Request) (*url.URL, error) {
		ctx, cancel := context.WithTimeout(req.Context(), time.Second)
		defer cancel()
		settings, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
		if err != nil {
			return nil, nil
		}
		cfg := *env
		cfg.HTTPSProxy = localTelegramProxy(string(settings))
		return cfg.ProxyFunc()(req.URL) // Keep NO_PROXY exclusions.
	}
	return &http.Client{Transport: transport, Timeout: client.Timeout, CheckRedirect: client.CheckRedirect}
}

func localTelegramProxy(settings string) string {
	values := make(map[string]string)
	for line := range strings.SplitSeq(settings, "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), " : "); ok {
			values[key] = value
		}
	}
	for _, kind := range []string{"HTTPS", "SOCKS"} {
		if values[kind+"Enable"] != "1" {
			continue
		}
		host := values[kind+"Proxy"]
		port := values[kind+"Port"]
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || (host != "localhost" && !net.ParseIP(host).IsLoopback()) {
			continue
		}
		scheme := "http" // macOS Secure Web Proxy uses HTTP CONNECT.
		if kind == "SOCKS" {
			scheme = "socks5"
		}
		return scheme + "://" + net.JoinHostPort(host, port)
	}
	return ""
}
