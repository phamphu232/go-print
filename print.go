package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Values of print_engine.
const (
	engineGhostscript = 1 // Windows (default)
	engineSumatra     = 2 // Windows
	engineCUPS        = 3 // Linux, macOS (default)
)

// defaultEngine is used when the request has no print_engine.
func defaultEngine(goos string) int {
	if goos == "windows" {
		return engineGhostscript
	}
	return engineCUPS
}

const (
	printTimeout    = 5 * time.Minute
	maxDownloadSize = 200 << 20 // 200 MiB
	maxRequestBody  = 1 << 20
)

// printRequest is the body of /print. It never carries a command: go-print
// builds it from the fields below.
type printRequest struct {
	JobID            int          `json:"job_id,omitempty"`
	PrinterID        string       `json:"printer_id"`
	PrintEngine      int          `json:"print_engine,omitempty"`
	PDFURL           string       `json:"pdf_url"`
	PrintOptions     printOptions `json:"print_options"`
	DeleteAfterPrint bool         `json:"delete_after_print,omitempty"`
	Overwrite        bool         `json:"overwrite,omitempty"`
	CallbackURL      string       `json:"callback_url,omitempty"`
}

// Replaced in tests.
var (
	printOS = runtime.GOOS

	listPrinters = func() []string {
		names, _, _ := getPrinters()
		return names
	}

	// runPrintCommand starts the program directly, without a shell.
	runPrintCommand = func(ctx context.Context, name string, args []string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = baseDir()
		hidePowerShellWindow(cmd)
		return cmd.CombinedOutput()
	}
)

// buildPrintCommand returns the program and arguments that print file.
func buildPrintCommand(goos, goarch string, req printRequest, file string) (string, []string, error) {
	windows := goos == "windows"
	if err := req.PrintOptions.check(); err != nil {
		return "", nil, err
	}
	if req.PrintEngine == 0 {
		req.PrintEngine = defaultEngine(goos)
	}

	switch {
	case req.PrintEngine == engineCUPS && !windows:
		// CUPS rotates by itself according to the page size of the PDF.
		args := append([]string{"-d", req.PrinterID}, req.PrintOptions.cupsArgs()...)
		return "lp", append(args, "--", file), nil

	case req.PrintEngine == engineSumatra && windows:
		exe := "SumatraPDF64.exe"
		if goarch == "386" {
			exe = "SumatraPDF32.exe"
		}
		args := []string{"-print-to", req.PrinterID, "-silent"}
		if settings := req.PrintOptions.sumatraSettings(); settings != "" {
			args = append(args, "-print-settings", settings)
		}
		return filepath.Join(baseDir(), "bin", exe), append(args, file), nil

	case req.PrintEngine == engineGhostscript && windows:
		exe := "gswin64c.exe"
		if goarch == "386" {
			exe = "gswin32c.exe"
		}
		args := []string{"-q", "-dSAFER", "-dNOPAUSE", "-dBATCH", "-dNoCancel", "-sDEVICE=mswinpr2"}
		if req.PrintOptions.KeepPageSize {
			args = append(args, "-dNORANGEPAGESIZE")
		}
		args = append(args, "-dAlignToPixels=1", "-dBitsPerPixel=1", "-r"+strconv.Itoa(req.PrintOptions.ghostscriptDPI()), "-sOutputFile=%printer%"+req.PrinterID)
		args = append(args, req.PrintOptions.ghostscriptArgs()...)
		if req.PrintOptions.Orientation == "landscape" {
			args = append(args, "-c", "<</Orientation 3>> setpagedevice", "-f")
		}
		return filepath.Join(baseDir(), "bin", exe), append(args, file), nil
	}

	return "", nil, fmt.Errorf("print_engine %d is not supported on %s", req.PrintEngine, goos)
}

// Print handles POST /print: download the PDF and send it to the printer.
// It answers 200 only when the print command succeeded.
func Print(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" && !originAllowed(origin) {
		reply(w, http.StatusForbidden, "Origin is not allowed")
		return
	}

	// Requiring JSON forces browsers to send a CORS preflight first.
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		reply(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}

	var req printRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		reply(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON: %v", err))
		return
	}

	if req.PrintEngine == 0 {
		req.PrintEngine = defaultEngine(printOS) // so the callback reports it
	}

	code, message := printPDF(req)
	log.Printf("Print job %d: %d %s", req.JobID, code, message)

	if req.CallbackURL != "" {
		status := 0
		if code == http.StatusOK {
			status = 1
		}
		sendCallback(req.CallbackURL, map[string]interface{}{
			"job_id":       req.JobID,
			"printer_id":   req.PrinterID,
			"print_engine": req.PrintEngine,
			"pdf_url":      req.PDFURL,
			"status":       status,
			"message":      message,
		})
	}

	reply(w, code, message)
}

