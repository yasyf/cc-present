package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yasyf/cc-present/internal/assets"
	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/docprep"
)

const mainGo = "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"

func gitRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string {
		//nolint:gosec // G204: test git setup over a t.TempDir() repo.
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "init")
	return dir, git("rev-parse", "--short", "HEAD")
}

func writeImage(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pic.png")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func imageBlock(t *testing.T, src string) doc.Block {
	t.Helper()
	raw := fmt.Sprintf(`{"id":"img1","type":"image","src":%q,"alt":"a"}`, src)
	b, err := doc.DecodeBlock(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("decode image block: %v", err)
	}
	return b
}

func TestInlineImagesRewritesLocal(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{3}, 8)...)
	path := writeImage(t, png)
	blk := imageBlock(t, path)
	if err := docprep.InlineImages([]doc.Block{blk}, docprep.LocalUploader); err != nil {
		t.Fatalf("inline: %v", err)
	}
	want := "asset:" + assets.SHA(png)
	if got := blk.(*doc.Image).Src; got != want {
		t.Fatalf("src = %q, want %q", got, want)
	}
}

func TestInlineImagesLeavesResolvedSrc(t *testing.T) {
	for _, src := range []string{
		"https://example.com/x.png",
		"asset:" + strings.Repeat("a", 64),
		"data:image/png;base64,AAAA",
	} {
		blk := imageBlock(t, src)
		if err := docprep.InlineImages([]doc.Block{blk}, func(string, doc.AssetKind) (string, error) {
			t.Fatal("uploader called for a resolved src")
			return "", nil
		}); err != nil {
			t.Fatalf("inline %q: %v", src, err)
		}
		if got := blk.(*doc.Image).Src; got != src {
			t.Fatalf("src = %q, want unchanged %q", got, src)
		}
	}
}

func TestInlineImagesRecursesIntoCards(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nxyz")
	path := writeImage(t, png)
	raw := fmt.Sprintf(`{"id":"c1","type":"card","children":[{"id":"img1","type":"image","src":%q,"alt":"a"}]}`, path)
	blk, err := doc.DecodeBlock(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("decode card: %v", err)
	}
	if err := docprep.InlineImages([]doc.Block{blk}, docprep.LocalUploader); err != nil {
		t.Fatalf("inline: %v", err)
	}
	child := blk.(*doc.Card).Children[0].(*doc.Image)
	if child.Src != "asset:"+assets.SHA(png) {
		t.Fatalf("child src = %q", child.Src)
	}
}

func TestInlineImagesErrors(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		blk := imageBlock(t, filepath.Join(t.TempDir(), "absent.png"))
		if err := docprep.InlineImages([]doc.Block{blk}, docprep.LocalUploader); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("err = %v, want 'not found'", err)
		}
	})
	t.Run("oversize file", func(t *testing.T) {
		path := writeImage(t, bytes.Repeat([]byte{1}, assets.MaxBytes+1))
		blk := imageBlock(t, path)
		if err := docprep.InlineImages([]doc.Block{blk}, docprep.LocalUploader); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("err = %v, want 'exceeds'", err)
		}
	})
}

// TestDryRunFlow exercises the push --dry-run pipeline: fill code from src and
// inline images locally, then validate the resulting document.
func TestDryRunFlow(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nQ")
	path := writeImage(t, png)
	valid := fmt.Sprintf(`{"version":1,"title":"T","blocks":[{"id":"img1","type":"image","src":%q,"alt":"a"}]}`, path)
	dd := &doc.Doc{}
	if err := json.Unmarshal([]byte(valid), dd); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := docprep.InlineImages(dd.Blocks, docprep.LocalUploader); err != nil {
		t.Fatalf("inline: %v", err)
	}
	if err := dd.Validate(doc.NoPacks); err != nil {
		t.Fatalf("validate after inline: %v", err)
	}

	invalid := &doc.Doc{}
	if err := json.Unmarshal([]byte(`{"version":1,"title":"T","blocks":[{"id":"p1","type":"progress","label":"x","value":9,"max":2}]}`), invalid); err != nil {
		t.Fatalf("decode invalid: %v", err)
	}
	if err := invalid.Validate(doc.NoPacks); err == nil {
		t.Fatal("invalid doc validated, want error")
	}

	root, _ := gitRepo(t, map[string]string{"main.go": mainGo, ".env": "PORT=1\n"})
	grounded := mustDoc(t, `{"version":1,"title":"T","blocks":[{"id":"c1","type":"code","src":"main.go","lines":"3-5","pins":[{"line":4,"title":"prints"}]}]}`)
	if msg, ok := dryRunReport(t.Context(), grounded, doc.NoPacks, root); !ok {
		t.Fatalf("dry-run grounded code = %q, want ok", msg)
	}
	secret := mustDoc(t, `{"version":1,"title":"T","blocks":[{"id":"c1","type":"code","src":".env"}]}`)
	msg, ok := dryRunReport(t.Context(), secret, doc.NoPacks, root)
	if want := `code "c1": src ".env" looks like a secret file (dotfile credential); not reading it`; ok || msg != want {
		t.Fatalf("dry-run .env = (%q, %v), want (%q, false)", msg, ok, want)
	}
}

