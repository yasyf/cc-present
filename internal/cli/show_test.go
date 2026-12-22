package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yasyf/cc-present/internal/assets"
	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/docprep"
	"github.com/yasyf/cc-present/internal/packs"
)

func loadUIPack(t *testing.T) *packs.Registry {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	src := os.DirFS(filepath.Join("..", "..", "plugin", ".claude", "components", "ui"))
	dst := t.TempDir()
	for _, rel := range []string{
		"cc-present.toml",
		"schema/page.json",
		"schema/page.interaction.json",
		"reference/blocks.md",
		"examples/page.json",
	} {
		data, err := fs.ReadFile(src, rel)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		out := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", out, err)
		}
		if err := os.WriteFile(out, data, 0o600); err != nil {
			t.Fatalf("write %s: %v", out, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dst, "dist"), 0o750); err != nil {
		t.Fatalf("mkdir dist: %v", err)
	}
	for _, name := range []string{"pack.js", "pack.css"} {
		if err := os.WriteFile(filepath.Join(dst, "dist", name), []byte("0"), 0o600); err != nil {
			t.Fatalf("write dist/%s: %v", name, err)
		}
	}
	reg := packs.Load(t.Context(), []string{dst}, nil)
	if len(reg.Dropped) != 0 {
		t.Fatalf("dropped packs = %+v", reg.Dropped)
	}
	return reg
}

func TestShowDoc(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		title  string
		height int
		want   string
	}{
		{
			name: "html",
			path: "/tmp/chart.html",
			want: `{"blocks":[{"id":"artifact","kind":"html","source":"body","type":"display.artifact"}],"title":"chart.html","version":1}`,
		},
		{
			name:   "svg with title and height",
			path:   "diagram.SVG",
			title:  "Flow",
			height: 320,
			want:   `{"blocks":[{"height":320,"id":"artifact","kind":"svg","source":"body","type":"display.artifact"}],"title":"Flow","version":1}`,
		},
		{
			name: "markdown",
			path: "notes.md",
			want: `{"blocks":[{"id":"page","md":"body","type":"display.page"}],"title":"notes.md","version":1}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := showDoc(tt.path, []byte("body"), tt.title, tt.height)
			if err != nil {
				t.Fatalf("showDoc: %v", err)
			}
			if string(got) != tt.want {
				t.Fatalf("showDoc =\n%s\nwant\n%s", got, tt.want)
			}
			d := &doc.Doc{}
			if err := json.Unmarshal(got, d); err != nil {
				t.Fatalf("decode doc: %v", err)
			}
		})
	}
}

func TestShowDocRejects(t *testing.T) {
	tests := []struct {
		name, path string
		height     int
		want       string
	}{
		{"unknown extension", "app.js", 0, `show: unsupported file type ".js" (want .json, .html, .htm, .svg, .md, or .markdown)`},
		{"no extension", "README", 0, `show: unsupported file type "" (want .json, .html, .htm, .svg, .md, or .markdown)`},
		{"height on markdown", "notes.markdown", 200, "show: --height applies to HTML and SVG files, not .markdown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := showDoc(tt.path, []byte("x"), "", tt.height)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestPrepareShowPage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storage-compare.page.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"title":"Storage options","glance":{"tone":"plain","status":"3 choices","next":"Pick one"},"blocks":[{"kind":"text","text":"Summary"}]}`)

	page, err := prepareShowPage(path, raw, "")
	if err != nil {
		t.Fatalf("prepareShowPage: %v", err)
	}
	if page.title != "Storage options" {
		t.Fatalf("title = %q, want %q", page.title, "Storage options")
	}
	if page.block.Type != "ui.page" {
		t.Fatalf("block type = %q, want ui.page", page.block.Type)
	}
	if !strings.HasPrefix(page.block.ID, "page-storage-compare-") {
		t.Fatalf("block id = %q, want prefix page-storage-compare-", page.block.ID)
	}

	t.Chdir(dir)
	rel, err := prepareShowPage("storage-compare.page.json", raw, "")
	if err != nil {
		t.Fatalf("prepareShowPage relative: %v", err)
	}
	if rel.block.ID != page.block.ID {
		t.Fatalf("relative id = %q, absolute id = %q, want identical", rel.block.ID, page.block.ID)
	}

	otherPath := filepath.Join(dir, "pricing.page.json")
	other, err := prepareShowPage(otherPath, raw, "Custom heading")
	if err != nil {
		t.Fatalf("prepareShowPage override: %v", err)
	}
	if other.block.ID == page.block.ID {
		t.Fatalf("distinct files produced identical id %q", other.block.ID)
	}
	if other.title != "Custom heading" {
		t.Fatalf("override title = %q, want Custom heading", other.title)
	}
	var blockTitle string
	if err := json.Unmarshal(other.block.Fields["title"], &blockTitle); err != nil || blockTitle != "Custom heading" {
		t.Fatalf("block title = %q (err %v), want Custom heading", blockTitle, err)
	}
}

func TestPrepareShowPageRejectsBadJSON(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantSub string
	}{
		{"syntax error", "{\n  \"title\": ]\n}", "line 2, column 12"},
		{"array", `[1, 2]`, "decode page:"},
		{"null", `null`, "expected a JSON object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := prepareShowPage("bad.json", []byte(tt.raw), "")
			if err == nil || !strings.Contains(err.Error(), tt.wantSub) {
				t.Fatalf("err = %v, want substring %q", err, tt.wantSub)
			}
		})
	}
}

