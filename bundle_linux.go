//go:build desktop

package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

//go:embed linux/window.py
var gtkShell string

//go:embed linux/icon.png
var desktopIcon []byte

func nativeWindow(address string) error {
	// Keep the session capability off the process command line.
	cmd := exec.Command("/usr/bin/python3", "-I", "-c", gtkShell)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	cmd.Stdin = bytes.NewReader(append([]byte(address+"\n"), desktopIcon...))
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return errors.New("Cannot open ConfigRelay. Install Python 3, PyGObject, GTK 3 and WebKitGTK 4.1, then start from a graphical session.")
	}
	return nil
}

func nativeAlert(message string) {
	fmt.Fprintln(os.Stderr, message)
	_ = exec.Command("zenity", "--error", "--no-markup", "--text", message).Run()
}
