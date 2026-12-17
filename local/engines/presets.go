package engines

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/pandanrain/airhelm/local/paths"
)

//go:embed presets/gemini-app/*
var embeddedPresets embed.FS

var presetRegistry = map[string]string{
	"gemini-app": "presets/gemini-app",
}

// ListPresets returns the sorted IDs of built-in installable external engine presets.
func ListPresets() []string {
	ids := make([]string, 0, len(presetRegistry))
	for id := range presetRegistry {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// HasPreset reports whether id matches a built-in embedded engine preset.
func HasPreset(id string) bool {
	_, ok := presetRegistry[strings.ToLower(strings.TrimSpace(id))]
	return ok
}

// InstallPreset installs an embedded preset engine plugin into <AIRHELM_DIR>/engines/<id>.
func InstallPreset(id string, force bool) (string, error) {
	return InstallPresetForDir("", id, force)
}

// InstallPresetForDir installs an embedded preset engine plugin into <rootDir>/engines/<id>.
func InstallPresetForDir(rootDir, id string, force bool) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(id))
	subRoot, ok := presetRegistry[norm]
	if !ok {
		return "", fmt.Errorf("unknown engine preset %q (available: %s)", id, strings.Join(ListPresets(), ", "))
	}

	destDir := filepath.Join(paths.EnginesDirForDir(rootDir), norm)
	if _, err := os.Stat(destDir); err == nil && !force {
		return "", fmt.Errorf("engine plugin %q already exists at %s (pass --force to overwrite)", norm, destDir)
	}
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", err
	}

	entries, err := fs.ReadDir(embeddedPresets, subRoot)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := embeddedPresets.ReadFile(subRoot + "/" + entry.Name())
		if err != nil {
			return "", err
		}
		mode := os.FileMode(0644)
		if strings.HasSuffix(entry.Name(), ".py") || strings.HasSuffix(entry.Name(), ".sh") {
			mode = 0755
		}
		if err := os.WriteFile(filepath.Join(destDir, entry.Name()), data, mode); err != nil {
			return "", err
		}
	}
	return destDir, nil
}

// InstallFromDir installs an external engine plugin from a local directory containing engine.yaml.
func InstallFromDir(srcDir, idOverride string, force bool) (string, string, error) {
	return InstallFromDirForDir("", srcDir, idOverride, force)
}

// InstallFromDirForDir installs an external engine plugin into <rootDir>/engines/<id>.
func InstallFromDirForDir(rootDir, srcDir, idOverride string, force bool) (string, string, error) {
	absSrc, err := filepath.Abs(strings.TrimSpace(srcDir))
	if err != nil {
		return "", "", err
	}
	raw, err := os.ReadFile(filepath.Join(absSrc, "engine.yaml"))
	if err != nil {
		return "", "", fmt.Errorf("missing engine.yaml in %s: %w", absSrc, err)
	}
	var mf Manifest
	if err := yaml.Unmarshal(raw, &mf); err != nil {
		return "", "", fmt.Errorf("invalid engine.yaml: %w", err)
	}
	id := strings.ToLower(strings.TrimSpace(idOverride))
	if id == "" {
		id = strings.ToLower(strings.TrimSpace(mf.ID))
	}
	if id == "" {
		id = strings.ToLower(strings.TrimSpace(filepath.Base(absSrc)))
	}
	if !validEngineIDRe.MatchString(id) || IsReservedID(id) {
		return "", "", fmt.Errorf("invalid or reserved engine id %q", id)
	}

	destDir := filepath.Join(paths.EnginesDirForDir(rootDir), id)
	if _, err := os.Stat(destDir); err == nil && !force {
		return "", "", fmt.Errorf("engine plugin %q already exists at %s (pass --force to overwrite)", id, destDir)
	}
	if err := copyPluginDir(absSrc, destDir); err != nil {
		return "", "", err
	}
	return id, destDir, nil
}

// Remove deletes an installed external engine plugin from <AIRHELM_DIR>/engines/<id>.
func Remove(id string) error {
	return RemoveForDir("", id)
}

// RemoveForDir deletes an installed external engine plugin from <rootDir>/engines/<id>.
func RemoveForDir(rootDir, id string) error {
	norm := strings.ToLower(strings.TrimSpace(id))
	if !validEngineIDRe.MatchString(norm) || IsReservedID(norm) {
		return fmt.Errorf("invalid external engine id %q", id)
	}
	destDir := filepath.Join(paths.EnginesDirForDir(rootDir), norm)
	if _, err := os.Stat(destDir); os.IsNotExist(err) {
		return fmt.Errorf("external engine %q is not installed in %s", norm, paths.EnginesDirForDir(rootDir))
	}
	return os.RemoveAll(destDir)
}

func copyPluginDir(srcDir, destDir string) error {
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