func TestInlineImagesRewritesPRAndPRGroupsPostersOnly(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nposter")
	path := writeImage(t, png)
	want := "asset:" + assets.SHA(png)
	video := "https://cdn.example.com/demo.webm"

	prRaw := fmt.Sprintf(`{"id":"p1","type":"pr","repo":"acme/app","number":7,"video":%q,"poster":%q}`, video, path)
	prBlk, err := doc.DecodeBlock(json.RawMessage(prRaw))
	if err != nil {
		t.Fatal(err)
	}
	if err := docprep.InlineImages([]doc.Block{prBlk}, docprep.LocalUploader); err != nil {
		t.Fatal(err)
	}
	pr := prBlk.(*doc.PR)
	if pr.Poster != want || pr.Video != video {
		t.Fatalf("pr = (poster=%q video=%q), want (%q, %q)", pr.Poster, pr.Video, want, video)
	}

	pgRaw := fmt.Sprintf(`{"id":"pg","type":"pr-groups","repo":"acme/app","groups":[{"id":"g1","title":"UI","summary":"S.","prs":[`+
		`{"number":41,"head":"abc1234","title":"Fix","change":"C","plan":"P","risk":"R","review":"Green","blocker":"None","video":%q,"poster":%q},`+
		`{"number":42,"head":"def5678","title":"No poster","change":"C","plan":"P","risk":"R","review":"Green","blocker":"None"}]}]}`, video, path)
	pgBlk, err := doc.DecodeBlock(json.RawMessage(pgRaw))
	if err != nil {
		t.Fatal(err)
	}
	if err := docprep.InlineImages([]doc.Block{pgBlk}, docprep.LocalUploader); err != nil {
		t.Fatal(err)
	}
	rows := pgBlk.(*doc.PRGroups).Groups[0].PRs
	if rows[0].Poster != want || rows[0].Video != video || rows[1].Poster != "" {
		t.Fatalf("rows = %+v, want row 0 poster inlined and row 1 untouched", rows)
	}
}

func writeMediaFile(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func testMP4Bytes(tail []byte) []byte {
	return append([]byte{
		0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00, 'm', 'p', '4', '1',
	}, tail...)
}

func TestInlineUIPageMediaRewritesLocalPaths(t *testing.T) {
	mp4 := testMP4Bytes(bytes.Repeat([]byte{7}, 64))
	poster := append([]byte("\x89PNG\r\n\x1a\n"), []byte("poster")...)
	shot := append([]byte("\x89PNG\r\n\x1a\n"), []byte("shot")...)
	before := append([]byte("\x89PNG\r\n\x1a\n"), []byte("before")...)
	after := append([]byte("\x89PNG\r\n\x1a\n"), []byte("after")...)
	stepImg := append([]byte("\x89PNG\r\n\x1a\n"), []byte("step")...)

	mp4Path := writeMediaFile(t, "demo.mp4", mp4)
	posterPath := writeMediaFile(t, "poster.png", poster)
	shotPath := writeMediaFile(t, "shot.png", shot)
	beforePath := writeMediaFile(t, "before.png", before)
	afterPath := writeMediaFile(t, "after.png", after)
	stepImgPath := writeMediaFile(t, "step.png", stepImg)

	raw := fmt.Sprintf(`{
		"id": "p1",
		"type": "ui.page",
		"title": "Demo",
		"blocks": [
			{"kind": "video", "src": %q, "poster": %q},
			{"kind": "video", "src": "https://cdn.example.com/clip.mp4"},
			{"kind": "image", "src": %q, "alt": "Shot"},
			{"kind": "before_after", "before": {"src": %q, "alt": "Before"}, "after": {"src": %q, "alt": "After"}},
			{"kind": "path", "steps": [{"label": "Verify", "image": {"src": %q, "alt": "Step shot"}}]}
		]
	}`, mp4Path, posterPath, shotPath, beforePath, afterPath, stepImgPath)

	blk, err := doc.DecodeBlock(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := docprep.InlineImages([]doc.Block{blk}, docprep.LocalUploader); err != nil {
		t.Fatalf("inline: %v", err)
	}

	var out struct {
		Blocks []json.RawMessage `json:"blocks"`
	}
	encoded, err := json.Marshal(blk)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out.Blocks) != 5 {
		t.Fatalf("blocks count = %d, want 5", len(out.Blocks))
	}
	body := string(encoded)
	for _, want := range []string{
		"asset:" + assets.SHA(mp4),
		"asset:" + assets.SHA(poster),
		"asset:" + assets.SHA(shot),
		"asset:" + assets.SHA(before),
		"asset:" + assets.SHA(after),
		"asset:" + assets.SHA(stepImg),
		"https://cdn.example.com/clip.mp4",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("rewritten ui.page missing %q: %s", want, body)
		}
	}
}

