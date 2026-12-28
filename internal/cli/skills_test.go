package cli

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"testing"
)

var skillDescription = regexp.MustCompile(`(?m)^description: (.*)$`)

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
			m := skillDescription.FindSubmatch(data)
			if m == nil {
				t.Fatal("no description line")
			}
			if len(m[1]) > 300 {
				t.Errorf("description is %d bytes, limit 300", len(m[1]))
			}
		})
	}
}
