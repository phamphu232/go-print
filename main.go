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

		// Do this off the main thread: the admin prompt and the ping block, and
		// on macOS the app must reach its event loop (systray.Run) promptly or
		// it is reported as "not responding".
		go func() {
			running := isServiceRunning()
			runAtStartup := getSetting().RunAtStartup
			if running && !runAtStartup {
				controlService("stop")
			} else if !running && runAtStartup {
				controlService("run")
			}
		}()

		systray.Run(onReady, onExit)
	}
}
