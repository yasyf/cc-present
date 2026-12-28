package cli

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const maxSourceLines = 21007

func TestSourceLineBudget(t *testing.T) {
	repoFS := os.DirFS(filepath.Join("..", ".."))
	total := 0
	for _, root := range []string{"cmd", "internal"} {
		err := fs.WalkDir(repoFS, root, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			data, err := fs.ReadFile(repoFS, p)
			if err != nil {
				return err
			}
			n := bytes.Count(data, []byte{'\n'})
			if len(data) > 0 && data[len(data)-1] != '\n' {
				n++
			}
			total += n
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	if total == 0 {
		t.Fatal("counted 0 Go source lines")
	}
	if total > maxSourceLines {
		t.Fatalf("Go source lines = %d, exceeds cap %d (raise only with PR-body line \"LOC cap +N: <eval result>\")", total, maxSourceLines)
	}
}
