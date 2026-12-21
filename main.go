package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"fyne.io/systray"
	"github.com/gofrs/flock"
	"github.com/kardianos/service"
)

func main() {
	bootstrap()

	s := initService()

	// Handle install / uninstall
	if len(os.Args) > 1 && os.Args[1] != serviceArg {
		if err := service.Control(s, os.Args[1]); err != nil {
			log.Printf("Control %q failed: %v", os.Args[1], err)
			fmt.Fprintf(os.Stderr, "Error: %v\nValid actions: %q\n", err, service.ControlAction)
			os.Exit(1)
		}
		return
	}

	asService := (len(os.Args) > 1 && os.Args[1] == serviceArg) ||
		(runtime.GOOS == "windows" && !service.Interactive())
	if asService {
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

		// The service is meant to run all the time; whether it prints is its
		// own runtime state (see control.go). Only when it is missing (not
		// installed, stopped, or an old build) is it repaired here, which is
		// the one case that needs an admin prompt.
		//
		// Do this off the main thread: the admin prompt and the request block,
		// and on macOS the app must reach its event loop (systray.Run)
		// promptly or it is reported as "not responding".
		go func() {
			if getSetting().RunAtStartup && getServiceState() == stateDown {
				controlService("run")
			}
		}()

		systray.Run(onReady, onExit)
	}
}
