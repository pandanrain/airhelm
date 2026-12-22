package deepseekclient

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveSDKLaunchConfig_PrefersAccountWithoutAPIKey(t *testing.T) {
	dshHome := t.TempDir()
	t.Setenv("DSH_HOME", dshHome)

	credYAML := `version: 1
records:
  deepseek-account-platform/default:
    kind: grant
`
	if err := os.WriteFile(filepath.Join(dshHome, ".credentials.yaml"), []byte(credYAML), 0600); err != nil {
		t.Fatal(err)
	}

	desktopDir := filepath.Join(dshHome, "profiles", "desktop")
	if err := os.MkdirAll(desktopDir, 0755); err != nil {
		t.Fatal(err)
	}
	desktopPatch := `
- id: agent-default-model
  name: "@deepseek-ai/dsh-agent-default-model"
  config:
    provider: deepseek-account
    model: deepseek-flash
    reasoningEffort: high
- id: mcp-client-governance
  name: "@deepseek-ai/dsh-mcp-client"
  config:
    transport: stdio
    serverName: governance
    command: node
    args:
      - "/tmp/gov.mjs"
- id: dynamic-js-row
  disabled: !!js "false"
`
	if err := os.WriteFile(filepath.Join(desktopDir, "cordis.patch.yml"), []byte(desktopPatch), 0600); err != nil {
		t.Fatal(err)
	}

	got := ResolveSDKLaunchConfig(dshHome, "deepseek-v4.1-flash", "", "", false)
	if got.Provider != "deepseek-account" || got.Model != "deepseek-flash" || got.ReasoningEffort != "high" {
		t.Fatalf("ResolveSDKLaunchConfig = %+v, want account/deepseek-flash/high", got)
	}

	// Explicit API key env switches route to deepseek-official.
	gotOfficial := ResolveSDKLaunchConfig(dshHome, "deepseek-v4-pro", "low", "", true)
	if gotOfficial.Provider != "deepseek-official" || gotOfficial.Model != "deepseek-v4-pro" || gotOfficial.ReasoningEffort != "low" {
		t.Fatalf("ResolveSDKLaunchConfig official = %+v", gotOfficial)
	}

	// Explicit non-flash model without effort does not force desktop's reasoningEffort.
	gotChat := ResolveSDKLaunchConfig(dshHome, "deepseek-chat", "", "", false)
	if gotChat.Model != "deepseek-chat" || gotChat.ReasoningEffort != "" {
		t.Fatalf("ResolveSDKLaunchConfig chat = %+v", gotChat)
	}
}

func TestBuildSDKPatchFile_ForwardsDesktopMCPWithoutDuplicates(t *testing.T) {
	dshHome := t.TempDir()
	desktopDir := filepath.Join(dshHome, "profiles", "desktop")
	sdkDir := filepath.Join(dshHome, "profiles", "sdk-preset")
	if err := os.MkdirAll(desktopDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sdkDir, 0755); err != nil {
		t.Fatal(err)
	}

	desktopPatch := `
- id: mcp-client-governance
  name: "@deepseek-ai/dsh-mcp-client"
  config:
    transport: stdio
    serverName: governance
    command: node
    args: ["/tmp/gov.mjs"]
- id: mcp-client-disabled
  name: "@deepseek-ai/dsh-mcp-client"
  disabled: true
  config:
    command: node
- id: mcp-client-existing
  name: "@deepseek-ai/dsh-mcp-client"
  config:
    command: node
`
	sdkPatch := `
- insert:
    - id: mcp-client-existing
      name: "@deepseek-ai/dsh-mcp-client"
`
	if err := os.WriteFile(filepath.Join(desktopDir, "cordis.patch.yml"), []byte(desktopPatch), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdkDir, "cordis.patch.yml"), []byte(sdkPatch), 0600); err != nil {
		t.Fatal(err)
	}

	patchPath, cleanup, err := BuildSDKPatchFile(dshHome)
	if err != nil {
		t.Fatalf("BuildSDKPatchFile error: %v", err)
	}
	if patchPath == "" || cleanup == nil {
		t.Fatalf("expected non-empty patch file")
	}
	defer cleanup()

	raw, err := os.ReadFile(patchPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "mcp-client-governance") || strings.Contains(text, "mcp-client-disabled") || strings.Contains(text, "mcp-client-existing") {
		t.Fatalf("unexpected patch content:\n%s", text)
	}
}
