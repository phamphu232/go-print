package main

import (
	_ "embed"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/getlantern/systray"
)

//go:embed icons/running.ico
var runningIcon []byte

//go:embed icons/stopped.ico
var stoppedIcon []byte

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
	menuStart = systray.AddMenuItem("Start", "Start server")
	menuRestart = systray.AddMenuItem("Restart", "Restart server")
	menuStop = systray.AddMenuItem("Stop", "Stop server")
	menuSetting = systray.AddMenuItem("Setting", "Open Setting")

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
				if old.RunAtStartup != cur.RunAtStartup {
					if cur.RunAtStartup {
						controlService("autostart")
					} else {
						controlService("stop")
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
				if serviceStatus.Load() {
					cfg := getSetting()
					openBrowser(fmt.Sprintf("http://%s:%d", cfg.Host, cfg.Port))
				}

			case <-menuStart.ClickedCh:
				if !isServiceRunning() {
					controlService("start")
				}

			case <-menuStop.ClickedCh:
				if isServiceRunning() {
					controlService("stop")
				}

			case <-menuRestart.ClickedCh:
				controlService("restart")

			case <-menuSetting.ClickedCh:
				cfg := getSetting()
				openBrowser(fmt.Sprintf("http://%s:%d/setting", cfg.Host, cfg.Port))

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
