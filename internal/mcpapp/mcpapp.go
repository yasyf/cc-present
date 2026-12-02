// Package mcpapp packages the embedded cc-present React SPA and active custom
// block packs (window.CcPresent v1) into a single self-contained HTML document
// under Cursor's 8 MiB MCP App payload limit (text/html;profile=mcp-app).
package mcpapp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/yasyf/cc-present/internal/packs"
)

// MaxHTMLBytes is the hard upper bound on one MCP App HTML payload (8 MiB).
const MaxHTMLBytes = 8 << 20

// ErrPayloadTooLarge is returned when the packaged MCP App HTML exceeds MaxHTMLBytes.
var ErrPayloadTooLarge = errors.New("mcp app html payload exceeds 8 MiB limit")

// BootstrapData is the JSON payload injected into window.__CC_PRESENT_MCP_APP__
// before the SPA module boots inside a Cursor MCP App iframe.
type BootstrapData struct {
	Mode            string          `json:"mode"`
	SubjectID       string          `json:"subjectId"`
	Slug            string          `json:"slug,omitempty"`
	URL             string          `json:"url,omitempty"`
	StateTool       string          `json:"stateTool,omitempty"`
	InteractTool    string          `json:"interactTool,omitempty"`
	InitialSnapshot json.RawMessage `json:"initialSnapshot,omitempty"`
	Packs           EmbeddedPacks   `json:"packs"`
}

// EmbeddedPacks mirrors GET /api/packs alongside the inlined ES-module JS and
// CSS sources for every active custom block pack so window.CcPresent v1 packs
// execute inside a network-isolated iframe with zero HTTP fetches.
type EmbeddedPacks struct {
	HostAPI int               `json:"hostApi"`
	Packs   []PackInfo        `json:"packs"`
	Dropped []DroppedInfo     `json:"dropped"`
	Bundles map[string]string `json:"bundles,omitempty"`
	Styles  map[string]string `json:"styles,omitempty"`
}

// PackInfo mirrors the SPA's PackInfo manifest entry.
type PackInfo struct {
	Name        string      `json:"name"`
	Version     string      `json:"version"`
	Description string      `json:"description"`
	Bundle      string      `json:"bundle"`
	Styles      string      `json:"styles,omitempty"`
	Blocks      []BlockInfo `json:"blocks"`
}

// BlockInfo mirrors the SPA's PackBlockInfo manifest entry.
type BlockInfo struct {
	Type        string          `json:"type"`
	Interactive bool            `json:"interactive"`
	Optional    bool            `json:"optional"`
	Schema      json.RawMessage `json:"schema"`
	Interaction json.RawMessage `json:"interaction,omitempty"`
}

// DroppedInfo reports a pack dropped during discovery.
type DroppedInfo struct {
	Dir    string `json:"dir"`
	Reason string `json:"reason"`
}

var (
	scriptSrcRE      = regexp.MustCompile(`(?i)<script\b[^>]*\bsrc\s*=\s*["'](/assets/[^"'?#\s>]+)(?:[?#][^"']*)?["'][^>]*>\s*</script>`)
	styleHrefRE      = regexp.MustCompile(`(?i)<link\b[^>]*\brel\s*=\s*["']stylesheet["'][^>]*\bhref\s*=\s*["'](/assets/[^"'?#\s>]+)(?:[?#][^"']*)?["'][^>]*>`)
	styleHrefAltRE   = regexp.MustCompile(`(?i)<link\b[^>]*\bhref\s*=\s*["'](/assets/[^"'?#\s>]+)(?:[?#][^"']*)?["'][^>]*\brel\s*=\s*["']stylesheet["'][^>]*>`)
	fontFaceRE       = regexp.MustCompile(`(?is)@font-face\s*\{[^}]*url\s*\(\s*["']?/assets/[^}]*\}`)
	assetImportRE    = regexp.MustCompile(`["'](?:\./|/assets/)([A-Za-z0-9_.-]+\.js)["']`)
	scriptCloseEscRE = regexp.MustCompile(`(?i)</(script)`)
)

// coreChunkPrefixes names small lazy chunks worth inlining into the importmap
// so animations and layout measurements work inside a sandboxed iframe while
// keeping total HTML size well below MaxHTMLBytes.
var coreChunkPrefixes = []string{
	"motionFeatures-",
	"sizeCapture-",
}

