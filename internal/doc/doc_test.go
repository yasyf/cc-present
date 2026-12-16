package doc_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yasyf/cc-present/internal/doc"
)

func parse(data string) (*doc.Doc, error) {
	var d doc.Doc
	if err := json.Unmarshal([]byte(data), &d); err != nil {
		return nil, err
	}
	return &d, d.Validate(doc.NoPacks)
}

func card(id, children string) string {
	return fmt.Sprintf(`{"id":%q,"type":"card","children":[%s]}`, id, children)
}

func docWith(blocks string) string {
	return fmt.Sprintf(`{"version":1,"title":"T","blocks":[%s]}`, blocks)
}

const richDoc = `{
  "version": 1,
  "title": "Opener approvals",
  "intro": "Review each proposed opener.",
  "stats": [{"label": "Repos", "value": "26"}],
  "submit": {"label": "Apply approved", "note": "Undecided stay as-is."},
  "blocks": [
    {"id": "sec1", "type": "section", "title": "Batch one", "md": "First ten."},
    {"id": "c1", "type": "card", "title": "acme", "flagged": true, "status": "open",
     "chips": [{"label": "demo", "tone": "demo"}, {"label": "flagged", "tone": "flag"}],
     "children": [
       {"id": "a1", "type": "approval", "prompt": "Use this opener?"},
       {"id": "ch1", "type": "choice", "prompt": "Pick a variant", "multi": true,
        "options": [{"id": "o1", "label": "Terse", "md": "A terse line."}, {"id": "o2", "label": "Warm"}]},
       {"id": "in1", "type": "input", "label": "Notes", "placeholder": "optional", "multiline": true},
       {"id": "md1", "type": "markdown", "md": "Was: old opener", "struck": true},
       {"id": "cd1", "type": "code", "lang": "go", "code": "package main", "title": "main.go"},
       {"id": "df1", "type": "diff", "diff": "@@ -1 +1 @@\n-a\n+b", "title": "README.md"},
       {"id": "img1", "type": "image", "src": "asset:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "alt": "logo", "caption": "the mark"},
       {"id": "tb1", "type": "table", "columns": [{"key": "k", "label": "Key", "align": "right"}], "rows": [{"k": "v"}]},
       {"id": "pr1", "type": "progress", "label": "Drafting", "value": 3, "max": 10, "state": "active"}
     ]}
  ]
}`

