// Package webui serves the embedded read-only dashboard for mill.
// Frontend source lives in web/ and compiles into internal/webui/dist/ via `npm --prefix web run build`.
package webui

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed dist/*
var distFS embed.FS

// BoardAppHTML returns a single self-contained HTML document for the MCP App board UI.
// When bootstrap is non-nil, it is JSON-encoded into window.__MILL_BOOTSTRAP__.
func BoardAppHTML(bootstrap any) (string, error) {
	indexBytes, err := distFS.ReadFile("dist/index.html")
	if err != nil {
		return "", fmt.Errorf("read index.html: %w", err)
	}
	cssBytes, err := distFS.ReadFile("dist/assets/app.css")
	if err != nil {
		return "", fmt.Errorf("read assets/app.css: %w", err)
	}
	jsBytes, err := distFS.ReadFile("dist/assets/app.js")
	if err != nil {
		return "", fmt.Errorf("read assets/app.js: %w", err)
	}

	bootstrapTag := ""
	if bootstrap != nil {
		encoded, err := json.Marshal(bootstrap)
		if err != nil {
			return "", fmt.Errorf("marshal bootstrap: %w", err)
		}
		replacer := strings.NewReplacer(
			"</", `<\/`,
			"\u2028", `\u2028`,
			"\u2029", `\u2029`,
		)
		bootstrapTag = "<script>window.__MILL_BOOTSTRAP__ = " + replacer.Replace(string(encoded)) + ";</script>\n    "
	}

	html := string(indexBytes)
	html = strings.Replace(html, `<link rel="stylesheet" crossorigin href="/assets/app.css">`, "<style>\n"+string(cssBytes)+"\n</style>", 1)
	html = strings.Replace(html, `<script type="module" crossorigin src="/assets/app.js"></script>`, bootstrapTag+"<script type=\"module\">\n"+string(jsBytes)+"\n</script>", 1)
	return html, nil
}

// Handler returns an HTTP handler serving "/" and "/assets/*".
// All slice and ledger data is loaded client-side via authenticated API endpoints.
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic("embedded webui dist missing: " + err.Error())
	}
	fileServer := http.FileServer(http.FS(sub))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "ui unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /assets/", func(w http.ResponseWriter, r *http.Request) {
		trimmed := strings.TrimPrefix(r.URL.Path, "/assets/")
		if trimmed == "" || strings.Contains(trimmed, "..") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fileServer.ServeHTTP(w, r)
	})
	return mux
}
