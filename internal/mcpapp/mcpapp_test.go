package mcpapp

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/yasyf/cc-present/internal/packs"
	"github.com/yasyf/cc-present/internal/web"
)

func TestRenderHTMLInlinesSPAAndPacks(t *testing.T) {
	dist := fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html>
<html><head>
<script type="module" crossorigin src="/assets/index-abc.js"></script>
<link rel="stylesheet" crossorigin href="/assets/index-abc.css">
</head><body><div id="root"></div></body></html>`)},
		"assets/index-abc.js": {Data: []byte(`import("./motionFeatures-123.js");console.log("hello </script>");`)},
		"assets/index-abc.css": {Data: []byte(`@font-face{font-family:Barlow;src:url(/assets/barlow.woff2) format("woff2");}
body{color:var(--text);}`)},
		"assets/motionFeatures-123.js": {Data: []byte(`export default { features: true };`)},
	}

	bootstrap := BootstrapData{
		SubjectID:       "sub-42",
		Slug:            "review--abcd",
		URL:             "http://127.0.0.1:9999/p/review--abcd",
		InitialSnapshot: json.RawMessage(`{"seq":3,"revision":1,"state":{"schemaVersion":1}}`),
		Packs: EmbeddedPacks{
			HostAPI: packs.HostAPIVersion,
			Packs: []PackInfo{{
				Name:        "standup",
				Version:     "0.1.0",
				Description: "Standup cards",
				Bundle:      "/packs/standup/dist/pack.js?v=0.1.0",
				Styles:      "/packs/standup/dist/pack.css?v=0.1.0",
				Blocks:      []BlockInfo{{Type: "standup.card", Interactive: true, Schema: json.RawMessage(`{}`)}},
			}},
			Dropped: []DroppedInfo{},
			Bundles: map[string]string{
				"/packs/standup/dist/pack.js?v=0.1.0": `export default { hostApi: 1, blocks: {} };`,
			},
			Styles: map[string]string{
				"/packs/standup/dist/pack.css?v=0.1.0": `.standup{padding:8px;}`,
			},
		},
	}

	html, err := RenderHTML(dist, bootstrap)
	if err != nil {
		t.Fatalf("RenderHTML() error = %v", err)
	}
	if len(html) > MaxHTMLBytes {
		t.Fatalf("html len = %d, exceeds %d", len(html), MaxHTMLBytes)
	}
	for _, want := range []string{
		`id="cc-present-mcp-bootstrap"`,
		`window.__CC_PRESENT_MCP_APP__`,
		`"subjectId":"sub-42"`,
		`type="importmap"`,
		`./motionFeatures-123.js`,
		`data-pack-style="/packs/standup/dist/pack.css?v=0.1.0"`,
		`.standup{padding:8px;}`,
		`body{color:var(--text);}`,
		`console.log("hello <\/script>");`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("RenderHTML() missing %q", want)
		}
	}
	if strings.Contains(html, `url(/assets/barlow.woff2)`) {
		t.Errorf("RenderHTML() should strip unresolvable /assets/ font-face URLs")
	}
}

func TestRenderHTMLEnforcesSizeCap(t *testing.T) {
	huge := strings.Repeat("a", MaxHTMLBytes+1024)
	dist := fstest.MapFS{
		"index.html":          {Data: []byte(`<script type="module" src="/assets/index-big.js"></script>`)},
		"assets/index-big.js": {Data: []byte(huge)},
	}

	_, err := RenderHTML(dist, BootstrapData{SubjectID: "sub-big"})
	if !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("RenderHTML() err = %v, want %v", err, ErrPayloadTooLarge)
	}
}

func TestCollectPacksReadsBundlesSafely(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	packDir := t.TempDir()
	for _, sub := range []string{"dist", "schema", "examples"} {
		if err := os.MkdirAll(filepath.Join(packDir, sub), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(packDir, "cc-present.toml"), []byte(`
name = "demo"
version = "0.2.0"
description = "Demo pack"
host_api = 1
entry = "dist/pack.js"
styles = "dist/pack.css"

[blocks.card]
description = "Demo card"
schema = "schema/card.json"
examples = ["examples/card.json"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "schema", "card.json"), []byte(`{"type":"object"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "examples", "card.json"), []byte(`{"id":"c1","type":"demo.card"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "dist", "pack.js"), []byte(`export default { hostApi: 1, blocks: { card: () => null } };`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "dist", "pack.css"), []byte(`.demo-card{color:red;}`), 0o600); err != nil {
		t.Fatal(err)
	}

	reg := packs.Load(context.Background(), []string{packDir}, nil)
	embedded, err := CollectPacks(reg)
	if err != nil {
		t.Fatalf("CollectPacks() error = %v", err)
	}
	if embedded.HostAPI != packs.HostAPIVersion {
		t.Fatalf("HostAPI = %d, want %d", embedded.HostAPI, packs.HostAPIVersion)
	}
	if len(embedded.Packs) != 1 || embedded.Packs[0].Name != "demo" {
		t.Fatalf("Packs = %+v, want 1 demo pack", embedded.Packs)
	}
	bundleURL := embedded.Packs[0].Bundle
	if got := embedded.Bundles[bundleURL]; !strings.Contains(got, "hostApi: 1") {
		t.Fatalf("Bundles[%q] = %q, want pack js", bundleURL, got)
	}
	stylesURL := embedded.Packs[0].Styles
	if got := embedded.Styles[stylesURL]; got != ".demo-card{color:red;}" {
		t.Fatalf("Styles[%q] = %q, want pack css", stylesURL, got)
	}
}

func TestRenderHTMLWithBuiltDist(t *testing.T) {
	dist := web.Dist()
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		t.Skip("embedded web/dist/index.html not built in this tree")
	}
	html, err := RenderHTML(dist, BootstrapData{
		SubjectID:       "board-built",
		Slug:            "built",
		InitialSnapshot: json.RawMessage(`{"seq":1,"revision":1,"state":{"doc":{"version":1,"title":"Built","blocks":[]},"interactions":{"decisions":{},"choices":{},"inputs":{},"packs":{},"feedback":{},"replies":{},"annotations":{},"triage":{},"viewed":{},"submitted":{"value":false,"revision":0},"closed":{"value":false}},"rounds":{"current":1,"blockRounds":{},"history":[]}}}`),
	})
	if err != nil {
		t.Fatalf("RenderHTML(web.Dist()): %v", err)
	}
	if len(html) >= MaxHTMLBytes {
		t.Fatalf("built MCP App HTML size %d >= %d", len(html), MaxHTMLBytes)
	}
	if !strings.Contains(html, "window.__CC_PRESENT_MCP_APP__") {
		t.Fatal("built MCP App HTML missing bootstrap script")
	}
	if strings.Contains(html, `src="/assets/`) || strings.Contains(html, `href="/assets/`) {
		t.Fatal("built MCP App HTML still contains external /assets/ links")
	}
	t.Logf("built MCP App HTML size = %d bytes (%.2f KiB)", len(html), float64(len(html))/1024)
}
