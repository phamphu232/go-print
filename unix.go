//go:build !windows

package main

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

func runAsAdmin(exePath string, args string) error {
	var cmd string

	switch args {
	// Each step is allowed to fail (already installed / already stopped / not
	// installed), so steps are separated with ";" rather than "&&".
	case "run":
		cmd = fmt.Sprintf("%q stop; %q uninstall; %q install; %q start", exePath, exePath, exePath, exePath)
	case "restart":
		cmd = fmt.Sprintf("%q stop; %q uninstall; %q install; %q start", exePath, exePath, exePath, exePath)
	case "autostart":
		cmd = fmt.Sprintf("%q stop; %q uninstall; %q install; %q start", exePath, exePath, exePath, exePath)
	default:
		cmd = fmt.Sprintf("%q %s", exePath, args)
	}

	switch runtime.GOOS {
	case "darwin":
		// "do shell script" already runs through sh; only the AppleScript string
		// literal needs escaping (\ and ").
		escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(cmd)
		appleScript := fmt.Sprintf(`do shell script "%s" with administrator privileges`, escaped)
		return runCapture(exec.Command("osascript", "-e", appleScript))

	case "linux":
		return runCapture(exec.Command("pkexec", "sh", "-c", cmd))

	default:
		return fmt.Errorf("error: OS %s not supported", runtime.GOOS)
	}
}

// runCapture runs cmd and includes its output in the error, so the log shows
// why elevation failed (e.g. "User canceled. (-128)") and not just "exit status 1".
func runCapture(cmd *exec.Cmd) error {
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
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
