package doc

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// spec is the per-type behavior a block registers: how to decode it, how to
// validate it, its nested children (card only), its per-slot visuals (choice
// options, triage items), pointers to its asset srcs (image only), and whether it
// is confined to the top level (section, card), and the markdown fields it
// renders.
type spec struct {
	decode    func(json.RawMessage, unmarshalFunc) (Block, error)
	validate  func(Block) error
	children  func(Block) []Block
	visuals   func(Block) []Block
	assetSrcs func(Block) []*string
	markdown  func(Block, func(*string))
	topOnly   bool
}

var registry map[string]spec

func init() {
	registry = map[string]spec{
		"section": {
			decode:   decodeLeaf[Section],
			validate: func(b Block) error { return validateSection(b.(*Section)) },
			topOnly:  true,
			markdown: func(b Block, f func(*string)) { f(&b.(*Section).Md) },
		},
		"card": {
			decode:   decodeCard,
			validate: func(b Block) error { return validateCard(b.(*Card)) },
			children: func(b Block) []Block { return b.(*Card).Children },
			topOnly:  true,
			markdown: func(b Block, f func(*string)) { f(&b.(*Card).Summary) },
		},
		"approval": {
			decode:   decodeLeaf[Approval],
			validate: func(b Block) error { return validateApproval(b.(*Approval)) },
			markdown: func(b Block, f func(*string)) { detailMarkdown(b.(*Approval).Detail, f) },
		},
		"choice": {
			decode:   decodeChoice,
			validate: func(b Block) error { return validateChoice(b.(*Choice)) },
			visuals:  func(b Block) []Block { return choiceVisuals(b.(*Choice)) },
			markdown: func(b Block, f func(*string)) { choiceMarkdown(b.(*Choice), f) },
		},
		"draft": {
			decode:   decodeLeaf[Draft],
			validate: func(b Block) error { return validateDraft(b.(*Draft)) },
		},
		"triage": {
			decode:   decodeTriage,
			validate: func(b Block) error { return validateTriage(b.(*Triage)) },
			visuals:  func(b Block) []Block { return triageVisuals(b.(*Triage)) },
			markdown: func(b Block, f func(*string)) { triageMarkdown(b.(*Triage), f) },
		},
		"input": {
			decode:   decodeLeaf[Input],
			validate: func(b Block) error { return validateInput(b.(*Input)) },
		},
		"markdown": {
			decode:   decodeLeaf[Markdown],
			validate: func(b Block) error { return validateMarkdown(b.(*Markdown)) },
			markdown: func(b Block, f func(*string)) { f(&b.(*Markdown).Md) },
		},
		"code": {
			decode:   decodeLeaf[Code],
			validate: func(b Block) error { return validateCode(b.(*Code)) },
		},
		"diff": {
			decode:   decodeLeaf[Diff],
			validate: func(b Block) error { return validateDiff(b.(*Diff)) },
		},
		"diagram": {
			decode:   decodeLeaf[Diagram],
			validate: func(b Block) error { return validateDiagram(b.(*Diagram)) },
		},
		"image": {
			decode:    decodeLeaf[Image],
			validate:  func(b Block) error { return validateImage(b.(*Image)) },
			assetSrcs: func(b Block) []*string { return []*string{&b.(*Image).Src} },
		},
		"table": {
			decode:   decodeLeaf[Table],
			validate: func(b Block) error { return validateTable(b.(*Table)) },
			markdown: func(b Block, f func(*string)) { tableMarkdown(b.(*Table), f) },
		},
		"progress": {
			decode:   decodeLeaf[Progress],
			validate: func(b Block) error { return validateProgress(b.(*Progress)) },
		},
		"chart": {
			decode:   decodeLeaf[Chart],
			validate: func(b Block) error { return validateChart(b.(*Chart)) },
		},
		"term": {
			decode:   decodeLeaf[Term],
			validate: func(b Block) error { return validateTerm(b.(*Term)) },
		},
		"filetree": {
			decode:   decodeLeaf[FileTree],
			validate: func(b Block) error { return validateFileTree(b.(*FileTree)) },
		},
		"record": {
			decode:   decodeLeaf[Record],
			validate: func(b Block) error { return validateRecord(b.(*Record)) },
		},
		"pr": {
			decode:    decodeLeaf[PR],
			validate:  func(b Block) error { return validatePR(b.(*PR)) },
			assetSrcs: func(b Block) []*string { return prAssetSrcs(b.(*PR)) },
			markdown:  func(b Block, f func(*string)) { f(&b.(*PR).Summary) },
		},
		"pr-groups": {
			decode:    decodeLeaf[PRGroups],
			validate:  func(b Block) error { return validatePRGroups(b.(*PRGroups)) },
			assetSrcs: func(b Block) []*string { return prGroupsAssetSrcs(b.(*PRGroups)) },
			markdown:  func(b Block, f func(*string)) { prGroupsMarkdown(b.(*PRGroups), f) },
		},
	}
}

