package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	ccdaemon "github.com/yasyf/cc-present/internal/daemon"
	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/docprep"
)

// reducedFixture is a reduced-state document with a top-level markdown, a card
// nesting a choice and an approval, and a top-level input, plus interactions on
// each interactive block — the input for filterBlock's client-side filter.
const reducedFixture = `{
  "doc": {
    "version": 1,
    "title": "T",
    "blocks": [
      {"id":"m1","type":"markdown","md":"hi"},
      {"id":"card1","type":"card","children":[
        {"id":"ch1","type":"choice","options":[{"id":"o1","label":"A"}]},
        {"id":"ap1","type":"approval","prompt":"ok?"}
      ]},
      {"id":"in1","type":"input","label":"Notes"}
    ]
  },
  "interactions": {
    "decisions": {"ap1": {"verdict":"approved","round":1}},
    "choices": {"ch1": {"optionIds":["o1"],"round":1}},
    "inputs": {"in1": {"text":"hello","round":1}},
    "packs": {},
    "feedback": {"ap1": [{"id":"f1","text":"x","round":1}], "ch1": [{"id":"f2","text":"y","round":1}], "card1": [{"id":"f3","text":"w","round":1}]},
    "replies": {},
    "annotations": {"m1": [{"id":"an1","anchor":"L1","text":"note","quote":"hi"}], "in1": [{"id":"an2","anchor":"L2","text":"other","quote":"q"}]},
    "triage": {"m1": {"t1": {"verdict":"approved"}}, "in1": {"t2": {"verdict":"rejected"}}},
    "viewed": {"m1": true, "in1": true},
    "submitted": {"value":true,"revision":0},
    "closed": {"value":false}
  },
  "rounds": {"current":2,"blockRounds":{},"history":[
    {"number":1,"title":"R1","blocks":[
      {"id":"m1","type":"markdown","md":"old body"},
      {"id":"card1","type":"card","children":[
        {"id":"ch1","type":"choice","options":[{"id":"o1","label":"A"}]}
      ]},
      {"id":"in1","type":"input","label":"Notes"}
    ],
    "decisions":{},
    "choices":{"ch1":{"optionIds":["o1"],"round":1}},
    "inputs":{"in1":{"text":"first","round":1}},
    "packs":{},
    "feedback":{"ch1":[{"id":"f0","text":"z","round":1}]},
    "annotations":{},
    "triage":{},
    "viewed":{},
    "submittedRevision":0}
  ]},
  "revising": {"blockIds":[]}
}`

func docBlockIDs(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	var dd doc.Doc
	if err := json.Unmarshal(m["doc"], &dd); err != nil {
		t.Fatalf("unmarshal doc: %v", err)
	}
	ids := make([]string, len(dd.Blocks))
	for i, b := range dd.Blocks {
		ids[i] = b.BlockID()
	}
	return ids
}

func cardChildIDs(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	var dd doc.Doc
	if err := json.Unmarshal(m["doc"], &dd); err != nil {
		t.Fatalf("unmarshal doc: %v", err)
	}
	card, ok := dd.Blocks[0].(*doc.Card)
	if !ok {
		t.Fatalf("first block is %T, want *doc.Card", dd.Blocks[0])
	}
	ids := make([]string, len(card.Children))
	for i, b := range card.Children {
		ids[i] = b.BlockID()
	}
	return ids
}

