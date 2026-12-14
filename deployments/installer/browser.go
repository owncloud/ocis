package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
)

// launchBrowser opens url in the default browser when this computer has a
// screen. Over SSH there is nothing to open, and the link in the terminal is
// used instead.
func launchBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if os.Getenv("SSH_CONNECTION") != "" {
			return errors.New("remote session")
		}
		cmd = exec.Command("open", url)
	case "linux":
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return errors.New("no graphical session")
		}
		cmd = exec.Command("xdg-open", url)
	default:
		return errors.New("unsupported")
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // do not leave a zombie process
	return nil
}
