package airhelm_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestModuleBoundary enforces clean package layering across the standalone Airhelm module.
func TestModuleBoundary(t *testing.T) {
	cmd := exec.Command("go", "list", "-f", `{{.ImportPath}} -> {{join .Imports " "}}`, "./...")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, string(out))
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		_, importsPart, ok := strings.Cut(line, " -> ")
		if !ok {
			continue
		}
		for _, imp := range strings.Fields(importsPart) {
			if strings.HasPrefix(imp, "governance") {
				t.Fatalf("forbidden legacy governance import: %s (line: %s)", imp, line)
			}
			if strings.Contains(line, "github.com/pandanrain/airhelm/server ->") && strings.HasPrefix(imp, "github.com/pandanrain/airhelm/local/") && imp != "github.com/pandanrain/airhelm/local/safego" {
				t.Fatalf("server must not depend on local runtime package %s", imp)
			}
		}
	}
}
