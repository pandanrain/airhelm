package binutil

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pandanrain/airhelm/proto"
)

func buildTestTarGz(t *testing.T, entryName string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{
		Name: entryName,
		Mode: 0755,
		Size: int64(len(payload)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDownloadFromGitHubReleaseExtractsBinary(t *testing.T) {
	want := bytes.Repeat([]byte("A"), 2<<20)
	archive := buildTestTarGz(t, "airhelm-v1.1.1-"+runtime.GOOS+"-"+runtime.GOARCH+"/airhelm", want)
	sum := sha256.Sum256(archive)
	assetName := "airhelm-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	checksumLine := hex.EncodeToString(sum[:]) + "  " + assetName + "\n"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pandanrain/airhelm/releases/latest/download/" + assetName:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(archive)
		case "/pandanrain/airhelm/releases/latest/download/checksums.txt":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(checksumLine))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := githubReleaseBaseURL
	githubReleaseBaseURL = srv.URL
	defer func() { githubReleaseBaseURL = oldBase }()

	got, source, err := downloadFromGitHubRelease(srv.Client(), "airhelm")
	if err != nil {
		t.Fatalf("downloadFromGitHubRelease failed: %v", err)
	}
	if source != "github:pandanrain/airhelm" {
		t.Fatalf("source = %q, want github:pandanrain/airhelm", source)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("extracted binary length = %d, want %d", len(got), len(want))
	}
}

func TestDownloadFromGitHubReleaseRejectsChecksumMismatch(t *testing.T) {
	want := bytes.Repeat([]byte("B"), 2<<20)
	archive := buildTestTarGz(t, "airhelm-v1.1.1-"+runtime.GOOS+"-"+runtime.GOARCH+"/airhelm", want)
	assetName := "airhelm-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pandanrain/airhelm/releases/latest/download/" + assetName:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(archive)
		case "/pandanrain/airhelm/releases/latest/download/checksums.txt":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  " + assetName + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := githubReleaseBaseURL
	githubReleaseBaseURL = srv.URL
	defer func() { githubReleaseBaseURL = oldBase }()

	if _, _, err := downloadFromGitHubRelease(srv.Client(), "airhelm"); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
}

func TestIsLoopbackServerURL(t *testing.T) {
	for _, raw := range []string{"", "http://127.0.0.1:6790", "http://localhost:6790", "http://[::1]:6790"} {
		if !isLoopbackServerURL(raw) {
			t.Fatalf("expected %q to be treated as loopback", raw)
		}
	}
	if isLoopbackServerURL("https://relay.example.com") {
		t.Fatal("expected remote HTTPS relay not to be loopback")
	}
}

func TestFetchLatestGitHubReleaseTagAndRedirectDownload(t *testing.T) {
	want := bytes.Repeat([]byte("R"), 2<<20)
	archive := buildTestTarGz(t, "airhelm-v1.1.7-"+runtime.GOOS+"-"+runtime.GOARCH+"/airhelm", want)

	assetName := "airhelm-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	sum := sha256.Sum256(archive)
	checksumLine := hex.EncodeToString(sum[:]) + "  " + assetName + "\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pandanrain/airhelm/releases/latest":
			http.Redirect(w, r, "/pandanrain/airhelm/releases/tag/v1.1.7", http.StatusFound)
		case "/pandanrain/airhelm/releases/latest/download/" + assetName:
			http.Redirect(w, r, "/cdn/"+assetName, http.StatusFound)
		case "/pandanrain/airhelm/releases/latest/download/checksums.txt":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(checksumLine))
		case "/cdn/" + assetName:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := githubReleaseBaseURL
	oldProtoBase := proto.GitHubReleaseBaseURL
	githubReleaseBaseURL = srv.URL
	proto.GitHubReleaseBaseURL = srv.URL
	defer func() {
		githubReleaseBaseURL = oldBase
		proto.GitHubReleaseBaseURL = oldProtoBase
	}()

	tag, err := proto.FetchLatestGitHubReleaseTag(srv.Client())
	if err != nil || tag != "v1.1.7" {
		t.Fatalf("FetchLatestGitHubReleaseTag = (%q, %v), want (v1.1.7, nil)", tag, err)
	}

	got, _, err := downloadFromGitHubRelease(srv.Client(), "airhelm")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("redirected download failed: len=%d err=%v", len(got), err)
	}

	if !proto.IsReleaseVersionAtLeast("1.1.7", "v1.1.7") {
		t.Fatal("expected 1.1.7 >= v1.1.7")
	}
	if !proto.IsReleaseVersionAtLeast("1.1.8", "v1.1.7") {
		t.Fatal("expected 1.1.8 >= v1.1.7")
	}
	if proto.IsReleaseVersionAtLeast("1.1.6", "v1.1.7") {
		t.Fatal("expected 1.1.6 < v1.1.7")
	}
}

func TestResolveUpdateTargetPathPrefersRunningExecutable(t *testing.T) {
	bundleDir := filepath.Join(t.TempDir(), "Airhelm.app", "Contents", "MacOS")
	if err := os.MkdirAll(bundleDir, 0755); err != nil {
		t.Fatal(err)
	}
	bundledBin := filepath.Join(bundleDir, "airhelm")
	if err := os.WriteFile(bundledBin, []byte("bin"), 0755); err != nil {
		t.Fatal(err)
	}
	realBundledBin, err := filepath.EvalSymlinks(bundledBin)
	if err != nil {
		realBundledBin = bundledBin
	}
	fakeHome := t.TempDir()

	if got := resolveUpdateTargetPathForExec(bundledBin, "airhelm", fakeHome); got != realBundledBin {
		t.Fatalf("got %q, want in-place %q", got, realBundledBin)
	}

	otherBin := filepath.Join(bundleDir, "other-tool")
	if got := resolveUpdateTargetPathForExec(otherBin, "airhelm", fakeHome); got == otherBin {
		t.Fatalf("non-matching executable should not be replaced in place: %q", got)
	}
}
