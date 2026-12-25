package agentweb

import (
	"bytes"
	"compress/gzip"
	"embed"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

const BasePath = "/"

//go:embed all:dist
var bundles embed.FS

var bundleAsset = regexp.MustCompile(`(?:src|href)="` + regexp.QuoteMeta(BasePath) + `([^"]+)"`)

// OpenBundle checks that an override is built for the Agent URL and has its entry assets.
func OpenBundle(dir string) (fs.FS, error) {
	dist := os.DirFS(dir)
	index, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		return nil, err
	}
	markup := string(index)
	if !strings.Contains(markup, `src="`+BasePath+`assets/`) {
		return nil, fmt.Errorf("frontend must be built for %s", BasePath)
	}
	paths := []string{"app.webmanifest", "sw.js", "install.sh"}
	for _, match := range bundleAsset.FindAllStringSubmatch(markup, -1) {
		paths = append(paths, match[1])
	}
	for _, path := range paths {
		info, err := fs.Stat(dist, path)
		if err != nil {
			return nil, fmt.Errorf("frontend asset %s: %w", path, err)
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("invalid frontend asset %s", path)
		}
	}
	return dist, nil
}

// RegisterRoutes mounts the standalone Airhelm Web/PWA application.
// An optional FS allows airhelm-server to serve an externally built bundle.
func RegisterRoutes(mux *http.ServeMux, dist fs.FS) {
	if dist == nil {
		dist, _ = fs.Sub(bundles, "dist")
	}
	app := spa(dist)
	mux.Handle("/", app)
	aliases := []string{
		"/agent-console", "/agent-console/tasks", "/agent-console/tasks/{id}", "/agent-console/about",
		"/agent", "/agent/tasks", "/agent/tasks/{id}",
		"/m/agent", "/m/agent/tasks", "/m/agent/tasks/{id}",
		"/m/agent/console", "/m/agent/console/tasks", "/m/agent/console/tasks/{id}",
	}
	for _, path := range aliases {
		mux.HandleFunc("GET "+path, RedirectToConsole)
		mux.HandleFunc("GET "+path+"/{$}", RedirectToConsole)
	}
}

func RedirectToConsole(w http.ResponseWriter, r *http.Request) {
	target := BasePath
	if id := r.PathValue("id"); id != "" {
		target += "tasks/" + url.PathEscape(id)
	}
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusTemporaryRedirect)
}

type cachedGzipAsset struct {
	gz          []byte
	contentType string
}

func isCompressibleExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".html", ".js", ".mjs", ".css", ".svg", ".webmanifest", ".json", ".sh":
		return true
	default:
		return false
	}
}

func contentTypeForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".webmanifest":
		return "application/manifest+json"
	case ".json":
		return "application/json; charset=utf-8"
	case ".sh":
		return "text/x-shellscript; charset=utf-8"
	default:
		if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		tok := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
		if strings.EqualFold(tok, "gzip") {
			return true
		}
	}
	return false
}

func spa(dist fs.FS) http.Handler {
	files := http.FileServer(http.FS(dist))
	var gzCache sync.Map // clean fs path -> *cachedGzipAsset

	serveGzip := func(w http.ResponseWriter, r *http.Request, relPath string) bool {
		if !isCompressibleExt(relPath) {
			return false
		}
		w.Header().Add("Vary", "Accept-Encoding")
		if r.Method != http.MethodGet || r.Header.Get("Range") != "" || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			return false
		}
		if v, ok := gzCache.Load(relPath); ok {
			if cached, ok2 := v.(*cachedGzipAsset); ok2 && cached != nil {
				w.Header().Set("Content-Type", cached.contentType)
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Length", strconv.Itoa(len(cached.gz)))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(cached.gz)
				return true
			}
			return false
		}
		raw, err := fs.ReadFile(dist, relPath)
		if err != nil || len(raw) < 512 {
			gzCache.Store(relPath, (*cachedGzipAsset)(nil))
			return false
		}
		var buf bytes.Buffer
		gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err != nil {
			return false
		}
		if _, err := gw.Write(raw); err != nil {
			return false
		}
		if err := gw.Close(); err != nil {
			return false
		}
		entry := &cachedGzipAsset{
			gz:          buf.Bytes(),
			contentType: contentTypeForPath(relPath),
		}
		gzCache.Store(relPath, entry)
		w.Header().Set("Content-Type", entry.contentType)
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(entry.gz)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(entry.gz)
		return true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "manifest.webmanifest" {
			http.Redirect(w, r, BasePath+"app.webmanifest", http.StatusTemporaryRedirect)
			return
		}
		if pagePath(strings.TrimPrefix(r.URL.EscapedPath(), "/")) {
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			if serveGzip(w, r, "index.html") {
				return
			}
			r.URL.Path, r.URL.RawPath = "/", ""
			files.ServeHTTP(w, r)
			return
		}

		info, err := fs.Stat(dist, path)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		switch {
		case strings.HasPrefix(path, "assets/"):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		case strings.HasSuffix(path, ".webmanifest"):
			w.Header().Set("Content-Type", "application/manifest+json")
			w.Header().Set("Cache-Control", "no-cache")
		case path == "sw.js" || path == "install.sh" || path == "plugin-sandbox.html":
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		}
		if serveGzip(w, r, path) {
			return
		}
		files.ServeHTTP(w, r)
	})
}

func pagePath(path string) bool {
	path = strings.TrimSuffix(path, "/")
	if path == "" || path == "about" || path == "rooms" || path == "settings" || path == "site" {
		return true
	}
	if id, ok := strings.CutPrefix(path, "tasks/"); ok && id != "" && !strings.Contains(id, "/") {
		return true
	}
	if id, ok := strings.CutPrefix(path, "rooms/"); ok && id != "" && !strings.Contains(id, "/") {
		return true
	}
	return false
}
