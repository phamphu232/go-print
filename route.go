package main

import (
	"embed"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

//go:embed favicon.ico
var faviconFile embed.FS

func setupRoutes() *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		data, _ := faviconFile.ReadFile("favicon.ico")
		w.Header().Set("Content-Type", "image/x-icon")
		w.Write(data)
	})
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "OK")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		cfg := getSetting()
		newURL := fmt.Sprintf("http://%s:%d/setting/", cfg.Host, cfg.Port)
		http.Redirect(w, r, newURL, http.StatusFound)
	})
	mux.HandleFunc("/setting/", basicAuth(editSetting))
	mux.HandleFunc("/setting/update", basicAuth(postOnly(sameOriginOnly(updateSetting))))
	mux.HandleFunc("/pc-info", getPCInfo)
	mux.HandleFunc("/printer-info", getPrinterInfo)
	mux.HandleFunc("/print", postOnly(Print))
	mux.HandleFunc("/test-print/", basicAuth(testPrintPage))
	mux.HandleFunc("/test-print/sample.pdf", testPrintSample)
	setupControlRoutes(mux)

	return mux
}

// postOnly rejects any method other than POST. CORS preflight (OPTIONS) is
// answered earlier by corsMiddleware, so it never reaches here.
func postOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "Method Not Allowed: use POST", http.StatusMethodNotAllowed)
			return
		}

		next(w, r)
	}
}

// sameOriginOnly blocks cross-site browser requests (CSRF). Browsers always
// send Origin on cross-site POSTs (Referer as a fallback), and it must point
// at this server. Requests with neither header (curl, scripts) are not
// browser-driven, so they pass.
func sameOriginOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		src := r.Header.Get("Origin")
		if src == "" {
			src = r.Header.Get("Referer")
		}

		if src != "" {
			u, err := url.Parse(src)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				http.Error(w, "Forbidden: cross-origin request", http.StatusForbidden)
				return
			}
		}

		next(w, r)
	}
}
