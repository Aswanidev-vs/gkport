//go:build windows

package main

import "golang.org/x/sys/windows"

func isElevated() bool {
	token, err := windows.OpenCurrentProcessToken()
	return err == nil && token.IsElevated()
}
