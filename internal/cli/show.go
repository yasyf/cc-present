package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yasyf/cc-interact/cmd"

	"github.com/yasyf/cc-present/internal/app"
	ccdaemon "github.com/yasyf/cc-present/internal/daemon"
	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/docprep"
	"github.com/yasyf/cc-present/internal/packs"
)

const showPageType = "ui.page"

var pageSlugStrip = regexp.MustCompile(`[^a-z0-9]+`)

type showPage struct {
	title   string
	payload json.RawMessage
	block   *doc.PackBlock
}

func newShowCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, title string
	var height int
	var fresh, replace bool
	c := &cobra.Command{
		Use:   "show <file.json|file.html|file.svg|file.md>",
		Short: "Show a cc-ui page or a one-off HTML, SVG, or Markdown file as this window's artifact",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			//nolint:gosec // G304: reading the file the user named is the command's purpose.
			raw, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			ctx := c.Context()
			if ext := strings.ToLower(filepath.Ext(args[0])); ext == ".json" {
				if height != 0 {
					return fmt.Errorf("show: --height applies to HTML and SVG files, not %s", ext)
				}
				return runShowPage(c, d, args[0], raw, session, cwd, title, fresh, replace)
			}
			docJSON, err := showDoc(args[0], raw, title, height)
			if err != nil {
				return err
			}
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			scope := mustCwd(cwd)
			pid := d.ClaudePID()
			res, err := cl.Start(ctx, sessionOr(ctx, session, scope, pid), scope, pid, ccdaemon.Writer{}, startMode(fresh, replace), namedOther(ctx, session, scope, pid), nil, ccdaemon.Reask{}, "", "", docJSON)
			if err != nil {
				return err
			}
			printStart(c, res.SubjectID, res.URL, res.TailnetURLs, res.ChannelState)
			return nil
		},
	}
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	c.Flags().StringVar(&title, "title", "", "artifact title (defaults to the page title for JSON, or the file name)")
	c.Flags().IntVar(&height, "height", 0, "fixed frame height in pixels for HTML and SVG (default: size to content)")
	c.Flags().BoolVar(&fresh, "new", false, "start a fresh artifact; refuses while this session has an open one")
	c.Flags().BoolVar(&replace, "replace", false, "close this session's open artifact and start a fresh one")
	return c
}

func runShowPage(c *cobra.Command, d cmd.Deps, path string, raw []byte, session, cwd, title string, fresh, replace bool) error {
	ctx := c.Context()
	page, err := prepareShowPage(path, raw, title)
	if err != nil {
		return err
	}
	cfg, err := app.ReadConfig()
	if err != nil {
		return err
	}
	if err := validateShowPage(page, packs.Load(ctx, cfg.PackDirs, cfg.DisabledPacks)); err != nil {
		return err
	}
	if err := d.EnsureCurrent(ctx); err != nil {
		return err
	}
	cl, err := client(ctx, d)
	if err != nil {
		return err
	}
	defer func() { _ = cl.CloseSession() }()
	scope := mustCwd(cwd)
	pid := d.ClaudePID()
	sess := sessionOr(ctx, session, scope, pid)
	_, port, err := cl.Resolve(ctx, sess, scope, pid)
	if err != nil {
		return err
	}
	if err := docprep.InlineImages([]doc.Block{page.block}, docprep.HTTPUploader(port)); err != nil {
		return err
	}
	blockJSON, err := json.Marshal(page.block)
	if err != nil {
		return err
	}
	res, err := cl.Show(ctx, sess, scope, pid, ccdaemon.Writer{}, startMode(fresh, replace), namedOther(ctx, session, scope, pid), page.title, blockJSON)
	if err != nil {
		return err
	}
	printStart(c, res.SubjectID, res.URL, res.TailnetURLs, res.ChannelState)
	return nil
}

