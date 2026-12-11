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

func TestManagerLocalUIAndListMeta(t *testing.T) {
	home := t.TempDir()
	pluginDir := filepath.Join(home, ".airhelm", "plugins", "custom-ui")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}

	manifest := `id: custom-ui
name: Custom UI Demo
command: ["./run.sh"]
ui: ui.html
`
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "ui.html"), []byte("<!doctype html><html><body>hello</body></html>"), 0644); err != nil {
		t.Fatal(err)
	}
	script := `#!/usr/bin/env sh
printf '{"items":[{"id":"1","title":"Item 1"}],"chatName":"BUG Group","hasMore":true}'
`
	if err := os.WriteFile(filepath.Join(pluginDir, "run.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(home, "")
	descs := mgr.DiscoverDescriptors()
	if len(descs) != 1 || !descs[0].HasUI {
		t.Fatalf("expected HasUI=true, got %+v", descs)
	}

	html, hash, err := mgr.GetUI("custom-ui")
	if err != nil || !strings.Contains(html, "hello") || hash == "" {
		t.Fatalf("GetUI failed: err=%v hash=%q html=%q", err, hash, html)
	}

	items, meta, err := mgr.ListWithMeta(context.Background(), "custom-ui", "", nil, 10)
	if err != nil || len(items) != 1 || !strings.Contains(string(meta), `"chatName":"BUG Group"`) {
		t.Fatalf("ListWithMeta failed: err=%v items=%+v meta=%s", err, items, string(meta))
	}

	// Reject path traversal ui declaration
	escapeDir := filepath.Join(home, ".airhelm", "plugins", "escape-ui")
	if err := os.MkdirAll(escapeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".airhelm", "secret.html"), []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(escapeDir, "plugin.yaml"), []byte("id: escape-ui\nname: Escape\ncommand: [\"./run.sh\"]\nui: ../../secret.html\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mgr.GetUI("escape-ui"); err == nil {
		t.Fatal("expected error when ui path escapes plugin directory")
	}
}
