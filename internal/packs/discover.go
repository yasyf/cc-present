package packs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
)

type tier int

const (
	tierPlugin tier = iota
	tierDev
)

// packRoot is a candidate pack directory tagged with its discovery tier. Dev
// dirs are emitted unconditionally; plugin dirs only when their manifest exists.
type packRoot struct {
	dir  string
	tier tier
}

type installedPlugins struct {
	Version int                          `json:"version"`
	Plugins map[string][]installedRecord `json:"plugins"`
}

type installedRecord struct {
	Scope       string `json:"scope"`
	InstallPath string `json:"installPath"`
	LastUpdated string `json:"lastUpdated"`
}

// ClaudeConfigDir returns the Claude config directory: $CLAUDE_CONFIG_DIR when
// set, else ~/.claude.
func ClaudeConfigDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".claude"
	}
	return filepath.Join(home, ".claude")
}

// discoverRoots lists pack roots: the configured dev dirs in order, then the
// packs of each installed plugin's most recently updated install, sorted by
// plugin key.
func discoverRoots(devDirs []string, configDir string) ([]packRoot, []DroppedPack) {
	roots := make([]packRoot, 0, len(devDirs))
	for _, d := range devDirs {
		roots = append(roots, packRoot{dir: d, tier: tierDev})
	}
	plugins, dropped := pluginRoots(configDir)
	return append(roots, plugins...), dropped
}

func pluginRoots(configDir string) ([]packRoot, []DroppedPack) {
	path := filepath.Join(configDir, "plugins", "installed_plugins.json")
	//nolint:gosec // G304: reading the Claude config's installed_plugins.json is discovery's purpose.
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		slog.Warn("read installed plugins", "path", path, "err", err)
		return nil, nil
	}
	var ip installedPlugins
	if err := json.Unmarshal(data, &ip); err != nil {
		slog.Warn("parse installed plugins", "path", path, "err", err)
		return nil, []DroppedPack{{Dir: path, Reason: fmt.Sprintf("installed_plugins.json parse error: %v", err)}}
	}
	if ip.Version != 2 {
		slog.Warn("unsupported installed_plugins.json version", "path", path, "version", ip.Version)
		return nil, []DroppedPack{{Dir: path, Reason: fmt.Sprintf("installed_plugins.json version %d unsupported (want 2)", ip.Version)}}
	}
	keys := make([]string, 0, len(ip.Plugins))
	for k := range ip.Plugins {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	seen := map[string]bool{}
	var roots []packRoot
	for _, k := range keys {
		p := newestInstall(ip.Plugins[k])
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		roots = append(roots, componentRoots(filepath.Join(p, ".claude", "components"))...)
	}
	return roots, nil
}

func newestInstall(recs []installedRecord) string {
	var best installedRecord
	for _, rec := range recs {
		if rec.LastUpdated > best.LastUpdated || (rec.LastUpdated == best.LastUpdated && rec.InstallPath > best.InstallPath) {
			best = rec
		}
	}
	return best.InstallPath
}

func componentRoots(components string) []packRoot {
	var roots []packRoot
	if fileExists(filepath.Join(components, ManifestName)) {
		roots = append(roots, packRoot{dir: components, tier: tierPlugin})
	}
	entries, err := os.ReadDir(components)
	if err != nil {
		return roots
	}
	for _, e := range entries {
		sub := filepath.Join(components, e.Name())
		if e.IsDir() && fileExists(filepath.Join(sub, ManifestName)) {
			roots = append(roots, packRoot{dir: sub, tier: tierPlugin})
		}
	}
	return roots
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// WorkspacePackDirs returns pack root directories found under a workspace's
// .cursor/components and .claude/components trees (including immediate
// subdirectories with cc-present.toml), deduplicated and ordered so workspace
// packs such as monorepo/.claude/components/ (standup, arch) load automatically.
func WorkspacePackDirs(workspace string) []string {
	if workspace == "" {
		return nil
	}
	var dirs []string
	seen := map[string]bool{}
	for _, rel := range []string{
		filepath.Join(".cursor", "components"),
		filepath.Join(".claude", "components"),
	} {
		for _, r := range componentRoots(filepath.Join(workspace, rel)) {
			clean := filepath.Clean(r.dir)
			if seen[clean] {
				continue
			}
			seen[clean] = true
			dirs = append(dirs, clean)
		}
	}
	return dirs
}
