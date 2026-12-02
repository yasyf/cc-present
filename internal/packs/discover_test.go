package packs

import (
	"path/filepath"
	"testing"
)

func TestDiscoverDisableList(t *testing.T) {
	devDir := writeTree(t, packFiles("foo"))
	roots, dropped := discoverRoots([]string{devDir}, t.TempDir())
	reg := buildRegistry(roots, dropped, []string{"foo"}, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 0 {
		t.Fatalf("packs = %v, want none", names)
	}
	if !hasDropReason(reg, devDir, "disabled") {
		t.Fatalf("dropped = %+v, want foo disabled", reg.Dropped)
	}
}

func TestDiscoverDevShadowsInstalled(t *testing.T) {
	devDir := writeTree(t, packFiles("foo"))
	install := mkPluginInstall(t, "foo")
	configDir := t.TempDir()
	writeInstalledPlugins(t, configDir, map[string][]string{"foo@mkt": {install}})

	roots, dropped := discoverRoots([]string{devDir}, configDir)
	reg := buildRegistry(roots, dropped, nil, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 1 || names[0] != "foo" {
		t.Fatalf("packs = %v, want [foo]", names)
	}
	if reg.Packs()[0].Dir != devDir {
		t.Fatalf("winner dir = %q, want dev dir %q", reg.Packs()[0].Dir, devDir)
	}
	components := filepath.Join(install, ".claude", "components")
	if !hasDropReason(reg, components, "shadowed by dev dir") {
		t.Fatalf("dropped = %+v, want plugin shadowed", reg.Dropped)
	}
}

func TestDiscoverSameTierDupes(t *testing.T) {
	dev1 := writeTree(t, packFiles("dup"))
	dev2 := writeTree(t, packFiles("dup"))
	roots, dropped := discoverRoots([]string{dev1, dev2}, t.TempDir())
	reg := buildRegistry(roots, dropped, nil, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 0 {
		t.Fatalf("packs = %v, want none", names)
	}
	if !hasDropReason(reg, dev1, "duplicate") || !hasDropReason(reg, dev2, "duplicate") {
		t.Fatalf("dropped = %+v, want both dup dropped", reg.Dropped)
	}
}

func TestDiscoverRottedAmongTwo(t *testing.T) {
	good := writeTree(t, packFiles("good"))
	badFiles := packFiles("bad")
	delete(badFiles, "schema/callout.json")
	bad := writeTree(t, badFiles)

	roots, dropped := discoverRoots([]string{good, bad}, t.TempDir())
	reg := buildRegistry(roots, dropped, nil, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 1 || names[0] != "good" {
		t.Fatalf("packs = %v, want [good]", names)
	}
	if len(reg.Dropped) != 1 || reg.Dropped[0].Dir != bad {
		t.Fatalf("dropped = %+v, want [%s]", reg.Dropped, bad)
	}
}

func TestDiscoverPluginPack(t *testing.T) {
	install := mkPluginInstall(t, "plug")
	configDir := t.TempDir()
	writeInstalledPlugins(t, configDir, map[string][]string{"plug@mkt": {install}})

	roots, dropped := discoverRoots(nil, configDir)
	reg := buildRegistry(roots, dropped, nil, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 1 || names[0] != "plug" {
		t.Fatalf("packs = %v, want [plug]", names)
	}
}

func TestDiscoverPluginWithoutComponentsSkipped(t *testing.T) {
	install := t.TempDir() // no .claude/components
	configDir := t.TempDir()
	writeInstalledPlugins(t, configDir, map[string][]string{"empty@mkt": {install}})

	roots, _ := discoverRoots(nil, configDir)
	if len(roots) != 0 {
		t.Fatalf("roots = %v, want none (silently skipped)", roots)
	}
}

func TestDiscoverNoPluginsFile(t *testing.T) {
	roots, dropped := discoverRoots(nil, t.TempDir())
	if len(roots) != 0 || len(dropped) != 0 {
		t.Fatalf("roots = %v, dropped = %v, want both empty", roots, dropped)
	}
}

func TestDiscoverMalformedPluginsFile(t *testing.T) {
	configDir := t.TempDir()
	writeTreeInto(t, configDir, map[string]string{
		filepath.Join("plugins", "installed_plugins.json"): "{not valid json",
	})
	path := filepath.Join(configDir, "plugins", "installed_plugins.json")

	roots, dropped := discoverRoots(nil, configDir)
	reg := buildRegistry(roots, dropped, nil, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 0 {
		t.Fatalf("packs = %v, want none", names)
	}
	if !hasDropReason(reg, path, "parse error") {
		t.Fatalf("dropped = %+v, want parse error naming %s", reg.Dropped, path)
	}
}

func TestDiscoverUnsupportedPluginsVersion(t *testing.T) {
	configDir := t.TempDir()
	writeTreeInto(t, configDir, map[string]string{
		filepath.Join("plugins", "installed_plugins.json"): `{"version":3,"plugins":{}}`,
	})
	path := filepath.Join(configDir, "plugins", "installed_plugins.json")

	roots, dropped := discoverRoots(nil, configDir)
	reg := buildRegistry(roots, dropped, nil, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 0 {
		t.Fatalf("packs = %v, want none", names)
	}
	if !hasDropReason(reg, path, "version 3 unsupported") {
		t.Fatalf("dropped = %+v, want version 3 unsupported naming %s", reg.Dropped, path)
	}
}

func TestDiscoverDedupeByInstallPath(t *testing.T) {
	install := mkPluginInstall(t, "shared")
	configDir := t.TempDir()
	writeInstalledPlugins(t, configDir, map[string][]string{
		"a@mkt": {install},
		"b@mkt": {install},
	})
	roots, _ := discoverRoots(nil, configDir)
	if len(roots) != 1 {
		t.Fatalf("roots = %d, want 1 (deduped by installPath)", len(roots))
	}
}

func TestDiscoverPluginSubdirPacks(t *testing.T) {
	install := mkPluginInstall(t, "root")
	writeTreeInto(t, filepath.Join(install, ".claude", "components", "extra"), packFiles("extra"))
	writeTreeInto(t, filepath.Join(install, ".claude", "components", "not-a-pack"), map[string]string{"x.txt": "x"})
	configDir := t.TempDir()
	writeInstalledPlugins(t, configDir, map[string][]string{"plug@mkt": {install}})

	roots, dropped := discoverRoots(nil, configDir)
	reg := buildRegistry(roots, dropped, nil, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 2 || names[0] != "extra" || names[1] != "root" {
		t.Fatalf("packs = %v, want [extra root]", names)
	}
}

func TestDiscoverPluginSubdirWithoutRootPack(t *testing.T) {
	install := t.TempDir()
	writeTreeInto(t, filepath.Join(install, ".claude", "components", "only"), packFiles("only"))
	configDir := t.TempDir()
	writeInstalledPlugins(t, configDir, map[string][]string{"plug@mkt": {install}})

	roots, _ := discoverRoots(nil, configDir)
	want := filepath.Join(install, ".claude", "components", "only")
	if len(roots) != 1 || roots[0].dir != want {
		t.Fatalf("roots = %+v, want [%s]", roots, want)
	}
}

func TestDiscoverNewestInstallWins(t *testing.T) {
	older := mkPluginInstall(t, "same")
	newer := mkPluginInstall(t, "same")
	configDir := t.TempDir()
	writeTreeInto(t, configDir, map[string]string{
		filepath.Join("plugins", "installed_plugins.json"): `{"version": 2, "plugins": {"same@mkt": [
			{"scope": "user", "installPath": "` + older + `", "lastUpdated": "2026-10-01T22:51:13.280Z"},
			{"scope": "project", "installPath": "` + newer + `", "lastUpdated": "2026-10-03T06:45:20.118Z"}
		]}}`,
	})

	roots, dropped := discoverRoots(nil, configDir)
	reg := buildRegistry(roots, dropped, nil, syncBuilds{ctx: t.Context()})
	if names := packNames(reg); len(names) != 1 || names[0] != "same" {
		t.Fatalf("packs = %v, want [same]; dropped = %+v", names, reg.Dropped)
	}
	if want := filepath.Join(newer, ".claude", "components"); reg.Packs()[0].Dir != want {
		t.Fatalf("winner dir = %q, want newest install %q", reg.Packs()[0].Dir, want)
	}
}

func TestWorkspacePackDirs(t *testing.T) {
	ws := t.TempDir()
	writeTreeInto(t, filepath.Join(ws, ".claude", "components", "standup"), packFiles("standup"))
	writeTreeInto(t, filepath.Join(ws, ".claude", "components", "arch"), packFiles("arch"))
	writeTreeInto(t, filepath.Join(ws, ".cursor", "components", "custom"), packFiles("custom"))

	got := WorkspacePackDirs(ws)
	want := []string{
		filepath.Join(ws, ".cursor", "components", "custom"),
		filepath.Join(ws, ".claude", "components", "arch"),
		filepath.Join(ws, ".claude", "components", "standup"),
	}
	if len(got) != len(want) {
		t.Fatalf("WorkspacePackDirs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("WorkspacePackDirs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
