//go:build windows

package main

import (
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"

	"golang.org/x/sys/windows"
)

func runAsAdmin(exePath string, args string) error {
	verbPtr, _ := windows.UTF16PtrFromString("runas")

	var targetExe string
	var targetArgs string

	switch args {
	case "run":
		targetExe = "cmd.exe"
		targetArgs = fmt.Sprintf("/s /c \" %q stop & %q uninstall & %q install & %q start \"", exePath, exePath, exePath, exePath)

	case "restart":
		targetExe = "cmd.exe"
		targetArgs = fmt.Sprintf("/s /c \" %q stop & %q uninstall & %q install & %q start \"", exePath, exePath, exePath, exePath)

	case "autostart":
		targetExe = "cmd.exe"
		targetArgs = fmt.Sprintf("/s /c \" %q stop & %q uninstall & %q install & %q start \"", exePath, exePath, exePath, exePath)

	default:
		targetExe = exePath
		targetArgs = args
	}

	exePtr, err := windows.UTF16PtrFromString(targetExe)
	if err != nil {
		return err
	}
	argsPtr, err := windows.UTF16PtrFromString(targetArgs)
	if err != nil {
		return err
	}
	cwdPtr, _ := windows.UTF16PtrFromString("")

	err = windows.ShellExecute(0, verbPtr, exePtr, argsPtr, cwdPtr, windows.SW_HIDE)
	if err != nil {
		return fmt.Errorf("ShellExecute error: %w", err)
	}

	return nil
}

func hidePowerShellWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
}

// shellCommand builds a "cmd /C" command. The line is passed verbatim via
// CmdLine: Go's default argument escaping (\") is not understood by cmd.exe
// and breaks quoted paths.
func shellCommand(ctx context.Context, line string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CmdLine:       `cmd /S /C "` + line + `"`,
		CreationFlags: 0x08000000,
	}
	return cmd
}

var (
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procMultiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
	procGetOEMCP            = kernel32.NewProc("GetOEMCP")
)

// decodeOEM converts console/tool output to UTF-8. Tools such as wmic and
// "cmd /C ver" write in the OEM code page (CP932 on Japanese Windows), which
// would otherwise turn Japanese text into garbage.
func decodeOEM(b []byte) string {
	if len(b) == 0 {
		return ""
	}

	// UTF-16LE with BOM
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
		return string(utf16.Decode(u))
	}

	if utf8.Valid(b) {
		return string(b)
	}

	cp, _, _ := procGetOEMCP.Call()
	n, _, _ := procMultiByteToWideChar.Call(cp, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return string(b)
	}

	buf := make([]uint16, n)
	procMultiByteToWideChar.Call(cp, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&buf[0])), n)

	return string(utf16.Decode(buf))
}

// printersFromRegistry lists printers from the spooler's registry keys. No
// process is spawned and names are native Unicode, so it works even when
// PowerShell / WMI are broken or restricted.
func printersFromRegistry() ([]PrinterInfo, error) {
	var list []PrinterInfo
	var lastErr error

	roots := []struct {
		key  registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Print\Printers`},
		{registry.CURRENT_USER, `Printers\Connections`},
	}

	for _, root := range roots {
		k, err := registry.OpenKey(root.key, root.path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			lastErr = err
			continue
		}
		names, err := k.ReadSubKeyNames(-1)
		k.Close()
		if err != nil {
			lastErr = err
			continue
		}

		for _, name := range names {
			// Network printers are stored as ",,server,printer" for \\server\printer.
			if strings.HasPrefix(name, ",,") {
				name = strings.ReplaceAll(name, ",", "\\")
			}
			list = append(list, PrinterInfo{Name: name})
		}
	}

	if len(list) == 0 {
		return nil, lastErr
	}

	return list, nil
}
