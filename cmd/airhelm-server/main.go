package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	agentserver "github.com/pandanrain/airhelm/server"
	agentweb "github.com/pandanrain/airhelm/web"
)

var (
	buildVersion = "dev"
	buildCommit  = ""
	buildTime    = ""
)

func resolveFileConfig(path string, explicit bool) (agentserver.FileConfig, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		cleanPath = "config.yaml"
	}
	if !explicit {
		if _, err := os.Stat(cleanPath); errors.Is(err, os.ErrNotExist) {
			log.Printf("[agent-server] config %s not found, using defaults", cleanPath)
			return agentserver.DefaultFileConfig(), nil
		}
	}
	cfg, err := agentserver.LoadFileConfig(cleanPath)
	if err != nil {
		return agentserver.FileConfig{}, err
	}
	log.Printf("[agent-server] loaded config from %s (addr=%s, enroll_mode=%q, admin_devices=%d, admin_sessions=%d)",
		cleanPath, cfg.Addr, cfg.EnrollMode, len(cfg.AdminDevices), len(cfg.AdminSessions))
	return cfg, nil
}

func main() {
	cfgPath := flag.String("config", "config.yaml", "Path to server YAML config file")
	flag.Parse()

	explicitConfig := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			explicitConfig = true
		}
	})

	fileCfg, err := resolveFileConfig(*cfgPath, explicitConfig)
	if err != nil {
		log.Fatalf("[agent-server] failed to load config %s: %v", *cfgPath, err)
	}

	srv := agentserver.New(fileCfg.ToServerConfig())
	defer func() { _ = srv.Close() }()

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
	if fileCfg.WebDir != "" {
		var err error
		webFS, err = agentweb.OpenBundle(fileCfg.WebDir)
		if err != nil {
			log.Printf("[agent-server] using embedded frontend instead of %q: %v", fileCfg.WebDir, err)
		}
	}
	agentweb.RegisterRoutes(mux, webFS)

	handlerWithSecurity := withRecovery(withSecurityHeaders(withRequestBodyLimit(mux)))
	httpServer := &http.Server{
		Addr:              fileCfg.Addr,
		Handler:           handlerWithSecurity,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("[agent-server] received signal %v, shutting down gracefully...", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(ctx); err != nil {
			log.Printf("[agent-server] graceful shutdown error: %v", err)
		}
	}()

	log.Printf("[agent-server] listening on %s (data=%s, bin=%s)", fileCfg.Addr, fileCfg.DataDir, fileCfg.BinDir)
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
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 500, "message": "internal server error"})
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
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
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
