package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pandanrain/airhelm/local/engines"
)

func TestRunEngineCommand(t *testing.T) {
	home := t.TempDir()

	var listOut bytes.Buffer
	if err := runEngineCommand([]string{"list"}, home, &listOut); err != nil {
		t.Fatalf("engine list failed: %v", err)
	}
	if !strings.Contains(listOut.String(), "No external engine plugins installed") {
		t.Fatalf("unexpected empty list output: %s", listOut.String())
	}

	var initOut bytes.Buffer
	if err := runEngineCommand([]string{"init", "my-ext", "--name", "My Ext"}, home, &initOut); err != nil {
		t.Fatalf("engine init failed: %v", err)
	}
	if !strings.Contains(initOut.String(), "Created external engine plugin scaffold") {
		t.Fatalf("unexpected init output: %s", initOut.String())
	}

	listOut.Reset()
	if err := runEngineCommand([]string{"list"}, home, &listOut); err != nil {
		t.Fatalf("engine list after init failed: %v", err)
	}
	if !strings.Contains(listOut.String(), "my-ext") || !strings.Contains(listOut.String(), "ready") || !strings.Contains(listOut.String(), "My Ext") {
		t.Fatalf("unexpected populated list output: %s", listOut.String())
	}

	var probeOut bytes.Buffer
	if err := runEngineCommand([]string{"probe", "my-ext"}, home, &probeOut); err != nil {
		t.Fatalf("engine probe failed: %v", err)
	}
	var probeRes map[string]any
	if err := json.Unmarshal(probeOut.Bytes(), &probeRes); err != nil {
		t.Fatalf("invalid probe JSON: %v\nout=%s", err, probeOut.String())
	}
	if probeRes["available"] != true {
		t.Fatalf("expected available=true, got %+v", probeRes)
	}

	var installOut bytes.Buffer
	if err := runEngineCommand([]string{"install", "gemini-app"}, home, &installOut); err != nil {
		t.Fatalf("engine install gemini-app failed: %v", err)
	}
	if !strings.Contains(installOut.String(), `Installed external engine plugin "gemini-app"`) {
		t.Fatalf("unexpected install output: %s", installOut.String())
	}

	// Trailing flags after positional argument must still be parsed (--force).
	installOut.Reset()
	if err := runEngineCommand([]string{"install", "gemini-app", "--force"}, home, &installOut); err != nil {
		t.Fatalf("engine install gemini-app --force failed: %v", err)
	}

	var rmOut bytes.Buffer
	if err := runEngineCommand([]string{"remove", "gemini-app"}, home, &rmOut); err != nil {
		t.Fatalf("engine remove gemini-app failed: %v", err)
	}
	if !strings.Contains(rmOut.String(), `Removed external engine plugin "gemini-app"`) {
		t.Fatalf("unexpected remove output: %s", rmOut.String())
	}

	if !needsAccessibilityPrompt(engines.ProbeResult{Available: false, Reason: "检查未通过 (退出码 10)：缺少 macOS 辅助功能权限"}) {
		t.Fatal("expected needsAccessibilityPrompt=true for exit code 10")
	}
	if needsAccessibilityPrompt(engines.ProbeResult{Available: true}) {
		t.Fatal("expected needsAccessibilityPrompt=false when available=true")
	}
}
