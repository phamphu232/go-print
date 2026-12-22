package main

import (
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

type Setting struct {
	Host             string `json:"host"`
	Port             int    `json:"port"`
	RunAsService     bool   `json:"run_as_service"`
	AutoUpdate       bool   `json:"auto_update"`
	LogRetentionDays int    `json:"log_retention_days"`
	PrintProcessor   string `json:"print_processor"`
	// Basic auth for the /setting/ pages (the tray opens them with these preset)
	// and for /print when the request carries print_command.
	BasicAuthUser string `json:"basic_auth_user"`
	BasicAuthPass string `json:"basic_auth_pass"`
	// AllowedOrigins is a comma-separated CORS origin list; empty or "*" = any.
	AllowedOrigins string `json:"allowed_origins"`
}

var (
	setting   Setting
	settingMu sync.RWMutex
)

func settingFilePath() string {
	return filepath.Join(baseDir(), "setting.json")
}

func defaultPrintProcessor() string {
	if runtime.GOOS == "windows" {
		return "ghostscript"
	}
	return "cups"
}

func defaultSetting() Setting {
	return Setting{
		Host:             "127.0.0.1",
		Port:             9101,
		RunAsService:     true,
		AutoUpdate:       true,
		LogRetentionDays: 30,
		PrintProcessor:   defaultPrintProcessor(),
		BasicAuthUser:    "admin",
		BasicAuthPass:    "91019101",
	}
}

// normalizeSetting replaces invalid or missing values with safe defaults.
// LogRetentionDays == 0 means "keep forever".
func normalizeSetting(s *Setting) {
	def := defaultSetting()

	switch s.Host {
	case "127.0.0.1", "localhost", "0.0.0.0":
	default:
		s.Host = def.Host
	}

	if s.Port < 1 || s.Port > 65535 {
		s.Port = def.Port
	}

	if s.LogRetentionDays < 0 {
		s.LogRetentionDays = def.LogRetentionDays
	}

	if s.BasicAuthUser == "" || s.BasicAuthPass == "" {
		s.BasicAuthUser, s.BasicAuthPass = def.BasicAuthUser, def.BasicAuthPass
	}

	valid := s.PrintProcessor == "cups"
	if runtime.GOOS == "windows" {
		valid = s.PrintProcessor == "ghostscript" || s.PrintProcessor == "sumatra-pdf"
	}
	if !valid {
		s.PrintProcessor = def.PrintProcessor
	}
}

// getSetting returns a snapshot copy of the current setting.
func getSetting() Setting {
	settingMu.RLock()
	defer settingMu.RUnlock()

	return setting
}

// readSettingFile parses setting.json on top of the defaults, so fields
// missing from an older file keep sane values.
func readSettingFile() (Setting, error) {
	s := defaultSetting()

	data, err := os.ReadFile(settingFilePath())
	if err != nil {
		return s, err
	}

	if err := json.Unmarshal(data, &s); err != nil {
		return defaultSetting(), err
	}

	normalizeSetting(&s)

	return s, nil
}

func loadSetting() {
	s, err := readSettingFile()

	switch {
	case err == nil:
	case os.IsNotExist(err):
		if werr := writeSettingFile(s); werr != nil {
			log.Printf("Failed to create default setting file: %v", werr)
		}
	default:
		// Do not crash (and crash-loop the service) on a broken file:
		// run with defaults and leave the file untouched for inspection.
		log.Printf("Failed to read setting file, using defaults: %v", err)
	}

	settingMu.Lock()
	setting = s
	settingMu.Unlock()
}

// reloadSetting re-reads setting.json (it may have been changed by the
// service process). It returns the old and new value and whether they differ.
func reloadSetting() (Setting, Setting, bool) {
	s, err := readSettingFile()
	if err != nil {
		old := getSetting()
		return old, old, false
	}

	settingMu.Lock()
	old := setting
	setting = s
	settingMu.Unlock()

	return old, s, old != s
}

// modifySetting applies fn to the setting, normalizes and persists it.
func modifySetting(fn func(s *Setting)) {
	settingMu.Lock()
	defer settingMu.Unlock()

	fn(&setting)
	normalizeSetting(&setting)

	if err := writeSettingFile(setting); err != nil {
		log.Printf("Failed to save setting: %v", err)
	}
}

// writeSettingFile writes atomically (temp file + rename) so a crash in the
// middle of a write cannot leave a truncated setting.json.
func writeSettingFile(s Setting) error {
	data, err := json.MarshalIndent(s, "", "    ")
	if err != nil {
		return err
	}

	path := settingFilePath()
	tmp := path + ".tmp"

	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}

	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}

	return nil
}

