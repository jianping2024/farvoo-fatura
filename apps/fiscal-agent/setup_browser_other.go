//go:build !windows

package main

import (
	"fmt"
	"os/exec"
	"runtime"
)

// openBrowser is a variable so tests never open a real page (see testmain_test.go).
var openBrowser = func(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open browser: %w", err)
	}
	return nil
}
