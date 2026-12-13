package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/getlantern/systray"
	"github.com/gofrs/flock"
	"github.com/kardianos/service"
)

func main() {
	bootstrap()

	s := initService()

	// Handle install / uninstall
	if len(os.Args) > 1 {
		if err := service.Control(s, os.Args[1]); err != nil {
			log.Printf("Control %q failed: %v", os.Args[1], err)
			fmt.Fprintf(os.Stderr, "Error: %v\nValid actions: %q\n", err, service.ControlAction)
			os.Exit(1)
		}
		return
	}

	if !service.Interactive() {
		if err := s.Run(); err != nil {
			log.Printf("Service run error: %v", err)
			os.Exit(1)
		}
	} else {
		exePath, _ := os.Executable()
		lockPath := filepath.Join(filepath.Dir(exePath), ".tray.lock")
		fileLock := flock.New(lockPath)
		locked, err := fileLock.TryLock()
		if err != nil || !locked {
			return
		}
		defer fileLock.Unlock()

		running := isServiceRunning()
		runAtStartup := getSetting().RunAtStartup
		if running && !runAtStartup {
			controlService("stop")
		} else if !running && runAtStartup {
			controlService("run")
		}

		systray.Run(onReady, onExit)
	}
}
