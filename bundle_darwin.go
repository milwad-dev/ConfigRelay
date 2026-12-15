//go:build macapp && cgo

package main

import "github.com/milwad-dev/ConfigRelay/macos"

func nativeWindow(address string) error { macos.Run(address); return nil }
func nativeAlert(message string)        { macos.Alert(message) }
