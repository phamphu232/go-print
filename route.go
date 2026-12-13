package main

import (
	"embed"
	"fmt"
	"net/http"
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
	mux.HandleFunc("/setting/", editSetting)
	mux.HandleFunc("/setting/update", postOnly(updateSetting))
	mux.HandleFunc("/pc-info", getPCInfo)
	mux.HandleFunc("/printer-info", getPrinterInfo)
	mux.HandleFunc("/print", postOnly(Print))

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
