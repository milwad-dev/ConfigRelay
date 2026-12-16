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
	"strconv"
	"strings"
	"time"
)

const maxSourceBytes = 4 << 20

type source struct {
	name, address, channel, post string
	minutes                      int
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
		if (len(fields) != 2 && len(fields) != 3) || !label.MatchString(fields[0]) || names[fields[0]] {
			return nil, fmt.Errorf("line %d: expected a unique source name and HTTPS URL", line)
		}
		s := source{name: fields[0], address: fields[1]}
		if len(fields) == 3 {
			n, err := strconv.Atoi(fields[2])
			if err != nil || n < 1 || n > 10080 {
				return nil, fmt.Errorf("line %d: refresh minutes must be 1-10080", line)
			}
			s.minutes = n
		}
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

func fetch(ctx context.Context, client *http.Client, address string, limit int) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("invalid source URL")
	}
	resp, err := client.Do(req)
	if err != nil {
		// HTTP errors can contain the full subscription URL.
		var requestError *url.Error
		if errors.As(err, &requestError) {
			err = requestError.Err
		}
		var networkError net.Error
		var dnsError *net.DNSError
		switch {
		case errors.Is(err, context.Canceled):
			return nil, context.Canceled
		case errors.As(err, &networkError) && networkError.Timeout():
			return nil, transientSourceError{"source request timed out"}
		case errors.As(err, &dnsError):
			return nil, transientSourceError{"source DNS lookup failed"}
		case errors.As(err, &networkError) || errors.Is(err, io.EOF):
			return nil, transientSourceError{"source request failed"}
		default:
			return nil, errors.New("source request failed")
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		message := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if resp.StatusCode == 408 || resp.StatusCode == 429 || resp.StatusCode >= 500 && resp.StatusCode < 600 {
			return nil, transientSourceError{message}
		}
		return nil, errors.New(message)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, transientSourceError{"incomplete response"}
	}
	if len(body) > limit {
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
	return (collectionOptions{}).refresh(input, transport, timeout, annotate, nil)
}

func (o collectionOptions) refresh(input io.Reader, transport http.RoundTripper, timeout time.Duration, annotate bool, cache *sourceCache) ([]byte, error) {
	sources, err := parseSources(input)
	if err != nil {
		return nil, err
	}
	data, _, err := o.collect(context.Background(), sources, transport, timeout, annotate, nil, nil, cache)
	return data, err
}

func (o collectionOptions) collect(ctx context.Context, sources []source, transport http.RoundTripper, timeout time.Duration, annotate bool, progress func(int), scores *sourceScores, cache *sourceCache) ([]byte, []sourceHealth, error) {
	results, err := o.load(ctx, sources, transport, timeout, progress, cache)
	if err != nil {
		return nil, nil, err
	}
	var links []*collectedLink
	index := map[string]*collectedLink{}
	health := make([]sourceHealth, len(sources))
	var firstErr error
	for i, r := range results {
		health[i] = r.health
		if r.health.Error != "" && firstErr == nil {
			firstErr = fmt.Errorf("source %d: %s", i+1, r.health.Error)
		}
		for _, item := range r.items {
			key := linkKey(item.link)
			scores.add(i, key)
			entry := index[key]
			if entry == nil {
				entry = &collectedLink{link: item.link}
				links = append(links, entry)
				index[key] = entry
			} else {
				health[i].Duplicates++
			}
			if annotate {
				origin := sources[i].name + item.post
				if len(entry.origins) == 0 || entry.origins[len(entry.origins)-1] != origin {
					entry.origins = append(entry.origins, origin)
				}
			}
		}
		fmt.Fprintln(os.Stderr, health[i].summary(i))
	}
	if ctx.Err() != nil {
		return nil, health, ctx.Err()
	}
	if firstErr != nil && (o.StrictSources || len(links) == 0) {
		return nil, health, firstErr
	}
	var out bytes.Buffer
	for _, entry := range links {
		for _, origin := range entry.origins {
			fmt.Fprintln(&out, "# source", origin)
		}
		fmt.Fprintln(&out, entry.link)
	}
	fmt.Fprintf(os.Stderr, "%d sources, %d unique links. Connectivity untested.\n", len(sources), len(links))
	return out.Bytes(), health, nil
}