// CollectPacks reads the active custom block packs from reg and embeds their
// prebuilt dist/ JS bundles and optional CSS stylesheets via os.OpenRoot.
func CollectPacks(reg *packs.Registry) (EmbeddedPacks, error) {
	out := EmbeddedPacks{
		HostAPI: packs.HostAPIVersion,
		Packs:   []PackInfo{},
		Dropped: []DroppedInfo{},
		Bundles: map[string]string{},
		Styles:  map[string]string{},
	}
	if reg == nil {
		return out, nil
	}
	for _, p := range reg.Packs() {
		bundleURL := "/packs/" + p.Name + "/" + p.Entry + "?v=" + p.Version
		jsBytes, err := readPackAsset(p.Dir, p.Entry)
		if err != nil {
			out.Dropped = append(out.Dropped, DroppedInfo{Dir: p.Name, Reason: fmt.Sprintf("read bundle %s: %v", p.Entry, err)})
			continue
		}
		info := PackInfo{
			Name:        p.Name,
			Version:     p.Version,
			Description: p.Description,
			Bundle:      bundleURL,
			Blocks:      make([]BlockInfo, 0, len(p.Blocks)),
		}
		out.Bundles[bundleURL] = string(jsBytes)
		if p.Styles != "" {
			cssBytes, err := readPackAsset(p.Dir, p.Styles)
			if err != nil {
				out.Dropped = append(out.Dropped, DroppedInfo{Dir: p.Name, Reason: fmt.Sprintf("read styles %s: %v", p.Styles, err)})
				delete(out.Bundles, bundleURL)
				continue
			}
			stylesURL := "/packs/" + p.Name + "/" + p.Styles + "?v=" + p.Version
			info.Styles = stylesURL
			out.Styles[stylesURL] = string(cssBytes)
		}
		for _, bt := range p.Blocks {
			info.Blocks = append(info.Blocks, BlockInfo{
				Type:        bt.FullType(),
				Interactive: bt.Interactive(),
				Optional:    bt.Optional,
				Schema:      bt.SchemaBytes,
				Interaction: bt.InteractionBytes,
			})
		}
		out.Packs = append(out.Packs, info)
	}
	for _, d := range reg.Dropped {
		out.Dropped = append(out.Dropped, DroppedInfo{Dir: path.Base(d.Dir), Reason: d.Reason})
	}
	return out, nil
}

func readPackAsset(packDir, rel string) ([]byte, error) {
	if !fs.ValidPath(rel) || !strings.HasPrefix(rel, "dist/") {
		return nil, fmt.Errorf("invalid pack asset path %q", rel)
	}
	root, err := os.OpenRoot(packDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return fs.ReadFile(root.FS(), rel)
}

// RenderHTML builds a self-contained HTML document from the embedded Vite dist
// filesystem and bootstrap payload. It inlines the SPA's entry CSS/JS, embeds
// active custom pack bundles and styles, adds an importmap for core lazy
// chunks, and enforces the 8 MiB MCP App payload cap.
func RenderHTML(dist fs.FS, data BootstrapData) (string, error) {
	indexBytes, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		return "", fmt.Errorf("read embedded index.html: %w", err)
	}
	indexHTML := string(indexBytes)

	jsRef := extractMatch(scriptSrcRE, indexHTML)
	if jsRef == "" {
		return "", errors.New("embedded index.html has no entry script reference")
	}
	entryJS, err := fs.ReadFile(dist, strings.TrimPrefix(jsRef, "/"))
	if err != nil {
		return "", fmt.Errorf("read embedded entry script %q: %w", jsRef, err)
	}

	cssRef := extractMatch(styleHrefRE, indexHTML)
	if cssRef == "" {
		cssRef = extractMatch(styleHrefAltRE, indexHTML)
	}
	var entryCSS string
	if cssRef != "" {
		cssBytes, err := fs.ReadFile(dist, strings.TrimPrefix(cssRef, "/"))
		if err != nil {
			return "", fmt.Errorf("read embedded entry stylesheet %q: %w", cssRef, err)
		}
		entryCSS = stripAssetFontFaces(string(cssBytes))
	}

	if data.Mode == "" {
		data.Mode = "mcp-app"
	}
	if data.Packs.HostAPI == 0 {
		data.Packs.HostAPI = packs.HostAPIVersion
	}
	if data.Packs.Packs == nil {
		data.Packs.Packs = []PackInfo{}
	}
	if data.Packs.Dropped == nil {
		data.Packs.Dropped = []DroppedInfo{}
	}

	bootstrapJSON, err := json.Marshal(data)
	if err != nil {
		return "", fmt.Errorf("marshal mcp app bootstrap: %w", err)
	}

	importMapJSON, err := buildImportMap(dist, string(entryJS))
	if err != nil {
		return "", err
	}

	html := assembleHTML(entryCSS, data.Packs.Styles, importMapJSON, bootstrapJSON, string(entryJS))
	if len(html) > MaxHTMLBytes && len(importMapJSON) > 0 {
		// Retry without optional lazy importmap chunks before failing the cap.
		html = assembleHTML(entryCSS, data.Packs.Styles, nil, bootstrapJSON, string(entryJS))
	}
	if len(html) > MaxHTMLBytes {
		return "", fmt.Errorf("%w: %d bytes > %d bytes", ErrPayloadTooLarge, len(html), MaxHTMLBytes)
	}
	return html, nil
}

