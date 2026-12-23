package agentweb

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAgentFrontendRoutes(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("api ok"))
	})
	RegisterRoutes(mux, nil)

	request := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		return response
	}

	for _, path := range []string{
		BasePath,
		BasePath + "tasks/codex:example",
		BasePath + "tasks/folder%2Fexample",
		BasePath + "about",
		BasePath + "settings",
		BasePath + "site",
		BasePath + "rooms",
		BasePath + "rooms?join=SLCN-ENET",
		BasePath + "rooms/room_123",
	} {
		t.Run(path, func(t *testing.T) {
			response := request(path)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), BasePath+"assets/") {
				t.Fatalf("expected Airhelm HTML, got status %d and body %q", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Header().Get("Cache-Control"), "no-store") {
				t.Fatal("Airhelm HTML should be revalidated on navigation")
			}
		})
	}
	if nestedRoom := request(BasePath + "rooms/a/b"); nestedRoom.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for nested invalid room route, got %d", nestedRoom.Code)
	}

	if worker := request(BasePath + "sw.js"); worker.Code != http.StatusOK || !strings.Contains(worker.Body.String(), BasePath) {
		t.Fatal("Airhelm entry must serve the service worker within its own scope")
	}

	oldRoutes := map[string]string{
		"/agent-console":                       BasePath,
		"/agent":                               BasePath,
		"/agent/tasks":                         BasePath,
		"/agent/tasks/codex:example?repo=app":  BasePath + "tasks/codex:example?repo=app",
		"/m/agent?pair=ABCDEF12":               BasePath + "?pair=ABCDEF12",
		"/m/agent/tasks/":                      BasePath,
		"/m/agent/tasks/folder%2Fexample":      BasePath + "tasks/folder%2Fexample",
		"/m/agent/console/tasks/codex:example": BasePath + "tasks/codex:example",
	}
	for path, target := range oldRoutes {
		t.Run(path, func(t *testing.T) {
			response := request(path)
			if response.Code != http.StatusTemporaryRedirect || response.Header().Get("Location") != target {
				t.Fatalf("unexpected legacy redirect: %d %q", response.Code, response.Header().Get("Location"))
			}
		})
	}
	manifest := request(BasePath + "app.webmanifest")
	if manifest.Code != http.StatusOK || manifest.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("unexpected manifest response: %d %s", manifest.Code, manifest.Header().Get("Content-Type"))
	}
	installer := request(BasePath + "install.sh")
	if installer.Code != http.StatusOK || !strings.HasPrefix(installer.Body.String(), "#!/usr/bin/env bash") {
		t.Fatalf("independent installer returned %d and body %q", installer.Code, installer.Body.String())
	}
	if !strings.Contains(installer.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("the installer should be fetched fresh")
	}
	if missing := request(BasePath + "assets/missing.js"); missing.Code != http.StatusNotFound {
		t.Fatalf("missing Airhelm asset returned %d", missing.Code)
	}
	if apiRes := request("/api/ping"); apiRes.Body.String() != "api ok" {
		t.Fatalf("API route was intercepted: %q", apiRes.Body.String())
	}
}

func TestOpenBundle(t *testing.T) {
	dir := t.TempDir()
	if _, err := OpenBundle(dir); err == nil {
		t.Fatal("accepted an empty override")
	}
	oldIndex := `<script type="module" src="/legacy-base/assets/index.js"></script>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(oldIndex), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBundle(dir); err == nil {
		t.Fatal("accepted an override built for the wrong base URL")
	}

	complete := t.TempDir()
	dist, err := fs.Sub(bundles, "dist")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(complete, dist); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBundle(complete); err != nil {
		t.Fatalf("valid override was rejected: %v", err)
	}
	if err := os.Remove(filepath.Join(complete, "install.sh")); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBundle(complete); err == nil {
		t.Fatal("accepted an override without the standalone installer")
	}
}

func TestGzipStaticAssets(t *testing.T) {
	mux := http.NewServeMux()
	RegisterRoutes(mux, nil)

	req := httptest.NewRequest(http.MethodGet, BasePath, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzipped index.html, got status=%d encoding=%q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("invalid gzip stream: %v", err)
	}
	plain, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil || !strings.Contains(string(plain), BasePath+"assets/") {
		t.Fatalf("unexpected unzipped index.html: err=%v len=%d", err, len(plain))
	}

	m := regexp.MustCompile(`src="(/assets/[^"]+\.js)"`).FindSubmatch(plain)
	if len(m) < 2 {
		t.Fatalf("could not find entry JS asset in %s", string(plain))
	}
	jsReq := httptest.NewRequest(http.MethodGet, string(m[1]), nil)
	jsReq.Header.Set("Accept-Encoding", "gzip")
	jsRec := httptest.NewRecorder()
	mux.ServeHTTP(jsRec, jsReq)
	if jsRec.Code != http.StatusOK || jsRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzipped JS asset, got status=%d encoding=%q", jsRec.Code, jsRec.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(jsRec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("expected immutable cache-control on hashed JS asset, got %q", jsRec.Header().Get("Cache-Control"))
	}
}

func TestEmbeddedAssetsIncludeAllDistFiles(t *testing.T) {
	mux := http.NewServeMux()
	RegisterRoutes(mux, nil)

	entries, err := os.ReadDir(filepath.Join("dist", "assets"))
	if err != nil {
		t.Fatalf("read dist/assets: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("dist/assets is empty")
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		assetPath := BasePath + "assets/" + entry.Name()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, assetPath, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("embedded asset %s returned %d (check //go:embed all:dist)", assetPath, rec.Code)
		}
	}
}
