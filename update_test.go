package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testArchive(t *testing.T, files ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, file := range files {
		w, err := z.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, "updated"); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSignedUpdate(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	name := "configrelay"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	portable := "configrelay-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	for _, tc := range []string{"check", "install", "desktop", "wrong flavor", "tamper", "forged", "replay", "duplicate", "traversal", "older", "prerelease", "dev", "backup failed"} {
		t.Run(tc, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, []byte("original"), 0755); err != nil {
				t.Fatal(err)
			}
			archive := testArchive(t, name, "README.md")
			pkg := portable
			if tc == "desktop" || tc == "wrong flavor" {
				pkg = "ConfigRelay-Desktop-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
				if tc == "desktop" {
					if runtime.GOOS == "windows" {
						archive = testArchive(t, "ConfigRelay.exe", "README.md", "Windows-Licenses.txt")
					} else {
						archive = testArchive(t, "ConfigRelay", "README.md", "icon.png", "install.sh")
					}
				}
			}
			tag := "v1.10.0"
			current := "v1.9.9"
			switch tc {
			case "duplicate":
				archive = testArchive(t, name, name)
			case "traversal":
				archive = testArchive(t, name, "../other")
			case "older":
				tag = "v1.8.1"
			case "dev":
				current = "dev"
			case "prerelease":
				tag = "v1.10.0-beta"
			case "backup failed":
				if err := os.Mkdir(path+".previous", 0700); err != nil {
					t.Fatal(err)
				}
			}
			sums := fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), pkg)
			sig := ed25519.Sign(key, []byte("ConfigRelay "+tag+"\n"+sums))
			switch tc {
			case "tamper":
				archive[0] ^= 1
			case "forged":
				sig[0] ^= 1
			case "replay":
				tag = "v2.0.0"
			}
			calls := 0
			base := releases + "/download/" + tag + "/"
			client := &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				var data []byte
				switch r.URL.String() {
				case latestAPI:
					data = []byte(fmt.Sprintf(`{"tag_name":%q}`, tag))
				case base + "SHA256SUMS":
					data = []byte(sums)
				case base + "SHA256SUMS.sig":
					data = sig
				case base + pkg:
					data = archive
				default:
					t.Fatal("unexpected release request")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
			})}
			u := updater{current: current, path: path, key: pub, client: client, desktop: tc == "desktop" || tc == "wrong flavor"}
			s, err := u.check(t.Context(), tc != "check")
			applied := tc == "install" || tc == "desktop"
			good := applied || tc == "check" || tc == "older"
			if (err == nil) != good || s.Installed != applied {
				t.Fatal("unexpected install outcome", err)
			}
			if tc == "dev" && calls != 0 || (tc == "older" || tc == "check") && calls != 1 || (tc == "forged" || tc == "replay") && calls != 3 {
				t.Fatal("unexpected download")
			}
			want := "original"
			if applied {
				want = "updated"
				if b, err := os.ReadFile(path + ".previous"); err != nil || string(b) != "original" {
					t.Fatal("missing backup")
				}
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != want {
				t.Fatal("unexpected executable contents")
			}
		})
	}
}
func TestUpdatePolicy(t *testing.T) {
	for _, address := range []string{"https://other.example/", "http://github.com/download", "https://github.com@other.example/download"} {
		req, _ := http.NewRequest("GET", address, nil)
		if releaseRedirect(req, nil) == nil {
			t.Error("allowed unsafe redirect")
		}
	}
	for _, tag := range []string{"v1.2.3", "v1.02.4", "v1.2.4-rc", "v1.2.4/../../test"} {
		if newer(tag, "v1.2.3") {
			t.Error("accepted invalid or equal version")
		}
	}
	u := updater{current: "v1.2.3", path: filepath.Join(t.TempDir(), "Test.app", "Contents", "MacOS", "Test"), key: make([]byte, 32)}
	if u.downloadURL() != releases+"/latest/download/ConfigRelay-macOS.dmg" {
		t.Fatal("wrong macOS installer")
	}
	if u.enabled() {
		t.Fatal("bundle self-update enabled")
	}
	u.client = &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("1234"))}, nil
	})}
	if _, err := u.get(t.Context(), latestAPI, 3); err == nil {
		t.Fatal("accepted oversized download")
	}
}

func TestDesktopUpdatesRequireSession(t *testing.T) {
	d := fixtureDesktop()
	h := d.handler()
	for _, path := range []string{"/api/version", "/api/update/check", "/api/update/install"} {
		method := "POST"
		if path == "/api/version" {
			method = "GET"
		}
		req := httptest.NewRequest(method, "http://"+d.host+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal("unauthorized update access")
		}
		req.Header.Set("X-Session", d.token)
		req.Header.Set("Origin", "https://unrelated.example")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal("cross-origin update access")
		}
	}
}
