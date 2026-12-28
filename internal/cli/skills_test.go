package cli

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func frontMatterDescription(t *testing.T, data []byte) string {
	t.Helper()
	front, ok := bytes.CutPrefix(data, []byte("---\n"))
	if !ok {
		t.Fatal("no front matter")
	}
	front, _, ok = bytes.Cut(front, []byte("\n---\n"))
	if !ok {
		t.Fatal("unterminated front matter")
	}
	var meta struct {
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal(front, &meta); err != nil {
		t.Fatalf("front matter: %v", err)
	}
	if meta.Description == "" {
		t.Fatal("no description")
	}
	return meta.Description
}

func TestSkillEntrySizes(t *testing.T) {
	ceilings := map[string]int{"present": 5176, "author-pack": 4532}
	skills := os.DirFS(filepath.Join("..", "..", "plugin", "skills"))
	entries, err := fs.Glob(skills, "*/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		skill := path.Dir(entry)
		t.Run(skill, func(t *testing.T) {
			data, err := fs.ReadFile(skills, entry)
			if err != nil {
				t.Fatal(err)
			}
			ceiling, ok := ceilings[skill]
			if !ok {
				t.Fatal("no entry-size ceiling")
			}
			if len(data) > ceiling {
				t.Errorf("SKILL.md is %d bytes, ceiling %d", len(data), ceiling)
			}
			if desc := frontMatterDescription(t, data); len(desc) > 300 {
				t.Errorf("description is %d bytes, limit 300", len(desc))
			}
		})
	}
}

func TestAgentListingDescriptions(t *testing.T) {
	agents := os.DirFS(filepath.Join("..", "..", "plugin", "agents"))
	entries, err := fs.Glob(agents, "*.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no agent files found")
	}
	for _, entry := range entries {
		t.Run(entry, func(t *testing.T) {
			data, err := fs.ReadFile(agents, entry)
			if err != nil {
				t.Fatal(err)
			}
			if desc := frontMatterDescription(t, data); len(desc) > 300 {
				t.Errorf("description is %d bytes, limit 300", len(desc))
			}
		})
	}
}