func interactionKeys(t *testing.T, raw json.RawMessage, group string) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	var inter map[string]json.RawMessage
	if err := json.Unmarshal(m["interactions"], &inter); err != nil {
		t.Fatalf("unmarshal interactions: %v", err)
	}
	var g map[string]json.RawMessage
	if err := json.Unmarshal(inter[group], &g); err != nil {
		t.Fatalf("unmarshal %s: %v", group, err)
	}
	keys := make([]string, 0, len(g))
	for k := range g {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestFilterBlockNarrowsAnnotationsTriageAndViewed(t *testing.T) {
	got, err := ccdaemon.FilterBlock(json.RawMessage(reducedFixture), "in1", shownIn(t, "in1"))
	if err != nil {
		t.Fatalf("ccdaemon.FilterBlock() error = %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	var itx map[string]json.RawMessage
	if err := json.Unmarshal(m["interactions"], &itx); err != nil {
		t.Fatalf("unmarshal interactions: %v", err)
	}
	for _, key := range []string{"annotations", "triage", "viewed"} {
		var byBlock map[string]json.RawMessage
		if err := json.Unmarshal(itx[key], &byBlock); err != nil {
			t.Fatalf("unmarshal %s: %v", key, err)
		}
		if len(byBlock) != 1 {
			t.Fatalf("%s keys = %d, want only in1", key, len(byBlock))
		}
		if _, ok := byBlock["in1"]; !ok {
			t.Fatalf("%s lost the filtered block's entries", key)
		}
	}
}

func shownIn(t *testing.T, id string) ccdaemon.BlockShow {
	t.Helper()
	var m struct {
		Doc doc.Doc `json:"doc"`
	}
	if err := json.Unmarshal([]byte(reducedFixture), &m); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	loc, ok := doc.Locate(&m.Doc, id)
	if !ok {
		t.Fatalf("fixture has no block %q", id)
	}
	top, err := json.Marshal(m.Doc.Blocks[loc.TopIndex])
	if err != nil {
		t.Fatalf("marshal top: %v", err)
	}
	return ccdaemon.BlockShow{Top: top, OnBoard: true}
}

func TestFilterBlockKeepsARemovedCardsAnswers(t *testing.T) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(reducedFixture), &m); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	m["doc"] = json.RawMessage(`{"version":1,"title":"T","blocks":[{"id":"m1","type":"markdown","md":"hi"}]}`)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	show := shownIn(t, "card1")
	show.OnBoard = false
	show.Events = []ccdaemon.BlockEvent{{Type: ccdaemon.EventChoiceSelected, Origin: "human", Round: 1, Payload: json.RawMessage(`{"blockId":"ch1","optionIds":["o1"]}`)}}
	got, err := ccdaemon.FilterBlock(raw, "card1", show)
	if err != nil {
		t.Fatalf("ccdaemon.FilterBlock() error = %v", err)
	}
	if ids := docBlockIDs(t, got); !slices.Equal(ids, []string{"card1"}) {
		t.Fatalf("doc block ids = %v, want the card as last shown", ids)
	}
	if keys := interactionKeys(t, got, "choices"); !slices.Equal(keys, []string{"ch1"}) {
		t.Fatalf("choices keys = %v, want the removed card's ch1", keys)
	}
	var out struct {
		OnBoard bool                  `json:"onBoard"`
		Answers []ccdaemon.BlockEvent `json:"answers"`
	}
	if err := json.Unmarshal(got, &out); err != nil {
		t.Fatalf("unmarshal filtered: %v", err)
	}
	if out.OnBoard || len(out.Answers) != 1 || out.Answers[0].Round != 1 {
		t.Fatalf("onBoard=%v answers=%+v, want off the board with its round-1 answer", out.OnBoard, out.Answers)
	}
}

func TestFilterBlock(t *testing.T) {
	tests := []struct {
		name          string
		id            string
		wantDoc       []string
		wantChildren  []string // children of the kept card, nil to skip
		wantDecisions []string
		wantChoices   []string
		wantInputs    []string
		wantFeedback  []string
	}{
		{
			name:       "top-level input keeps its own subtree and interactions",
			id:         "in1",
			wantDoc:    []string{"in1"},
			wantInputs: []string{"in1"},
		},
		{
			name:         "child choice keeps the enclosing card and its own interactions",
			id:           "ch1",
			wantDoc:      []string{"card1"},
			wantChildren: []string{"ch1", "ap1"},
			wantChoices:  []string{"ch1"},
			wantFeedback: []string{"ch1"},
		},
		{
			name:          "top-level card keeps its own and its children's interactions",
			id:            "card1",
			wantDoc:       []string{"card1"},
			wantChildren:  []string{"ch1", "ap1"},
			wantDecisions: []string{"ap1"},
			wantChoices:   []string{"ch1"},
			wantFeedback:  []string{"ap1", "card1", "ch1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ccdaemon.FilterBlock(json.RawMessage(reducedFixture), tt.id, shownIn(t, tt.id))
			if err != nil {
				t.Fatalf("ccdaemon.FilterBlock() error = %v", err)
			}
			if ids := docBlockIDs(t, got); !slices.Equal(ids, tt.wantDoc) {
				t.Fatalf("doc block ids = %v, want %v", ids, tt.wantDoc)
			}
			if tt.wantChildren != nil {
				if ids := cardChildIDs(t, got); !slices.Equal(ids, tt.wantChildren) {
					t.Fatalf("card child ids = %v, want %v", ids, tt.wantChildren)
				}
			}
			for _, g := range []struct {
				group string
				want  []string
			}{
				{"decisions", tt.wantDecisions},
				{"choices", tt.wantChoices},
				{"inputs", tt.wantInputs},
				{"feedback", tt.wantFeedback},
			} {
				if keys := interactionKeys(t, got, g.group); !slices.Equal(keys, g.want) {
					t.Fatalf("%s keys = %v, want %v", g.group, keys, g.want)
				}
			}
		})
	}
}

func TestLineCol(t *testing.T) {
	tests := []struct {
		name     string
		data     string
		offset   int64
		wantLine int
		wantCol  int
	}{
		{"first line bracket", `{ "a": ]`, 8, 1, 8},
		{"multiline second comma", "{\n  \"version\": 1,\n  \"title\": \"T\",,\n}", 34, 3, 16},
		{"offset one is start", "abc", 1, 1, 1},
		{"offset past end clamps", "ab\ncd", 100, 2, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			line, col := lineCol([]byte(tt.data), tt.offset)
			if line != tt.wantLine || col != tt.wantCol {
				t.Fatalf("lineCol() = (%d, %d), want (%d, %d)", line, col, tt.wantLine, tt.wantCol)
			}
		})
	}
}

