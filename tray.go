package main

import (
	_ "embed"
	"fmt"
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

// lastState is -1 until the first update, so the first one always applies.
var lastState atomic.Int32

func init() { lastState.Store(-1) }

func updateTrayStatus(force bool) {
	state := getServiceState()

	if !force && int32(state) == lastState.Load() {
		return
	}

	lastState.Store(int32(state))
	cfg := getSetting()

	switch state {
	case stateEnabled:
		systray.SetIcon(runningIcon)
		systray.SetTooltip("Go Print: Running")
		menuStatus.SetTitle(fmt.Sprintf("Listen: %s:%d", cfg.Host, cfg.Port))

		menuStart.Hide()
		menuStop.Show()
		menuRestart.Show()
		menuSetting.Show()

	case stateDisabled:
		systray.SetIcon(stoppedIcon)
		systray.SetTooltip("Go Print: Stopped")
		menuStatus.SetTitle("Go Print: Stopped")

		menuStart.Show()
		menuStop.Hide()
		menuRestart.Show()
		menuSetting.Show()

	default:
		systray.SetIcon(stoppedIcon)
		systray.SetTooltip("Go Print: Service not running")
		menuStatus.SetTitle("Service not running")

		menuStart.Show()
		menuStop.Hide()
		menuRestart.Hide()
		menuSetting.Hide()
	}
}

func onReady() {
	systray.SetIcon(stoppedIcon)
	systray.SetTooltip("Go Print")

	menuStatus = systray.AddMenuItem("Go Print: Stopped", "Server status")
	systray.AddSeparator()

	menuStart = systray.AddMenuItem("Start", "Start server")
	menuRestart = systray.AddMenuItem("Restart", "Restart server")
	menuStop = systray.AddMenuItem("Stop", "Stop server")
	menuLog := systray.AddMenuItem("Log", "View logs")
	menuSetting = systray.AddMenuItem("Setting", "Open Setting")

	systray.AddSeparator()
	mExit := systray.AddMenuItem("Exit", "Exit")

	updateTrayStatus(true)

	go func() {
		for {
			time.Sleep(2 * time.Second)

			// The service process owns setting.json; pick up its changes
			// (e.g. a new port) so the tray keeps calling the right address.
			old, cur, changed := reloadSetting()
			force := changed && (old.Host != cur.Host || old.Port != cur.Port)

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

			// Start/Stop/Restart talk to the running service over /control/
			// and need no admin rights; only Start on a missing service
			// falls back to an elevated install (see startPrinting).
			case <-menuStart.ClickedCh:
				startPrinting()
				updateTrayStatus(true)

			case <-menuStop.ClickedCh:
				stopPrinting()
				updateTrayStatus(true)

			case <-menuRestart.ClickedCh:
				restartPrinting()
				time.Sleep(time.Second)
				updateTrayStatus(true)

			case <-menuSetting.ClickedCh:
				openBrowser(settingURL())

			case <-mExit.ClickedCh:
				// Quitting the tray leaves the service and its state alone,
				// like closing a VPN client UI does not disconnect.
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
