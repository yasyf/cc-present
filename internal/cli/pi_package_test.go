package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestPiPackageManifest(t *testing.T) {
	repoFS := os.DirFS(filepath.Join("..", ".."))
	raw, err := fs.ReadFile(repoFS, "package.json")
	if err != nil {
		t.Fatalf("read package.json: %v", err)
	}
	var pkg struct {
		Pi struct {
			Skills     []string `json:"skills"`
			Extensions []string `json:"extensions"`
		} `json:"pi"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatalf("decode package.json: %v", err)
	}
	if len(pkg.Pi.Skills) == 0 {
		t.Fatal("package.json pi.skills is empty")
	}
	if len(pkg.Pi.Extensions) != 0 {
		t.Fatalf("package.json pi.extensions = %v, want none", pkg.Pi.Extensions)
	}
	found := 0
	for _, dir := range pkg.Pi.Skills {
		clean := path.Clean(dir)
		err := fs.WalkDir(repoFS, clean, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || d.Name() != "SKILL.md" {
				return nil
			}
			data, err := fs.ReadFile(repoFS, p)
			if err != nil {
				return err
			}
			text := string(data)
			if !strings.HasPrefix(text, "---\n") || !strings.Contains(text, "\nname:") || !strings.Contains(text, "\ndescription:") {
				t.Errorf("%s missing YAML frontmatter with name and description", p)
			}
			found++
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", clean, err)
		}
	}
	if found < 2 {
		t.Fatalf("discovered %d SKILL.md files under pi.skills, want at least 2", found)
	}
}

func TestSkillsAreHostNeutral(t *testing.T) {
	repoFS := os.DirFS(filepath.Join("..", ".."))
	forbidden := []string{
		"$CLAUDE_CODE_SESSION_ID",
		"$CLAUDE_LONG_RUNNING_LANE",
		"${CLAUDE_PLUGIN_ROOT}",
		"--owner-reask",
		"Bash tool",
		"TaskStop",
		"SendMessage",
		"AskUserQuestion",
		"subagent_type",
		"run_in_background",
	}
	monitorRe := regexp.MustCompile(`\bMonitor\b`)
	checked := 0
	err := fs.WalkDir(repoFS, "plugin/skills", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		data, err := fs.ReadFile(repoFS, p)
		if err != nil {
			return err
		}
		text := string(data)
		for _, tok := range forbidden {
			if strings.Contains(text, tok) {
				t.Errorf("%s contains forbidden token %q", p, tok)
			}
		}
		if monitorRe.MatchString(text) {
			t.Errorf("%s contains Claude-only tool name Monitor", p)
		}
		checked++
		return nil
	})
	if err != nil {
		t.Fatalf("walk plugin/skills: %v", err)
	}
	if checked == 0 {
		t.Fatal("checked 0 markdown files under plugin/skills")
	}
}

func TestCLIFlagsAreHostNeutral(t *testing.T) {
	owned := map[string]bool{
		"start":        true,
		"show":         true,
		"push":         true,
		"update-block": true,
		"remove-block": true,
		"move-block":   true,
		"reply":        true,
		"verdict":      true,
		"ask":          true,
		"send":         true,
		"slack-sync":   true,
		"round":        true,
		"revising":     true,
		"outcomes":     true,
		"block":        true,
		"close":        true,
		"mcp":          true,
		"steer":        true,
	}
	root := NewRootCmd()
	var walk func(c *cobra.Command, checkSession bool)
	walk = func(c *cobra.Command, checkSession bool) {
		if c.Flags().Lookup("owner-reask") != nil {
			t.Errorf("command %q still registers --owner-reask", c.CommandPath())
		}
		if checkSession {
			if f := c.Flags().Lookup("session"); f != nil {
				if strings.Contains(f.Usage, "Claude") || strings.Contains(f.Usage, "CLAUDE_CODE_SESSION_ID") {
					t.Errorf("command %q --session usage %q is not host-neutral", c.CommandPath(), f.Usage)
				}
			}
			if f := c.Flags().Lookup("lane"); f != nil {
				if strings.Contains(f.Usage, "CLAUDE_LONG_RUNNING_LANE") {
					t.Errorf("command %q --lane usage %q references CLAUDE_LONG_RUNNING_LANE", c.CommandPath(), f.Usage)
				}
			}
		}
		for _, sub := range c.Commands() {
			walk(sub, checkSession || owned[sub.Name()])
		}
	}
	walk(root, false)
}
