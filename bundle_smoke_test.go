//go:build desktop && (windows || linux)

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// Run on the initial OS thread (required by WebView2). Only native CI runners
// opt in to opening a window. No real profile, clipboard or service is used.
func TestMain(m *testing.M) {
	if os.Getenv("CONFIGRELAY_DESKTOP_SMOKE") != "1" {
		os.Exit(m.Run())
	}
	timeout := time.AfterFunc(45*time.Second, func() { fmt.Fprintln(os.Stderr, "native window did not finish loading"); os.Exit(1) })
	defer timeout.Stop()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!doctype html><button id="updates">Updates</button><script>
    const state = {checking:false, canRun:true, running:false, verified:0, canToggle:false};
    if (window.chrome?.webview) {
      window.chrome.webview.postMessage(JSON.stringify({name:"trayState",token:"fixture",body:state}));
    } else {
      window.webkit.messageHandlers.trayState.postMessage(state);
    }
    setTimeout(() => fetch("/ready"), 1000);
   </script>`)
		case "/ready":
			os.Exit(0)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	if err := nativeWindow(server.URL + "/#fixture"); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(1)
}
