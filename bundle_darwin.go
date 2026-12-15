//go:build macapp && cgo

package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/milwad-dev/ConfigRelay/macos"
)

func init() {
	if len(os.Args) != 1 {
		return
	}
	runtime.LockOSThread()
	bundleMain = func() {
		if err := startBundle(); err != nil {
			macos.Alert(err.Error())
		}
	}
}

func startBundle() error {
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "ConfigRelay")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	return openDesktop("sources.txt", defaultProbe, http.DefaultTransport, func(server *http.Server, l net.Listener, address string) error {
		go server.Serve(l)
		defer server.Close()
		macos.Run(address)
		return nil
	})
}