func printPDF(req printRequest) (int, string) {
	if req.PrinterID == "" || req.PDFURL == "" {
		return http.StatusBadRequest, "printer_id and pdf_url are required"
	}

	// Check the engine before downloading anything.
	if _, _, err := buildPrintCommand(printOS, runtime.GOARCH, req, ""); err != nil {
		return http.StatusBadRequest, err.Error()
	}

	if u, err := url.Parse(req.PDFURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return http.StatusBadRequest, "pdf_url must be an http or https URL"
	}

	if !containsString(listPrinters(), req.PrinterID) {
		return http.StatusBadRequest, fmt.Sprintf("Printer not found: %s", req.PrinterID)
	}

	file, err := downloadFile(req.PDFURL, filepath.Join(baseDir(), "downloads"), req.Overwrite)
	if err != nil {
		return http.StatusBadGateway, fmt.Sprintf("Failed to download file: %v", err)
	}

	// Remove the downloaded file once we are done, whether or not printing succeeded.
	if req.DeleteAfterPrint {
		defer func() {
			if err := os.Remove(file); err != nil {
				log.Printf("Failed to delete file: %s, %v", file, err)
			}
		}()
	}

	// Ghostscript also runs PostScript, so accept nothing but PDF.
	if !isPDF(file) {
		os.Remove(file)
		return http.StatusBadGateway, "The downloaded file is not a PDF"
	}

	name, args, err := buildPrintCommand(printOS, runtime.GOARCH, req, file)
	if err != nil {
		return http.StatusBadRequest, err.Error()
	}
	log.Printf("Print command: %s %q", name, args)

	ctx, cancel := context.WithTimeout(context.Background(), printTimeout)
	defer cancel()

	out, err := runPrintCommand(ctx, name, args)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return http.StatusGatewayTimeout, fmt.Sprintf("Print command timed out after %v", printTimeout)
		}
		return http.StatusInternalServerError, fmt.Sprintf("Failed to print: %v, Output: %s", err, strings.TrimSpace(decodeOEM(out)))
	}

	return http.StatusOK, fmt.Sprintf("Printed. %s", strings.TrimSpace(decodeOEM(out)))
}

func reply(w http.ResponseWriter, code int, message string) {
	status := 0
	if code == http.StatusOK {
		status = 1
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]interface{}{"status": status, "message": message})
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func isPDF(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()

	head := make([]byte, 5)
	_, err = io.ReadFull(f, head)

	return err == nil && string(head) == "%PDF-"
}

// fileNameFromURL derives a safe local file name from the URL *path*
// (query string and fragment are ignored).
func fileNameFromURL(rawURL string) string {
	name := ""
	if u, err := url.Parse(rawURL); err == nil {
		name = path.Base(u.Path)
	}
	if name == "/" || name == "." {
		name = ""
	}

	// Keep only letters, digits and . _ - ( ) so the name is inert in a shell.
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("._-()", r) {
			return r
		}
		return '_'
	}, strings.TrimSpace(name))
	name = strings.Trim(name, ". ")
	if name == "" {
		name = "unknown"
	}

	return name
}

// downloadFile saves rawURL under saveDir/<yyyy>/<mm>/<dd>/. With overwrite,
// an existing file of the same name is deleted first so the name is reused;
// otherwise (or if it cannot be deleted, e.g. still locked on Windows) a free
// name like "file(1).pdf" is picked.
func downloadFile(rawURL string, saveDir string, overwrite bool) (string, error) {
	client := &http.Client{Timeout: 180 * time.Second}
	resp, err := client.Get(rawURL)
	if err != nil {
		return "", fmt.Errorf("Failed to download file: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Bad status: %s", resp.Status)
	}

	if resp.ContentLength > maxDownloadSize {
		return "", fmt.Errorf("File too large: %d bytes", resp.ContentLength)
	}

	dayDir := filepath.Join(saveDir, todayDir())
	if err := os.MkdirAll(dayDir, 0755); err != nil {
		return "", fmt.Errorf("Failed to create directory: %v", err)
	}

	fileName := fileNameFromURL(rawURL)
	ext := filepath.Ext(fileName)
	baseName := strings.TrimSuffix(fileName, ext)

	if overwrite {
		oldPath := filepath.Join(dayDir, fileName)
		if err := os.Remove(oldPath); err != nil && !os.IsNotExist(err) {
			log.Printf("Failed to delete old file before download: %s, %v", oldPath, err)
		}
	}

	// O_EXCL makes "check then create" atomic, so concurrent downloads of the
	// same name cannot overwrite each other.
	var out *os.File
	var destPath string
	for counter := 0; ; counter++ {
		name := fileName
		if counter > 0 {
			name = fmt.Sprintf("%s(%d)%s", baseName, counter, ext)
		}
		destPath = filepath.Join(dayDir, name)

		out, err = os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err == nil {
			break
		}
		if !os.IsExist(err) || counter > 1000 {
			return "", fmt.Errorf("Failed to create file: %v", err)
		}
	}

	n, err := io.Copy(out, io.LimitReader(resp.Body, maxDownloadSize+1))
	closeErr := out.Close()

	if err == nil && n > maxDownloadSize {
		err = fmt.Errorf("file exceeds %d bytes", maxDownloadSize)
	}
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(destPath)
		return "", fmt.Errorf("Failed to save file: %v", err)
	}

	return destPath, nil
}

func sendCallback(url string, payload map[string]interface{}) {
	jsonData, err := json.Marshal(payload)
	if err != nil {
		log.Printf("[Callback] Marshal error: %v", err)
		return
	}

	go func() {
		defer logPanic("callback")

		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Post(url, "application/json", bytes.NewBuffer(jsonData))
		if err != nil {
			log.Printf("[Callback] Post error to %s: %v", url, err)
			return
		}
		defer resp.Body.Close()

		log.Printf("[Callback] Sent to %s - Status: %s", url, resp.Status)
	}()
}
