package agentweb

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
)

const BasePath = "/"

//go:embed dist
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

func spa(dist fs.FS) http.Handler {
	files := http.FileServer(http.FS(dist))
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
		case path == "sw.js" || path == "install.sh":
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		}
		files.ServeHTTP(w, r)
	})
}

func pagePath(path string) bool {
	path = strings.TrimSuffix(path, "/")
	id, task := strings.CutPrefix(path, "tasks/")
	return path == "" || path == "about" || (task && id != "" && !strings.Contains(id, "/"))
}