// Children returns the blocks nested one level inside b — a card's children, and
// nil for every other block type.
func Children(b Block) []Block {
	sp := registry[b.BlockType()]
	if sp.children == nil {
		return nil
	}
	return sp.children(b)
}

// Visuals returns the visual leaf blocks carried by b — a choice's per-option
// visuals or a triage's per-item visuals, and nil for every other block type.
func Visuals(b Block) []Block {
	sp := registry[b.BlockType()]
	if sp.visuals == nil {
		return nil
	}
	return sp.visuals(b)
}

func choiceVisuals(c *Choice) []Block {
	var vs []Block
	for i := range c.Options {
		if c.Options[i].Visual != nil {
			vs = append(vs, c.Options[i].Visual)
		}
	}
	return vs
}

func triageVisuals(t *Triage) []Block {
	var vs []Block
	for i := range t.Items {
		if t.Items[i].Visual != nil {
			vs = append(vs, t.Items[i].Visual)
		}
	}
	return vs
}

func detailMarkdown(d *Detail, f func(*string)) {
	if d != nil {
		f(&d.Md)
	}
}

func choiceMarkdown(c *Choice, f func(*string)) {
	for i := range c.Options {
		o := &c.Options[i]
		f(&o.Hint)
		f(&o.Md)
		detailMarkdown(o.Detail, f)
	}
}

func prAssetSrcs(p *PR) []*string {
	if p.Poster == "" {
		return nil
	}
	return []*string{&p.Poster}
}

func prGroupsAssetSrcs(g *PRGroups) []*string {
	var ptrs []*string
	for i := range g.Groups {
		for j := range g.Groups[i].PRs {
			if g.Groups[i].PRs[j].Poster != "" {
				ptrs = append(ptrs, &g.Groups[i].PRs[j].Poster)
			}
		}
	}
	return ptrs
}

func prGroupsMarkdown(g *PRGroups, f func(*string)) {
	for i := range g.Groups {
		gr := &g.Groups[i]
		f(&gr.Summary)
		for j := range gr.PRs {
			r := &gr.PRs[j]
			for _, s := range []*string{&r.Change, &r.Plan, &r.Risk, &r.Review, &r.Blocker, &r.Md} {
				f(s)
			}
		}
	}
}

func triageMarkdown(t *Triage, f func(*string)) {
	for i := range t.Items {
		it := &t.Items[i]
		f(&it.Hint)
		f(&it.Md)
		detailMarkdown(it.Detail, f)
	}
}

func tableMarkdown(t *Table, f func(*string)) {
	for _, row := range t.Rows {
		for k, v := range row {
			f(&v)
			row[k] = v
		}
	}
}

var (
	refTitlePattern = regexp.MustCompile(`ref:([0-9a-f]{64})`)
	htmlComment     = regexp.MustCompile(`(?s)[ \t]*<!--.*?-->`)
)

