package main

import (
	"encoding/json"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	agentserver "github.com/pandanrain/airhelm/server"
	agentweb "github.com/pandanrain/airhelm/web"
)

var (
	buildVersion = "dev"
	buildCommit  = ""
	buildTime    = ""
)

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := flag.String("addr", envOrDefault("AGENT_SERVER_ADDR", "127.0.0.1:6790"), "HTTP listen address")
	dataDir := flag.String("data-dir", envOrDefault("AGENT_SERVER_DATA_DIR", "data/agent-server"), "Directory for pairing, deletion tombstones, and local assets")
	binDir := flag.String("bin-dir", envOrDefault("AGENT_SERVER_BIN_DIR", "bin"), "Directory containing airhelm binary distributions")
	webDir := flag.String("web-dir", envOrDefault("AGENT_SERVER_WEB_DIR", ""), "Optional Agent frontend build directory overriding the embedded app")
	flag.Parse()

	srv := agentserver.New(agentserver.Config{
		DataDir: *dataDir,
		BinDir:  *binDir,
	})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":   buildVersion,
			"commit":    buildCommit,
			"buildTime": buildTime,
		})
	})

	srv.RegisterRoutes(mux)

	var webFS fs.FS
	if *webDir != "" {
		var err error
		webFS, err = agentweb.OpenBundle(*webDir)
		if err != nil {
			log.Printf("[agent-server] using embedded frontend instead of %q: %v", *webDir, err)
		}
	}
	agentweb.RegisterRoutes(mux, webFS)

	handlerWithSecurity := withRecovery(withSecurityHeaders(withRequestBodyLimit(mux)))
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           handlerWithSecurity,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	log.Printf("[agent-server] listening on %s (data=%s, bin=%s)", *addr, *dataDir, *binDir)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("[agent-server] server failed: %v", err)
	}
}

func withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[agent-server PANIC] %s %s: %v", r.Method, r.URL.Path, rec)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 500, "message": "服务内部异常"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https://*.myqcloud.com; font-src 'self' data:; connect-src 'self' https://*.myqcloud.com; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func withRequestBodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Body != nil && r.Body != http.NoBody {
			r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		}
		next.ServeHTTP(w, r)
	})
}
