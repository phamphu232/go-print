//go:build !windows

package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const trayLabel = "com.monotos.biz.go-print.tray"

// enableTrayAutostart registers the tray to start when the current user logs
// in. It is per user, so no admin rights are needed.
func enableTrayAutostart(exePath string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	switch runtime.GOOS {
	case "darwin":
		// A quarantined app runs from a random, temporary path that would be
		// gone at the next login.
		if strings.Contains(exePath, "/AppTranslocation/") {
			return fmt.Errorf("app is translocated, move it to Applications first")
		}

		var escaped bytes.Buffer
		if err := xml.EscapeText(&escaped, []byte(exePath)); err != nil {
			return err
		}
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
</dict>
</plist>
`, trayLabel, escaped.String())

		return writeAutostartFile(filepath.Join(home, "Library", "LaunchAgents", trayLabel+".plist"), plist)

	case "linux":
		configDir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		// Desktop Entry spec: quote the path, escape reserved characters inside
		// the quotes, then escape backslashes again for the string value.
		quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`).Replace(exePath)
		quoted = strings.NewReplacer(`\`, `\\`, `%`, `%%`).Replace(quoted)
		entry := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=Go Print\nExec=\"%s\"\nTerminal=false\n", quoted)

		return writeAutostartFile(filepath.Join(configDir, "autostart", "go-print.desktop"), entry)

	default:
		return fmt.Errorf("OS %s not supported", runtime.GOOS)
	}
}

func writeAutostartFile(path, content string) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == content {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0644)
}
