package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// printerMethod is one way of enumerating printers. getPrinters tries the
// methods of the current OS in order and uses the first that finds printers.
type printerMethod struct {
	name string
	fn   func() ([]PrinterInfo, error)
}

func getPrinters() ([]string, map[string]interface{}, error) {
	printerNames := make([]string, 0)
	printerDetails := make(map[string]interface{})

	var methods []printerMethod
	switch runtime.GOOS {
	case "windows":
		methods = []printerMethod{
			{"powershell Get-CimInstance", printersPowerShellCim},
			{"powershell Get-WmiObject", printersPowerShellWmi},
			{"powershell Get-Printer", printersPowerShellGetPrinter},
			{"wmic", printersWmic},
			{"registry", printersFromRegistry},
		}
	case "linux", "darwin":
		methods = []printerMethod{
			{"lpstat -p", printersLpstatP},
			{"lpstat -e", printersLpstatE},
			{"lpstat -a", printersLpstatA},
			{"lpstat -v", printersLpstatV},
			{"cups printers.conf", printersCupsConf},
		}
		if runtime.GOOS == "darwin" {
			methods = append(methods, printerMethod{"system_profiler", printersSystemProfiler})
		}
	}

	var lastErr error
	for _, m := range methods {
		list, err := m.fn()
		if err != nil {
			lastErr = err
			log.Printf("[Printers] %s failed: %v", m.name, err)
			continue
		}
		if len(list) == 0 {
			log.Printf("[Printers] %s found no printers", m.name)
			continue
		}

		for _, info := range list {
			// Printer names may be Japanese (or any Unicode): keep them intact,
			// only strip control characters.
			name := normalizeText(info.Name)
			if name == "" {
				continue
			}
			if _, dup := printerDetails[name]; dup {
				continue
			}
			info.Name = name
			printerNames = append(printerNames, name)
			printerDetails[name] = info
		}

		if len(printerNames) > 0 {
			markDefaultPrinter(printerNames, printerDetails)
			return printerNames, printerDetails, nil
		}
	}

	return printerNames, printerDetails, lastErr
}

// markDefaultPrinter fills the Default field on CUPS systems (best effort).
func markDefaultPrinter(names []string, details map[string]interface{}) {
	if runtime.GOOS == "windows" {
		return
	}
	out, err := runCommand(10*time.Second, "lpstat", "-d")
	if err != nil {
		return
	}
	// "system default destination: NAME"
	line := strings.TrimSpace(string(out))
	if i := strings.LastIndex(line, ":"); i >= 0 {
		def := normalizeText(line[i+1:])
		if info, ok := details[def].(PrinterInfo); ok {
			info.Default = "True"
			details[def] = info
		}
	}
}

// runCommand runs a command with a timeout, a hidden window (Windows) and the
// C locale, so tool output is not localized (e.g. Japanese lpstat messages).
func runCommand(d time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	hidePowerShellWindow(cmd)

	return cmd.Output()
}

// ---------------------------------------------------------------- Windows --

// runPowerShellBase64 runs a script whose result is a string and returns it
// decoded. The script must Base64-encode its UTF-8 output: this bypasses the
// console code page entirely (CP932 on Japanese Windows), so Unicode printer
// names survive intact.
func runPowerShellBase64(script string) (string, error) {
	out, err := runCommand(30*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	if err != nil {
		return "", err
	}

	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		return "", fmt.Errorf("decode powershell output: %w", err)
	}

	return strings.TrimPrefix(string(raw), "\ufeff"), nil
}

const psBase64Tail = ` | ConvertTo-Csv -NoTypeInformation | Out-String;` +
	` [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($o))`

func printersPowerShellCim() ([]PrinterInfo, error) {
	return psPrinterCsv(`$ErrorActionPreference='Stop'; $o = Get-CimInstance -ClassName Win32_Printer` +
		` | Select-Object Name,ShareName,PrinterState,PrinterStatus,Status,StatusInfo,Default` + psBase64Tail)
}

func printersPowerShellWmi() ([]PrinterInfo, error) {
	return psPrinterCsv(`$ErrorActionPreference='Stop'; $o = Get-WmiObject -Class Win32_Printer` +
		` | Select-Object Name,ShareName,PrinterState,PrinterStatus,Status,StatusInfo,Default` + psBase64Tail)
}

func printersPowerShellGetPrinter() ([]PrinterInfo, error) {
	return psPrinterCsv(`$ErrorActionPreference='Stop'; $o = Get-Printer | ForEach-Object {` +
		` [pscustomobject]@{Name=$_.Name; ShareName=$_.ShareName; PrinterStatus=[string]$_.PrinterStatus; Default=''} }` + psBase64Tail)
}

func psPrinterCsv(script string) ([]PrinterInfo, error) {
	text, err := runPowerShellBase64(script)
	if err != nil {
		return nil, err
	}

	return parsePrinterCsv(text)
}

func printersWmic() ([]PrinterInfo, error) {
	out, err := runCommand(30*time.Second, "wmic", "printer", "get", "Default,Name,ShareName,Status", "/format:csv")
	if err != nil {
		return nil, err
	}

	// wmic writes in the OEM code page (CP932 on Japanese Windows) and uses
	// "\r\r\n" line endings.
	text := strings.ReplaceAll(decodeOEM(out), "\r", "")

	return parsePrinterCsv(strings.TrimSpace(text))
}

