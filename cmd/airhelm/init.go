package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/proto"
)

func handleAgentInit(args []string) error {
	return runInitCommand(args, os.Stdin, os.Stdout)
}

func runInitCommand(args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		yes       bool
		serverURL string
		workspace string
		engine    string
		mode      string
	)
	fs.BoolVar(&yes, "yes", false, "accept detected defaults without prompting")
	fs.BoolVar(&yes, "y", false, "accept detected defaults without prompting")
	fs.StringVar(&serverURL, "server", "", "Airhelm relay server URL")
	fs.StringVar(&workspace, "workspace", "", "root directory containing git repositories")
	fs.StringVar(&engine, "engine", "", "default AI coding engine (claude/codex/antigravity/deepseek/codebuddy)")
	fs.StringVar(&mode, "mode", "", "safety approval mode (ask/auto/read-only)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	userHome, _ := os.UserHomeDir()
	_ = os.MkdirAll(paths.RootDir(), 0755)

	defaultServer := strings.TrimSpace(cfg.RemoteControl.ServerURL)
	if serverURL != "" {
		defaultServer = strings.TrimSpace(serverURL)
	}
	if defaultServer == "" {
		defaultServer = "http://127.0.0.1:8090"
	}

	defaultWorkspace := strings.TrimSpace(cfg.WorkspaceRoot)
	if workspace != "" {
		defaultWorkspace = strings.TrimSpace(workspace)
	}
	if defaultWorkspace == "" && userHome != "" {
		defaultWorkspace = filepath.Join(userHome, "workspace")
	}

	reader := bufio.NewReader(in)
	if !yes {
		fmt.Fprintln(out, "Airhelm Setup Wizard")
		fmt.Fprintln(out, "────────────────────────────────────────")
		if v := promptWithDefault(reader, out, "Relay server URL", defaultServer); v != "" {
			defaultServer = v
		}
		if v := promptWithDefault(reader, out, "Workspace root directory", defaultWorkspace); v != "" {
			defaultWorkspace = expandHomePath(v, userHome)
		}
	}

	cfg.RemoteControl.ServerURL = strings.TrimRight(defaultServer, "/")
	cfg.WorkspaceRoot = expandHomePath(defaultWorkspace, userHome)

	engines := cfg.DiscoverEngines()
	repos := cfg.DiscoverRepoSummaries(true)

	defaultEngine := pickBestEngine(cfg.DefaultEngine, engines)
	if engine != "" {
		defaultEngine = proto.NormalizeEngine(engine)
	} else if !yes {
		fmt.Fprintln(out, "\nDetected AI Engines:")
		for _, eng := range engines {
			status := "not found"
			if eng.Available {
				status = "available"
			}
			fmt.Fprintf(out, "  - %-12s (%s): %s\n", eng.Value, eng.Label, status)
		}
		if v := promptWithDefault(reader, out, "Default engine", defaultEngine); v != "" {
			defaultEngine = proto.NormalizeEngine(v)
		}
	}
	cfg.DefaultEngine = defaultEngine

	defaultMode := normalizeInitApprovalMode(cfg.ApprovalMode)
	if mode != "" {
		defaultMode = normalizeInitApprovalMode(mode)
	} else if !yes {
		if v := promptWithDefault(reader, out, "Safety approval mode (ask/auto/read-only)", defaultMode); v != "" {
			defaultMode = normalizeInitApprovalMode(v)
		}
	}
	cfg.ApprovalMode = defaultMode

	if err := config.SaveConfig(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}

	fmt.Fprintf(out, "\n✓ Saved Airhelm config: %s\n", config.GetConfigPath())
	fmt.Fprintf(out, "  Relay URL:      %s\n", cfg.RemoteControl.ServerURL)
	fmt.Fprintf(out, "  Workspace Root: %s (%d git repos discovered)\n", cfg.WorkspaceRoot, len(repos))
	fmt.Fprintf(out, "  Default Engine: %s\n", cfg.DefaultEngine)
	fmt.Fprintf(out, "  Approval Mode:  %s\n", cfg.ApprovalMode)
	fmt.Fprintln(out, "\nNext steps:")
	fmt.Fprintln(out, "  1. Start background service: airhelm up -d")
	fmt.Fprintln(out, "  2. Pair your phone/browser:  airhelm pair")
	return nil
}

func promptWithDefault(r *bufio.Reader, out io.Writer, label, fallback string) string {
	fmt.Fprintf(out, "%s [%s]: ", label, fallback)
	line, err := r.ReadString('\n')
	if err != nil && line == "" {
		return fallback
	}
	val := strings.TrimSpace(line)
	if val == "" {
		return fallback
	}
	return val
}

func expandHomePath(p, home string) string {
	p = strings.TrimSpace(p)
	if home == "" || p == "" {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, strings.TrimPrefix(p, "~/"))
	}
	return p
}

func pickBestEngine(configured string, engines []proto.EngineInfo) string {
	priority := []string{"claude", "codex", "antigravity", "deepseek", "codebuddy"}
	avail := make(map[string]bool, len(engines))
	for _, e := range engines {
		if e.Available {
			avail[strings.ToLower(e.Value)] = true
		}
	}
	for _, p := range priority {
		if avail[p] {
			return p
		}
	}
	for _, e := range engines {
		if e.Available && strings.TrimSpace(e.Value) != "" {
			return strings.ToLower(strings.TrimSpace(e.Value))
		}
	}
	if norm := proto.NormalizeEngine(configured); norm != "" {
		return norm
	}
	return "claude"
}

func normalizeInitApprovalMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto", "bypass":
		return "auto"
	case "read-only", "readonly", "plan":
		return "read-only"
	default:
		return "ask"
	}
}
