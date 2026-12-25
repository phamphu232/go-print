package main

import (
	"crypto/subtle"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// recoverMiddleware turns a panic in a handler into a logged 500 response.
// net/http alone would keep the process alive but drop the connection, leaving
// the client without an answer.
func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			err := recover()
			if err == nil {
				return
			}
			// The standard way to abort a response on purpose.
			if err == http.ErrAbortHandler {
				panic(err)
			}
			log.Printf("Panic on %s %s: %v\n%s", r.Method, r.URL.Path, err, debug.Stack())
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}()

		next.ServeHTTP(w, r)
	})
}

// logRequestMiddleware intercepts HTTP requests to log them
func logRequestMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" || r.URL.Path == "/favicon.ico" {
			next.ServeHTTP(w, r)
			return
		}

		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(sw, r)

		log.Printf("%s %s %s %d %v", r.RemoteAddr, r.Method, r.URL.RequestURI(), sw.status, time.Since(start))
	})
}

// allowsAnyOrigin reports whether no origin restriction is configured.
func allowsAnyOrigin() bool {
	allowed := strings.TrimSpace(getSetting().AllowedOrigins)

	return allowed == "" || allowed == "*"
}

// originAllowed reports whether a web page of this origin may call the server.
func originAllowed(origin string) bool {
	if allowsAnyOrigin() {
		return true
	}

	for _, o := range strings.Split(getSetting().AllowedOrigins, ",") {
		if strings.EqualFold(strings.TrimSpace(o), origin) {
			return true
		}
	}

	return false
}

// corsMiddleware adds CORS headers to responses
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowsAnyOrigin() {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if origin != "" && originAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		}
		// Echo back whatever headers the preflight asks for (e.g. X-CSRF-TOKEN
		// added globally by $.ajaxSetup); a fixed list rejects any custom header.
		// "*" is not used because it does not cover Authorization.
		if reqHeaders := r.Header.Get("Access-Control-Request-Headers"); reqHeaders != "" {
			w.Header().Set("Access-Control-Allow-Headers", reqHeaders)
			w.Header().Add("Vary", "Access-Control-Request-Headers")
		} else {
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Requested-With")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, HEAD")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Max-Age", "43200")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// validBasicAuth reports whether r carries the Basic auth login from the
// settings, comparing in constant time.
func validBasicAuth(r *http.Request) bool {
	cfg := getSetting()
	user, pass, ok := r.BasicAuth()

	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(cfg.BasicAuthUser)) == 1
	passOK := subtle.ConstantTimeCompare([]byte(pass), []byte(cfg.BasicAuthPass)) == 1

	return ok && userOK && passOK
}

// basicAuth protects the settings pages with HTTP Basic auth.
func basicAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !validBasicAuth(r) {
			w.Header().Set("WWW-Authenticate", `Basic realm="go-print", charset="UTF-8"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		next(w, r)
	}
}
