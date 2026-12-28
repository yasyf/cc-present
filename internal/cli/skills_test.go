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

func TestSkillEntrySizes(t *testing.T) {
	ceilings := map[string]int{"skills/present/SKILL.md": 5176, "skills/author-pack/SKILL.md": 4532}
	plugin := os.DirFS(filepath.Join("..", "..", "plugin"))
	for _, pattern := range []string{"skills/*/SKILL.md", "agents/*.md"} {
		entries, err := fs.Glob(plugin, pattern)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 0 {
			t.Fatalf("no files matching %s", pattern)
		}
		for _, entry := range entries {
			t.Run(entry, func(t *testing.T) {
				data, err := fs.ReadFile(plugin, entry)
				if err != nil {
					t.Fatal(err)
				}
				if path.Base(entry) == "SKILL.md" {
					ceiling, ok := ceilings[entry]
					if !ok {
						t.Fatal("no entry-size ceiling")
					}
					if len(data) > ceiling {
						t.Errorf("SKILL.md is %d bytes, ceiling %d", len(data), ceiling)
					}
				}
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
				if len(meta.Description) > 300 {
					t.Errorf("description is %d bytes, limit 300", len(meta.Description))
				}
			})
		}
	}
}
