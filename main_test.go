package main

import (
	"strings"
	"testing"
)

func TestCollect(t *testing.T) {
	base := "vless://11111111-2222-4333-8444-555555555555@"
	link := base + "example.org:443?security=tls"
	input := strings.Join([]string{"# comment", link + "#first", link + "#other", base + "bad:65536", "vless://bad@example.org:443", base + "[::1]:443"}, "\n")
	got, err := collect(strings.NewReader(input))
	if err != nil || string(got) != link+"#first\n"+base+"[::1]:443\n" {
		t.Fatal("unexpected offline export", err)
	}
	if _, err := collect(strings.NewReader("invalid")); err == nil {
		t.Fatal("expected rejection")
	}
}