func TestJSONErrorAt(t *testing.T) {
	syntaxRaw := []byte(`{ "a": ]`)
	var m map[string]any
	syntaxErr := json.Unmarshal(syntaxRaw, &m)

	typeRaw := []byte("{\n  \"version\": \"oops\"\n}")
	var d doc.Doc
	typeErr := json.Unmarshal(typeRaw, &d)

	// A nested block/child type mismatch offsets a RawMessage sub-slice, not raw.
	nestedRaw := []byte("{\n  \"version\": 1,\n  \"title\": \"T\",\n  \"blocks\": [\n    { \"id\": \"p1\", \"type\": \"progress\", \"label\": \"x\", \"value\": \"oops\", \"max\": 10 }\n  ]\n}")
	var nd doc.Doc
	nestedErr := json.Unmarshal(nestedRaw, &nd)

	childRaw := []byte("{\n  \"version\": 1,\n  \"title\": \"T\",\n  \"blocks\": [\n    { \"id\": \"c1\", \"type\": \"card\", \"children\": [\n      { \"id\": \"p1\", \"type\": \"progress\", \"label\": \"x\", \"value\": \"oops\", \"max\": 5 }\n    ] }\n  ]\n}")
	var cd doc.Doc
	childErr := json.Unmarshal(childRaw, &cd)

	plain := errors.New("boom")

	tests := []struct {
		name string
		raw  []byte
		err  error
		want string
	}{
		{"syntax error annotated", syntaxRaw, syntaxErr, syntaxErr.Error() + " (line 1, column 8)"},
		{"envelope type error passthrough", typeRaw, typeErr, typeErr.Error()},
		{"nested block type error passthrough", nestedRaw, nestedErr, nestedErr.Error()},
		{"nested card child type error passthrough", childRaw, childErr, childErr.Error()},
		{"non-json passthrough", nil, plain, "boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err == nil {
				t.Fatal("test setup: err is nil")
			}
			got := docprep.JSONErrorAt(tt.raw, tt.err)
			if got.Error() != tt.want {
				t.Fatalf("docprep.JSONErrorAt() = %q, want %q", got.Error(), tt.want)
			}
		})
	}
}

