// Package web serves the embedded zero-build "Leśny zielnik" browser panel
// for AgentInk (ADR 0011, ADR 0012, DESIGN.md).
package web

import (
	"bytes"
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"
)

//go:embed assets
var embeddedAssetsFS embed.FS

const (
	cspHeader       = "default-src 'self'; style-src 'self'; script-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'; frame-src 'self' http://127.0.0.1:* http://localhost:*; frame-ancestors 'none'; base-uri 'self'"
	assetCSPHeader  = "default-src 'none'"
	workerCSPHeader = "default-src 'none'; connect-src 'self'; script-src 'self'"
)

// New returns an HTTP handler serving the embedded browser panel (/, /assets/*)
// and the injected theme fonts (/fonts/*).
func New(fontsFS fs.FS) http.Handler {
	sub, err := fs.Sub(embeddedAssetsFS, "assets")
	if err != nil {
		sub = embeddedAssetsFS
	}

	return NewWithAssets(sub, fontsFS)
}

// NewWithAssets returns an HTTP handler serving browser panel assets from the
// provided fs.FS (e.g. os.DirFS for live disk development) and fonts from fontsFS.
func NewWithAssets(assetsFS, fontsFS fs.FS) http.Handler {
	if assetsFS == nil {
		sub, err := fs.Sub(embeddedAssetsFS, "assets")
		if err != nil {
			sub = embeddedAssetsFS
		}

		assetsFS = sub
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", serveIndex(assetsFS))
	mux.HandleFunc("GET /assets/{path...}", serveAsset(assetsFS))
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

func serveIndex(assetsFS fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(assetsFS, "index.html")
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
}

func serveAsset(assetsFS fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		case ".js", ".mjs":
			contentType = "text/javascript; charset=utf-8"
			cacheControl = "no-cache"
		case ".json":
			// World pack manifests (ADR 0029).
			contentType = "application/json; charset=utf-8"
			cacheControl = "no-cache"
		case ".png":
			contentType = "image/png"
			cacheControl = "public, max-age=86400"
		case ".jpg", ".jpeg":
			contentType = "image/jpeg"
			cacheControl = "public, max-age=86400"
		case ".webp":
			contentType = "image/webp"
			cacheControl = "public, max-age=86400"
		default:
			http.NotFound(w, r)

			return
		}

		data, err := readAsset(assetsFS, raw)
		if err != nil {
			http.NotFound(w, r)

			return
		}

		csp := assetCSPHeader
		if raw == "core/sse-worker.js" {
			csp = workerCSPHeader
		}

		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", cacheControl)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data) //nolint:gosec // embedded or operator-configured static asset from fs.FS
	}
}

func readAsset(assetsFS fs.FS, raw string) ([]byte, error) {
	if raw == "styles.css" {
		if bundled, ok, err := bundleStyles(assetsFS); err != nil {
			return nil, err
		} else if ok {
			return bundled, nil
		}
	}

	return fs.ReadFile(assetsFS, raw)
}

func bundleStyles(assetsFS fs.FS) ([]byte, bool, error) {
	entries, err := fs.ReadDir(assetsFS, "styles")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}

		return nil, false, err
	}

	var names []string

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".css") {
			continue
		}

		names = append(names, entry.Name())
	}

	if len(names) == 0 {
		return nil, false, nil
	}

	sort.Strings(names)

	var buf bytes.Buffer

	for i, name := range names {
		part, err := fs.ReadFile(assetsFS, path.Join("styles", name))
		if err != nil {
			return nil, false, err
		}

		if i > 0 {
			buf.WriteByte('\n')
		}

		buf.Write(part)
	}

	return buf.Bytes(), true, nil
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
