package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// logPanic must be deferred at the top of a background goroutine: a panic
// there is outside any request and would otherwise kill the whole process.
func logPanic(where string) {
	if err := recover(); err != nil {
		log.Printf("Panic in %s: %v\n%s", where, err, debug.Stack())
	}
}

func makeDownloadDir() {
	err := os.MkdirAll(filepath.Join(baseDir(), "downloads"), 0755)
	if err != nil {
		log.Printf("Failed to create directory: %v", err)
	}
}

func startCleanupWorker() {
	go func() {
		for {
			// Recover per run, so one failure does not end the worker.
			func() {
				defer logPanic("cleanup worker")

				// 0 (or less) means "keep forever"; never treat it as "delete everything".
				if days := getSetting().LogRetentionDays; days > 0 {
					cleanOldFiles(filepath.Join(baseDir(), "logs"), days)
					cleanOldFiles(filepath.Join(baseDir(), "downloads"), days)
				}
			}()

			time.Sleep(24 * time.Hour)
		}
	}()
}

func normalizeText(s string) string {
	s = strings.TrimSpace(s)

	// remove control characters
	s = strings.Map(func(r rune) rune {
		if r < 32 {
			return -1
		}
		return r
	}, s)

	return s
}

func todayDir() string {
	return filepath.Join(time.Now().Format("2006"), time.Now().Format("01"), time.Now().Format("02"))
}

func baseDir() string {
	exePath, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	baseDir := filepath.Dir(exePath)

	return baseDir
}

func cleanOldFiles(rootPath string, days int) {
	cutoff := time.Now().AddDate(0, 0, -days)

	filepath.Walk(rootPath, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}

		if !info.IsDir() {
			if info.ModTime().Before(cutoff) {
				os.Remove(path)
			}
		}

		return nil
	})

	filepath.Walk(rootPath, func(path string, info os.FileInfo, err error) error {
		if info != nil && info.IsDir() && path != rootPath {
			os.Remove(path)
		}

		return nil
	})
}