// DropComments removes HTML comments from the words of b and its nested blocks.
// A comment is for its writer, and not every surface hides one.
func DropComments(b Block) {
	drop := func(words *string) {
		if strings.Contains(*words, "<!--") {
			*words = strings.TrimSpace(htmlComment.ReplaceAllString(*words, ""))
		}
	}
	markdownPtrs(b, drop)
	Walk(b, func(b Block) {
		switch b := b.(type) {
		case *Card:
			drop(&b.Title)
		case *Choice:
			for i := range b.Options {
				drop(&b.Options[i].Label)
				dropFacts(b.Options[i].Facts, drop)
			}
		case *Record:
			dropFacts(b.Facts, drop)
		case *PackBlock:
			var md string
			if json.Unmarshal(b.Fields["md"], &md) != nil {
				return
			}
			drop(&md)
			if raw, err := json.Marshal(md); err == nil {
				b.Fields["md"] = raw
			}
		}
	})
}

func dropFacts(facts []Fact, drop func(*string)) {
	for i := range facts {
		drop(&facts[i].Value)
	}
}

// RefTitle is the link title that marks a markdown link as a resolved reference
// whose hover snippet is the stored asset sha.
func RefTitle(sha string) string { return "ref:" + sha }

// RefShas returns the snippet sha of every resolved reference link in b's
// markdown and its nested blocks' markdown.
func RefShas(b Block) []string {
	var shas []string
	markdownPtrs(b, func(p *string) {
		for _, m := range refTitlePattern.FindAllStringSubmatch(*p, -1) {
			shas = append(shas, m[1])
		}
	})
	return shas
}

// VisitMarkdown calls fn with every non-empty markdown field in b and its
// nested blocks.
func VisitMarkdown(b Block, fn func(string)) {
	markdownPtrs(b, func(p *string) {
		if *p != "" {
			fn(*p)
		}
	})
}

// RewriteMarkdown replaces every non-empty markdown field in b and its nested
// blocks with the result of fn, stopping at and returning the first error.
func RewriteMarkdown(b Block, fn func(string) (string, error)) error {
	var err error
	markdownPtrs(b, func(p *string) {
		if err != nil || *p == "" {
			return
		}
		var v string
		if v, err = fn(*p); err == nil {
			*p = v
		}
	})
	return err
}

func markdownPtrs(b Block, f func(*string)) {
	Walk(b, func(b Block) {
		if sp := registry[b.BlockType()]; sp.markdown != nil {
			sp.markdown(b, f)
		}
	})
}

// AssetKind classifies an asset reference as an image or a video.
type AssetKind int

// AssetImage and AssetVideo distinguish image and video asset references.
const (
	AssetImage AssetKind = iota
	AssetVideo
)

// AssetRefs returns the sha256 digest of every asset:<sha256> reference in b
// and its nested blocks, including media fields inside ui.page pack blocks.
func AssetRefs(b Block) []string {
	var refs []string
	for _, p := range assetSrcPtrs(b) {
		if sha, ok := strings.CutPrefix(*p, "asset:"); ok {
			refs = append(refs, sha)
		}
	}
	Walk(b, func(b Block) {
		if pb, ok := b.(*PackBlock); ok && pb.Type == "ui.page" {
			_ = visitUIPageMedia(pb, func(src string, _ AssetKind) (string, error) {
				if sha, ok := strings.CutPrefix(src, "asset:"); ok {
					refs = append(refs, sha)
				}
				return src, nil
			})
		}
	})
	return refs
}

// RewriteAssetSrcs replaces every asset src in b and its nested blocks,
// including media fields inside ui.page pack blocks, with the result of fn.
func RewriteAssetSrcs(b Block, fn func(string, AssetKind) (string, error)) error {
	for _, p := range assetSrcPtrs(b) {
		v, err := fn(*p, AssetImage)
		if err != nil {
			return err
		}
		*p = v
	}
	var err error
	Walk(b, func(b Block) {
		if err != nil {
			return
		}
		if pb, ok := b.(*PackBlock); ok && pb.Type == "ui.page" {
			err = visitUIPageMedia(pb, fn)
		}
	})
	return err
}

