package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagerDiscoverListAndDetail(t *testing.T) {
	home := t.TempDir()
	pluginDir := filepath.Join(home, ".airhelm", "plugins", "demo-issues")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}

	manifest := `id: demo-issues
name: Demo Issues
description: Synthetic test source plugin
icon: issue
command: ["./run.sh"]
has_detail: true
supports_query: true
query_label: Repo
query_placeholder: owner/repo
prompt_template: "Fix {{title}}: {{body}}"
`
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	script := `#!/usr/bin/env sh
if [ "$1" = "list" ]; then
  printf '[{"id":"42","title":"Race condition in cache","summary":"Query=%s","severity":"high","tags":["bug"]}]' "$AIRHELM_PLUGIN_QUERY"
elif [ "$1" = "detail" ]; then
  printf '{"id":"%s","title":"Race condition in cache","body":"Full stack trace here","url":"https://example.com/issues/%s"}' "$2" "$2"
fi
`
	if err := os.WriteFile(filepath.Join(pluginDir, "run.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(home, "/tmp/ws")
	descs := mgr.DiscoverDescriptors()
	if len(descs) != 1 || descs[0].ID != "demo-issues" || descs[0].Name != "Demo Issues" || !descs[0].HasDetail {
		t.Fatalf("unexpected descriptors: %+v", descs)
	}

	items, err := mgr.ListItems(context.Background(), "demo-issues", "pandanrain/Airhelm", 10)
	if err != nil {
		t.Fatalf("ListItems failed: %v", err)
	}
	if len(items) != 1 || items[0].ID != "42" || items[0].Summary != "Query=pandanrain/Airhelm" || items[0].PluginID != "demo-issues" {
		t.Fatalf("unexpected items: %+v", items)
	}

	detail, err := mgr.GetDetail(context.Background(), "demo-issues", "42")
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}
	if detail.Body != "Full stack trace here" || detail.URL != "https://example.com/issues/42" {
		t.Fatalf("unexpected detail: %+v", detail)
	}

	// Reject path traversal IDs
	if _, err := mgr.ListItems(context.Background(), "../escape", "", 10); err == nil {
		t.Fatal("expected error for invalid plugin id")
	}
}

func TestManagerDeclarativeFieldsAndJSONParams(t *testing.T) {
	home := t.TempDir()
	pluginDir := filepath.Join(home, ".airhelm", "plugins", "json-query")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}

	manifest := `id: json-query
name: JSON Query Demo
command: ["./run.sh"]
fields:
  - key: repo
    label: Repository
    placeholder: owner/repo
  - key: assignee
    label: Assignee
`
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	script := `#!/usr/bin/env sh
printf '[{"id":"1","title":"Params Check","summary":"%s"}]' "$(printf '%s' "$AIRHELM_PLUGIN_PARAMS" | sed 's/"/\\"/g')"
`
	if err := os.WriteFile(filepath.Join(pluginDir, "run.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(home, "")
	descs := mgr.DiscoverDescriptors()
	if len(descs) != 1 || !strings.Contains(string(descs[0].Fields), `"assignee"`) || !json.Valid(descs[0].Fields) {
		t.Fatalf("unexpected raw fields descriptor: %s", string(descs[0].Fields))
	}

	rawParams := json.RawMessage(`{"repo":"pandanrain/Airhelm","assignee":"alice"}`)
	items, err := mgr.ListItemsWithParams(context.Background(), "json-query", "", rawParams, 10)
	if err != nil {
		t.Fatalf("ListItemsWithParams failed: %v", err)
	}
	if len(items) != 1 || items[0].Summary != string(rawParams) {
		t.Fatalf("unexpected items: %+v", items)
	}
}
