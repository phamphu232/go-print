package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// The service runs all the time (installed once, with admin rights) and the
// tray, running as a normal user, only switches printing on and off through
// the /control/ endpoints. That is what lets the user start and stop printing
// without an elevation prompt: the privileged work stays in the service.

// printingEnabled is the runtime on/off state. It is not persisted: on service
// start it follows Setting.RunAtStartup.
var printingEnabled atomic.Bool

const controlTokenHeader = "X-Control-Token"

func controlTokenPath() string {
	return filepath.Join(baseDir(), ".control-token")
}

// writeControlToken creates a fresh token for this service run. The file is
// world-readable on purpose: any local user may control the service (as with
// the tray), while web pages, which cannot read local files, cannot.
func writeControlToken() {
	token := generateToken()
	if token == "" {
		log.Printf("Failed to generate control token")
		return
	}
	if err := os.WriteFile(controlTokenPath(), []byte(token), 0644); err != nil {
		log.Printf("Failed to write control token: %v", err)
	}
}

func readControlToken() string {
	b, err := os.ReadFile(controlTokenPath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// ---- server side ----

type controlStatus struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
}

func setupControlRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/control/status", localOnly(func(w http.ResponseWriter, r *http.Request) {
		writeControlStatus(w)
	}))
	mux.HandleFunc("/control/enable", localOnly(postOnly(withControlToken(func(w http.ResponseWriter, r *http.Request) {
		printingEnabled.Store(true)
		log.Println("Printing enabled by control request")
		writeControlStatus(w)
	}))))
	mux.HandleFunc("/control/disable", localOnly(postOnly(withControlToken(func(w http.ResponseWriter, r *http.Request) {
		printingEnabled.Store(false)
		log.Println("Printing disabled by control request")
		writeControlStatus(w)
	}))))
	mux.HandleFunc("/control/restart", localOnly(postOnly(withControlToken(func(w http.ResponseWriter, r *http.Request) {
		log.Println("Server restart by control request")
		writeControlStatus(w)
		// Shutdown waits for in-flight requests, this one included, so it
		// must run after the response has been sent.
		go restartServer("", 0)
	}))))
}

func writeControlStatus(w http.ResponseWriter) {
	cfg := getSetting()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(controlStatus{
		Enabled: printingEnabled.Load(),
		Host:    cfg.Host,
		Port:    cfg.Port,
	})
}

// localOnly accepts only non-browser requests from this machine. The server
// may listen on 0.0.0.0, and the CORS policy is open for /print, so both the
// peer address and the Origin header are checked.
func localOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if err != nil || ip == nil || !ip.IsLoopback() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if r.Header.Get("Origin") != "" {
			http.Error(w, "Forbidden: browser request", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func withControlToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		want := readControlToken()
		got := r.Header.Get(controlTokenHeader)
		if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// pausableMiddleware answers 503 on the printing endpoints while printing is
// disabled, so web clients see the server as unavailable (as when it was
// stopped). The settings pages and /control/ stay reachable.
func pausableMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !printingEnabled.Load() {
			switch r.URL.Path {
			case "/ping", "/print", "/pc-info", "/printer-info":
				http.Error(w, "Go Print is stopped", http.StatusServiceUnavailable)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ---- tray (client) side ----

type serviceState int

const (
	// stateDown: nothing answers, or an old build without /control/. The
	// service has to be installed or started, which needs admin rights.
	stateDown serviceState = iota
	stateDisabled
	stateEnabled
)

var controlClient = &http.Client{Timeout: 3 * time.Second}

func controlURL(action string) string {
	cfg := getSetting()
	host := cfg.Host
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s:%d/control/%s", host, cfg.Port, action)
}

func getServiceState() serviceState {
	resp, err := controlClient.Get(controlURL("status"))
	if err != nil {
		return stateDown
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return stateDown
	}

	var st controlStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return stateDown
	}
	if st.Enabled {
		return stateEnabled
	}
	return stateDisabled
}

// sendControl asks the running service to enable, disable or restart.
func sendControl(action string) error {
	req, err := http.NewRequest(http.MethodPost, controlURL(action), nil)
	if err != nil {
		return err
	}
	req.Header.Set(controlTokenHeader, readControlToken())

	resp, err := controlClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("control %s: %s", action, resp.Status)
	}
	return nil
}

// startPrinting enables printing. Only when the service does not answer at
// all is it (re)installed and started, with an admin prompt; it then comes up
// enabled or disabled per RunAtStartup, so enable it explicitly afterwards.
func startPrinting() {
	if getServiceState() == stateDown {
		controlService("run")
		if !waitForService(30 * time.Second) {
			log.Printf("Service did not come up after install/start")
			return
		}
	}
	if err := sendControl("enable"); err != nil {
		log.Printf("Enable printing failed: %v", err)
	}
}

func stopPrinting() {
	if err := sendControl("disable"); err != nil {
		log.Printf("Disable printing failed: %v", err)
	}
}

func restartPrinting() {
	if err := sendControl("restart"); err != nil {
		log.Printf("Restart failed: %v", err)
	}
}

func waitForService(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if getServiceState() != stateDown {
			return true
		}
		time.Sleep(time.Second)
	}
	return false
}
