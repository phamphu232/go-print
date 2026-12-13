//go:build !windows

package main

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
)

func runAsAdmin(exePath string, args string) error {
	var cmd string

	switch args {
	// Each step is allowed to fail (already installed / already stopped / not
	// installed), so steps are separated with ";" rather than "&&".
	case "run":
		cmd = fmt.Sprintf("%q install; %q start", exePath, exePath)
	case "autostart":
		cmd = fmt.Sprintf("%q stop; %q uninstall; %q install; %q start", exePath, exePath, exePath, exePath)
	default:
		cmd = fmt.Sprintf("%q %s", exePath, args)
	}

	switch runtime.GOOS {
	case "darwin":
		appleScript := fmt.Sprintf("do shell script \"sh -c %q\" with administrator privileges", cmd)
		return exec.Command("osascript", "-e", appleScript).Run()

	case "linux":
		return exec.Command("pkexec", "sh", "-c", cmd).Run()

	default:
		return fmt.Errorf("error: OS %s not supported", runtime.GOOS)
	}
}

func hidePowerShellWindow(cmd *exec.Cmd) {
	// Do nothing on non-Windows systems
}

func shellCommand(ctx context.Context, line string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", line)
}

// decodeOEM is only meaningful on Windows; elsewhere output is already UTF-8.
func decodeOEM(b []byte) string { return string(b) }

func printersFromRegistry() ([]PrinterInfo, error) { return nil, nil }
