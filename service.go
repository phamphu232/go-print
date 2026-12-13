package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/kardianos/service"
)

type program struct{}

func initService() service.Service {
	exePath, _ := os.Executable()

	svcConfig := &service.Config{
		Name:        "GoPrintService",
		DisplayName: "GoPrintService",
		Description: "Go Print Service",

		WorkingDirectory: filepath.Dir(exePath),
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
