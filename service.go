package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/kardianos/service"
)

const serviceArg = "--service"

type program struct{}

func initService() service.Service {
	exePath, _ := os.Executable()

	svcConfig := &service.Config{
		Name:        "GoPrintService",
		DisplayName: "GoPrintService",
		Description: "Go Print Service",

		WorkingDirectory: filepath.Dir(exePath),

		// Explicit marker for "launched by the service manager". On macOS
		// service.Interactive() is just "parent pid != 1", which is also true
		// for an app opened from Finder/open, so it cannot tell them apart.
		Arguments: []string{serviceArg},

		// The service must always be up (the tray only enables/disables
		// printing through it). launchd defaults RunAtLoad to false.
		Option: service.KeyValue{
			"RunAtLoad": true,
			"KeepAlive": true,
		},
	}

	prg := &program{}
	s, err := service.New(prg, svcConfig)
	if err != nil {
		log.Fatalf("Failed to initialize service: %v", err)
	}

	return s
}

// Logic for service
func (p *program) Start(s service.Service) error {
	// RunAtStartup now means "printing is on when the service starts"; the
	// service itself is always installed with automatic start.
	printingEnabled.Store(getSetting().RunAtStartup)
	writeControlToken()

	// Bind synchronously so a failure is reported to the service manager
	// instead of leaving a "running" service that listens on nothing.
	return startServer("", 0)
}

func (p *program) Stop(s service.Service) error {
	stopServer()
	return nil
}

func controlService(action string) {
	exePath, _ := os.Executable()

	err := runAsAdmin(exePath, action)
	if err != nil {
		log.Printf("Error: %v", err)
	}
}
