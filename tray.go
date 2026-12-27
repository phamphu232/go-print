package main

import (
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"fyne.io/systray"
)

//go:embed app-icon.ico
var runningIco []byte

//go:embed app-icon-stopped.ico
var stoppedIco []byte

// macOS/Linux status items need PNG; the .ico files only render on Windows.
//
//go:embed app-icon.png
var runningPng []byte

//go:embed app-icon-stopped.png
var stoppedPng []byte

var runningIcon, stoppedIcon = pickIcons()

func pickIcons() ([]byte, []byte) {
	if runtime.GOOS == "windows" {
		return runningIco, stoppedIco
	}
	return runningPng, stoppedPng
}

var (
	menuStatus  *systray.MenuItem
	menuStart   *systray.MenuItem
	menuStop    *systray.MenuItem
	menuRestart *systray.MenuItem
	menuSetting *systray.MenuItem
)

var serviceStatus atomic.Bool

var pingClient = &http.Client{Timeout: 2 * time.Second}

func updateTrayStatus(force bool) {
	isRunning := isServiceRunning()

	if !force && isRunning == serviceStatus.Load() {
		return
	}

	serviceStatus.Store(isRunning)
	cfg := getSetting()

	switch isRunning {
	case true:
		systray.SetIcon(runningIcon)
		systray.SetTooltip("Go Print: Running")
		menuStatus.SetTitle(fmt.Sprintf("Listen: %s:%d", cfg.Host, cfg.Port))

		menuStart.Hide()
		menuStop.Show()
		menuRestart.Show()
		menuSetting.Show()

	case false:
		systray.SetIcon(stoppedIcon)
		systray.SetTooltip("Go Print: Stopped")
		menuStatus.SetTitle("Go Print: Stopped")

		menuStart.Show()
		menuStop.Hide()
		menuRestart.Hide()
		menuSetting.Hide()
	}
}

func isServiceRunning() bool {
	cfg := getSetting()
	resp, err := pingClient.Get(fmt.Sprintf("http://%s:%d/ping", cfg.Host, cfg.Port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}

func onReady() {
	systray.SetIcon(stoppedIcon)
	systray.SetTooltip("Go Print")

	menuStatus = systray.AddMenuItem("Go Print: Stopped", "Server status")
	systray.AddSeparator()

	menuSetting = systray.AddMenuItem("Setting", "Open Setting")
	menuStart = systray.AddMenuItem("Start", "Start server")
	menuRestart = systray.AddMenuItem("Restart", "Restart server")
	menuStop = systray.AddMenuItem("Stop", "Stop server")
	menuLog := systray.AddMenuItem("Log", "View logs")

	systray.AddSeparator()
	systray.AddMenuItem(fmt.Sprintf("V%s", versionString()), "Version info")
	mExit := systray.AddMenuItem("Exit", "Exit")

	updateTrayStatus(true)

	go func() {
		for {
			time.Sleep(2 * time.Second)

			// The service process owns setting.json; pick up its changes
			// (e.g. a new port) so the tray keeps pinging the right address.
			old, cur, changed := reloadSetting()
			force := false
			if changed {
				force = old.Host != cur.Host || old.Port != cur.Port
				if old.RunAsService != cur.RunAsService {
					if cur.RunAsService {
						controlService("autostart")
					} else {
						controlService("uninstall")
					}
				}
			}

			updateTrayStatus(force)
		}
	}()

	go func() {
		for {
			select {
			case <-menuStatus.ClickedCh:
				// Informational only: do nothing.

			case <-menuLog.ClickedCh:
				openTodayLog()

			case <-menuStart.ClickedCh:
				if !isServiceRunning() {
					controlService("run")
				}

			case <-menuStop.ClickedCh:
				if isServiceRunning() {
					controlService("stop")
				}

			case <-menuRestart.ClickedCh:
				controlService("restart")

			case <-menuSetting.ClickedCh:
				openBrowser(settingURL())

			case <-mExit.ClickedCh:
				if isServiceRunning() {
					controlService("stop")
				}
				systray.Quit()
				os.Exit(0)
			}
		}
	}()
}

func onExit() {}

// settingURL is the settings page URL with the Basic-auth credentials preset,
// so opening it from the tray does not prompt for a login.
func settingURL() string {
	cfg := getSetting()
	u := url.URL{
		Scheme: "http",
		User:   url.UserPassword(cfg.BasicAuthUser, cfg.BasicAuthPass),
		Host:   fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		Path:   "/setting/",
	}
	return u.String()
}

// openTodayLog opens today's log file with the default app, or the logs
// folder if today's file does not exist yet.
func openTodayLog() {
	now := time.Now()
	logsDir := filepath.Join(baseDir(), "logs")
	target := filepath.Join(logsDir, now.Format("2006"), now.Format("01"), now.Format("2006-01-02")+".log")

	if _, err := os.Stat(target); err != nil {
		target = logsDir
		os.MkdirAll(target, 0755)
	}

	openPath(target)
}

// openPath opens a local file or folder with the OS default handler.
func openPath(p string) {
	switch runtime.GOOS {
	case "windows":
		// The empty "" is the window title; without it a quoted path is
		// mistaken for the title.
		exec.Command("cmd", "/c", "start", "", p).Start()
	case "darwin":
		exec.Command("open", p).Start()
	default:
		exec.Command("xdg-open", p).Start()
	}
}

func openBrowser(url string) {
	var cmd string
	var args []string

	switch runtime.GOOS {
	case "windows":
		cmd = "cmd"
		args = []string{"/c", "start", url}
	case "darwin":
		cmd = "open"
		args = []string{url}
	default:
		cmd = "xdg-open"
		args = []string{url}
	}

	exec.Command(cmd, args...).Start()
}
