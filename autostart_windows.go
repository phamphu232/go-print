package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Paths are passed through the environment so that quotes or "$" in them are
// never parsed as PowerShell code.
const createShortcutScript = `$ErrorActionPreference = 'Stop'
$s = (New-Object -ComObject WScript.Shell).CreateShortcut($env:GP_LINK)
$s.TargetPath = $env:GP_TARGET
$s.WorkingDirectory = $env:GP_WORKDIR
$s.Description = 'Go Print'
$s.Save()`

// enableTrayAutostart puts a shortcut to the tray in the current user's
// Startup folder (shell:startup), so it starts at login. No admin rights are
// needed.
func enableTrayAutostart(exePath string) error {
	startup, err := windows.KnownFolderPath(windows.FOLDERID_Startup, windows.KF_FLAG_CREATE)
	if err != nil {
		return err
	}

	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", createShortcutScript)
	cmd.Env = append(os.Environ(),
		"GP_LINK="+filepath.Join(startup, serviceName+".lnk"),
		"GP_TARGET="+exePath,
		"GP_WORKDIR="+filepath.Dir(exePath),
	)
	hidePowerShellWindow(cmd)

	return runCapture(cmd)
}

// runCapture runs cmd and includes its output in the error.
func runCapture(cmd *exec.Cmd) error {
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(decodeOEM(out)))
	}
	return nil
}