func historyRounds(t *testing.T, raw json.RawMessage) []map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	var rounds struct {
		History []map[string]json.RawMessage `json:"history"`
	}
	if err := json.Unmarshal(m["rounds"], &rounds); err != nil {
		t.Fatalf("unmarshal rounds: %v", err)
	}
	return rounds.History
}

func historyBlockIDs(t *testing.T, r map[string]json.RawMessage) []string {
	t.Helper()
	var ids []string
	if err := json.Unmarshal(r["blockIds"], &ids); err != nil {
		t.Fatalf("unmarshal blockIds: %v", err)
	}
	return ids
}

func TestStripDocs(t *testing.T) {
	got, err := ccdaemon.StripDocs(json.RawMessage(reducedFixture))
	if err != nil {
		t.Fatalf("ccdaemon.StripDocs() error = %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	if _, ok := m["doc"]; ok {
		t.Fatal("ccdaemon.StripDocs() kept the doc key")
	}
	var fixture map[string]json.RawMessage
	if err := json.Unmarshal(json.RawMessage(reducedFixture), &fixture); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	var wantInter, gotInter bytes.Buffer
	if err := json.Compact(&wantInter, fixture["interactions"]); err != nil {
		t.Fatalf("compact fixture interactions: %v", err)
	}
	if err := json.Compact(&gotInter, m["interactions"]); err != nil {
		t.Fatalf("compact interactions: %v", err)
	}
	if gotInter.String() != wantInter.String() {
		t.Fatalf("interactions = %s, want %s", gotInter.String(), wantInter.String())
	}
	if strings.Contains(string(m["rounds"]), `"children"`) || strings.Contains(string(m["rounds"]), "old body") {
		t.Fatalf("rounds carry block bodies: %s", m["rounds"])
	}
	history := historyRounds(t, got)
	if len(history) != 1 {
		t.Fatalf("history rounds = %d, want 1", len(history))
	}
	if _, ok := history[0]["blocks"]; ok {
		t.Fatal("history round kept its blocks key")
	}
	if ids := historyBlockIDs(t, history[0]); !slices.Equal(ids, []string{"m1", "card1", "in1"}) {
		t.Fatalf("history blockIds = %v, want [m1 card1 in1]", ids)
	}
	if string(history[0]["title"]) != `"R1"` {
		t.Fatalf("history title = %s, want \"R1\"", history[0]["title"])
	}
}

func TestFilterBlockThenStripDocsNarrowsHistory(t *testing.T) {
	filtered, err := ccdaemon.FilterBlock(json.RawMessage(reducedFixture), "ch1", shownIn(t, "ch1"))
	if err != nil {
		t.Fatalf("ccdaemon.FilterBlock() error = %v", err)
	}
	history := historyRounds(t, filtered)
	var blocks []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(history[0]["blocks"], &blocks); err != nil {
		t.Fatalf("unmarshal history blocks: %v", err)
	}
	if len(blocks) != 1 || blocks[0].ID != "card1" {
		t.Fatalf("history blocks = %v, want only card1", blocks)
	}
	for key, want := range map[string]string{
		"choices":  `{"ch1":{"optionIds":["o1"],"round":1}}`,
		"inputs":   `{}`,
		"feedback": `{"ch1":[{"id":"f0","text":"z","round":1}]}`,
	} {
		if got := string(history[0][key]); got != want {
			t.Fatalf("history %s = %s, want %s", key, got, want)
		}
	}
	got, err := ccdaemon.StripDocs(filtered)
	if err != nil {
		t.Fatalf("ccdaemon.StripDocs() error = %v", err)
	}
	if ids := historyBlockIDs(t, historyRounds(t, got)[0]); !slices.Equal(ids, []string{"card1"}) {
		t.Fatalf("history blockIds = %v, want [card1]", ids)
	}
}

func TestSplitReasonRoutesBetweenWithdrawalAndReask(t *testing.T) {
	var reask ccdaemon.Reask
	if got := splitReason(&reask, "superseded"); got != "superseded" || reask.Reason != "" {
		t.Fatalf("without owner-reask: withdraw=%q reask.Reason=%q, want superseded and empty", got, reask.Reason)
	}

	reask = ccdaemon.Reask{PRs: []string{"42"}}
	if got := splitReason(&reask, "owner asked again"); got != "" || reask.Reason != "owner asked again" {
		t.Fatalf("with owner-reask: withdraw=%q reask.Reason=%q, want empty and owner asked again", got, reask.Reason)
	}
}

func mustDoc(t *testing.T, s string) *doc.Doc {
	t.Helper()
	var d doc.Doc
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		t.Fatalf("unmarshal doc: %v", err)
	}
	return &d
}