func editSetting(w http.ResponseWriter, r *http.Request) {
	cfg := getSetting()
	status := r.URL.Query().Get("status")
	ref := r.Referer()
	processorOptions := ""
	if runtime.GOOS == "windows" {
		processorOptions = fmt.Sprintf("<option value=\"ghostscript\" %s>Ghostscript</option>", selected(cfg.PrintProcessor, "ghostscript"))
		processorOptions += fmt.Sprintf("<option value=\"sumatra-pdf\" %s>Sumatra-PDF</option>", selected(cfg.PrintProcessor, "sumatra-pdf"))
	} else {
		processorOptions = fmt.Sprintf("<option value=\"cups\" %s>CUPS</option>", selected(cfg.PrintProcessor, "cups"))
	}

	fmt.Fprintf(
		w,
		`
		<!DOCTYPE html>
		<html>
		<head>
			<meta charset="utf-8">
			<meta http-equiv="X-UA-Compatible" content="IE=edge">
			<meta name="viewport" content="width=device-width, initial-scale=1.0">
			<title>Settings</title>
			<style>
				body {
					font-family: Arial, sans-serif;
					padding: 15px;
				}
				fieldset {
					display: inline-block;
					min-width: 350px;
					max-width: 100%%;
					border: 1px solid #ccc;
					border-radius: 4px;
				}
				legend {
					font-weight: bold;
					padding: 0 10px;
				}
				table {
					width: 100%%;
				}
				input[type="text"], input[type="number"], select {
					padding: 5px;
				}
				input[type="text"] {
					width: 200px;
				}
				textarea {
					width: 260px;
					padding: 5px;
					font-family: monospace;
					resize: vertical;
				}
				button {
					padding: 8px 16px;
					background-color: #007bff;
					color: white;
					border: none;
					border-radius: 4px;
					cursor: pointer;
				}
				button:hover {
					background-color: #0056b3;
				}
			</style>
		</head>
		<body>
			<fieldset>
				<legend>Settings</legend>
				<form action="/setting/update" method="post">
					<table cellpadding="5" cellspacing="0" border="0">
						<tr>
							<td>Listen host:</td>
							<td>
								<input type="text" name="host" placeholder="127.0.0.1" value="%s" title="Input: 0.0.0.0 to allow remote setting">
							</td>
						</tr>
						<tr>
							<td>Listen port:</td>
							<td><input type="number" name="port" placeholder="9101" value="%d" min="1" max="65535"></td>
						</tr>
						<tr>
							<td>Print processor:</td>
							<td><select name="print_processor">%s</select></td>
						</tr>
						<tr>
							<td>Run as service:</td>
							<td><input type="checkbox" name="run_as_service" %s></td>
						</tr>
						<!--
						<tr>
							<td>Auto update:</td>
							<td><input type="checkbox" name="auto_update" %s></td>
						</tr>
						-->
						<tr>
							<td>Log retention:</td>
							<td><input type="number" name="log_retention_days" placeholder="30" value="%d" min="0" max="65535" width="50px" title="0 = keep forever">&nbsp;days</td>
						</tr>
						<tr>
							<td>Allowed origins:</td>
							<td><textarea name="allowed_origins" rows="4" placeholder="* (any)&#10;https://erp.example.com&#10;https://app.example.com" title="One CORS origin per line. Empty or * = any">%s</textarea></td>
						</tr>
						<tr>
							<td></td>
							<td>
								<button type="submit">Save</button>
								%s
							</td>
						</tr>
					</table>
				</form>
			</fieldset>
			<br>
			<fieldset>
				<legend>API list</legend>
				<table cellpadding="5" cellspacing="0" border="1" style="border-collapse:collapse;">
					<tr><th align="left">Method</th><th align="left">Endpoint</th><th align="left">Description</th></tr>
					<tr><td>GET</td><td><a href="/pc-info">/pc-info</a></td><td>PC information</td></tr>
					<tr><td>GET</td><td><a href="/printer-info">/printer-info</a></td><td>List of printers</td></tr>
					<tr><td>GET</td><td><a href="/test-print/">/test-print/</a></td><td>Test print page (basic auth)</td></tr>
				</table>
			</fieldset>
		</body>
		</html>
		`,
		cfg.Host,
		cfg.Port,
		processorOptions,
		checked(cfg.RunAsService),
		checked(cfg.AutoUpdate),
		cfg.LogRetentionDays,
		html.EscapeString(strings.ReplaceAll(cfg.AllowedOrigins, ",", "\n")),
		func() string {
			if status == "1" && ref != "" && (strings.Contains(ref, "localhost") || strings.Contains(ref, "127.0.0.1") || strings.Contains(ref, "0.0.0.0")) {
				return fmt.Sprintf(`<span style="color:green;">%s</span>`, "Saved successfully.")
			}
			if status == "2" && ref != "" && (strings.Contains(ref, "localhost") || strings.Contains(ref, "127.0.0.1") || strings.Contains(ref, "0.0.0.0")) {
				return fmt.Sprintf(`<span style="color:red;">%s</span>`, "Failed action.")
			}
			return ""
		}(),
	)
}

