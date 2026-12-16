// Package web serves the embedded zero-build "Leśny zielnik" browser panel
// for AgentInk (ADR 0011, ADR 0012, DESIGN.md).
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed assets/*
var assetsFS embed.FS

const (
	cspHeader      = "default-src 'self'; style-src 'self'; script-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'; frame-src 'self' http://127.0.0.1:* http://localhost:*; frame-ancestors 'none'; base-uri 'self'"
	assetCSPHeader = "default-src 'none'"
)

// New returns an HTTP handler serving the browser panel (/, /assets/*) and
// the injected theme fonts (/fonts/*).
func New(fontsFS fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", serveIndex)
	mux.HandleFunc("GET /assets/{path...}", serveAsset)
	mux.HandleFunc("GET /fonts/{file}", serveFont(fontsFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			raw := strings.TrimPrefix(r.URL.Path, "/assets/")
			if !fs.ValidPath(raw) || strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2e") {
				http.NotFound(w, r)

				return
			}
		}

		mux.ServeHTTP(w, r)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := assetsFS.ReadFile("assets/index.html")
	if err != nil {
		http.NotFound(w, r)

		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", cspHeader)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func serveAsset(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("path")
	if !fs.ValidPath(raw) || raw == "index.html" {
		http.NotFound(w, r)

		return
	}

	var contentType, cacheControl string

	switch strings.ToLower(path.Ext(raw)) {
	case ".css":
		contentType = "text/css; charset=utf-8"
		cacheControl = "no-cache"
	case ".js":
		contentType = "text/javascript; charset=utf-8"
		cacheControl = "no-cache"
	case ".png":
		contentType = "image/png"
		cacheControl = "public, max-age=86400"
	case ".jpg", ".jpeg":
		contentType = "image/jpeg"
		cacheControl = "public, max-age=86400"
	default:
		http.NotFound(w, r)

		return
	}

	data, err := assetsFS.ReadFile("assets/" + raw)
	if err != nil {
		http.NotFound(w, r)

		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Security-Policy", assetCSPHeader)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", cacheControl)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) //nolint:gosec // embedded static asset from embed.FS
}

func serveFont(fontsFS fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if fontsFS == nil {
			http.NotFound(w, r)

			return
		}

		name := path.Base(r.PathValue("file"))
		if name == "" || name == "." || name == "/" || strings.Contains(name, "..") {
			http.NotFound(w, r)

			return
		}

		data, err := fs.ReadFile(fontsFS, name)
		if err != nil {
			http.NotFound(w, r)

			return
		}

		switch path.Ext(name) {
		case ".ttf":
			w.Header().Set("Content-Type", "font/ttf")
		case ".txt":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data) //nolint:gosec // embedded static font from injected fs.FS
	}
}