func assembleHTML(entryCSS string, packStyles map[string]string, importMapJSON, bootstrapJSON []byte, entryJS string) string {
	var b strings.Builder
	b.Grow(len(entryCSS) + len(bootstrapJSON) + len(entryJS) + len(importMapJSON) + 4096)
	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n")
	b.WriteString("  <meta charset=\"UTF-8\" />\n")
	b.WriteString("  <meta name=\"viewport\" content=\"width=device-width, initial-scale=1.0\" />\n")
	b.WriteString("  <meta name=\"color-scheme\" content=\"light dark\" />\n")
	b.WriteString("  <title>cc-present</title>\n")
	if entryCSS != "" {
		b.WriteString("  <style data-cc-present-spa=\"1\">")
		b.WriteString(escapeStyleContent(entryCSS))
		b.WriteString("</style>\n")
	}
	if len(packStyles) > 0 {
		keys := make([]string, 0, len(packStyles))
		for k := range packStyles {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString("  <style data-pack-style=\"")
			b.WriteString(escapeAttr(k))
			b.WriteString("\">")
			b.WriteString(escapeStyleContent(packStyles[k]))
			b.WriteString("</style>\n")
		}
	}
	if len(importMapJSON) > 0 {
		b.WriteString("  <script type=\"importmap\">")
		b.Write(importMapJSON)
		b.WriteString("</script>\n")
	}
	b.WriteString("  <script type=\"application/json\" id=\"cc-present-mcp-bootstrap\">")
	b.Write(bootstrapJSON)
	b.WriteString("</script>\n")
	b.WriteString("  <script>(function(){var el=document.getElementById('cc-present-mcp-bootstrap');if(el&&el.textContent){window.__CC_PRESENT_MCP_APP__=JSON.parse(el.textContent);}})();</script>\n")
	b.WriteString("</head>\n<body>\n  <div id=\"root\"></div>\n  <script type=\"module\">")
	b.WriteString(escapeInlineScript(entryJS))
	b.WriteString("</script>\n</body>\n</html>\n")
	return b.String()
}

func buildImportMap(dist fs.FS, entryJS string) ([]byte, error) {
	matches := assetImportRE.FindAllStringSubmatch(entryJS, -1)
	if len(matches) == 0 {
		return nil, nil
	}
	imports := map[string]string{}
	seen := map[string]bool{}
	for _, m := range matches {
		name := m[1]
		if seen[name] || !isCoreChunk(name) {
			continue
		}
		seen[name] = true
		chunkBytes, err := fs.ReadFile(dist, "assets/"+name)
		if err != nil {
			continue
		}
		dataURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(chunkBytes)
		imports["./"+name] = dataURL
		imports["/assets/"+name] = dataURL
	}
	if len(imports) == 0 {
		return nil, nil
	}
	return json.Marshal(map[string]any{"imports": imports})
}

func isCoreChunk(name string) bool {
	for _, prefix := range coreChunkPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func extractMatch(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func stripAssetFontFaces(css string) string {
	return fontFaceRE.ReplaceAllString(css, "")
}

func escapeInlineScript(js string) string {
	return scriptCloseEscRE.ReplaceAllString(js, `<\/$1`)
}

func escapeStyleContent(css string) string {
	return strings.ReplaceAll(css, "</style", `<\/style`)
}

func escapeAttr(s string) string {
	r := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
