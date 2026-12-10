package binutil

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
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

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expectedPath := "/pandanrain/Airhelm/releases/latest/download/airhelm-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
		if r.URL.Path != expectedPath {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	oldBase := githubReleaseBaseURL
	githubReleaseBaseURL = srv.URL
	defer func() { githubReleaseBaseURL = oldBase }()

	got, source, err := downloadFromGitHubRelease(srv.Client(), "airhelm")
	if err != nil {
		t.Fatalf("downloadFromGitHubRelease failed: %v", err)
	}
	if source != "github:pandanrain/Airhelm" {
		t.Fatalf("source = %q, want github:pandanrain/Airhelm", source)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("extracted binary length = %d, want %d", len(got), len(want))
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
