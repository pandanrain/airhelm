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
	if err := WriteProvider(home, ProviderZentao, map[string]any{
		"zentaoUrl": "https://zbox.example.com",
		"account":   "alice_zt",
		"zentaosid": "sid-123",
	}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProvider(home, ProviderFeishu, map[string]any{
		"appId":             "cli_abc",
		"appSecret":         "sec_xyz",
		"tenantAccessToken": "fs-tok-1",
	}); err != nil {
		t.Fatal(err)
	}

	if got := LoadRelayToken(home); got != "relay-tok-1" {
		t.Fatalf("LoadRelayToken = %q, want relay-tok-1", got)
	}
	if got := LoadServerURL(home); got != "https://relay.example.com" {
		t.Fatalf("LoadServerURL = %q, want https://relay.example.com", got)
	}

	zt, err := ReadProvider(home, ProviderZentao)
	if err != nil || zt["account"] != "alice_zt" {
		t.Fatalf("ReadProvider zentao failed: %v, %+v", err, zt)
	}
	fs, err := ReadProvider(home, ProviderFeishu)
	if err != nil || fs["appId"] != "cli_abc" {
		t.Fatalf("ReadProvider feishu failed: %v, %+v", err, fs)
	}

	all := LoadAll(home)
	if all.Relay["user"] != "alice" || all.Zentao["account"] != "alice_zt" || all.Feishu["appId"] != "cli_abc" {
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
	if err := WriteProvider(home, ProviderZentao, map[string]any{"account": "u1"}); err != nil {
		t.Fatal(err)
	}

	if err := DeleteProvider(home, ProviderRelay); err != nil {
		t.Fatal(err)
	}
	if got := LoadRelayToken(home); got != "" {
		t.Fatalf("expected empty token after delete, got %q", got)
	}
	if zt, err := ReadProvider(home, ProviderZentao); err != nil || zt["account"] != "u1" {
		t.Fatalf("deleting relay should not affect zentao: %v, %+v", err, zt)
	}
}
