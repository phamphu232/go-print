package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

var (
	server *http.Server
	mu     sync.Mutex
)

func startServer(host string, port int) error {
	mu.Lock()
	defer mu.Unlock()

	// Prevent multiple server instances from running simultaneously
	if server != nil {
		return nil
	}

	cfg := getSetting()

	// Determine the primary target address based on input parameters
	targetAddr := fmt.Sprintf("%s:%d", host, port)
	if host == "" || port == 0 {
		targetAddr = fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	}

	// Attempt to open a TCP listener on the target address
	ln, err := net.Listen("tcp", targetAddr)

	if err != nil {
		log.Printf("Failed to bind to %s, falling back to default: %v", targetAddr, err)

		// Fallback: Attempt to bind to the saved configuration
		targetAddr = fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
		ln, err = net.Listen("tcp", targetAddr)
		if err != nil {
			log.Printf("Critical: Could not start server even with default config: %v", err)
			return fmt.Errorf("could not bind %s: %w", targetAddr, err)
		}
	} else if host != "" && port != 0 {
		// Persist configuration only if the new parameters were successful
		modifySetting(func(s *Setting) {
			s.Host = host
			s.Port = port
		})
	}

	srv := &http.Server{
		Handler:           logRequestMiddleware(corsMiddleware(pausableMiddleware(setupRoutes()))),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	server = srv

	go func() {
		log.Printf("Server started at: http://%s", targetAddr)
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Println("Server error:", err)
		}
	}()

	return nil
}

func restartServer(host string, port int) {
	stopServer()
	time.Sleep(500 * time.Millisecond)
	if err := startServer(host, port); err != nil {
		log.Printf("Restart failed: %v", err)
	}
}

func stopServer() {
	mu.Lock()
	defer mu.Unlock()

	if server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(ctx)
		server = nil
	}

	log.Println("Server stopped")
}
