package model

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pandanrain/airhelm/local/paths"
)

var macProtectedHomeSubdirs = []string{
	"Documents",
	"Desktop",
	"Downloads",
	"Library",
	"Pictures",
	"Movies",
	"Music",
}

// IsProtectedUserPath reports whether path points to the user's home root itself
// or a macOS TCC-protected personal directory (Downloads, Desktop, Documents, Library, etc.)
// that background daemon polling must never probe implicitly.
func IsProtectedUserPath(path string) bool {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return false
	}
	return IsProtectedUserPathForHome(home, path)
}

// IsProtectedUserPathForHome evaluates protected-path membership relative to an explicit home directory.
func IsProtectedUserPathForHome(home, rawPath string) bool {
	cleanHome := normalizePathForGuard(home)
	cleanPath := normalizePathForGuard(rawPath)
	if cleanHome == "" || cleanPath == "" {
		return false
	}
	if pathsEqualForPlatform(cleanPath, cleanHome) {
		return true
	}
	for _, sub := range macProtectedHomeSubdirs {
		dir := filepath.Join(cleanHome, sub)
		if pathsEqualForPlatform(cleanPath, dir) || hasPathPrefixForPlatform(cleanPath, dir) {
			return true
		}
	}
	return false
}

// SafeDaemonWorkDir returns ~/.governance (creating it if needed) so background daemons
// and spawned child CLI hosts never inherit $HOME as their working directory.
func SafeDaemonWorkDir() string {
	home, err := os.UserHomeDir()
	if err == nil && strings.TrimSpace(home) != "" {
		dir := paths.RootDir(home)
		if mkErr := os.MkdirAll(dir, 0755); mkErr == nil {
			return dir
		}
	}
	return os.TempDir()
}

func normalizePathForGuard(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			s = u.Path
		} else {
			s = strings.TrimPrefix(s, "file://")
		}
	}
	return filepath.Clean(s)
}

func pathsEqualForPlatform(a, b string) bool {
	if runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func hasPathPrefixForPlatform(path, dir string) bool {
	prefix := dir + string(filepath.Separator)
	if runtime.GOOS == "darwin" {
		return len(path) >= len(prefix) && strings.EqualFold(path[:len(prefix)], prefix)
	}
	return strings.HasPrefix(path, prefix)
}
