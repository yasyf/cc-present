package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestSkillsAreHostNeutral(t *testing.T) {
	repoFS := os.DirFS(filepath.Join("..", ".."))
	forbidden := []string{
		"$CLAUDE_CODE_SESSION_ID",
		"$CLAUDE_LONG_RUNNING_LANE",
		"${CLAUDE_PLUGIN_ROOT}",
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
