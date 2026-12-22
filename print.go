package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

func Print(w http.ResponseWriter, r *http.Request) {
	requestParams := requestParam(r)

	printCommand := ""

	status := 0
	message := ""

	callbackURL, hasRequestCallbackURL := requestParams["callback_url"].(string)
	defer func() {
		if hasRequestCallbackURL && callbackURL != "" {
			requestParams["status"] = status
			requestParams["message"] = message
			requestParams["print_command"] = printCommand

			jsonCallbackRequestParams, err := json.Marshal(requestParams)
			if err == nil {
				log.Printf("Callback Request params: %s", string(jsonCallbackRequestParams))
			}

			sendCallback(callbackURL, requestParams)
		}
	}()

	// Keep the signature out of logs and callbacks: until it expires, whoever
	// reads it could replay the request.
	signature, _ := requestParams["signature"].(string)
	delete(requestParams, "signature")

	jsonRequestParams, err := json.Marshal(requestParams)
	if err != nil {
		message = fmt.Sprintf("Failed to marshal params: %v", err)
		log.Printf("%s", message)
		fmt.Fprintln(w, message)
		return
	}

	log.Printf("Print request: %s", string(jsonRequestParams))

	// The server builds the print command; it is only run when signed.
	pCmd, _ := requestParams["print_command"].(string)
	if pCmd == "" {
		message = "No print_command"
		log.Printf("%s", message)
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintln(w, message)
		return
	}
	if !validSignature(requestParams, signature) {
		message = "Unauthorized: print_command requires a valid, unexpired signature"
		log.Printf("%s (from %s)", message, r.RemoteAddr)
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintln(w, message)
		return
	}

	saveFilePath := ""
	if fileURL, ok := requestParams["file_url"].(string); ok && fileURL != "" {
		saveFilePath, err = downloadFile(fileURL, filepath.Join(baseDir(), "downloads"), paramBool(requestParams["overwrite"]))
		if err != nil {
			message = fmt.Sprintf("⚠️ Failed to download file: %s, %v", fileURL, err)
			log.Printf("%s", message)
			fmt.Fprintln(w, message)
			return
		}
	}

	if saveFilePath == "" {
		message = "No file to print"
		log.Printf("%s", message)
		fmt.Fprintln(w, message)
		return
	}

	quotedPath := "\"" + saveFilePath + "\""
	if strings.Contains(pCmd, "{file}") {
		printCommand = strings.ReplaceAll(pCmd, "{file}", quotedPath)
	} else {
		printCommand = pCmd + " " + quotedPath
	}

	log.Printf("Print command: %s", printCommand)
	fmt.Fprintln(w, "Print command: ", printCommand)

	// Remove the downloaded file once we are done, whether or not printing succeeded.
	if paramBool(requestParams["delete_after_print"]) {
		defer func() {
			if err := os.Remove(saveFilePath); err != nil {
				log.Printf("Failed to delete file: %s, %v", saveFilePath, err)
			}
		}()
	}

	ctx, cancel := context.WithTimeout(context.Background(), printTimeout)
	defer cancel()

	cmd := shellCommand(ctx, printCommand)
	// So commands can use paths relative to the app, e.g. bin\SumatraPDF64.exe;
	// a service does not necessarily start in its own folder.
	cmd.Dir = baseDir()
	out, err := cmd.CombinedOutput()

	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			message = fmt.Sprintf("⚠️ Print command timed out after %v: %s", printTimeout, saveFilePath)
		} else {
			message = fmt.Sprintf("⚠️ Failed to print file: %s, Error: %v, Output: %s", saveFilePath, err, string(out))
		}
		log.Printf("%s", message)
		fmt.Fprintln(w, message)
		return
	}

	status = 1
	message = fmt.Sprintf("✅ File printed successfully!, 🖨️ Output: %s", string(out))
	log.Printf("%s", message)
	fmt.Fprintln(w, message)
}

const (
	printTimeout    = 5 * time.Minute
	maxDownloadSize = 200 << 20 // 200 MiB
)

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