func prepareShowPage(path string, raw []byte, title string) (showPage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return showPage{}, fmt.Errorf("decode page: %w", docprep.JSONErrorAt(raw, err))
	}
	if fields == nil {
		return showPage{}, errors.New("decode page: expected a JSON object")
	}
	if title != "" {
		enc, err := json.Marshal(title)
		if err != nil {
			return showPage{}, err
		}
		fields["title"] = enc
	}
	var docTitle string
	if rawTitle, ok := fields["title"]; ok {
		_ = json.Unmarshal(rawTitle, &docTitle)
	}
	if docTitle == "" {
		docTitle = filepath.Base(path)
	}
	blockID := pageBlockID(path)
	if rawID, hasID := fields["id"]; hasID {
		var explicit string
		if json.Unmarshal(rawID, &explicit) == nil && explicit != "" {
			blockID = explicit
		}
	} else {
		enc, err := json.Marshal(blockID)
		if err != nil {
			return showPage{}, err
		}
		fields["id"] = enc
	}
	if _, hasType := fields["type"]; !hasType {
		fields["type"] = json.RawMessage(`"ui.page"`)
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return showPage{}, err
	}
	mediaFields := make(map[string]json.RawMessage, len(fields))
	maps.Copy(mediaFields, fields)
	idJSON, err := json.Marshal(blockID)
	if err != nil {
		return showPage{}, err
	}
	mediaFields["id"] = idJSON
	mediaFields["type"] = json.RawMessage(`"ui.page"`)
	mediaJSON, err := json.Marshal(mediaFields)
	if err != nil {
		return showPage{}, err
	}
	blk, err := doc.DecodeBlock(mediaJSON)
	if err != nil {
		return showPage{}, err
	}
	return showPage{title: docTitle, payload: payload, block: blk.(*doc.PackBlock)}, nil
}

func validateShowPage(page showPage, pt doc.PackTypes) error {
	var errs []error
	if err := pt.ValidateBlock(showPageType, page.payload); err != nil {
		errs = append(errs, err)
	}
	if err := docprep.ValidateLocalMedia([]doc.Block{page.block}); err != nil {
		errs = append(errs, err)
	}
	env, err := json.Marshal(map[string]any{
		"version":      1,
		"title":        page.title,
		"presentation": "board",
		"blocks":       []any{page.payload},
	})
	if err != nil {
		errs = append(errs, fmt.Errorf("marshal doc: %w", err))
	} else if len(env) > doc.MaxDocBytes {
		errs = append(errs, fmt.Errorf("doc is %d bytes, exceeds %d", len(env), doc.MaxDocBytes))
	}
	return errors.Join(errs...)
}

func pageBlockID(path string) string {
	key := path
	if abs, err := filepath.Abs(path); err == nil {
		key = abs
	}
	if resolved, err := filepath.EvalSymlinks(key); err == nil {
		key = resolved
	}
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	stem = strings.TrimSuffix(stem, ".page")
	slug := strings.Trim(pageSlugStrip.ReplaceAllString(strings.ToLower(stem), "-"), "-")
	if len(slug) > 40 {
		slug = strings.TrimRight(slug[:40], "-")
	}
	sum := sha256.Sum256([]byte(key))
	hash := hex.EncodeToString(sum[:4])
	if slug == "" {
		return "page-" + hash
	}
	return "page-" + slug + "-" + hash
}

func showDoc(path string, raw []byte, title string, height int) (json.RawMessage, error) {
	if title == "" {
		title = filepath.Base(path)
	}
	var block map[string]any
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".html", ".htm", ".svg":
		kind := "html"
		if ext == ".svg" {
			kind = "svg"
		}
		block = map[string]any{"id": "artifact", "type": "display.artifact", "kind": kind, "source": string(raw)}
		if height != 0 {
			block["height"] = height
		}
	case ".md", ".markdown":
		if height != 0 {
			return nil, fmt.Errorf("show: --height applies to HTML and SVG files, not %s", ext)
		}
		block = map[string]any{"id": "page", "type": "display.page", "md": string(raw)}
	default:
		return nil, fmt.Errorf("show: unsupported file type %q (want .json, .html, .htm, .svg, .md, or .markdown)", ext)
	}
	return json.Marshal(map[string]any{"version": 1, "title": title, "blocks": []any{block}})
}