func visitUIPageMedia(pb *PackBlock, fn func(string, AssetKind) (string, error)) error {
	if raw, ok := pb.Fields["blocks"]; ok {
		next, changed, err := rewriteJSONArray(raw, func(item json.RawMessage) (json.RawMessage, bool, error) {
			return rewriteUIPageBlock(item, fn)
		})
		if err != nil {
			return err
		}
		if changed {
			pb.Fields["blocks"] = next
		}
	}
	if raw, ok := pb.Fields["rows"]; ok {
		next, changed, err := rewriteUIPageRows(raw, fn)
		if err != nil {
			return err
		}
		if changed {
			pb.Fields["rows"] = next
		}
	}
	return nil
}

func rewriteUIPageBlock(raw json.RawMessage, fn func(string, AssetKind) (string, error)) (json.RawMessage, bool, error) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return raw, false, nil
	}
	var kind string
	if json.Unmarshal(obj["kind"], &kind) != nil {
		return raw, false, nil
	}
	var changed bool
	var err error
	switch kind {
	case "video", "image":
		changed, err = rewriteMediaKind(obj, kind, fn)
	case "before_after":
		var c1, c2 bool
		c1, err = rewriteObjectSrcField(obj, "before", fn)
		if err == nil {
			c2, err = rewriteObjectSrcField(obj, "after", fn)
		}
		changed = c1 || c2
	case "change":
		changed, err = rewriteMediaArrayField(obj, "media", fn)
	case "path", "progress":
		changed, err = rewriteStepsImageField(obj, "steps", fn)
	default:
		return raw, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !changed {
		return raw, false, nil
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

func rewriteUIPageRows(raw json.RawMessage, fn func(string, AssetKind) (string, error)) (json.RawMessage, bool, error) {
	var scopes map[string]json.RawMessage
	if json.Unmarshal(raw, &scopes) != nil {
		return raw, false, nil
	}
	var changed bool
	for _, k := range slices.Sorted(maps.Keys(scopes)) {
		var scopeObj map[string]json.RawMessage
		if json.Unmarshal(scopes[k], &scopeObj) != nil {
			continue
		}
		prsRaw, ok := scopeObj["prs"]
		if !ok {
			continue
		}
		nextPRs, prsChanged, err := rewriteJSONArray(prsRaw, func(prRaw json.RawMessage) (json.RawMessage, bool, error) {
			var prObj map[string]json.RawMessage
			if json.Unmarshal(prRaw, &prObj) != nil {
				return prRaw, false, nil
			}
			c, err := rewriteMediaArrayField(prObj, "media", fn)
			if err != nil {
				return nil, false, err
			}
			if !c {
				return prRaw, false, nil
			}
			out, err := json.Marshal(prObj)
			return out, true, err
		})
		if err != nil {
			return nil, false, err
		}
		if prsChanged {
			scopeObj["prs"] = nextPRs
			out, err := json.Marshal(scopeObj)
			if err != nil {
				return nil, false, err
			}
			scopes[k] = out
			changed = true
		}
	}
	if !changed {
		return raw, false, nil
	}
	out, err := json.Marshal(scopes)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

func rewriteStepsImageField(obj map[string]json.RawMessage, key string, fn func(string, AssetKind) (string, error)) (bool, error) {
	raw, ok := obj[key]
	if !ok {
		return false, nil
	}
	next, changed, err := rewriteJSONArray(raw, func(item json.RawMessage) (json.RawMessage, bool, error) {
		var step map[string]json.RawMessage
		if json.Unmarshal(item, &step) != nil {
			return item, false, nil
		}
		c, err := rewriteObjectSrcField(step, "image", fn)
		if err != nil {
			return nil, false, err
		}
		if !c {
			return item, false, nil
		}
		out, err := json.Marshal(step)
		return out, true, err
	})
	if err != nil {
		return false, err
	}
	if !changed {
		return false, nil
	}
	obj[key] = next
	return true, nil
}

func rewriteMediaArrayField(obj map[string]json.RawMessage, key string, fn func(string, AssetKind) (string, error)) (bool, error) {
	raw, ok := obj[key]
	if !ok {
		return false, nil
	}
	next, changed, err := rewriteJSONArray(raw, func(item json.RawMessage) (json.RawMessage, bool, error) {
		var m map[string]json.RawMessage
		if json.Unmarshal(item, &m) != nil {
			return item, false, nil
		}
		var kind string
		if json.Unmarshal(m["kind"], &kind) != nil {
			return item, false, nil
		}
		c, err := rewriteMediaKind(m, kind, fn)
		if err != nil {
			return nil, false, err
		}
		if !c {
			return item, false, nil
		}
		out, err := json.Marshal(m)
		return out, true, err
	})
	if err != nil {
		return false, err
	}
	if !changed {
		return false, nil
	}
	obj[key] = next
	return true, nil
}

func rewriteMediaKind(obj map[string]json.RawMessage, kind string, fn func(string, AssetKind) (string, error)) (bool, error) {
	switch kind {
	case "video":
		c1, err := rewriteStringField(obj, "src", AssetVideo, fn)
		if err != nil {
			return false, err
		}
		c2, err := rewriteStringField(obj, "poster", AssetImage, fn)
		if err != nil {
			return false, err
		}
		return c1 || c2, nil
	case "image":
		return rewriteStringField(obj, "src", AssetImage, fn)
	default:
		return false, nil
	}
}

func rewriteObjectSrcField(obj map[string]json.RawMessage, key string, fn func(string, AssetKind) (string, error)) (bool, error) {
	raw, ok := obj[key]
	if !ok {
		return false, nil
	}
	var inner map[string]json.RawMessage
	if json.Unmarshal(raw, &inner) != nil {
		return false, nil
	}
	changed, err := rewriteStringField(inner, "src", AssetImage, fn)
	if err != nil || !changed {
		return false, err
	}
	out, err := json.Marshal(inner)
	if err != nil {
		return false, err
	}
	obj[key] = out
	return true, nil
}

func rewriteStringField(obj map[string]json.RawMessage, key string, kind AssetKind, fn func(string, AssetKind) (string, error)) (bool, error) {
	raw, ok := obj[key]
	if !ok {
		return false, nil
	}
	var cur string
	if json.Unmarshal(raw, &cur) != nil || cur == "" {
		return false, nil
	}
	next, err := fn(cur, kind)
	if err != nil {
		return false, err
	}
	if next == cur {
		return false, nil
	}
	out, err := json.Marshal(next)
	if err != nil {
		return false, err
	}
	obj[key] = out
	return true, nil
}

func rewriteJSONArray(raw json.RawMessage, fn func(json.RawMessage) (json.RawMessage, bool, error)) (json.RawMessage, bool, error) {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return raw, false, nil
	}
	var changed bool
	for i, item := range items {
		next, c, err := fn(item)
		if err != nil {
			return nil, false, err
		}
		if c {
			items[i] = next
			changed = true
		}
	}
	if !changed {
		return raw, false, nil
	}
	out, err := json.Marshal(items)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

// Walk calls fn on b, then depth-first on each of its visuals and children.
func Walk(b Block, fn func(Block)) {
	fn(b)
	for _, v := range Visuals(b) {
		Walk(v, fn)
	}
	for _, child := range Children(b) {
		Walk(child, fn)
	}
}

func assetSrcPtrs(b Block) []*string {
	var ptrs []*string
	Walk(b, func(b Block) {
		if sp := registry[b.BlockType()]; sp.assetSrcs != nil {
			ptrs = append(ptrs, sp.assetSrcs(b)...)
		}
	})
	return ptrs
}
