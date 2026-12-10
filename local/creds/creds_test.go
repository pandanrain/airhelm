package creds

import (
	"os"
	"testing"
)

func TestWriteReadAllAndPermissions(t *testing.T) {
	home := t.TempDir()

	if err := WriteProvider(home, ProviderRelay, map[string]any{
		"serverUrl":     "https://relay.example.com",
		"token":         "relay-tok-1",
		"prodDataToken": "prod-tok-1",
		"user":          "alice",
	}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProvider(home, "tracker", map[string]any{
		"url":     "https://tracker.example.com",
		"account": "alice_tr",
		"sid":     "sid-123",
	}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProvider(home, "chatops", map[string]any{
		"appId":             "cli_abc",
		"appSecret":         "sec_xyz",
		"tenantAccessToken": "tok-1",
	}); err != nil {
		t.Fatal(err)
	}

	if got := LoadRelayToken(home); got != "relay-tok-1" {
		t.Fatalf("LoadRelayToken = %q, want relay-tok-1", got)
	}
	if got := LoadServerURL(home); got != "https://relay.example.com" {
		t.Fatalf("LoadServerURL = %q, want https://relay.example.com", got)
	}

	tr, err := ReadProvider(home, "tracker")
	if err != nil || tr["account"] != "alice_tr" {
		t.Fatalf("ReadProvider tracker failed: %v, %+v", err, tr)
	}
	ch, err := ReadProvider(home, "chatops")
	if err != nil || ch["appId"] != "cli_abc" {
		t.Fatalf("ReadProvider chatops failed: %v, %+v", err, ch)
	}

	all := LoadAll(home)
	if all.Relay["user"] != "alice" || all.Providers["tracker"]["account"] != "alice_tr" || all.Providers["chatops"]["appId"] != "cli_abc" {
		t.Fatalf("LoadAll mismatch: %+v", all)
	}

	// 校验文件权限隔离 (creds 目录 0700, 凭据文件 0600)
	dirInfo, err := os.Stat(Dir(home))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("creds dir mode = %o, want 0700", dirInfo.Mode().Perm())
	}
	fileInfo, err := os.Stat(ProviderPath(home, ProviderRelay))
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm() != 0600 {
		t.Fatalf("provider file mode = %o, want 0600", fileInfo.Mode().Perm())
	}
}

func TestWriteAndDeleteProviderIsolated(t *testing.T) {
	home := t.TempDir()
	if err := WriteProvider(home, ProviderRelay, map[string]any{"token": "t1"}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProvider(home, "tracker", map[string]any{"account": "u1"}); err != nil {
		t.Fatal(err)
	}

	if err := DeleteProvider(home, ProviderRelay); err != nil {
		t.Fatal(err)
	}
	if got := LoadRelayToken(home); got != "" {
		t.Fatalf("expected empty token after delete, got %q", got)
	}
	if tr, err := ReadProvider(home, "tracker"); err != nil || tr["account"] != "u1" {
		t.Fatalf("deleting relay should not affect tracker: %v, %+v", err, tr)
	}
}
