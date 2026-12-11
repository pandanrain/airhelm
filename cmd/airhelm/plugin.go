package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/plugins"
)

func handlePluginCommand(args []string) error {
	return runPluginCommand(args, "", os.Stdout)
}

func runPluginCommand(args []string, home string, out io.Writer) error {
	sub := "list"
	var rest []string
	if len(args) > 0 {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
		rest = args[1:]
	}

	switch sub {
	case "list", "ls":
		cfg, _ := config.LoadConfig()
		ws := ""
		if cfg != nil {
			ws = cfg.WorkspaceRoot
		}
		mgr := plugins.NewManager(home, ws)
		descs := mgr.DiscoverDescriptors()
		if len(descs) == 0 {
			fmt.Fprintf(out, "No source plugins installed in %s\n", paths.PluginsDir(home))
			fmt.Fprintln(out, "Run `airhelm plugin init <id>` to create one.")
			return nil
		}
		for _, d := range descs {
			uiMode := "default-ui"
			if d.HasUI {
				uiMode = "custom-ui"
			}
			icon := d.Icon
			if icon == "" {
				icon = "🔌"
			}
			fmt.Fprintf(out, "%s  %-18s  %-10s  %s\n", icon, d.ID, uiMode, d.Name)
		}
		return nil

	case "init":
		fs := flag.NewFlagSet("plugin init", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		var name string
		var noUI bool
		fs.StringVar(&name, "name", "", "display name")
		fs.BoolVar(&noUI, "no-ui", false, "skip generating ui.html")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			return fmt.Errorf("usage: airhelm plugin init <id> [--name \"Display Name\"] [--no-ui]")
		}
		dir, err := plugins.InitScaffold(home, fs.Arg(0), name, !noUI)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "✓ Created plugin scaffold at %s\n", dir)
		fmt.Fprintln(out, "  Edit plugin.yaml / run.mjs / ui.html — Airhelm discovers plugins automatically within 30s.")
		return nil

	default:
		return fmt.Errorf("unknown plugin subcommand %q (supported: list, init)", sub)
	}
}