type allowAllPacks struct{}

func (allowAllPacks) ValidateBlock(string, json.RawMessage) error { return nil }

func (allowAllPacks) Interactive(string) bool { return false }

func TestDryRunUIPageMediaFailures(t *testing.T) {
	pngPath := writeMediaFile(t, "pic.png", []byte("\x89PNG\r\n\x1a\nQ"))
	mp4Path := writeMediaFile(t, "demo.mp4", testMP4Bytes([]byte("payload")))

	bigImage := writeMediaFile(t, "big.png", []byte("\x89PNG\r\n\x1a\n"))
	if err := os.Truncate(bigImage, assets.MaxBytes+1); err != nil {
		t.Fatal(err)
	}
	bigVideo := writeMediaFile(t, "big.mp4", testMP4Bytes(nil))
	if err := os.Truncate(bigVideo, assets.MaxVideoBytes+1); err != nil {
		t.Fatal(err)
	}
	mediumVideo := writeMediaFile(t, "med.mp4", testMP4Bytes(nil))
	if err := os.Truncate(mediumVideo, assets.MaxBytes+1024); err != nil {
		t.Fatal(err)
	}

	pageDoc := func(blocks string) *doc.Doc {
		return mustDoc(t, fmt.Sprintf(`{"version":1,"title":"T","blocks":[{"id":"p1","type":"ui.page","title":"Demo","blocks":[%s]}]}`, blocks))
	}

	tests := []struct {
		name    string
		blocks  string
		wantSub string
	}{
		{
			name:    "missing video",
			blocks:  fmt.Sprintf(`{"kind":"video","src":%q}`, filepath.Join(t.TempDir(), "missing.mp4")),
			wantSub: "not found",
		},
		{
			name:    "missing image",
			blocks:  fmt.Sprintf(`{"kind":"image","src":%q,"alt":"x"}`, filepath.Join(t.TempDir(), "missing.png")),
			wantSub: "not found",
		},
		{
			name:    "missing before_after image",
			blocks:  fmt.Sprintf(`{"kind":"before_after","before":{"src":%q,"alt":"a"},"after":{"src":%q,"alt":"b"}}`, pngPath, filepath.Join(t.TempDir(), "absent.png")),
			wantSub: "not found",
		},
		{
			name:    "missing path step image",
			blocks:  fmt.Sprintf(`{"kind":"path","steps":[{"label":"s1","image":{"src":%q,"alt":"step"}}]}`, filepath.Join(t.TempDir(), "absent-step.png")),
			wantSub: "not found",
		},
		{
			name:    "oversized image",
			blocks:  fmt.Sprintf(`{"kind":"image","src":%q,"alt":"x"}`, bigImage),
			wantSub: "exceeds",
		},
		{
			name:    "oversized video",
			blocks:  fmt.Sprintf(`{"kind":"video","src":%q}`, bigVideo),
			wantSub: "exceeds",
		},
		{
			name:    "wrong type for video",
			blocks:  fmt.Sprintf(`{"kind":"video","src":%q}`, pngPath),
			wantSub: "not a video",
		},
		{
			name:    "wrong type for image",
			blocks:  fmt.Sprintf(`{"kind":"image","src":%q,"alt":"x"}`, mp4Path),
			wantSub: "not an image",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg, ok := dryRunReport(t.Context(), pageDoc(tt.blocks), allowAllPacks{}, "")
			if ok || !strings.Contains(msg, tt.wantSub) {
				t.Fatalf("dryRunReport = (%q, %v), want substring %q and ok=false", msg, ok, tt.wantSub)
			}
		})
	}

	okDoc := pageDoc(fmt.Sprintf(`{"kind":"video","src":%q,"poster":%q}`, mediumVideo, pngPath))
	if msg, ok := dryRunReport(t.Context(), okDoc, allowAllPacks{}, ""); !ok {
		t.Fatalf("dryRunReport 5 MiB+ video = (%q, false), want ok", msg)
	}
}
