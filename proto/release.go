package proto

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const DefaultGitHubRepo = "pandanrain/airhelm"

var GitHubReleaseBaseURL = "https://github.com"

// ResolveGitHubRepo returns the owner/repo used for GitHub Releases lookups.
func ResolveGitHubRepo() string {
	if envRepo := strings.TrimSpace(os.Getenv("AIRHELM_GITHUB_REPO")); envRepo != "" {
		return strings.Trim(envRepo, "/")
	}
	return DefaultGitHubRepo
}

// NormalizeReleaseVersion strips whitespace and a leading "v" prefix from a release tag/version.
func NormalizeReleaseVersion(v string) string {
	trimmed := strings.TrimSpace(v)
	trimmed = strings.TrimPrefix(trimmed, "v")
	trimmed = strings.TrimPrefix(trimmed, "V")
	return trimmed
}

// IsReleaseVersionAtLeast reports whether current semantic version (e.g. "1.1.7")
// is greater than or equal to latest (e.g. "v1.1.7").
func IsReleaseVersionAtLeast(current, latest string) bool {
	curParts, curPre, okCur := parseSemverParts(current)
	latParts, latPre, okLat := parseSemverParts(latest)
	if !okCur || !okLat {
		return false
	}
	for i := 0; i < 3; i++ {
		if curParts[i] != latParts[i] {
			return curParts[i] > latParts[i]
		}
	}
	if curPre == "" && latPre != "" {
		return true
	}
	if curPre != "" && latPre == "" {
		return false
	}
	return curPre >= latPre
}

func parseSemverParts(raw string) ([3]int, string, bool) {
	var parts [3]int
	v := NormalizeReleaseVersion(raw)
	if v == "" {
		return parts, "", false
	}
	if plusIdx := strings.IndexByte(v, '+'); plusIdx >= 0 {
		v = v[:plusIdx]
	}
	pre := ""
	if dashIdx := strings.IndexByte(v, '-'); dashIdx >= 0 {
		pre = v[dashIdx+1:]
		v = v[:dashIdx]
	}
	segs := strings.Split(v, ".")
	if len(segs) < 2 || len(segs) > 3 {
		return parts, "", false
	}
	for i, s := range segs {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return parts, "", false
		}
		parts[i] = n
	}
	return parts, pre, true
}

// FetchLatestGitHubReleaseTag resolves the latest published tag (e.g. "v1.1.7")
// from GitHub Releases without downloading release artifacts.
func FetchLatestGitHubReleaseTag(client *http.Client) (string, error) {
	repo := ResolveGitHubRepo()
	latestURL := fmt.Sprintf("%s/%s/releases/latest", strings.TrimRight(GitHubReleaseBaseURL, "/"), repo)

	reqClient := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if client != nil {
		if client.Timeout > 0 {
			reqClient.Timeout = client.Timeout
		}
		if client.Transport != nil {
			reqClient.Transport = client.Transport
		}
	}

	resp, err := reqClient.Head(latestURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if loc != "" {
			if u, pErr := url.Parse(loc); pErr == nil {
				const marker = "/releases/tag/"
				if idx := strings.LastIndex(u.Path, marker); idx >= 0 {
					tag := strings.Trim(u.Path[idx+len(marker):], "/")
					if tag != "" {
						return tag, nil
					}
				}
			}
		}
	}
	return "", fmt.Errorf("无法解析 GitHub Release 最新版本 (HTTP %d)", resp.StatusCode)
}