func updateSetting(w http.ResponseWriter, r *http.Request) {
	status := 1

	old := getSetting()

	r.ParseForm()

	newHost := r.FormValue("host")
	if newHost != "127.0.0.1" && newHost != "localhost" && newHost != "0.0.0.0" {
		newHost = "127.0.0.1"
	}

	var newPort int
	fmt.Sscan(r.FormValue("port"), &newPort)

	// Note: RunAsService is applied by the tray (which can elevate and has a
	// UI session). The service must not reinstall itself from inside a
	// request, because that would kill this very process mid-response.
	modifySetting(func(s *Setting) {
		s.RunAsService = r.FormValue("run_as_service") == "on"
		s.AutoUpdate = r.FormValue("auto_update") == "on"
		if days, err := strconv.Atoi(r.FormValue("log_retention_days")); err == nil {
			s.LogRetentionDays = days
		}
		s.PrintProcessor = r.FormValue("print_processor")
		s.AllowedOrigins = normalizeOrigins(r.FormValue("allowed_origins"))
	})

	if newPort < 1 || newPort > 65535 {
		status = 2
	} else if newHost != old.Host || newPort != old.Port {
		restartServer(newHost, newPort)

		cur := getSetting()
		if newHost != cur.Host || newPort != cur.Port {
			status = 2
		}
	}

	cur := getSetting()
	newURL := fmt.Sprintf("http://%s:%d/setting/?status=%d", cur.Host, cur.Port, status)
	http.Redirect(w, r, newURL, http.StatusFound)
}

func checked(v bool) string {
	if v {
		return "checked"
	}
	return ""
}

func selected(v string, value string) string {
	if v == value {
		return "selected"
	}
	return ""
}

// normalizeOrigins accepts origins separated by newlines (the settings
// textarea) or commas, trims each, drops empty entries and trailing slashes
// (browsers send Origin without one), and stores them comma-separated, so
// "a.com/\n b.com" becomes "a.com,b.com".
func normalizeOrigins(v string) string {
	var out []string
	for _, o := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		if o != "" {
			out = append(out, o)
		}
	}
	return strings.Join(out, ",")
}
