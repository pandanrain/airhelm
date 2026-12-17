package creds

import (
	"os"
	"testing"
)

func TestWriteReadAllAndPermissions(t *testing.T) {
	dir := t.TempDir()

	if err := WriteProviderForDir(dir, ProviderRelay, map[string]any{
		"serverUrl": "https://relay.example.com",
		"token":     "relay-tok-1",
		"user":      "alice",
	}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProviderForDir(dir, "tracker", map[string]any{
		"url":     "https://tracker.example.com",
		"account": "alice_tr",
		"sid":     "sid-123",
	}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProviderForDir(dir, "notifier", map[string]any{
		"appId":       "cli_abc",
		"appSecret":   "sec_xyz",
		"accessToken": "tok-1",
	}); err != nil {
		t.Fatal(err)
	}

	if got := LoadRelayTokenForDir(dir); got != "relay-tok-1" {
		t.Fatalf("LoadRelayTokenForDir = %q, want relay-tok-1", got)
	}
	if got := LoadServerURLForDir(dir); got != "https://relay.example.com" {
		t.Fatalf("LoadServerURLForDir = %q, want https://relay.example.com", got)
	}

	tr, err := ReadProviderForDir(dir, "tracker")
	if err != nil || tr["account"] != "alice_tr" {
		t.Fatalf("ReadProviderForDir tracker failed: %v, %+v", err, tr)
	}
	nf, err := ReadProviderForDir(dir, "notifier")
	if err != nil || nf["appId"] != "cli_abc" {
		t.Fatalf("ReadProviderForDir notifier failed: %v, %+v", err, nf)
	}

	all := LoadAllForDir(dir)
	if all.Relay["user"] != "alice" || all.Providers["tracker"]["account"] != "alice_tr" || all.Providers["notifier"]["appId"] != "cli_abc" {
		t.Fatalf("LoadAllForDir mismatch: %+v", all)
	}

	// 校验文件权限隔离 (creds 目录 0700, 凭据文件 0600)
	dirInfo, err := os.Stat(DirForDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("creds dir mode = %o, want 0700", dirInfo.Mode().Perm())
	}
	fileInfo, err := os.Stat(ProviderPathForDir(dir, ProviderRelay))
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm() != 0600 {
		t.Fatalf("provider file mode = %o, want 0600", fileInfo.Mode().Perm())
	}
}

func TestWriteAndDeleteProviderIsolated(t *testing.T) {
	dir := t.TempDir()
	if err := WriteProviderForDir(dir, ProviderRelay, map[string]any{"token": "t1"}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProviderForDir(dir, "tracker", map[string]any{"account": "u1"}); err != nil {
		t.Fatal(err)
	}

	if err := DeleteProviderForDir(dir, ProviderRelay); err != nil {
		t.Fatal(err)
	}
	if got := LoadRelayTokenForDir(dir); got != "" {
		t.Fatalf("expected empty token after delete, got %q", got)
	}
	if tr, err := ReadProviderForDir(dir, "tracker"); err != nil || tr["account"] != "u1" {
		t.Fatalf("deleting relay should not affect tracker: %v, %+v", err, tr)
	}
}

func TestEnsureDeviceCredsRespectsAirhelmDir(t *testing.T) {
	defaultDir := t.TempDir()
	isolatedDir := t.TempDir()

	if err := SaveDeviceCredsForDir(defaultDir, &DeviceCreds{
		ServerURL:    "http://127.0.0.1:6790",
		DeviceID:     "home-dev",
		DeviceSecret: "sec-home",
	}); err != nil {
		t.Fatal(err)
	}

	t.Setenv("AIRHELM_DIR", isolatedDir)
	dc, err := EnsureDeviceCreds("https://relay.example.com", "host-pub")
	if err != nil {
		t.Fatalf("EnsureDeviceCreds failed: %v", err)
	}
	if dc.DeviceID == "home-dev" {
		t.Fatalf("EnsureDeviceCreds leaked default deviceId %q into AIRHELM_DIR", dc.DeviceID)
	}
	if dc.ServerURL != "https://relay.example.com" {
		t.Fatalf("ServerURL = %q, want https://relay.example.com", dc.ServerURL)
	}
	loaded, err := LoadDeviceCreds()
	if err != nil {
		t.Fatalf("LoadDeviceCreds in AIRHELM_DIR failed: %v", err)
	}
	if loaded.DeviceID != dc.DeviceID {
		t.Fatalf("saved DeviceID = %q, want %q", loaded.DeviceID, dc.DeviceID)
	}
}