func TestValidateShowPage(t *testing.T) {
	reg := loadUIPack(t)

	mp4 := testMP4Bytes(bytes.Repeat([]byte{5}, 64))
	poster := []byte("\x89PNG\r\n\x1a\nposter")
	shot := []byte("\x89PNG\r\n\x1a\nshot")
	before := []byte("\x89PNG\r\n\x1a\nbefore")
	after := []byte("\x89PNG\r\n\x1a\nafter")
	stepImg := []byte("\x89PNG\r\n\x1a\nstep")

	mp4Path := writeMediaFile(t, "clip.mp4", mp4)
	posterPath := writeMediaFile(t, "poster.png", poster)
	shotPath := writeMediaFile(t, "shot.png", shot)
	beforePath := writeMediaFile(t, "before.png", before)
	afterPath := writeMediaFile(t, "after.png", after)
	stepImgPath := writeMediaFile(t, "step.png", stepImg)

	validRaw := fmt.Sprintf(`{
		"title": "Release walkthrough",
		"glance": {"tone": "info", "status": "Ready", "next": "Review clip"},
		"blocks": [
			{"kind": "callout", "tone": "info", "text": "Checklist includes queued and skipped items."},
			{"kind": "video", "src": %q, "poster": %q},
			{"kind": "image", "src": %q, "alt": "Dashboard", "caption": "See [metrics](./metrics.md)."},
			{"kind": "before_after", "before": {"src": %q, "alt": "Before"}, "after": {"src": %q, "alt": "After"}},
			{"kind": "path", "title": "Try it", "steps": [{"label": "Run proofs", "state": "done", "text": "Verify core."}, {"label": "Check replay", "state": "working", "image": {"src": %q, "alt": "Replay"}}, {"label": "Tag release", "state": "todo"}, {"label": "Legacy step", "state": "skipped"}]},
			{"kind": "tasks", "title": "Checklist", "tasks": [{"title": "Isolate core", "state": "done", "role": "Builder"}, {"title": "Draft notes", "state": "todo"}, {"title": "Await approval", "state": "pending"}, {"title": "Old backfill", "state": "skipped"}]},
			{"kind": "progress", "title": "Stages", "steps": [{"label": "Schema", "state": "done", "done": 3, "total": 3}, {"label": "Canary", "state": "pending", "done": 0, "total": 2}]},
			{"kind": "timeline", "title": "Log", "events": [{"at": "2026-12-16", "kind": "live", "tone": "info", "text": "Clean replay"}]},
			{"kind": "status", "title": "Checks", "items": [{"label": "Core", "state": "done", "text": "14 proofs green"}, {"label": "Smoke", "state": "todo", "text": "Queued"}, {"label": "Shadow", "state": "skipped", "text": "Not needed"}]},
			{"kind": "table", "title": "Canary", "columns": ["Service", "State"], "rows": [["api", {"text": "Queued", "tone": "info"}], {"cells": ["search", {"text": "Held", "tone": "bad"}], "tone": "bad"}]},
			{"kind": "change", "number": 42, "repo": "acme/app", "tone": "info", "review": "pending"}
		]
	}`, mp4Path, posterPath, shotPath, beforePath, afterPath, stepImgPath)

	page, err := prepareShowPage("walkthrough.page.json", []byte(validRaw), "")
	if err != nil {
		t.Fatalf("prepareShowPage: %v", err)
	}
	if err := validateShowPage(page, reg); err != nil {
		t.Fatalf("validateShowPage valid = %v, want nil", err)
	}

	if err := docprep.InlineImages([]doc.Block{page.block}, docprep.LocalUploader); err != nil {
		t.Fatalf("inlineImages: %v", err)
	}
	encoded, err := json.Marshal(page.block)
	if err != nil {
		t.Fatalf("marshal block: %v", err)
	}
	for _, want := range []string{
		"asset:" + assets.SHA(mp4),
		"asset:" + assets.SHA(poster),
		"asset:" + assets.SHA(shot),
		"asset:" + assets.SHA(before),
		"asset:" + assets.SHA(after),
		"asset:" + assets.SHA(stepImg),
	} {
		if !strings.Contains(string(encoded), want) {
			t.Fatalf("inlined block missing %q: %s", want, encoded)
		}
	}

	missingImg := filepath.Join(t.TempDir(), "missing.png")
	missingVid := filepath.Join(t.TempDir(), "missing.mp4")
	badRaw := fmt.Sprintf(`{
		"extraKey": true,
		"glance": {"tone": "purple"},
		"blocks": [
			{"kind": "image", "src": %q, "alt": "One"},
			{"kind": "video", "src": %q},
			{"kind": "widget"}
		]
	}`, missingImg, missingVid)

	badPage, err := prepareShowPage("broken.page.json", []byte(badRaw), "")
	if err != nil {
		t.Fatalf("prepareShowPage broken: %v", err)
	}
	err = validateShowPage(badPage, reg)
	if err == nil {
		t.Fatal("validateShowPage broken = nil, want every violation")
	}
	for _, want := range []string{"title", "extraKey", "glance", missingImg, missingVid, "blocks/2"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("validation error missing %q:\n%v", want, err)
		}
	}

	wrongType, err := prepareShowPage("card.json", []byte(`{"type":"card","title":"Nope","blocks":[]}`), "")
	if err != nil {
		t.Fatalf("prepareShowPage card: %v", err)
	}
	err = validateShowPage(wrongType, reg)
	if err == nil {
		t.Fatal("validateShowPage card = nil, want type and blocks violations")
	}
	for _, want := range []string{"/type", "/blocks"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("wrong-type error missing %q:\n%v", want, err)
		}
	}
}
