package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const maxSourceBytes = 4 << 20

type source struct {
	name, address, channel, post string
}

var telegramPath = regexp.MustCompile("^/(?:s/)?([A-Za-z][A-Za-z0-9_]{3,31})(?:/([1-9][0-9]{0,18}))?/?$")

func parseSources(input io.Reader) ([]source, error) {
	scanner := bufio.NewScanner(input)
	var sources []source
	names := map[string]bool{}
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Fields(text)
		if len(fields) != 2 || !label.MatchString(fields[0]) || names[fields[0]] {
			return nil, fmt.Errorf("line %d: expected a unique source name and HTTPS URL", line)
		}
		s := source{name: fields[0], address: fields[1]}
		names[s.name] = true
		u, err := url.Parse(s.address)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return nil, fmt.Errorf("line %d: invalid HTTPS source", line)
		}
		if strings.EqualFold(u.Hostname(), "t.me") {
			match := telegramPath.FindStringSubmatch(u.Path)
			if match == nil || u.Port() != "" {
				return nil, fmt.Errorf("line %d: expected a public Telegram channel or post", line)
			}
			s.channel, s.post = match[1], match[2]
			s.address = "https://t.me/s/" + s.channel
			if s.post != "" {
				s.address += "/" + s.post
			}
		}
		sources = append(sources, s)
		if len(sources) > 64 {
			return nil, errors.New("maximum 64 sources per refresh")
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, errors.New("no sources configured")
	}

	return sources, nil
}

func fetch(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("invalid source URL")
	}
	resp, err := client.Do(req)
	if err != nil {
		// HTTP errors can contain the full subscription URL.
		var networkError net.Error
		var dnsError *net.DNSError
		switch {
		case errors.Is(err, context.Canceled):
			return nil, context.Canceled
		case errors.As(err, &networkError) && networkError.Timeout():
			return nil, errors.New("source request timed out")
		case errors.As(err, &dnsError):
			return nil, errors.New("source DNS lookup failed")
		default:
			return nil, errors.New("source request failed")
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceBytes+1))
	if err != nil {
		return nil, errors.New("incomplete response")
	}
	if len(body) > maxSourceBytes {
		return nil, errors.New("response exceeds 4 MiB")
	}

	return body, nil
}

func subscription(body []byte, add func(string)) {
	text := strings.TrimSpace(string(body))
	if !strings.Contains(text, "://") {
		encoded := strings.TrimRight(strings.Join(strings.Fields(text), ""), "=")
		for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			if decoded, err := encoding.DecodeString(encoded); err == nil {
				text = string(decoded)
				break
			}
		}
	}
	for line := range strings.SplitSeq(text, "\n") {
		add(strings.TrimSpace(line))
	}
}

type collectedLink struct {
	link    string
	origins []string
}

func refresh(input io.Reader, transport http.RoundTripper, timeout time.Duration, annotate bool) ([]byte, error) {
	sources, err := parseSources(input)
	if err != nil {
		return nil, err
	}

	return collectSources(context.Background(), sources, transport, timeout, annotate, nil, nil)
}

func collectSources(ctx context.Context, sources []source, transport http.RoundTripper, timeout time.Duration, annotate bool, progress func(int), scores *sourceScores) ([]byte, error) {
	client := &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var telegramClient *http.Client
	var links []*collectedLink
	index := map[string]*collectedLink{}
	total := 0
	for i, s := range sources {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if progress != nil {
			progress(i)
		}
		current := client
		if s.channel != "" {
			if telegramClient == nil {
				telegramClient = telegramHTTPClient(client)
				if telegramClient != client {
					defer telegramClient.CloseIdleConnections()
				}
			}
			current = telegramClient
		}
		body, err := fetch(ctx, current, s.address)
		if err != nil {
			if s.channel != "" {
				return nil, fmt.Errorf("source %d: Telegram preview: %w. Check access to t.me and your proxy settings", i+1, err)
			}
			return nil, fmt.Errorf("source %d: %w", i+1, err)
		}

		total += len(body)
		if total > 32<<20 {
			return nil, errors.New("combined responses exceed 32 MiB")
		}

		found := false
		add := func(link, origin string) {
			link = normalizeLink(link)
			if len(link) >= bufio.MaxScanTokenSize || strings.ContainsAny(link, "\r\n") || !valid(link) {
				return
			}
			found = true
			key := linkKey(link)
			scores.add(i, key)
			entry := index[key]
			if entry == nil {
				entry = &collectedLink{link: link}
				links = append(links, entry)
				index[key] = entry
			}
			// Occurrences from the same subscription or post are adjacent for each link.
			if len(entry.origins) == 0 || entry.origins[len(entry.origins)-1] != origin {
				entry.origins = append(entry.origins, origin)
			}
		}
		if s.channel != "" {
			telegramLinks(body, s, add)
		} else {
			subscription(body, func(link string) { add(link, s.name) })
		}

		if !found {
			return nil, fmt.Errorf("source %d: no usable VLESS links", i+1)
		}
	}
	var out bytes.Buffer
	for _, entry := range links {
		if annotate {
			for _, origin := range entry.origins {
				fmt.Fprintln(&out, "# source", origin)
			}
		}
		fmt.Fprintln(&out, entry.link)
	}
	fmt.Fprintf(os.Stderr, "%d sources, %d unique links. Connectivity untested.\n", len(sources), len(links))

	return out.Bytes(), nil
}