func mustBlock(t *testing.T, s string) doc.Block {
	t.Helper()
	b, err := doc.DecodeBlock([]byte(s))
	if err != nil {
		t.Fatalf("decode block: %v", err)
	}
	return b
}

func TestDryRunReport(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		asBlock bool
		want    string
		wantOk  bool
	}{
		{
			name:   "valid doc ok",
			raw:    `{"version":1,"title":"T","blocks":[{"id":"m1","type":"markdown","md":"hi"}]}`,
			want:   "ok",
			wantOk: true,
		},
		{
			name: "invalid doc reports every violation",
			raw:  `{"version":1,"title":"T","blocks":[{"id":"s1","type":"section"},{"id":"m1","type":"markdown","md":""}]}`,
			want: `section "s1": title must not be empty
markdown "m1": md must not be empty`,
			wantOk: false,
		},
		{
			name:    "valid single block ok",
			raw:     `{"id":"m1","type":"markdown","md":"hi"}`,
			asBlock: true,
			want:    "ok",
			wantOk:  true,
		},
		{
			name:    "invalid single block reports violation",
			raw:     `{"id":"in1","type":"input"}`,
			asBlock: true,
			want:    `input "in1": label must not be empty`,
			wantOk:  false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var dd *doc.Doc
			if tt.asBlock {
				dd = blockDoc(mustBlock(t, tt.raw))
			} else {
				dd = mustDoc(t, tt.raw)
			}
			msg, ok := dryRunReport(t.Context(), dd, doc.NoPacks, "")
			if ok != tt.wantOk {
				t.Fatalf("dryRunReport() ok = %v, want %v", ok, tt.wantOk)
			}
			if msg != tt.want {
				t.Fatalf("dryRunReport() msg = %q, want %q", msg, tt.want)
			}
		})
	}
}

func TestNestReplies(t *testing.T) {
	in := `{"doc":{},"interactions":{
	  "feedback":{"ap1":[{"id":"f1","text":"shorter"},{"id":"f2","text":"why?"}]},
	  "replies":{"ap1":[
	    {"id":"r1","md":"cut","re":"f1"},
	    {"id":"r2","md":"general"},
	    {"id":"r3","md":"cut more","re":"f1"},
	    {"id":"r4","md":"lost","re":"f9"}
	  ],"m1":[{"id":"r5","md":"on f2","re":"f2"}]}}}`
	want := `{"feedback":{"ap1":[` +
		`{"id":"f1","text":"shorter","replies":[{"id":"r1","md":"cut","re":"f1"},{"id":"r3","md":"cut more","re":"f1"}]},` +
		`{"id":"f2","text":"why?","replies":[{"id":"r5","md":"on f2","re":"f2"}]}]},` +
		`"replies":{"ap1":[{"id":"r2","md":"general"},{"id":"r4","md":"lost","re":"f9"}]}}`
	got, err := ccdaemon.NestReplies(json.RawMessage(in))
	if err != nil {
		t.Fatalf("ccdaemon.NestReplies() error = %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, m["interactions"]); err != nil {
		t.Fatalf("compact interactions: %v", err)
	}
	if buf.String() != want {
		t.Fatalf("interactions = %s, want %s", buf.String(), want)
	}
}