// parsePrinterCsv parses CSV with a header row, matching columns by name
// (case-insensitive) so column order and extra columns do not matter.
func parsePrinterCsv(text string) ([]PrinterInfo, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) < 2 {
		return nil, nil
	}

	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	nameIdx, ok := col["name"]
	if !ok {
		return nil, fmt.Errorf("no Name column in header %v", records[0])
	}

	get := func(row []string, key string) string {
		if i, ok := col[key]; ok && i < len(row) {
			return row[i]
		}
		return ""
	}

	var list []PrinterInfo
	for _, row := range records[1:] {
		if nameIdx >= len(row) || strings.TrimSpace(row[nameIdx]) == "" {
			continue
		}
		list = append(list, PrinterInfo{
			Name:          strings.TrimSpace(row[nameIdx]),
			ShareName:     strings.TrimSpace(get(row, "sharename")),
			PrinterState:  get(row, "printerstate"),
			PrinterStatus: get(row, "printerstatus"),
			Status:        get(row, "status"),
			StatusInfo:    get(row, "statusinfo"),
			Default:       get(row, "default"),
		})
	}

	return list, nil
}

// ------------------------------------------------------------ CUPS (unix) --

func lpstatLines(args ...string) ([]string, error) {
	out, err := runCommand(15*time.Second, "lpstat", args...)
	if err != nil {
		return nil, err
	}

	var lines []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}

	return lines, nil
}

// "printer NAME is idle.  enabled since ..." / "printer NAME disabled since ..."
func printersLpstatP() ([]PrinterInfo, error) {
	lines, err := lpstatLines("-p")
	if err != nil {
		return nil, err
	}

	var list []PrinterInfo
	for _, line := range lines {
		parts := strings.Fields(line)
		if len(parts) < 2 || parts[0] != "printer" {
			continue
		}

		status := ""
		switch {
		case len(parts) >= 4 && parts[2] == "is":
			status = strings.TrimSuffix(parts[3], ".")
		case len(parts) >= 3:
			status = parts[2]
		}

		list = append(list, PrinterInfo{Name: parts[1], Status: status})
	}

	return list, nil
}

// "lpstat -e": one destination name per line.
func printersLpstatE() ([]PrinterInfo, error) {
	lines, err := lpstatLines("-e")
	if err != nil {
		return nil, err
	}

	var list []PrinterInfo
	for _, line := range lines {
		if f := strings.Fields(line); len(f) == 1 {
			list = append(list, PrinterInfo{Name: f[0]})
		}
	}

	return list, nil
}

// "NAME accepting requests since ..."
func printersLpstatA() ([]PrinterInfo, error) {
	lines, err := lpstatLines("-a")
	if err != nil {
		return nil, err
	}

	var list []PrinterInfo
	for _, line := range lines {
		if f := strings.Fields(line); len(f) >= 2 && f[1] == "accepting" {
			list = append(list, PrinterInfo{Name: f[0]})
		}
	}

	return list, nil
}

// "device for NAME: ipp://..."
func printersLpstatV() ([]PrinterInfo, error) {
	lines, err := lpstatLines("-v")
	if err != nil {
		return nil, err
	}

	var list []PrinterInfo
	for _, line := range lines {
		rest, ok := strings.CutPrefix(line, "device for ")
		if !ok {
			continue
		}
		if i := strings.Index(rest, ":"); i > 0 {
			list = append(list, PrinterInfo{Name: strings.TrimSpace(rest[:i])})
		}
	}

	return list, nil
}

// Works even when the lpstat binary or the scheduler is unavailable
// (needs read access to /etc/cups, which the root service has).
func printersCupsConf() ([]PrinterInfo, error) {
	data, err := os.ReadFile("/etc/cups/printers.conf")
	if err != nil {
		return nil, err
	}

	var list []PrinterInfo
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		for _, tag := range []string{"<Printer ", "<DefaultPrinter "} {
			if rest, ok := strings.CutPrefix(line, tag); ok {
				info := PrinterInfo{Name: strings.TrimSpace(strings.TrimSuffix(rest, ">"))}
				if tag == "<DefaultPrinter " {
					info.Default = "True"
				}
				list = append(list, info)
			}
		}
	}

	return list, nil
}

func printersSystemProfiler() ([]PrinterInfo, error) {
	out, err := runCommand(30*time.Second, "system_profiler", "SPPrintersDataType", "-json")
	if err != nil {
		return nil, err
	}

	var data struct {
		Printers []struct {
			Name    string `json:"_name"`
			Status  string `json:"status"`
			Default string `json:"default"`
		} `json:"SPPrintersDataType"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &data); err != nil {
		return nil, err
	}

	var list []PrinterInfo
	for _, p := range data.Printers {
		// _name is the display name and may contain spaces / Japanese text;
		// the CUPS destination name replaces spaces with underscores.
		def := ""
		if p.Default == "yes" {
			def = "True"
		}
		list = append(list, PrinterInfo{Name: strings.ReplaceAll(p.Name, " ", "_"), Status: p.Status, Default: def})
	}

	return list, nil
}