func TestValidate(t *testing.T) {
	bigData := "data:image/png;base64," + strings.Repeat("A", doc.MaxDataURIBytes)
	okData := "data:image/png;base64," + strings.Repeat("A", 100)
	bigMd := strings.Repeat("x", doc.MaxDocBytes+1)
	bigSource := strings.Repeat("x", doc.MaxDiagramBytes+1)
	bigOutput := strings.Repeat("x", doc.MaxTermBytes+1)
	bigDraft := strings.Repeat("x", doc.MaxDraftBytes+1)

	manySeries := make([]string, doc.MaxChartSeries+1)
	for i := range manySeries {
		manySeries[i] = fmt.Sprintf(`{"label":"s%d","values":[1]}`, i)
	}
	overSeriesChart := fmt.Sprintf(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[%s]}`, strings.Join(manySeries, ","))

	manyCats := make([]string, doc.MaxChartPoints+1)
	manyVals := make([]string, doc.MaxChartPoints+1)
	for i := range manyCats {
		manyCats[i] = fmt.Sprintf(`"c%d"`, i)
		manyVals[i] = "1"
	}
	overPointsChart := fmt.Sprintf(`{"id":"cht1","type":"chart","kind":"bar","categories":[%s],"series":[{"label":"S","values":[%s]}]}`, strings.Join(manyCats, ","), strings.Join(manyVals, ","))

	manyEntries := make([]string, doc.MaxTreeEntries+1)
	for i := range manyEntries {
		manyEntries[i] = fmt.Sprintf(`{"path":"f%d"}`, i)
	}
	overEntriesTree := fmt.Sprintf(`{"id":"ft1","type":"filetree","entries":[%s]}`, strings.Join(manyEntries, ","))

	manyFacts := make([]string, doc.MaxRecordFacts+1)
	for i := range manyFacts {
		manyFacts[i] = fmt.Sprintf(`{"label":"L%d","value":"v"}`, i)
	}
	overFactsRecord := fmt.Sprintf(`{"id":"rec1","type":"record","facts":[%s]}`, strings.Join(manyFacts, ","))

	seriesJSON := func(n int) string {
		s := make([]string, n)
		for i := range s {
			s[i] = fmt.Sprintf(`{"label":"s%d","values":[1]}`, i)
		}
		return strings.Join(s, ",")
	}
	atSeriesChart := fmt.Sprintf(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[%s]}`, seriesJSON(doc.MaxChartSeries))

	atCats := make([]string, doc.MaxChartPoints)
	atVals := make([]string, doc.MaxChartPoints)
	for i := range atCats {
		atCats[i] = fmt.Sprintf(`"c%d"`, i)
		atVals[i] = "1"
	}
	atPointsChart := fmt.Sprintf(`{"id":"cht1","type":"chart","kind":"bar","categories":[%s],"series":[{"label":"S","values":[%s]}]}`, strings.Join(atCats, ","), strings.Join(atVals, ","))

	atEntries := make([]string, doc.MaxTreeEntries)
	for i := range atEntries {
		atEntries[i] = fmt.Sprintf(`{"path":"f%d"}`, i)
	}
	atEntriesTree := fmt.Sprintf(`{"id":"ft1","type":"filetree","entries":[%s]}`, strings.Join(atEntries, ","))

	atFacts := make([]string, doc.MaxRecordFacts)
	for i := range atFacts {
		atFacts[i] = fmt.Sprintf(`{"label":"L%d","value":"v"}`, i)
	}
	atFactsRecord := fmt.Sprintf(`{"id":"rec1","type":"record","facts":[%s]}`, strings.Join(atFacts, ","))

	chipsJSON := func(n int) string {
		cs := make([]string, n)
		for i := range cs {
			cs[i] = fmt.Sprintf(`{"label":"c%d"}`, i)
		}
		return strings.Join(cs, ",")
	}
	linksJSON := func(n int) string {
		ls := make([]string, n)
		for i := range ls {
			ls[i] = fmt.Sprintf(`{"label":"l%d","url":"https://x.com/%d"}`, i, i)
		}
		return strings.Join(ls, ",")
	}
	atChipsRecord := fmt.Sprintf(`{"id":"rec1","type":"record","chips":[%s],"facts":[{"label":"L","value":"x"}]}`, chipsJSON(doc.MaxRecordChips))
	overChipsRecord := fmt.Sprintf(`{"id":"rec1","type":"record","chips":[%s],"facts":[{"label":"L","value":"x"}]}`, chipsJSON(doc.MaxRecordChips+1))
	atLinksRecord := fmt.Sprintf(`{"id":"rec1","type":"record","links":[%s],"facts":[{"label":"L","value":"x"}]}`, linksJSON(doc.MaxRecordLinks))
	overLinksRecord := fmt.Sprintf(`{"id":"rec1","type":"record","links":[%s],"facts":[{"label":"L","value":"x"}]}`, linksJSON(doc.MaxRecordLinks+1))

	deepPath := strings.Repeat("a/", doc.MaxTreeDepth) + "b"      // MaxTreeDepth+1 segments
	atDepthPath := strings.Repeat("a/", doc.MaxTreeDepth-1) + "b" // MaxTreeDepth segments
	deepTree := fmt.Sprintf(`{"id":"ft1","type":"filetree","entries":[{"path":%q}]}`, deepPath)
	atDepthTree := fmt.Sprintf(`{"id":"ft1","type":"filetree","entries":[{"path":%q}]}`, atDepthPath)

	triageItems := func(n int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = fmt.Sprintf(`{"id":"i%d","label":"L%d"}`, i, i)
		}
		return strings.Join(items, ",")
	}
	overItemsTriage := fmt.Sprintf(`{"id":"tr1","type":"triage","items":[%s]}`, triageItems(doc.MaxTriageItems+1))
	atItemsTriage := fmt.Sprintf(`{"id":"tr1","type":"triage","items":[%s]}`, triageItems(doc.MaxTriageItems))

	tests := []struct {
		name    string
		doc     string
		wantErr string
	}{
		{"happy path rich doc", richDoc, ""},
		{"empty card children", docWith(card("c1", "")), ""},
		{"table with no rows", docWith(card("c1", `{"id":"t1","type":"table","columns":[{"key":"k","label":"K"}],"rows":[]}`)), ""},
		{"https image", docWith(card("c1", `{"id":"i1","type":"image","src":"https://x/y.png","alt":"a"}`)), ""},
		{"small data uri image", docWith(card("c1", fmt.Sprintf(`{"id":"i1","type":"image","src":%q,"alt":"a"}`, okData))), ""},
		{"leaf at top level", docWith(`{"id":"m1","type":"markdown","md":"hi"}`), ""},

		{"version not 1", `{"version":2,"title":"T","blocks":[]}`, "version must be 1"},
		{"empty title", `{"version":1,"title":"","blocks":[]}`, "title must not be empty"},
		{"presentation focus", `{"version":1,"title":"T","presentation":"focus","blocks":[]}`, ""},
		{"presentation board", `{"version":1,"title":"T","presentation":"board","blocks":[]}`, ""},
		{"presentation empty", `{"version":1,"title":"T","presentation":"","blocks":[]}`, "presentation must be"},
		{"presentation junk", `{"version":1,"title":"T","presentation":"carousel","blocks":[]}`, "presentation must be"},
		{"unknown block type", docWith(`{"id":"x1","type":"frobnicate"}`), `unknown type "frobnicate"`},
		{"empty block id", docWith(`{"id":"","type":"section","title":"S"}`), "block id must not be empty"},
		{"duplicate top-level id", docWith(`{"id":"d","type":"section","title":"A"},{"id":"d","type":"section","title":"B"}`), `duplicate block id "d"`},
		{"duplicate child vs card id", docWith(card("c1", `{"id":"c1","type":"markdown","md":"m"}`)), `duplicate block id "c1"`},
		{"card nested in card", docWith(card("c1", card("c2", ""))), `may not be a card`},
		{"section nested in card", docWith(card("c1", `{"id":"s2","type":"section","title":"S"}`)), `may not be a section`},

		{"section missing title", docWith(`{"id":"s1","type":"section"}`), "title must not be empty"},
		{"input missing label", docWith(card("c1", `{"id":"in1","type":"input"}`)), "label must not be empty"},
		{"markdown missing md", docWith(card("c1", `{"id":"m1","type":"markdown"}`)), "md must not be empty"},
		{"code missing lang", docWith(card("c1", `{"id":"cd1","type":"code","code":"x"}`)), "lang must not be empty"},
		{"code missing code", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go"}`)), "code must not be empty"},
		{"code src filled", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","src":"cmd/main.go","lines":"3-5","start":3,"code":"a\nb\nc","highlight":"3,4-5","pins":[{"line":4,"title":"here","tone":"warn"}],"sha":"abc1234+wt"}`)), ""},
		{"code start without src", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","start":10,"code":"a\nb","highlight":"11","pins":[{"line":10,"title":"t"}]}`)), ""},
		{"code src unfilled", docWith(card("c1", `{"id":"cd1","type":"code","src":"main.go"}`)), `src "main.go" is unfilled; it is filled by push/update-block/start --doc`},
		{"code src absolute", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","src":"/etc/passwd"}`)), "must be relative"},
		{"code src dot segment", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","src":"../x.go"}`)), "empty or dot segment"},
		{"code lines without src", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","lines":"1"}`)), "lines requires src"},
		{"code sha without src", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","sha":"abc1234"}`)), "sha requires src"},
		{"code bad sha", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","src":"a.go","sha":"main"}`)), `sha "main" must be a hex commit`},
		{"code bad lines", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","src":"a.go","lines":"5-2"}`)), "ends before it starts"},
		{"code lines mismatch code", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","src":"a.go","lines":"1-2"}`)), `lines "1-2" spans 2 lines but code has 1`},
		{"code start mismatch lines", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","src":"a.go","lines":"4","start":3}`)), `start 3 must match lines "4"`},
		{"code negative start", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","start":-1}`)), "start -1 must be between 1 and 1000000"},
		{"code highlight out of range", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"a\nb","start":5,"highlight":"5-7"}`)), `highlight "5-7" falls outside lines 5-6`},
		{"code start past the line cap", docWith(card("c1", `{"id":"cd1","type":"code","lang":"text","code":"x","start":9007199254740992,"highlight":"9007199254740992"}`)), "start 9007199254740992 must be between 1 and 1000000"},
		{"code highlight past the line cap", docWith(card("c1", `{"id":"cd1","type":"code","lang":"text","code":"x","highlight":"1000001"}`)), `line range "1000001" exceeds line 1000000`},
		{"code lines past the line cap", docWith(card("c1", `{"id":"cd1","type":"code","lang":"text","code":"x","src":"a.txt","lines":"1000001"}`)), `line range "1000001" exceeds line 1000000`},
		{"code highlight malformed", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","highlight":"one"}`)), "must look like 40 or 40-72"},
		{"code pin out of range", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","pins":[{"line":2,"title":"t"}]}`)), "pin on line 2 falls outside lines 1-1"},
		{"code pin missing title", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","pins":[{"line":1}]}`)), "pin on line 1: title must not be empty"},
		{"code pin bad tone", docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"x","pins":[{"line":1,"title":"t","tone":"flag"}]}`)), `tone must be default, good, warn, or bad, got "flag"`},
		{"option visual code src unfilled", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"code","src":"a.go"}}]}`)), `code "v1": src "a.go" is unfilled`},
		{"diff missing diff", docWith(card("c1", `{"id":"df1","type":"diff"}`)), "diff must not be empty"},

		{"image missing alt", docWith(card("c1", `{"id":"i1","type":"image","src":"https://x/y.png"}`)), "alt must not be empty"},
		{"image bad scheme", docWith(card("c1", `{"id":"i1","type":"image","src":"ftp://x","alt":"a"}`)), "src must be https"},
		{"image bad asset sha", docWith(card("c1", `{"id":"i1","type":"image","src":"asset:zzz","alt":"a"}`)), "asset src must be"},
		{"image data uri too big", docWith(card("c1", fmt.Sprintf(`{"id":"i1","type":"image","src":%q,"alt":"a"}`, bigData))), "data URI is"},

		{"table no columns", docWith(card("c1", `{"id":"t1","type":"table","columns":[],"rows":[]}`)), "at least one column"},
		{"table column missing key", docWith(card("c1", `{"id":"t1","type":"table","columns":[{"key":"","label":"K"}],"rows":[]}`)), "column key must not be empty"},
		{"table column missing label", docWith(card("c1", `{"id":"t1","type":"table","columns":[{"key":"k","label":""}],"rows":[]}`)), "label must not be empty"},
		{"table bad align", docWith(card("c1", `{"id":"t1","type":"table","columns":[{"key":"k","label":"K","align":"center"}],"rows":[]}`)), "invalid align"},

		{"progress max zero", docWith(card("c1", `{"id":"p1","type":"progress","label":"L","value":0,"max":0}`)), "max must be > 0"},
		{"progress value out of range", docWith(card("c1", `{"id":"p1","type":"progress","label":"L","value":5,"max":3}`)), "out of range"},
		{"progress missing label", docWith(card("c1", `{"id":"p1","type":"progress","value":1,"max":3}`)), "label must not be empty"},
		{"progress bad state", docWith(card("c1", `{"id":"p1","type":"progress","label":"L","value":1,"max":3,"state":"paused"}`)), "invalid state"},

		{"choice no options", docWith(card("c1", `{"id":"ch1","type":"choice","options":[]}`)), "at least one option"},
		{"choice duplicate option id", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A"},{"id":"o","label":"B"}]}`)), `duplicate option id "o"`},
		{"choice option missing id", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"","label":"A"}]}`)), "option id must not be empty"},
		{"choice option missing label", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":""}]}`)), "label must not be empty"},
		{"choice option with hint", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","hint":"a few words"}]}`)), ""},
		{"choice option hint with newline", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","hint":"line1\nline2"}]}`)), "hint must be a single line"},

		{"choice option with facts and detail", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","facts":[{"label":"Cost","value":"$5/mo","tone":"good"},{"value":"no label"}],"detail":{"pros":["fast","cheap"],"cons":["locks in"],"md":"Full rationale.","mode":"modal"}}]}`)), ""},
		{"choice option nil detail omitted facts", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A"}]}`)), ""},
		{"fact empty value", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","facts":[{"label":"Cost","value":""}]}]}`)), `choice "ch1": option "o": fact value must not be empty`},
		{"fact value with newline", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","facts":[{"value":"line1\nline2"}]}]}`)), "fact value must be a single line"},
		{"fact label with newline", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","facts":[{"label":"a\nb","value":"x"}]}]}`)), "fact label must be a single line"},
		{"fact bad tone", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","facts":[{"value":"x","tone":"loud"}]}]}`)), `fact tone must be default, good, warn, or bad, got "loud"`},
		{"detail all empty", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","detail":{}}]}`)), `choice "ch1": option "o": detail must set at least one of pros, cons, or md`},
		{"detail empty pro", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","detail":{"pros":[""]}}]}`)), "detail pro must not be empty"},
		{"detail pro with newline", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","detail":{"pros":["a\nb"]}}]}`)), "detail pro must be a single line"},
		{"detail empty con", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","detail":{"cons":[""]}}]}`)), "detail con must not be empty"},
		{"detail con with newline", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","detail":{"cons":["a\nb"]}}]}`)), "detail con must be a single line"},
		{"detail bad mode", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o","label":"A","detail":{"md":"x","mode":"popover"}}]}`)), `detail mode must be inline or modal, got "popover"`},

		{"approval with detail", docWith(card("c1", `{"id":"a1","type":"approval","prompt":"OK?","detail":{"pros":["safe"],"md":"why"}}`)), ""},
		{"approval nil detail", docWith(card("c1", `{"id":"a1","type":"approval","prompt":"OK?"}`)), ""},
		{"approval all-empty detail", docWith(card("c1", `{"id":"a1","type":"approval","detail":{}}`)), `approval "a1": detail must set at least one of pros, cons, or md`},
		{"approval detail bad mode", docWith(card("c1", `{"id":"a1","type":"approval","detail":{"md":"x","mode":"popover"}}`)), `approval "a1": detail mode must be inline or modal, got "popover"`},

		{"card with summary", docWith(`{"id":"c1","type":"card","summary":"One crisp line.","children":[]}`), ""},
		{"card summary with newline", docWith(`{"id":"c1","type":"card","summary":"line1\nline2","children":[]}`), "summary must be a single line"},
		{"card bad status", docWith(`{"id":"c1","type":"card","status":"pending","children":[]}`), "invalid status"},
		{"card with two prompted decisions", docWith(`{"id":"c1","type":"card","children":[{"id":"a1","type":"approval","prompt":"Ship?"},{"id":"ch1","type":"choice","prompt":"Which window?","options":[{"id":"o","label":"A"}]}]}`), ""},
		{"card with an unprompted second decision", docWith(`{"id":"c1","type":"card","children":[{"id":"a1","type":"approval","prompt":"Ship?"},{"id":"ch1","type":"choice","options":[{"id":"o","label":"A"}]}]}`), `card "c1": choice "ch1" needs a prompt`},
		{"card bad chip tone", docWith(`{"id":"c1","type":"card","chips":[{"label":"x","tone":"loud"}],"children":[]}`), "invalid chip tone"},

		{"diagram at top level", docWith(`{"id":"dg1","type":"diagram","kind":"mermaid","source":"graph TD; A-->B"}`), ""},
		{"diagram in card with title", docWith(card("c1", `{"id":"dg1","type":"diagram","kind":"mermaid","source":"graph LR; A-->B","title":"Flow"}`)), ""},
		{"diagram bad kind", docWith(card("c1", `{"id":"dg1","type":"diagram","kind":"d2","source":"x"}`)), "kind must be mermaid"},
		{"diagram empty source", docWith(card("c1", `{"id":"dg1","type":"diagram","kind":"mermaid","source":""}`)), "source must not be empty"},
		{"diagram oversized source", docWith(card("c1", fmt.Sprintf(`{"id":"dg1","type":"diagram","kind":"mermaid","source":%q}`, bigSource))), "exceeds"},
		{"diagram multiline title", docWith(card("c1", `{"id":"dg1","type":"diagram","kind":"mermaid","source":"x","title":"a\nb"}`)), "title must be a single line"},

		{"choice one recommended single-select", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","recommended":true},{"id":"o2","label":"B"}]}`)), ""},
		{"choice recommended label says recommended", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A (Recommended)","recommended":true},{"id":"o2","label":"B"}]}`)), "label repeats \"recommended\""},
		{"choice two recommended single-select", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","recommended":true},{"id":"o2","label":"B","recommended":true}]}`)), "at most one recommended"},
		{"option build branch", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","recommended":true,"build":{"repo":"yasyf/cc-present","branch":"faster-boards"}},{"id":"o2","label":"B"}]}`)), ""},
		{"option build nothing to build", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","recommended":true,"build":{"none":"a process pick"}},{"id":"o2","label":"B"}]}`)), ""},
		{"option build branch and none", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","build":{"repo":"a/b","branch":"x","none":"why"}}]}`)), "never both"},
		{"option build bare repo", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","build":{"repo":"cc-present","branch":"x"}}]}`)), "name the repo as OWNER/NAME"},
		{"option build no branch", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","build":{"repo":"a/b"}}]}`)), "name the repo as OWNER/NAME"},
		{"option approves a PR at a head", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"Approve","approves":{"repo":"o/r","number":7,"head":"abc1234"}},{"id":"o2","label":"Hold"}]}`)), ""},
		{"option approves no head", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"Approve","approves":{"repo":"o/r","number":7}}]}`)), "the commit it approves"},
		{"option approves no number", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"Approve","approves":{"repo":"o/r","head":"abc1234"}}]}`)), "the commit it approves"},
		{"option approves a bare repo", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"Approve","approves":{"repo":"r","number":7,"head":"abc1234"}}]}`)), "the commit it approves"},
		{"choice two recommended multi-select", docWith(card("c1", `{"id":"ch1","type":"choice","multi":true,"options":[{"id":"o1","label":"A","recommended":true},{"id":"o2","label":"B","recommended":true}]}`)), ""},

		{"option visual code", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"code","lang":"go","code":"x"}}]}`)), ""},
		{"option visual diagram", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"diagram","kind":"mermaid","source":"graph TD; A-->B"}}]}`)), ""},
		{"option visual disallowed type", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"approval"}}]}`)), "not an allowed visual"},
		{"option visual unknown type", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"frobnicate"}}]}`)), `unknown type "frobnicate"`},
		{"option visual invalid leaf", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"diagram","kind":"d2","source":"x"}}]}`)), "kind must be mermaid"},
		{"duplicate id via visual", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"ch1","type":"code","lang":"go","code":"x"}}]}`)), `duplicate block id "ch1"`},

		{"card empty chip label rejected", docWith(`{"id":"c1","type":"card","chips":[{"label":""}],"children":[]}`), "chip label must not be empty"},

		{"chart valid bar top-level", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["Q1","Q2"],"series":[{"label":"Rev","values":[10,20]}]}`), ""},
		{"chart valid line with title and unit", docWith(card("c1", `{"id":"cht1","type":"chart","kind":"line","title":"Latency","unit":"ms","categories":["a","b"],"series":[{"label":"p50","values":[1.5,2.5]},{"label":"p99","values":[3,4]}]}`)), ""},
		{"chart negative values allowed", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a","b"],"series":[{"label":"Delta","values":[-5,3]}]}`), ""},
		{"chart bad kind", docWith(`{"id":"cht1","type":"chart","kind":"donut","categories":["a"],"series":[{"label":"S","values":[1]}]}`), "kind must be bar or line"},
		{"chart ragged series", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a","b"],"series":[{"label":"S","values":[1]}]}`), "one per category"},
		{"chart empty categories", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":[],"series":[{"label":"S","values":[]}]}`), "at least one category"},
		{"chart empty series", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[]}`), "at least one series"},
		{"chart empty series label", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[{"label":"","values":[1]}]}`), "series label must not be empty"},
		{"chart duplicate series label", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[{"label":"S","values":[1]},{"label":"S","values":[2]}]}`), "duplicate series label"},
		{"chart empty category", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a",""],"series":[{"label":"S","values":[1,2]}]}`), "category must not be empty"},
		{"chart duplicate category", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a","a"],"series":[{"label":"S","values":[1,2]}]}`), "duplicate category"},
		{"chart over series cap", docWith(overSeriesChart), "exceeds"},
		{"chart over points cap", docWith(overPointsChart), "exceeds"},
		{"chart at series cap accepted", docWith(atSeriesChart), ""},
		{"chart at points cap accepted", docWith(atPointsChart), ""},
		{"chart value magnitude too large", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[{"label":"S","values":[1e16]}]}`), "magnitude must be 0 or within"},
		{"chart value magnitude too small", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[{"label":"S","values":[1e-16]}]}`), "magnitude must be 0 or within"},
		{"chart value magnitude at bounds accepted", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a","b"],"series":[{"label":"S","values":[1e15,1e-15]}]}`), ""},
		{"chart zero value accepted", docWith(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[{"label":"S","values":[0]}]}`), ""},
		{"chart title with carriage return", docWith(`{"id":"cht1","type":"chart","kind":"bar","title":"a\rb","categories":["a"],"series":[{"label":"S","values":[1]}]}`), "title must be a single line"},

		{"term valid", docWith(`{"id":"tm1","type":"term","command":"go test ./...","output":"ok","title":"Tests"}`), ""},
		{"term output empty", docWith(`{"id":"tm1","type":"term","output":""}`), "output must not be empty"},
		{"term multiline command", docWith(`{"id":"tm1","type":"term","command":"line1\nline2","output":"x"}`), "command must be a single line"},
		{"term multiline title", docWith(`{"id":"tm1","type":"term","output":"x","title":"a\nb"}`), "title must be a single line"},
		{"term output too big", docWith(fmt.Sprintf(`{"id":"tm1","type":"term","output":%q}`, bigOutput)), "exceeds"},

		{"filetree valid", docWith(`{"id":"ft1","type":"filetree","title":"Changes","entries":[{"path":"cmd/main.go","badge":"added","note":"new entrypoint"},{"path":"internal/doc/doc.go","badge":"modified"}]}`), ""},
		{"filetree empty entries", docWith(`{"id":"ft1","type":"filetree","entries":[]}`), "at least one entry"},
		{"filetree dotdot segment", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"a/../b"}]}`), "empty or dot segment"},
		{"filetree absolute path", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"/a/b"}]}`), "must be relative"},
		{"filetree trailing slash", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"a/b/"}]}`), "must not end with a slash"},
		{"filetree duplicate path", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"a/b"},{"path":"a/b"}]}`), "duplicate path"},
		{"filetree bad badge", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"a","badge":"renamed"}]}`), "invalid badge"},
		{"filetree multiline note", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"a","note":"x\ny"}]}`), "note must be a single line"},
		{"filetree over entries cap", docWith(overEntriesTree), "exceeds"},
		{"filetree at entries cap accepted", docWith(atEntriesTree), ""},
		{"filetree path too deep", docWith(deepTree), "exceeds depth"},
		{"filetree path at max depth accepted", docWith(atDepthTree), ""},
		{"filetree windows drive path rejected", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"C:/Users/x/file.txt"}]}`), "must be relative"},
		{"filetree backslash path rejected", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"a\\b"}]}`), "must use forward slashes"},
		{"filetree note with carriage return", docWith(`{"id":"ft1","type":"filetree","entries":[{"path":"a","note":"x\ry"}]}`), "note must be a single line"},

		{"record valid", docWith(`{"id":"rec1","type":"record","title":"AA123","chips":[{"label":"Nonstop","tone":"flag"}],"facts":[{"label":"Cabin","value":"Business","tone":"good"},{"label":"Miles","value":"70k"}],"links":[{"label":"Book","url":"https://example.com/book"}]}`), ""},
		{"record missing facts", docWith(`{"id":"rec1","type":"record","facts":[]}`), "at least one fact"},
		{"record label-less fact rejected", docWith(`{"id":"rec1","type":"record","facts":[{"value":"x"}]}`), "fact label must not be empty"},
		{"record duplicate fact labels accepted", docWith(`{"id":"rec1","type":"record","facts":[{"label":"L","value":"a"},{"label":"L","value":"b"}]}`), ""},
		{"record empty chip label rejected", docWith(`{"id":"rec1","type":"record","chips":[{"label":""}],"facts":[{"label":"L","value":"x"}]}`), "chip label must not be empty"},
		{"record empty link label rejected", docWith(`{"id":"rec1","type":"record","facts":[{"label":"L","value":"x"}],"links":[{"label":"","url":"https://x.com"}]}`), "link label must not be empty"},
		{"record http link rejected", docWith(`{"id":"rec1","type":"record","facts":[{"label":"L","value":"x"}],"links":[{"label":"Book","url":"http://x.com"}]}`), "must be https"},
		{"record relative link rejected", docWith(`{"id":"rec1","type":"record","facts":[{"label":"L","value":"x"}],"links":[{"label":"Book","url":"/path"}]}`), "must be https"},
		{"record javascript link rejected", docWith(`{"id":"rec1","type":"record","facts":[{"label":"L","value":"x"}],"links":[{"label":"Book","url":"javascript:alert(1)"}]}`), "must be https"},
		{"record over facts cap", docWith(overFactsRecord), "exceeds"},
		{"record at facts cap accepted", docWith(atFactsRecord), ""},
		{"record at chips cap accepted", docWith(atChipsRecord), ""},
		{"record over chips cap", docWith(overChipsRecord), "exceeds"},
		{"record at links cap accepted", docWith(atLinksRecord), ""},
		{"record over links cap", docWith(overLinksRecord), "exceeds"},
		{"record link out-of-range port rejected", docWith(`{"id":"rec1","type":"record","facts":[{"label":"L","value":"x"}],"links":[{"label":"Book","url":"https://example.com:99999"}]}`), "invalid port"},
		{"record link valid explicit port accepted", docWith(`{"id":"rec1","type":"record","facts":[{"label":"L","value":"x"}],"links":[{"label":"Book","url":"https://example.com:8443/x"}]}`), ""},
		{"record link port-only authority rejected", docWith(`{"id":"rec1","type":"record","facts":[{"label":"L","value":"x"}],"links":[{"label":"Book","url":"https://:443/path"}]}`), "must be https with a host"},
		{"record title with carriage return", docWith(`{"id":"rec1","type":"record","title":"a\rb","facts":[{"label":"L","value":"x"}]}`), "title must be a single line"},
		{"pr valid", docWith(`{"id":"pr1","type":"pr","repo":"yasyf/cc-present","number":8,"title":"Bump cc-interact","summary":"Why it is here.","files":["go.mod","internal/*.go"]}`), ""},
		{"pr card child", docWith(card("c1", `{"id":"pr1","type":"pr","repo":"yasyf/cc-present","number":8}`)), ""},
		{"pr missing number", docWith(`{"id":"pr1","type":"pr","repo":"yasyf/cc-present"}`), `pr "pr1": number must be a positive integer`},
		{"pr asked at a head", docWith(`{"id":"pr1","type":"pr","repo":"yasyf/cc-present","number":8,"head":"713f07d"}`), ""},
		{"pr head not a sha", docWith(`{"id":"pr1","type":"pr","repo":"yasyf/cc-present","number":8,"head":"main"}`), `pr "pr1": head must be a 7 to 40 character lowercase hex sha`},
		{"pr missing repo", docWith(`{"id":"pr1","type":"pr","number":8}`), `pr "pr1": repo must be owner/name`},
		{"pr repo without owner", docWith(`{"id":"pr1","type":"pr","repo":"cc-present","number":8}`), "repo must be owner/name"},
		{"pr multiline title", docWith(`{"id":"pr1","type":"pr","repo":"a/b","number":1,"title":"a\nb"}`), "title must be a single line"},
		{"pr bad files glob", docWith(`{"id":"pr1","type":"pr","repo":"a/b","number":1,"files":["["]}`), `files pattern "[" is not a valid glob`},
		{"pr empty files pattern", docWith(`{"id":"pr1","type":"pr","repo":"a/b","number":1,"files":[""]}`), "is not a valid glob"},
		{"pr unknown field", docWith(`{"id":"pr1","type":"pr","repo":"a/b","number":1,"state":"open"}`), "state"},
		{"pr-groups valid", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","md":"Full text.\n\nSecond paragraph.","carried":["def5678"],"files":["web/src"]}]}]}`), ""},
		{"pr-groups slack thread", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","slack":"1792842193.708029","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), ""},
		{"pr-groups slack unbound", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","slack":"","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), ""},
		{"pr-groups slack permalink", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","slack":"https://x.slack.com/archives/D1/p1792842193708029","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), "slack must be the ts of a Slack DM message"},
		{"pr-groups card child", docWith(card("c1", `{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`)), ""},
		{"pr-groups missing repo", docWith(`{"id":"pg1","type":"pr-groups","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), "pr-groups \"pg1\": repo must be owner/name"},
		{"pr-groups no groups", docWith(`{"id":"pg1","type":"pr-groups","repo":"a/b","groups":[]}`), "at least one group"},
		{"pr-groups empty group", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"S.","prs":[]}]}`), "group \"g1\" must have at least one pull request"},
		{"pr-groups duplicate group id", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]},{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":9,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), "duplicate group id \"g1\""},
		{"pr-groups group without summary", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), "summary must be one non-empty line"},
		{"pr-groups duplicate number across groups", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]},{"id":"g2","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), "#8 appears more than once"},
		{"pr-groups short head", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc12","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), "head must be a 7 to 40 character lowercase hex sha"},
		{"pr-groups bad carried head", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","carried":["XYZ1234"]}]}]}`), "carried head must be"},
		{"pr-groups row without its lines", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","review":"Approved, CI green."}]}]}`), ""},
		{"pr-groups missing review", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","blocker":"Nothing."}]}]}`), "#8 review must not be empty"},
		{"pr-groups multiline change", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"a\nb","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), "#8 change must be a single line"},
		{"pr-groups bad files glob", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","files":["["]}]}]}`), "files pattern \"[\" is not a valid glob"},
		{"pr-groups stack row", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","stack":[{"number":6,"head":"def5678"},{"number":7,"head":"0123456"}]}]}]}`), ""},
		{"pr-groups stack member also a row", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","stack":[{"number":6,"head":"def5678"}]},{"number":6,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing."}]}]}`), "#6 appears more than once"},
		{"pr-groups stack member is its own row", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","stack":[{"number":8,"head":"def5678"}]}]}]}`), "#8 appears more than once"},
		{"pr-groups stack member bad head", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","stack":[{"number":6,"head":"XYZ"}]}]}]}`), "#8 stack #6 head must be"},
		{"pr-groups stack member bad number", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","stack":[{"number":0,"head":"def5678"}]}]}]}`), "#8 stack: number must be a positive integer"},
		{"pr-groups unknown row field", docWith(`{"id":"pg1","type":"pr-groups","repo":"yasyf/cc-present","groups":[{"id":"g1","title":"Group","summary":"Changes Y for users.","prs":[{"number":8,"head":"abc1234","title":"Bump","change":"Users see X.","plan":"Matches the plan.","risk":"Low.","review":"Approved, CI green.","blocker":"Nothing.","state":"open"}]}]}`), "state"},
		{"term command with carriage return", docWith(`{"id":"tm1","type":"term","command":"first\rsecond","output":"x"}`), "command must be a single line"},

		{"option visual chart", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"chart","kind":"bar","categories":["a"],"series":[{"label":"S","values":[1]}]}}]}`)), ""},
		{"option visual term", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"term","output":"ok"}}]}`)), ""},
		{"option visual filetree", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"filetree","entries":[{"path":"a"}]}}]}`)), ""},
		{"option visual record", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"record","facts":[{"label":"L","value":"x"}]}}]}`)), ""},
		{"option visual error names new types", docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"approval"}}]}`)), "chart, term, filetree, record"},

		{"draft valid", docWith(card("c1", `{"id":"dr1","type":"draft","lang":"markdown","text":"Body line."}`)), ""},
		{"draft top-level with title", docWith(`{"id":"dr1","type":"draft","lang":"go","text":"package main","title":"main.go"}`), ""},
		{"draft missing lang", docWith(card("c1", `{"id":"dr1","type":"draft","text":"Body."}`)), "lang must not be empty"},
		{"draft empty text", docWith(card("c1", `{"id":"dr1","type":"draft","lang":"markdown","text":""}`)), "text must not be empty"},
		{"draft oversize text", docWith(card("c1", fmt.Sprintf(`{"id":"dr1","type":"draft","lang":"markdown","text":%q}`, bigDraft))), "text is"},
		{"draft multiline title", docWith(card("c1", `{"id":"dr1","type":"draft","lang":"markdown","text":"Body.","title":"a\nb"}`)), "title must be a single line"},
		{"draft carriage-return title", docWith(card("c1", `{"id":"dr1","type":"draft","lang":"markdown","text":"Body.","title":"a\rb"}`)), "title must be a single line"},

		{"triage valid", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"First"}]}`)), ""},
		{"triage top-level with prompt and allowNotes", docWith(`{"id":"tr1","type":"triage","prompt":"Sort these","allowNotes":false,"items":[{"id":"i1","label":"First","hint":"a note"}]}`), ""},
		{"triage allowNotes omitted defaults", docWith(`{"id":"tr1","type":"triage","items":[{"id":"i1","label":"First"}]}`), ""},
		{"triage item full", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"First","md":"detail","facts":[{"label":"Cost","value":"$5","tone":"good"}],"detail":{"pros":["fast"]},"visual":{"id":"v1","type":"code","lang":"go","code":"x"}}]}`)), ""},
		{"triage no items", docWith(card("c1", `{"id":"tr1","type":"triage","items":[]}`)), "at least one item"},
		{"triage over items cap", docWith(overItemsTriage), "exceeds"},
		{"triage at items cap accepted", docWith(atItemsTriage), ""},
		{"triage duplicate item id", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"A"},{"id":"i1","label":"B"}]}`)), `duplicate item id "i1"`},
		{"triage item missing id", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"","label":"A"}]}`)), "item id must not be empty"},
		{"triage item missing label", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":""}]}`)), "label must not be empty"},
		{"triage item hint with newline", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"A","hint":"a\nb"}]}`)), "hint must be a single line"},
		{"triage item bad fact", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"A","facts":[{"value":""}]}]}`)), "fact value must not be empty"},
		{"triage item bad detail", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"A","detail":{}}]}`)), "detail must set at least one"},
		{"triage item off-whitelist visual rejected", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"A","visual":{"id":"v1","type":"approval"}}]}`)), "not an allowed visual"},
		{"triage item unknown visual type", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"A","visual":{"id":"v1","type":"frobnicate"}}]}`)), `unknown type "frobnicate"`},
		{"triage item invalid visual leaf", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"A","visual":{"id":"v1","type":"diagram","kind":"d2","source":"x"}}]}`)), "kind must be mermaid"},
		{"triage duplicate id via item visual", docWith(card("c1", `{"id":"tr1","type":"triage","items":[{"id":"i1","label":"A","visual":{"id":"tr1","type":"code","lang":"go","code":"x"}}]}`)), `duplicate block id "tr1"`},

		{"doc too big", docWith(card("c1", fmt.Sprintf(`{"id":"m1","type":"markdown","md":%q}`, bigMd))), "exceeds"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(tt.doc)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("parse() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("parse() error = nil, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("parse() error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestValidateDesignCard(t *testing.T) {
	mock := `{"id":"m1","type":"plan.mock","html":"<main>v4</main>"}`
	live := `{"id":"shot-live","type":"image","src":"https://x/live.png","alt":"the dashboard today"}`
	inPlace := `{"id":"shot-in-place","type":"image","src":"https://x/in-place.png","alt":"the milestone row inside today's dashboard"}`
	approval := `{"id":"a1","type":"approval","prompt":"Ship the milestone row?"}`
	designCard := func(design string, children ...string) string {
		return fmt.Sprintf(`{"id":"c1","type":"card","title":"Add a milestone row?","design":%s,"children":[%s]}`, design, strings.Join(children, ","))
	}
	full := `{"changes":"the v3 drive dashboard","live":"shot-live","inPlace":"shot-in-place","record":"ccn doc 4f1e2a7; answers 9b3c2d1, 77ae01c"}`
	tests := []struct {
		name    string
		doc     string
		wantErr string
	}{
		{"both screenshots and a record cite", docWith(designCard(full, mock, live, inPlace, approval)), ""},
		{"in-place render as an option visual", docWith(designCard(full, live, `{"id":"ch1","type":"choice","prompt":"Which row?","options":[{"id":"o1","label":"Milestones","visual":`+inPlace+`}]}`)), ""},
		{"a new artifact", docWith(designCard(`{"new":"no Slack digest card exists yet"}`, mock, approval)), ""},
		{"images without a mock", docWith(card("c1", live+","+approval)), ""},
		{"mock without a design", docWith(card("c1", mock+","+approval)), `card "c1": nests a plan.mock but sets no design`},
		{"missing the live screenshot", docWith(designCard(`{"changes":"the v3 drive dashboard","inPlace":"shot-in-place","record":"ccn doc 4f1e2a7"}`, mock, inPlace)), `proposes a change to the v3 drive dashboard but is missing design.live, a screenshot of the live artifact as it is`},
		{"missing the in-place render", docWith(designCard(`{"changes":"the v3 drive dashboard","live":"shot-live","record":"ccn doc 4f1e2a7"}`, mock, live)), `is missing design.inPlace, a screenshot of the change rendered inside the live artifact`},
		{"missing the record cite", docWith(designCard(`{"changes":"the v3 drive dashboard","live":"shot-live","inPlace":"shot-in-place"}`, mock, live, inPlace)), `is missing design.record, a cite of the artifact's design record`},
		{"missing all three", docWith(designCard(`{"changes":"the v3 drive dashboard"}`, mock)), `is missing design.live, a screenshot of the live artifact as it is; design.inPlace, a screenshot of the change rendered inside the live artifact; design.record`},
		{"live names a mock, not an image", docWith(designCard(`{"changes":"the v3 drive dashboard","live":"m1","inPlace":"shot-in-place","record":"ccn doc 4f1e2a7"}`, mock, inPlace)), `design.live "m1" names no image on this card`},
		{"in-place render missing from the card", docWith(designCard(full, mock, live)), `design.inPlace "shot-in-place" names no image on this card`},
		{"one image for both", docWith(designCard(`{"changes":"the v3 drive dashboard","live":"shot-live","inPlace":"shot-live","record":"ccn doc 4f1e2a7"}`, mock, live)), `design.live and design.inPlace both name image "shot-live"`},
		{"both changes and new", docWith(designCard(`{"changes":"the v3 drive dashboard","new":"nothing like it"}`, mock)), "design sets exactly one of changes"},
		{"neither changes nor new", docWith(designCard(`{"record":"ccn doc 4f1e2a7"}`, mock)), "design sets exactly one of changes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var d doc.Doc
			if err := json.Unmarshal([]byte(tt.doc), &d); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			err := d.Validate(&stubPacks{valid: map[string]bool{"plan.mock": true}})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

// TestChartNonFiniteValueRejected pins the finite-value guard on a constructed
// struct, since JSON literals cannot carry NaN or Inf. The block is decoded from
// a valid chart so its base (id/type) is set, then a single value is poisoned.
func TestChartNonFiniteValueRejected(t *testing.T) {
	tests := []struct {
		name string
		v    float64
	}{
		{"NaN", math.NaN()},
		{"positive infinity", math.Inf(1)},
		{"negative infinity", math.Inf(-1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := doc.DecodeBlock([]byte(`{"id":"cht1","type":"chart","kind":"bar","categories":["a"],"series":[{"label":"S","values":[0]}]}`))
			if err != nil {
				t.Fatalf("decode chart: %v", err)
			}
			c, ok := b.(*doc.Chart)
			if !ok {
				t.Fatalf("decoded block type = %T, want *doc.Chart", b)
			}
			c.Series[0].Values[0] = tt.v
			d := &doc.Doc{Version: 1, Title: "T", Blocks: []doc.Block{c}}
			err = d.Validate(doc.NoPacks)
			if err == nil || !strings.Contains(err.Error(), "non-finite") {
				t.Fatalf("Validate() = %v, want error containing %q", err, "non-finite")
			}
		})
	}
}

// TestValidateJoinsViolations pins the all-violations behavior: three distinct
// problems across three blocks surface together as one errors.Join string, in
// document order, rather than fail-fasting on the first.
func TestValidateJoinsViolations(t *testing.T) {
	d := docWith(strings.Join([]string{
		`{"id":"s1","type":"section"}`,
		`{"id":"c1","type":"card","status":"bogus","children":[]}`,
		`{"id":"p1","type":"progress","label":"L","value":9,"max":3}`,
	}, ","))
	_, err := parse(d)
	if err == nil {
		t.Fatal("parse() error = nil, want three joined violations")
	}
	want := `section "s1": title must not be empty
card "c1": invalid status "bogus"
progress "p1": value 9 out of range [0,3]`
	if err.Error() != want {
		t.Fatalf("parse() error =\n%s\nwant\n%s", err.Error(), want)
	}
	if got := strings.Count(err.Error(), "\n"); got != 2 {
		t.Fatalf("joined error has %d newlines, want 2 (one per violation, newline-joined)", got)
	}
}

func TestDecodeRejectsUnknownFields(t *testing.T) {
	sectionsEnvelope, err := os.ReadFile("testdata/sections-envelope.json")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		doc  string
		want string
	}{
		{
			name: "sections envelope",
			doc:  string(sectionsEnvelope),
			want: `unmarshal doc: json: unknown field "sections" (a doc's keys are version, title, intro, stats, submit, presentation, proof, sources, and blocks; sections and cards are siblings in blocks)`,
		},
		{
			name: "section children",
			doc:  docWith(`{"id":"s1","type":"section","title":"S","children":[` + card("c1", "") + `]}`),
			want: `block "s1": decode section block: json: unknown field "children"`,
		},
		{
			name: "card child field",
			doc:  docWith(card("c1", `{"id":"a1","type":"approval","label":"x"}`)),
			want: `block "a1": decode approval block: json: unknown field "label"`,
		},
		{
			name: "approval allowFeedback",
			doc:  docWith(`{"id":"a1","type":"approval","allowFeedback":false}`),
			want: `block "a1": decode approval block: json: unknown field "allowFeedback"`,
		},
		{
			name: "option field",
			doc:  docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"L","why":"x"}]}`)),
			want: `block "ch1": decode choice block: unmarshal option: json: unknown field "why"`,
		},
		{
			name: "earlier occurrence of a repeated options key",
			doc:  docWith(`{"id":"ch1","type":"choice","options":[{"id":"o1","label":"L","legacy":true}],"options":[{"id":"o1","label":"L"}]}`),
			want: `block "ch1": decode choice block: unmarshal option: json: unknown field "legacy"`,
		},
		{
			name: "earlier occurrence of a repeated items key",
			doc:  docWith(`{"id":"t1","type":"triage","items":[{"id":"i1","label":"L","legacy":true}],"items":[{"id":"i1","label":"L"}]}`),
			want: `block "t1": decode triage block: unmarshal item: json: unknown field "legacy"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(tt.doc)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parse() error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestDecodeStoredIgnoresUnknownFields(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		want string
	}{
		{
			name: "doc key",
			doc:  `{"version":1,"title":"T","legacy":true,"blocks":[]}`,
			want: docWith(``),
		},
		{
			name: "top-level block key",
			doc:  docWith(`{"id":"a1","type":"approval","allowFeedback":false}`),
			want: docWith(`{"id":"a1","type":"approval"}`),
		},
		{
			name: "card key",
			doc:  docWith(`{"id":"c1","type":"card","legacy":true,"children":[]}`),
			want: docWith(card("c1", ``)),
		},
		{
			name: "card child key",
			doc:  docWith(card("c1", `{"id":"a1","type":"approval","allowFeedback":false}`)),
			want: docWith(card("c1", `{"id":"a1","type":"approval"}`)),
		},
		{
			name: "nested detail key",
			doc:  docWith(`{"id":"a1","type":"approval","detail":{"md":"m","legacy":true}}`),
			want: docWith(`{"id":"a1","type":"approval","detail":{"md":"m"}}`),
		},
		{
			name: "choice and option keys",
			doc:  docWith(`{"id":"ch1","type":"choice","legacy":true,"options":[{"id":"o1","label":"L","why":"x"}]}`),
			want: docWith(`{"id":"ch1","type":"choice","options":[{"id":"o1","label":"L"}]}`),
		},
		{
			name: "option visual key",
			doc:  docWith(`{"id":"ch1","type":"choice","options":[{"id":"o1","label":"L","visual":{"id":"v1","type":"code","lang":"go","code":"x","legacy":true}}]}`),
			want: docWith(`{"id":"ch1","type":"choice","options":[{"id":"o1","label":"L","visual":{"id":"v1","type":"code","lang":"go","code":"x"}}]}`),
		},
		{
			name: "triage and item keys",
			doc:  docWith(`{"id":"t1","type":"triage","legacy":true,"items":[{"id":"i1","label":"L","why":"x"}]}`),
			want: docWith(`{"id":"t1","type":"triage","items":[{"id":"i1","label":"L"}]}`),
		},
		{
			name: "repeated options key keeps the last occurrence",
			doc:  docWith(`{"id":"ch1","type":"choice","options":[{"id":"o1","label":"First","legacy":true}],"options":[{"id":"o2","label":"Last"}]}`),
			want: docWith(`{"id":"ch1","type":"choice","options":[{"id":"o2","label":"Last"}]}`),
		},
		{
			name: "repeated items key keeps the last occurrence",
			doc:  docWith(`{"id":"t1","type":"triage","items":[{"id":"i1","label":"First","legacy":true}],"items":[{"id":"i2","label":"Last"}]}`),
			want: docWith(`{"id":"t1","type":"triage","items":[{"id":"i2","label":"Last"}]}`),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parse(tt.doc); err == nil || !strings.Contains(err.Error(), "unknown field") {
				t.Fatalf("parse() error = %v, want the strict decoder to reject an unknown field", err)
			}
			d, err := doc.DecodeStored([]byte(tt.doc))
			if err != nil {
				t.Fatalf("DecodeStored() error = %v", err)
			}
			got, err := json.Marshal(d)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != tt.want {
				t.Fatalf("DecodeStored() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestDecodeStoredBlock(t *testing.T) {
	tests := []struct {
		name       string
		block      string
		want       string
		wantStrict string
	}{
		{
			name:       "built-in block drops an unknown key",
			block:      `{"id":"a1","type":"approval","allowFeedback":false}`,
			want:       `{"id":"a1","type":"approval"}`,
			wantStrict: `block "a1": decode approval block: json: unknown field "allowFeedback"`,
		},
		{
			name:  "pack block keeps every key",
			block: `{"id":"p1","type":"example.rating","legacy":true,"value":3}`,
			want:  `{"id":"p1","legacy":true,"type":"example.rating","value":3}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, strictErr := doc.DecodeBlock(json.RawMessage(tt.block))
			if tt.wantStrict == "" && strictErr != nil {
				t.Fatalf("DecodeBlock() error = %v, want nil", strictErr)
			}
			if tt.wantStrict != "" && (strictErr == nil || strictErr.Error() != tt.wantStrict) {
				t.Fatalf("DecodeBlock() error = %v, want %q", strictErr, tt.wantStrict)
			}
			b, err := doc.DecodeStoredBlock(json.RawMessage(tt.block))
			if err != nil {
				t.Fatalf("DecodeStoredBlock() error = %v", err)
			}
			got, err := json.Marshal(b)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != tt.want {
				t.Fatalf("DecodeStoredBlock() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestRoundTrip(t *testing.T) {
	var d doc.Doc
	if err := json.Unmarshal([]byte(richDoc), &d); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	out, err := json.Marshal(&d)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var reparsed doc.Doc
	if err := json.Unmarshal(out, &reparsed); err != nil {
		t.Fatalf("re-unmarshal: %v", err)
	}
	if err := reparsed.Validate(doc.NoPacks); err != nil {
		t.Fatalf("validate re-parsed: %v", err)
	}
	if got := len(reparsed.Blocks); got != 2 {
		t.Fatalf("blocks = %d, want 2", got)
	}
	c, ok := reparsed.Blocks[1].(*doc.Card)
	if !ok {
		t.Fatalf("block[1] type = %T, want *doc.Card", reparsed.Blocks[1])
	}
	if got := len(c.Children); got != 9 {
		t.Fatalf("card children = %d, want 9", got)
	}
}

// TestFieldRoundTrip guards the tier fields against silent loss on the marshal
// path: card.summary must survive Card.UnmarshalJSON's raw struct (which decodes
// into a shadow type and copies fields across), and option.hint must survive the
// plain Option struct's tags.
func TestFieldRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		doc   string
		check func(t *testing.T, c *doc.Card)
	}{
		{
			name: "card summary survives marshal",
			doc:  docWith(`{"id":"c1","type":"card","title":"acme","summary":"One crisp line.","children":[]}`),
			check: func(t *testing.T, c *doc.Card) {
				if c.Summary != "One crisp line." {
					t.Fatalf("summary = %q, want %q", c.Summary, "One crisp line.")
				}
			},
		},
		{
			name: "option hint survives marshal",
			doc:  docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"Terse","hint":"fewest words"}]}`)),
			check: func(t *testing.T, c *doc.Card) {
				ch, ok := c.Children[0].(*doc.Choice)
				if !ok {
					t.Fatalf("child[0] type = %T, want *doc.Choice", c.Children[0])
				}
				if got := ch.Options[0].Hint; got != "fewest words" {
					t.Fatalf("hint = %q, want %q", got, "fewest words")
				}
			},
		},
		{
			name: "option facts and detail survive marshal",
			doc:  docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"Terse","facts":[{"label":"Cost","value":"$5/mo","tone":"good"}],"detail":{"pros":["fast"],"cons":["locks in"],"md":"why","mode":"modal"}}]}`)),
			check: func(t *testing.T, c *doc.Card) {
				ch, ok := c.Children[0].(*doc.Choice)
				if !ok {
					t.Fatalf("child[0] type = %T, want *doc.Choice", c.Children[0])
				}
				o := ch.Options[0]
				if len(o.Facts) != 1 {
					t.Fatalf("facts = %d, want 1", len(o.Facts))
				}
				if o.Facts[0] != (doc.Fact{Label: "Cost", Value: "$5/mo", Tone: "good"}) {
					t.Fatalf("fact = %+v, want {Cost $5/mo good}", o.Facts[0])
				}
				if o.Detail == nil {
					t.Fatal("detail = nil, want set")
				}
				if got := o.Detail.Pros; len(got) != 1 || got[0] != "fast" {
					t.Fatalf("detail pros = %v, want [fast]", got)
				}
				if got := o.Detail.Cons; len(got) != 1 || got[0] != "locks in" {
					t.Fatalf("detail cons = %v, want [locks in]", got)
				}
				if o.Detail.Md != "why" || o.Detail.Mode != "modal" {
					t.Fatalf("detail md/mode = %q/%q, want why/modal", o.Detail.Md, o.Detail.Mode)
				}
			},
		},
		{
			name: "approval detail survives marshal",
			doc:  docWith(card("c1", `{"id":"a1","type":"approval","prompt":"OK?","detail":{"pros":["safe"],"md":"why"}}`)),
			check: func(t *testing.T, c *doc.Card) {
				a, ok := c.Children[0].(*doc.Approval)
				if !ok {
					t.Fatalf("child[0] type = %T, want *doc.Approval", c.Children[0])
				}
				if a.Detail == nil {
					t.Fatal("detail = nil, want set")
				}
				if got := a.Detail.Pros; len(got) != 1 || got[0] != "safe" {
					t.Fatalf("detail pros = %v, want [safe]", got)
				}
				if a.Detail.Md != "why" {
					t.Fatalf("detail md = %q, want why", a.Detail.Md)
				}
			},
		},
		{
			name: "option recommended and visual survive marshal",
			doc:  docWith(card("c1", `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","recommended":true,"visual":{"id":"v1","type":"diagram","kind":"mermaid","source":"graph TD; A-->B"}}]}`)),
			check: func(t *testing.T, c *doc.Card) {
				ch, ok := c.Children[0].(*doc.Choice)
				if !ok {
					t.Fatalf("child[0] type = %T, want *doc.Choice", c.Children[0])
				}
				o := ch.Options[0]
				if !o.Recommended {
					t.Fatal("recommended = false, want true")
				}
				dg, ok := o.Visual.(*doc.Diagram)
				if !ok {
					t.Fatalf("visual type = %T, want *doc.Diagram", o.Visual)
				}
				if dg.ID != "v1" || dg.Kind != "mermaid" || dg.Source != "graph TD; A-->B" {
					t.Fatalf("visual = %+v, want {v1 mermaid graph TD; A-->B}", dg)
				}
			},
		},
		{
			name: "draft fields survive marshal",
			doc:  docWith(card("c1", `{"id":"dr1","type":"draft","lang":"go","text":"package main\nfunc main() {}","title":"main.go"}`)),
			check: func(t *testing.T, c *doc.Card) {
				dr, ok := c.Children[0].(*doc.Draft)
				if !ok {
					t.Fatalf("child[0] type = %T, want *doc.Draft", c.Children[0])
				}
				if dr.Lang != "go" || dr.Title != "main.go" {
					t.Fatalf("draft lang/title = %q/%q, want go/main.go", dr.Lang, dr.Title)
				}
				if dr.Text != "package main\nfunc main() {}" {
					t.Fatalf("draft text = %q", dr.Text)
				}
			},
		},
		{
			name: "triage fields survive marshal",
			doc:  docWith(card("c1", `{"id":"tr1","type":"triage","prompt":"Sort","allowNotes":false,"items":[{"id":"i1","label":"First","hint":"a hint","md":"body","facts":[{"label":"Cost","value":"$5","tone":"good"}],"detail":{"pros":["fast"],"mode":"modal"},"visual":{"id":"v1","type":"code","lang":"go","code":"x"}}]}`)),
			check: func(t *testing.T, c *doc.Card) {
				tr, ok := c.Children[0].(*doc.Triage)
				if !ok {
					t.Fatalf("child[0] type = %T, want *doc.Triage", c.Children[0])
				}
				if tr.Prompt != "Sort" {
					t.Fatalf("prompt = %q, want Sort", tr.Prompt)
				}
				if tr.AllowNotes == nil || *tr.AllowNotes {
					t.Fatalf("allowNotes = %v, want false", tr.AllowNotes)
				}
				if len(tr.Items) != 1 {
					t.Fatalf("items = %d, want 1", len(tr.Items))
				}
				it := tr.Items[0]
				if it.ID != "i1" || it.Label != "First" || it.Hint != "a hint" || it.Md != "body" {
					t.Fatalf("item = %+v, want {i1 First a hint body}", it)
				}
				if len(it.Facts) != 1 || it.Facts[0] != (doc.Fact{Label: "Cost", Value: "$5", Tone: "good"}) {
					t.Fatalf("facts = %+v, want [{Cost $5 good}]", it.Facts)
				}
				if it.Detail == nil || len(it.Detail.Pros) != 1 || it.Detail.Pros[0] != "fast" || it.Detail.Mode != "modal" {
					t.Fatalf("detail = %+v, want pros=[fast] mode=modal", it.Detail)
				}
				cd, ok := it.Visual.(*doc.Code)
				if !ok {
					t.Fatalf("visual type = %T, want *doc.Code", it.Visual)
				}
				if cd.ID != "v1" || cd.Lang != "go" || cd.Code != "x" {
					t.Fatalf("visual = %+v, want {v1 go x}", cd)
				}
			},
		},
		{
			name: "code grounding fields survive marshal",
			doc:  docWith(card("c1", `{"id":"cd1","type":"code","lang":"go","code":"a\nb","src":"main.go","lines":"3-4","start":3,"highlight":"4","pins":[{"line":3,"title":"t","body":"b","tone":"bad"}],"sha":"abc1234"}`)),
			check: func(t *testing.T, c *doc.Card) {
				cd, ok := c.Children[0].(*doc.Code)
				if !ok {
					t.Fatalf("child[0] type = %T, want *doc.Code", c.Children[0])
				}
				if cd.Src != "main.go" || cd.Lines != "3-4" || cd.Start != 3 || cd.Highlight != "4" || cd.Sha != "abc1234" {
					t.Fatalf("code = %+v, want src main.go lines 3-4 start 3 highlight 4 sha abc1234", cd)
				}
				if len(cd.Pins) != 1 || cd.Pins[0] != (doc.CodePin{Line: 3, Title: "t", Body: "b", Tone: "bad"}) {
					t.Fatalf("pins = %+v, want [{3 t b bad}]", cd.Pins)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var d doc.Doc
			if err := json.Unmarshal([]byte(tt.doc), &d); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			out, err := json.Marshal(&d)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var reparsed doc.Doc
			if err := json.Unmarshal(out, &reparsed); err != nil {
				t.Fatalf("re-unmarshal: %v", err)
			}
			c, ok := reparsed.Blocks[0].(*doc.Card)
			if !ok {
				t.Fatalf("block[0] type = %T, want *doc.Card", reparsed.Blocks[0])
			}
			tt.check(t, c)
		})
	}
}

// TestVisualAssetRefs pins the registry visuals hook: an asset image carried as an
// option.visual is reachable by AssetRefs, so CLI image inlining and the GC keep
// set see it. Missing the hook silently strands the ref.
func TestVisualAssetRefs(t *testing.T) {
	const sha = "asset:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	raw := card("c1", fmt.Sprintf(`{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"image","src":%q,"alt":"x"}}]}`, sha))
	var d doc.Doc
	if err := json.Unmarshal([]byte(docWith(raw)), &d); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	refs := doc.AssetRefs(d.Blocks[0])
	want := sha[len("asset:"):]
	if len(refs) != 1 || refs[0] != want {
		t.Fatalf("AssetRefs = %v, want [%s]", refs, want)
	}
}

// TestPresentationRoundTrip guards Doc.UnmarshalJSON's pointer copy of the
// presentation hint: a present value survives decode and re-marshal, and an
// absent field stays nil and re-marshals without the key.
func TestPresentationRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		doc   string
		check func(t *testing.T, d *doc.Doc, marshaled string)
	}{
		{
			name: "board value survives decode and marshal",
			doc:  `{"version":1,"title":"T","presentation":"board","blocks":[]}`,
			check: func(t *testing.T, d *doc.Doc, marshaled string) {
				if d.Presentation == nil {
					t.Fatalf("presentation = nil, want %q", "board")
				}
				if *d.Presentation != "board" {
					t.Fatalf("presentation = %q, want %q", *d.Presentation, "board")
				}
				if !strings.Contains(marshaled, `"presentation":"board"`) {
					t.Fatalf("marshal = %s, want substring %q", marshaled, `"presentation":"board"`)
				}
			},
		},
		{
			name: "absent field stays nil and omits the key",
			doc:  `{"version":1,"title":"T","blocks":[]}`,
			check: func(t *testing.T, d *doc.Doc, marshaled string) {
				if d.Presentation != nil {
					t.Fatalf("presentation = %q, want nil", *d.Presentation)
				}
				if strings.Contains(marshaled, "presentation") {
					t.Fatalf("marshal = %s, want no presentation key", marshaled)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var d doc.Doc
			if err := json.Unmarshal([]byte(tt.doc), &d); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			out, err := json.Marshal(&d)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			tt.check(t, &d, string(out))
		})
	}
}

func TestProofSurvivesEveryDecodeAndMarshal(t *testing.T) {
	const marked = `{"version":1,"title":"T","proof":true,"blocks":[]}`
	var strict doc.Doc
	if err := json.Unmarshal([]byte(marked), &strict); err != nil {
		t.Fatalf("a doc marked proof = %v, want it accepted", err)
	}
	stored, err := doc.DecodeStored([]byte(marked))
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]*doc.Doc{"strict": &strict, "stored": stored} {
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Proof || !strings.Contains(string(raw), `"proof":true`) {
			t.Errorf("%s: proof = %v, marshal = %s, want the mark kept", name, d.Proof, raw)
		}
	}
}

func TestAThreadSectionAndItsCardsKeepTheirFields(t *testing.T) {
	d, err := parse(docWith(`{"id":"talk","type":"section","title":"Talk","writers":["yphone"]},{"id":"r1","type":"card","re":"n1","children":[{"id":"r1-md","type":"markdown","md":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	section, ok := d.Blocks[0].(*doc.Section)
	if !ok || !slices.Equal(section.Writers, []string{"yphone"}) {
		t.Fatalf("section = %+v, want writers kept", d.Blocks[0])
	}
	card, ok := d.Blocks[1].(*doc.Card)
	if !ok || card.Re != "n1" {
		t.Fatalf("card = %+v, want re kept", d.Blocks[1])
	}
}

func TestATableWithRowsThatOpenAndAct(t *testing.T) {
	table := func(extra string) string {
		return docWith(`{"id":"t1","type":"table","columns":[{"key":"name","label":"Name","filter":true,"sort":true}],"rows":[{"name":"a"},{"name":"b"}]` + extra + `}`)
	}
	tests := []struct {
		name, extra, wantErr string
	}{
		{name: "plain"},
		{name: "details and actions", extra: `,"rowKey":"name","details":{"a":"**more**"},"actions":[{"id":"why","label":"Why?","target":"talk"}]`},
		{name: "details without a key", extra: `,"details":{"a":"x"}`, wantErr: "need a rowKey"},
		{name: "unknown key column", extra: `,"rowKey":"nope"`, wantErr: "names no column"},
		{name: "detail for no row", extra: `,"rowKey":"name","details":{"c":"x"}`, wantErr: "names no row"},
		{name: "action with no label", extra: `,"rowKey":"name","actions":[{"id":"why"}]`, wantErr: "id and a label"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(table(tt.extra))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestDropCommentsLeavesNoCommentInAnyWordHeReads(t *testing.T) {
	raw := strings.ReplaceAll(`{"id":"c","type":"card","title":"Land it?~","summary":"It broke.~ Then it healed.","children":[`+
		`{"id":"m","type":"markdown","md":"Cause.~"},`+
		`{"id":"f","type":"record","facts":[{"label":"Why","value":"The move.~"}]},`+
		`{"id":"t","type":"table","columns":[{"key":"a","label":"A"}],"rows":[{"a":"Cell.~"}]},`+
		`{"id":"p","type":"display.page","md":"Explain.~"},`+
		`{"id":"k","type":"code","lang":"html","code":"<!-- kept -->"},`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Yes~","hint":"H~","md":"M~","facts":[{"label":"Cost","value":"V~"}],"detail":{"md":"D~"}},{"id":"o2","label":"No"}]}]}`,
		"~", " <!-- cci #453550 -->")
	block, err := doc.DecodeBlock([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	doc.DropComments(block)
	got, err := json.Marshal(block)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "453550") {
		t.Errorf("a comment survived: %s", got)
	}
	if !strings.Contains(string(got), "It broke. Then it healed.") {
		t.Errorf("the words around a comment do not run on: %s", got)
	}
	if !strings.Contains(string(got), "kept") {
		t.Errorf("a code block's own text went: %s", got)
	}
}

func TestPRAndPRRowDemoVideoAndPosterValidation(t *testing.T) {
	sha := strings.Repeat("a", 64)
	tests := []struct {
		name, raw, wantErr string
	}{
		{
			name: "pr with https video and asset poster",
			raw:  docWith(`{"id":"p1","type":"pr","repo":"acme/app","number":7,"video":"https://cdn.example.com/demo.webm","poster":"asset:` + sha + `"}`),
		},
		{
			name:    "pr rejects non-https video",
			raw:     docWith(`{"id":"p1","type":"pr","repo":"acme/app","number":7,"video":"http://cdn.example.com/demo.webm"}`),
			wantErr: "video url must be https",
		},
		{
			name:    "pr rejects bad poster",
			raw:     docWith(`{"id":"p1","type":"pr","repo":"acme/app","number":7,"poster":"asset:notasha"}`),
			wantErr: "poster: asset src",
		},
		{
			name: "pr-groups row with video and https poster",
			raw: docWith(`{"id":"pg","type":"pr-groups","repo":"acme/app","groups":[{"id":"g1","title":"UI","summary":"Updates UI.","prs":[` +
				`{"number":41,"head":"abc1234","title":"Fix","change":"C","plan":"P","risk":"R","review":"Green","blocker":"None","video":"https://cdn.example.com/d.mp4","poster":"https://cdn.example.com/p.png"}]}]}`),
		},
		{
			name: "pr-groups row rejects http video",
			raw: docWith(`{"id":"pg","type":"pr-groups","repo":"acme/app","groups":[{"id":"g1","title":"UI","summary":"Updates UI.","prs":[` +
				`{"number":41,"head":"abc1234","title":"Fix","change":"C","plan":"P","risk":"R","review":"Green","blocker":"None","video":"ftp://cdn.example.com/d.mp4"}]}]}`),
			wantErr: "video url must be https",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(tt.raw)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

