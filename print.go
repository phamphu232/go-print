package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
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

	// Running a caller-supplied command requires the shared secret.
	pCmd, _ := requestParams["print_command"].(string)
	if pCmd != "" && !authorized(r, requestParams) {
		status = 0
		message = "Unauthorized: print_command requires a valid auth token"
		log.Printf("%s (from %s)", message, r.RemoteAddr)
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintln(w, message)
		return
	}
	// Keep the secret out of logs and callbacks.
	delete(requestParams, "auth_token")

	jsonRequestParams, err := json.Marshal(requestParams)
	if err != nil {
		message = fmt.Sprintf("Failed to marshal params: %v", err)
		log.Printf("%s", message)
		fmt.Fprintln(w, message)
		return
	}

	log.Printf("Print request: %s", string(jsonRequestParams))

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

	// Prefer print command from request
	if pCmd != "" {
		quotedPath := "\"" + saveFilePath + "\""
		if strings.Contains(pCmd, "{file}") {
			printCommand = strings.ReplaceAll(pCmd, "{file}", quotedPath)
		} else {
			printCommand = pCmd + " " + quotedPath
		}
	} else {
		switch runtime.GOOS {
		case "windows":
			printProcessor, hasRequestPrintProcessor := requestParams["print_processor"].(string)
			if hasRequestPrintProcessor {
				printProcessor = strings.ToLower(printProcessor)
			}

			if hasRequestPrintProcessor && printProcessor == "sumatra-pdf" {
				printCommand = buildPrintCommandWithSumatraPDF(requestParams, saveFilePath)
			} else if hasRequestPrintProcessor && printProcessor == "ghostscript" {
				printCommand = buildPrintCommandWithGhostscript(requestParams, saveFilePath)
			} else if getSetting().PrintProcessor == "sumatra-pdf" {
				printCommand = buildPrintCommandWithSumatraPDF(requestParams, saveFilePath)
			} else {
				printCommand = buildPrintCommandWithGhostscript(requestParams, saveFilePath)
			}
		default:
			printCommand = buildPrintCommandWithCUPS(requestParams, saveFilePath)
		}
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

	if printCommand != "" {
		ctx, cancel := context.WithTimeout(context.Background(), printTimeout)
		defer cancel()

		out, err := shellCommand(ctx, printCommand).CombinedOutput()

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

// authorized checks the shared secret from the Authorization (Bearer),
// X-Auth-Token header or the auth_token param, in constant time.
func authorized(r *http.Request, params map[string]interface{}) bool {
	want := getSetting().AuthToken
	if want == "" {
		return false
	}

	got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if got == "" {
		got = r.Header.Get("X-Auth-Token")
	}
	if got == "" {
		got, _ = params["auth_token"].(string)
	}

	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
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

func buildPrintCommandWithCUPS(requestParams map[string]interface{}, filePath string) string {
	// Ref: https://www.cups.org/doc/man-lp.html
	var options []string

	printerName, _ := requestParams["printer_name"].(string)
	if printerName == "" {
		printerName, _ = requestParams["printer_id"].(string)
	}

	if printerName != "" {
		options = append(options, fmt.Sprintf("-d \"%s\"", printerName))
	}

	if copies, ok := paramInt(requestParams["copies"]); ok && copies > 1 {
		options = append(options, fmt.Sprintf("-n %d", copies))
	}

	if pageList, ok := requestParams["page_list"].(string); ok && pageList != "" {
		options = append(options, fmt.Sprintf("-P %s", pageList))
	}

	if orientation, ok := requestParams["orientation"].(string); ok && orientation != "" {
		options = append(options, fmt.Sprintf("-o %s", orientation))
	}

	if duplex, ok := requestParams["duplex"].(string); ok && duplex != "" {
		options = append(options, fmt.Sprintf("-o %s", duplex))
	}

	if paperSize, ok := requestParams["paper_size"].(string); ok && paperSize != "" {
		options = append(options, fmt.Sprintf("-o media=%s", paperSize))
	}

	if otherSettings, ok := requestParams["other_settings"].(string); ok && otherSettings != "" {
		options = append(options, otherSettings)
	}

	if otherOptions, ok := requestParams["other_options"].(string); ok && otherOptions != "" {
		options = append(options, otherOptions)
	}

	printCommand := fmt.Sprintf("lp %s \"%s\"", strings.Join(options, " "), filePath)

	return printCommand
}

func buildPrintCommandWithGhostscript(requestParams map[string]interface{}, filePath string) string {
	archNumber := strings.TrimLeft(runtime.GOARCH, "abcdefghijklmnopqrstuvwxyz")

	gsExe := filepath.Join(baseDir(), "bin", fmt.Sprintf("gswin%sc.exe", archNumber))

	var gsOptions []string
	gsOptions = append(gsOptions, "-dNOPAUSE")
	gsOptions = append(gsOptions, "-dNOPROMPT")
	gsOptions = append(gsOptions, "-dNoCancel")
	gsOptions = append(gsOptions, "-dSAFER")
	gsOptions = append(gsOptions, "-dBATCH")

	printerName, _ := requestParams["printer_name"].(string)
	if printerName == "" {
		printerName, _ = requestParams["printer_id"].(string)
	}

	if printerName != "" {
		gsOptions = append(gsOptions, "-sDEVICE=mswinpr2")
		gsOptions = append(gsOptions, fmt.Sprintf("-sOutputFile=\"%%printer%%%s\"", printerName))
	}

	if paperSize, ok := requestParams["paper_size"].(string); ok && paperSize != "" {
		gsOptions = append(gsOptions, fmt.Sprintf("-sPAPERSIZE=%s", strings.ToLower(paperSize)))
	} else if pageWith, ok := requestParams["page_width"].(string); ok && pageWith != "" {
		if pageHeight, ok := requestParams["page_height"].(string); ok && pageHeight != "" {
			gsOptions = append(gsOptions, "-dFIXEDMEDIA")
			gsOptions = append(gsOptions, "-dPDFFitPage")
			gsOptions = append(gsOptions, fmt.Sprintf("-dDEVICEWIDTHPOINTS=%s", pageWith))
			gsOptions = append(gsOptions, fmt.Sprintf("-dDEVICEHEIGHTPOINTS=%s", pageHeight))
		}
	}

	if orientation, ok := requestParams["orientation"].(string); ok && orientation != "" {
		switch strings.ToLower(orientation) {
		case "landscape":
			gsOptions = append(gsOptions, "-c \"<</Orientation 3>> setpagedevice\"")
		case "portrait":
			gsOptions = append(gsOptions, "-c \"<</Orientation 1>> setpagedevice\"")
		}
	}

	if pageList, ok := requestParams["page_list"].(string); ok && pageList != "" {
		gsOptions = append(gsOptions, fmt.Sprintf("-sPageList=%s", pageList))
	}

	if otherOptions, ok := requestParams["other_options"].(string); ok && otherOptions != "" {
		gsOptions = append(gsOptions, otherOptions)
	}

	printCommand := fmt.Sprintf("\"%s\" %s -f \"%s\"", gsExe, strings.Join(gsOptions, " "), filePath)

	return printCommand
}

func buildPrintCommandWithSumatraPDF(requestParams map[string]interface{}, filePath string) string {
	// Ref: https://www.sumatrapdfreader.org/docs/Printing
	// Ref: https://www.sumatrapdfreader.org/docs/Command-line-arguments

	var printCommand string

	var printSettings []string

	if pageList, ok := requestParams["page_list"].(string); ok && pageList != "" {
		printSettings = append(printSettings, pageList)
	}

	if orientation, ok := requestParams["orientation"].(string); ok && orientation != "" {
		printSettings = append(printSettings, orientation)
	}

	if scale, ok := requestParams["scale"].(string); ok && scale != "" {
		printSettings = append(printSettings, scale)
	}

	if color, ok := requestParams["color"].(string); ok && color != "" {
		printSettings = append(printSettings, color)
	}

	if duplex, ok := requestParams["duplex"].(string); ok && duplex != "" {
		printSettings = append(printSettings, duplex)
	}

	if bin, ok := requestParams["bin"].(string); ok && bin != "" {
		printSettings = append(printSettings, bin)
	}

	if paperSize, ok := requestParams["paper_size"].(string); ok && paperSize != "" {
		printSettings = append(printSettings, paperSize)
	}

	if copies, ok := paramInt(requestParams["copies"]); ok && copies > 0 {
		printSettings = append(printSettings, fmt.Sprintf("%dx", copies))
	}

	if otherSettings, ok := requestParams["other_settings"].(string); ok && otherSettings != "" {
		printSettings = append(printSettings, otherSettings)
	}

	otherOptions, _ := requestParams["other_options"].(string)

	archNumber := strings.TrimLeft(runtime.GOARCH, "abcdefghijklmnopqrstuvwxyz")

	exePath := filepath.Join(baseDir(), "bin", fmt.Sprintf("SumatraPDF%s.exe", archNumber))

	printerName, _ := requestParams["printer_name"].(string)
	if printerName == "" {
		printerName, _ = requestParams["printer_id"].(string)
	}

	printCommand = fmt.Sprintf("\"%s\"", exePath)
	if printerName != "" {
		printCommand += fmt.Sprintf(" -print-to \"%s\"", printerName)
	} else {
		printCommand += " -print-to-default"
	}
	printCommand += fmt.Sprintf(" -print-settings \"%s\"", strings.Join(printSettings, ","))
	printCommand += fmt.Sprintf(" -silent -exit-when-done %s", otherOptions)
	printCommand += fmt.Sprintf(" \"%s\"", filePath)

	return printCommand
}

func sendCallback(url string, payload map[string]interface{}) {
	jsonData, err := json.Marshal(payload)
	if err != nil {
		log.Printf("[Callback] Marshal error: %v", err)
		return
	}

	go func() {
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
