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
