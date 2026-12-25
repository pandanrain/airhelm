package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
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

func defaultConfigPath() string {
	if envCfg := strings.TrimSpace(os.Getenv("AIRHELM_SERVER_CONFIG")); envCfg != "" {
		return envCfg
	}
	return "config.yaml"
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "invite" {
		if err := runInviteCLI(os.Args[2:], defaultConfigPath(), false, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	cfgPath := flag.String("config", defaultConfigPath(), "Path to server YAML config file")
	flag.Parse()

	explicitConfig := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			explicitConfig = true
		}
	})

	if rest := flag.Args(); len(rest) > 0 && rest[0] == "invite" {
		if err := runInviteCLI(rest[1:], *cfgPath, explicitConfig, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}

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
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.URL.Path == "/plugin-sandbox.html" {
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src blob: data:; font-src data:; connect-src 'none'; form-action 'none'; base-uri 'none'; frame-ancestors 'self'")
		} else {
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		}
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

func runInviteCLI(args []string, defaultCfgPath string, defaultExplicit bool, stdout, stderr io.Writer) error {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Fprintln(stdout, `Usage:
  airhelm-server invite [label] [-ttl 30m] [-c config.yaml] [-json]   Create a one-time enroll token
  airhelm-server invite ls      [-c config.yaml] [-json]              List active enroll tokens
  airhelm-server invite rm <id> [-c config.yaml] [-json]              Delete an enroll token

Manage one-time device enrollment tokens for enroll_mode: invite.
Changes are picked up live by a running airhelm-server without restart.`)
		return nil
	}

	action := "create"
	flagArgs := args
	if len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "ls":
			action = "ls"
			flagArgs = args[1:]
		case "rm":
			action = "rm"
			flagArgs = args[1:]
		}
	}

	fs := flag.NewFlagSet("invite", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var cfgPath string
	fs.StringVar(&cfgPath, "config", defaultCfgPath, "Path to server YAML config file")
	fs.StringVar(&cfgPath, "c", defaultCfgPath, "Shorthand for -config")
	dataDirFlag := fs.String("data-dir", "", "Override server data directory (contains agent_pairing.json)")
	jsonOut := fs.Bool("json", false, "Output result as JSON")
	ttlStr := fs.String("ttl", "30m", "Token lifetime (e.g. 10m, 1h, 24h; max 24h)")

	if err := fs.Parse(flagArgs); err != nil {
		return err
	}

	explicitConfig := defaultExplicit
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "config" || f.Name == "c" {
			explicitConfig = true
		}
	})

	dataDir := strings.TrimSpace(*dataDirFlag)
	if dataDir == "" {
		fileCfg, err := resolveFileConfig(cfgPath, explicitConfig)
		if err != nil {
			return fmt.Errorf("load config %s: %w", cfgPath, err)
		}
		dataDir = fileCfg.DataDir
	}

	ps := agentserver.NewPairingStore(dataDir)

	switch action {
	case "create":
		ttl, err := time.ParseDuration(strings.TrimSpace(*ttlStr))
		if err != nil || ttl <= 0 {
			return fmt.Errorf("invalid -ttl %q (examples: 10m, 1h, 24h)", *ttlStr)
		}
		finalLabel := strings.TrimSpace(strings.Join(fs.Args(), " "))
		rawToken, info, err := ps.CreateEnrollToken(finalLabel, ttl)
		if err != nil {
			return fmt.Errorf("create enroll token: %w", err)
		}
		if *jsonOut {
			return json.NewEncoder(stdout).Encode(map[string]any{
				"token":     rawToken,
				"id":        info.ID,
				"label":     info.Label,
				"createdAt": info.CreatedAt,
				"expiresAt": info.ExpiresAt,
			})
		}
		fmt.Fprintf(stdout, "Enroll token created (one-time use):\n")
		fmt.Fprintf(stdout, "  Token:   %s\n", rawToken)
		fmt.Fprintf(stdout, "  ID:      %s\n", info.ID)
		if info.Label != "" {
			fmt.Fprintf(stdout, "  Label:   %s\n", info.Label)
		}
		fmt.Fprintf(stdout, "  Expires: %s\n", time.Unix(info.ExpiresAt, 0).Format(time.RFC3339))
		fmt.Fprintf(stdout, "\nUse on client device:\n  airhelm up -d --server=<YOUR_SERVER_URL> --enroll-token=%s\n", rawToken)
		return nil

	case "ls":
		tokens := ps.ListEnrollTokens()
		if *jsonOut {
			return json.NewEncoder(stdout).Encode(map[string]any{
				"tokens": tokens,
			})
		}
		if len(tokens) == 0 {
			fmt.Fprintln(stdout, "No active enroll tokens.")
			return nil
		}
		fmt.Fprintf(stdout, "%-18s  %-25s  %s\n", "ID", "EXPIRES", "LABEL")
		for _, tok := range tokens {
			fmt.Fprintf(stdout, "%-18s  %-25s  %s\n",
				tok.ID,
				time.Unix(tok.ExpiresAt, 0).Format(time.RFC3339),
				tok.Label,
			)
		}
		return nil

	case "rm":
		if fs.NArg() == 0 || strings.TrimSpace(fs.Arg(0)) == "" {
			return fmt.Errorf("missing token ID (usage: airhelm-server invite rm <tok_...>)")
		}
		id := strings.TrimSpace(fs.Arg(0))
		deleted, err := ps.DeleteEnrollToken(id)
		if err != nil {
			return fmt.Errorf("delete enroll token: %w", err)
		}
		if !deleted {
			return fmt.Errorf("enroll token %q not found", id)
		}
		if *jsonOut {
			return json.NewEncoder(stdout).Encode(map[string]any{
				"deleted": true,
				"id":      id,
			})
		}
		fmt.Fprintf(stdout, "Deleted enroll token %s\n", id)
		return nil
	}
	return nil
}
