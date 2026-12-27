package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBuildPrintCommand(t *testing.T) {
	job := printRequest{PrinterID: "HP Office", PrintEngine: engineCUPS, PrintOptions: printOptions{Noscale: true}}
	name, args, err := buildPrintCommand("darwin", "arm64", job, "/tmp/a.pdf")
	if err != nil || name != "lp" || !reflect.DeepEqual(args, []string{"-d", "HP Office", "-o", "print-scaling=none", "--", "/tmp/a.pdf"}) {
		t.Fatalf("cups: %q %q %v", name, args, err)
	}

	job = printRequest{PrinterID: "SATO", PrintEngine: engineSumatra, PrintOptions: printOptions{Noscale: true}}
	name, args, err = buildPrintCommand("windows", "amd64", job, `C:\a.pdf`)
	if err != nil || !strings.HasSuffix(name, "SumatraPDF64.exe") ||
		!reflect.DeepEqual(args, []string{"-print-to", "SATO", "-silent", "-print-settings", "noscale", `C:\a.pdf`}) {
		t.Fatalf("sumatra: %q %q %v", name, args, err)
	}

	job = printRequest{PrinterID: "EPSON", PrintEngine: engineGhostscript, PrintOptions: printOptions{KeepPageSize: true, Orientation: "landscape"}}
	name, args, err = buildPrintCommand("windows", "386", job, `C:\a.pdf`)
	joined := strings.Join(args, "|")
	if err != nil || !strings.HasSuffix(name, "gswin32c.exe") || !strings.Contains(joined, "-dNORANGEPAGESIZE") ||
		!strings.Contains(joined, "-sOutputFile=%printer%EPSON|-c|<</Orientation 3>> setpagedevice|-f|C:\\a.pdf") {
		t.Fatalf("ghostscript: %q %q %v", name, args, err)
	}

	for _, c := range []struct {
		goos   string
		engine int
	}{{"darwin", engineGhostscript}, {"linux", engineSumatra}, {"windows", engineCUPS}, {"darwin", 9}} {
		if _, _, err := buildPrintCommand(c.goos, "amd64", printRequest{PrinterID: "x", PrintEngine: c.engine}, "a.pdf"); err == nil {
			t.Errorf("%s engine %d: expected an error", c.goos, c.engine)
		}
	}
}

func TestDefaultEngine(t *testing.T) {
	for goos, want := range map[string]string{"windows": "gswin64c.exe", "linux": "lp", "darwin": "lp"} {
		name, _, err := buildPrintCommand(goos, "amd64", printRequest{PrinterID: "x"}, "a.pdf")
		if err != nil || !strings.HasSuffix(name, want) {
			t.Errorf("%s: got %q %v, want %s", goos, name, err, want)
		}
	}
}

// fakePrinting replaces the printer list, OS and command runner for one test.
func fakePrinting(t *testing.T, runErr error) *[][]string {
	calls := &[][]string{}
	oldList, oldRun, oldOS, oldSetting := listPrinters, runPrintCommand, printOS, setting
	listPrinters = func() []string { return []string{"HP"} }
	knownPrinters.names = nil
	printOS = "darwin"
	runPrintCommand = func(_ context.Context, name string, args []string) ([]byte, error) {
		*calls = append(*calls, append([]string{name}, args...))
		return []byte("out"), runErr
	}
	setting = defaultSetting()
	printJobs = &jobRegistry{}
	t.Cleanup(func() { listPrinters, runPrintCommand, printOS, setting = oldList, oldRun, oldOS, oldSetting })

	return calls
}

func pdfServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.pdf":
			w.Write([]byte("%PDF-1.4 test"))
		case "/script.pdf":
			w.Write([]byte("%!PS not a pdf"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	return srv
}

func callPrint(body, contentType, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/print", strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	Print(w, r)

	return w
}

func body(printer string, engine int, url string) string {
	return `{"job_id":1,"printer_id":"` + printer + `","print_engine":` + strconv.Itoa(engine) + `,"file_url":"` + url + `","delete_after_print":true,"print_options":{"noscale":true}}`
}

func TestPrintStatusCodes(t *testing.T) {
	calls := fakePrinting(t, nil)
	srv := pdfServer(t)
	ok := body("HP", engineCUPS, srv.URL+"/ok.pdf")

	cases := []struct {
		name, body, contentType string
		code                    int
	}{
		{"not json", ok, "text/plain", 415},
		{"bad json", "{", "application/json", 400},
		{"unknown printer", body("Other", engineCUPS, srv.URL+"/ok.pdf"), "application/json", 400},
		{"engine not for this OS", body("HP", engineGhostscript, srv.URL+"/ok.pdf"), "application/json", 400},
		{"not http", body("HP", engineCUPS, "file:///etc/passwd"), "application/json", 400},
		{"download fails", body("HP", engineCUPS, srv.URL+"/missing.pdf"), "application/json", 502},
		{"not a pdf", body("HP", engineCUPS, srv.URL+"/script.pdf"), "application/json", 502},
		{"no engine", `{"printer_id":"HP","file_url":"` + srv.URL + `/missing.pdf"}`, "application/json", 502},
		{"printed", ok, "application/json; charset=utf-8", 200},
	}
	for _, c := range cases {
		if w := callPrint(c.body, c.contentType, ""); w.Code != c.code {
			t.Errorf("%s: got %d %s, want %d", c.name, w.Code, w.Body, c.code)
		}
	}
	if len(*calls) != 1 || (*calls)[0][0] != "lp" {
		t.Fatalf("only the valid request may run a command: %q", *calls)
	}
}

func TestPrintCommandFailureIs500(t *testing.T) {
	fakePrinting(t, errors.New("exit status 1"))
	srv := pdfServer(t)

	w := callPrint(body("HP", engineCUPS, srv.URL+"/ok.pdf"), "application/json", "")
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"status":0`) {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
}

func TestPrintRejectsOtherOrigin(t *testing.T) {
	calls := fakePrinting(t, nil)
	setting.AllowedOrigins = "https://nk2.example.com"
	srv := pdfServer(t)
	ok := body("HP", engineCUPS, srv.URL+"/ok.pdf")

	if w := callPrint(ok, "application/json", "https://evil.example.com"); w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
	if w := callPrint(ok, "application/json", "https://nk2.example.com"); w.Code != 200 || len(*calls) != 1 {
		t.Fatalf("got %d, calls %q", w.Code, *calls)
	}
}

func TestPrintDuplicateJob(t *testing.T) {
	calls := fakePrinting(t, nil)
	srv := pdfServer(t)

	for i, c := range []struct {
		url  string
		code int
	}{
		{"/missing.pdf", 502}, // a failed job can be sent again
		{"/ok.pdf", 200},
		{"/ok.pdf", 409},
	} {
		if w := callPrint(body("HP", engineCUPS, srv.URL+c.url), "application/json", ""); w.Code != c.code {
			t.Errorf("request %d: got %d %s, want %d", i, w.Code, w.Body, c.code)
		}
	}

	// The same job_id from another web app is another job.
	if w := callPrint(body("HP", engineCUPS, srv.URL+"/ok.pdf"), "application/json", "https://other.example.com"); w.Code != 200 {
		t.Errorf("other origin: got %d %s", w.Code, w.Body)
	}
	if len(*calls) != 2 {
		t.Errorf("printed %d times, want 2: %q", len(*calls), *calls)
	}
}

func TestJobRegistryExpiry(t *testing.T) {
	r := &jobRegistry{}
	key := jobKey{id: 1}
	now := time.Now()

	if !r.start(key, now) || r.start(key, now.Add(time.Hour)) {
		t.Fatal("a job must stay reserved while it is printing")
	}
	r.finish(key, true, now)
	if r.start(key, now.Add(jobTTL-time.Second)) {
		t.Fatal("still within jobTTL")
	}
	if !r.start(key, now.Add(jobTTL)) {
		t.Fatal("must be accepted after jobTTL")
	}
}

func TestDownloadRenamesOldFile(t *testing.T) {
	srv := pdfServer(t)
	dir := t.TempDir()
	download := func() string {
		file, err := downloadFile(srv.URL+"/ok.pdf", dir)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	count := func(pattern string) int {
		found, _ := filepath.Glob(filepath.Join(dir, "*", "*", "*", pattern))
		return len(found)
	}

	first := download()
	// Still in use: the old file keeps its name.
	second := download()
	if filepath.Base(first) != "ok.pdf" || filepath.Base(second) != "ok(1).pdf" {
		t.Fatalf("got %s, %s", first, second)
	}
	releaseFile(first)
	releaseFile(second)

	// Released: the old file is renamed, also twice within one second.
	for i := 0; i < 2; i++ {
		file := download()
		if file != first {
			t.Fatalf("got %s, want %s", file, first)
		}
		releaseFile(file)
	}
	if n := count("ok-del-*.pdf"); n != 2 {
		t.Fatalf("got %d renamed files, want 2", n)
	}
}

func TestPrinterExistsListsOnlyUnknownNames(t *testing.T) {
	oldList := listPrinters
	t.Cleanup(func() { listPrinters, knownPrinters.names = oldList, nil })
	knownPrinters.names = nil

	calls := 0
	listPrinters = func() []string { calls++; return []string{"HP"} }

	if !printerExists("HP") || !printerExists("HP") || calls != 1 {
		t.Fatalf("known printer: listed %d times, want 1", calls)
	}
	if printerExists("Canon") || calls != 2 {
		t.Fatalf("unknown printer: listed %d times, want 2", calls)
	}
}
