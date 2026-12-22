package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/kardianos/service"
)

const (
	serviceName = "go-print"
	serviceArg  = "--service"
)

type program struct{}

func initService() service.Service {
	exePath, _ := os.Executable()

	svcConfig := &service.Config{
		Name:        serviceName,
		DisplayName: serviceName,
		Description: "Go Print Service",

		WorkingDirectory: filepath.Dir(exePath),

		// Explicit marker for "launched by the service manager". On macOS
		// service.Interactive() is just "parent pid != 1", which is also true
		// for an app opened from Finder/open, so it cannot tell them apart.
		Arguments: []string{serviceArg},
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
