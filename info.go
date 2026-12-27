package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

type PCInfo struct {
	AppVersion string   `json:"app_version"`
	Hostname   string   `json:"pc_id"`
	OSPlatform string   `json:"os_platform"`
	OSVersion  string   `json:"os_version"`
	OSArch     string   `json:"os_arch"`
	Printers   []string `json:"printers"`
}

var cachedPCInfo PCInfo

func setCachePCInfo() {
	hostname, _ := os.Hostname()
	printers, _, _ := getPrinters()
	rememberPrinters(printers)

	cachedPCInfo = PCInfo{
		AppVersion: "0.0.1",
		Hostname:   hostname,
		OSPlatform: runtime.GOOS,
		OSArch:     runtime.GOARCH,
		OSVersion:  getOSVersion(),
		Printers:   printers,
	}
}

type PrinterInfo struct {
	Name          string `json:"name"`
	ShareName     string `json:"share_name"`
	PrinterState  string `json:"printer_state"`
	PrinterStatus string `json:"printer_status"`
	Status        string `json:"status"`
	StatusInfo    string `json:"status_info"`
	Default       string `json:"default"`
}

func getPCInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	response := map[string]any{
		"status":  1,
		"message": "OK",
		"data":    cachedPCInfo,
	}

	json.NewEncoder(w).Encode(response)
}

func getPrinterInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	names, printerInfo, _ := getPrinters()
	rememberPrinters(names)

	response := map[string]any{
		"status":  1,
		"message": "OK",
		"data":    printerInfo,
	}

	json.NewEncoder(w).Encode(response)
}

func getOSVersion() string {
	switch runtime.GOOS {
	case "windows":
		cmd := exec.Command("cmd", "/C", "ver")
		hidePowerShellWindow(cmd)
		out, err := cmd.Output()
		if err != nil {
			return "unknown"
		}
		// "ver" prints in the OEM code page (CP932 on Japanese Windows).
		return strings.TrimSpace(decodeOEM(out))

	case "linux":
		out, err := exec.Command("bash", "-c", "cat /etc/os-release | grep PRETTY_NAME").Output()
		if err != nil {
			return "unknown"
		}

		s := string(out)
		s = strings.Split(s, "=")[1]
		return strings.Trim(s, "\"\n")

	case "darwin":
		out, err := exec.Command("sw_vers", "-productVersion").Output()
		if err != nil {
			return "unknown"
		}
		return "macOS " + strings.TrimSpace(string(out))

	default:
		return "unknown"
	}
}
