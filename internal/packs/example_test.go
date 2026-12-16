package packs

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestLintExamplePack lints the committed reference pack in examples/packs/example
// with a stubbed bundle, so go test needs no JS toolchain. It is the Go half of
// the pack's CI gate: the real manifest, schemas, and examples must validate.
func TestLintExamplePack(t *testing.T) {
	src := filepath.Join("..", "..", "examples", "packs", "example")
	dir := t.TempDir()
	copyPackTree(t, src, dir)
	// dist/ is not committed; stub the bundle lint only checks for existence.
	writeTreeInto(t, dir, map[string]string{"dist/pack.js": "0"})

	p, err := Lint(t.Context(), dir)
	if err != nil {
		t.Fatalf("Lint(example pack): %v", err)
	}
	if p.Name != "example" {
		t.Errorf("pack name = %q, want %q", p.Name, "example")
	}
	byName := map[string]*BlockType{}
	for _, bt := range p.Blocks {
		byName[bt.Name] = bt
	}
	if byName["callout"] == nil || byName["rating"] == nil || byName["survey"] == nil {
		t.Fatalf("blocks = %v, want callout, rating, and survey", blockNames(p))
	}
	if byName["callout"].Interactive() {
		t.Errorf("callout should be content-only, got interactive")
	}
	if !byName["rating"].Interactive() {
		t.Errorf("rating should be interactive")
	}
	if !byName["survey"].Interactive() {
		t.Errorf("survey should be interactive")
	}
}

func blockNames(p *Pack) []string {
	out := make([]string, 0, len(p.Blocks))
	for _, bt := range p.Blocks {
		out = append(out, bt.Name)
	}
	return out
}

func copyPackTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "dist" {
				return fs.SkipDir
			}
			return nil
		}
		//nolint:gosec // G304: reading the repo's own committed example pack tree in a test.
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
			return err
		}
		//nolint:gosec // G703: out is rooted at t.TempDir(); rel comes from the trusted source tree.
		return os.WriteFile(out, data, 0o600)
	})
	if err != nil {
		t.Fatalf("copy pack tree: %v", err)
	}
}

// TestLintPluginPack lints the pr pack the plugin ships at plugin/.claude/components.
func TestLintPluginPack(t *testing.T) {
	src := filepath.Join("..", "..", "plugin", ".claude", "components")
	dir := t.TempDir()
	copyPackTree(t, src, dir)
	writeTreeInto(t, dir, map[string]string{"dist/pack.js": "0"})

	p, err := Lint(t.Context(), dir)
	if err != nil {
		t.Fatalf("Lint(pr pack): %v", err)
	}
	if p.Name != "pr" {
		t.Errorf("pack name = %q, want %q", p.Name, "pr")
	}
	got := blockNames(p)
	slices.Sort(got)
	want := []string{"card", "commits", "diff"}
	if !slices.Equal(got, want) {
		t.Fatalf("blocks = %v, want %v", got, want)
	}
	for _, bt := range p.Blocks {
		if bt.Interactive() {
			t.Errorf("%s should be content-only, got interactive", bt.Name)
		}
	}
}

func TestLintDisplayPack(t *testing.T) {
	src := filepath.Join("..", "..", "plugin", ".claude", "components", "display")
	dir := t.TempDir()
	copyPackTree(t, src, dir)
	writeTreeInto(t, dir, map[string]string{"dist/pack.js": "0", "dist/pack.css": ""})

	p, err := Lint(t.Context(), dir)
	if err != nil {
		t.Fatalf("Lint(display pack): %v", err)
	}
	if p.Name != "display" {
		t.Errorf("pack name = %q, want %q", p.Name, "display")
	}
	got := blockNames(p)
	slices.Sort(got)
	if want := []string{"artifact", "compare", "designdoc", "page", "sequence", "system", "timeline"}; !slices.Equal(got, want) {
		t.Fatalf("blocks = %v, want %v", got, want)
	}
	for _, bt := range p.Blocks {
		if bt.Interactive() {
			t.Errorf("%s should be read-only, got interactive", bt.Name)
		}
	}
}

func TestDisplayPackSchemas(t *testing.T) {
	src := filepath.Join("..", "..", "plugin", ".claude", "components", "display")
	dir := t.TempDir()
	copyPackTree(t, src, dir)
	writeTreeInto(t, dir, map[string]string{"dist/pack.js": "0", "dist/pack.css": ""})
	reg := buildRegistry([]packRoot{{dir: dir, tier: tierDev}}, nil, nil, syncBuilds{ctx: t.Context()})
	if len(reg.Dropped) != 0 {
		t.Fatalf("dropped = %+v", reg.Dropped)
	}

	tests := []struct {
		name, block string
		ok          bool
	}{
		{"artifact html", `{"id":"a","type":"display.artifact","kind":"html","source":"<p>x</p>"}`, true},
		{"artifact script kind", `{"id":"a","type":"display.artifact","kind":"js","source":"x"}`, false},
		{"artifact empty source", `{"id":"a","type":"display.artifact","kind":"svg","source":""}`, false},
		{"artifact height floor", `{"id":"a","type":"display.artifact","kind":"svg","source":"x","height":10}`, false},
		{"page", `{"id":"p","type":"display.page","md":"# hi"}`, true},
		{"page multiline title", `{"id":"p","type":"display.page","md":"x","title":"a\nb"}`, false},
		{"sequence note step", `{"id":"s","type":"display.sequence","panels":[{"actors":[{"id":"a","label":"A"}],"steps":[{"from":"a","label":"think"}]}]}`, true},
		{"sequence four panels", `{"id":"s","type":"display.sequence","panels":[` + strings.Repeat(`{"actors":[{"id":"a","label":"A"}],"steps":[{"from":"a","label":"x"}]},`, 3) + `{"actors":[{"id":"a","label":"A"}],"steps":[{"from":"a","label":"x"}]}]}`, false},
		{"sequence fast interval", `{"id":"s","type":"display.sequence","intervalMs":100,"panels":[{"actors":[{"id":"a","label":"A"}],"steps":[{"from":"a","label":"x"}]}]}`, false},
		{"timeline http url", `{"id":"t","type":"display.timeline","events":[{"when":"Oct 3","title":"x","url":"http://example.com"}]}`, false},
		{"timeline", `{"id":"t","type":"display.timeline","events":[{"when":"Oct 3","title":"x","tone":"danger","url":"https://example.com/x"}]}`, true},
		{"compare mixed cells", `{"id":"c","type":"display.compare","columns":[{"label":"A"},{"label":"B"}],"rows":[{"label":"r","cells":["yes",{"md":"no","tone":"bad"}]}]}`, true},
		{"compare unknown tone", `{"id":"c","type":"display.compare","columns":[{"label":"A"}],"rows":[{"label":"r","cells":[{"md":"no","tone":"red"}]}]}`, false},
		{"system", `{"id":"m","type":"display.system","title":"Orders reach disk first","blocks":[{"id":"app","kind":"app","name":"Shop app","role":"places orders"},{"id":"log","kind":"log","name":"Order log","role":"keeps every order","medium":"disk","critical":true}],"links":[{"from":"app","to":"log","label":"append"}],"path":{"title":"An order","steps":[{"from":"app","to":"log","say":"append"},{"from":"log","to":"app","say":"ack","waitsFor":1}]}}`, true},
		{"system unknown block kind", `{"id":"m","type":"display.system","title":"x","blocks":[{"id":"a","kind":"robot","name":"A","role":"r"},{"id":"b","kind":"app","name":"B","role":"r"}]}`, false},
		{"system missing title", `{"id":"m","type":"display.system","blocks":[{"id":"a","kind":"app","name":"A","role":"r"},{"id":"b","kind":"app","name":"B","role":"r"}]}`, false},
		{"system bad id", `{"id":"m","type":"display.system","title":"x","blocks":[{"id":"Shop_App","kind":"app","name":"A","role":"r"},{"id":"b","kind":"app","name":"B","role":"r"}]}`, false},
		{"system eleven blocks", `{"id":"m","type":"display.system","title":"x","blocks":[{"id":"b0","kind":"service","name":"Box 0","role":"does one thing"},{"id":"b1","kind":"service","name":"Box 1","role":"does one thing"},{"id":"b2","kind":"service","name":"Box 2","role":"does one thing"},{"id":"b3","kind":"service","name":"Box 3","role":"does one thing"},{"id":"b4","kind":"service","name":"Box 4","role":"does one thing"},{"id":"b5","kind":"service","name":"Box 5","role":"does one thing"},{"id":"b6","kind":"service","name":"Box 6","role":"does one thing"},{"id":"b7","kind":"service","name":"Box 7","role":"does one thing"},{"id":"b8","kind":"service","name":"Box 8","role":"does one thing"},{"id":"b9","kind":"service","name":"Box 9","role":"does one thing"},{"id":"b10","kind":"service","name":"Box 10","role":"does one thing"}]}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var typ struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal([]byte(tt.block), &typ); err != nil {
				t.Fatal(err)
			}
			err := reg.ValidateBlock(typ.Type, json.RawMessage(tt.block))
			if (err == nil) != tt.ok {
				t.Fatalf("ValidateBlock err = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}

func TestLintPlanPack(t *testing.T) {
	src := filepath.Join("..", "..", "plugin", ".claude", "components", "plan")
	dir := t.TempDir()
	copyPackTree(t, src, dir)
	writeTreeInto(t, dir, map[string]string{"dist/pack.js": "0", "dist/pack.css": ""})

	p, err := Lint(t.Context(), dir)
	if err != nil {
		t.Fatalf("Lint(plan pack): %v", err)
	}
	if p.Name != "plan" {
		t.Errorf("pack name = %q, want %q", p.Name, "plan")
	}
	got := blockNames(p)
	slices.Sort(got)
	if want := []string{"calls", "machine", "mock"}; !slices.Equal(got, want) {
		t.Fatalf("blocks = %v, want %v", got, want)
	}
	for _, bt := range p.Blocks {
		wantInteractive := bt.Name != "machine"
		if bt.Interactive() != wantInteractive || bt.Optional != wantInteractive {
			t.Errorf("%s interactive=%v optional=%v, want both %v", bt.Name, bt.Interactive(), bt.Optional, wantInteractive)
		}
	}
}

func TestPlanPackSchemas(t *testing.T) {
	src := filepath.Join("..", "..", "plugin", ".claude", "components", "plan")
	dir := t.TempDir()
	copyPackTree(t, src, dir)
	writeTreeInto(t, dir, map[string]string{"dist/pack.js": "0", "dist/pack.css": ""})
	reg := buildRegistry([]packRoot{{dir: dir, tier: tierDev}}, nil, nil, syncBuilds{ctx: t.Context()})
	if len(reg.Dropped) != 0 {
		t.Fatalf("dropped = %+v", reg.Dropped)
	}

	blocks := []struct {
		name, block string
		ok          bool
	}{
		{"calls nested", `{"id":"c","type":"plan.calls","calls":[{"call":"a()","mark":"~","calls":[{"id":"b","call":"b()","mark":"+","new":true,"at":"web/b.ts:12"}]}]}`, true},
		{"calls missing mark", `{"id":"c","type":"plan.calls","calls":[{"call":"a()"}]}`, false},
		{"calls unknown mark", `{"id":"c","type":"plan.calls","calls":[{"call":"a()","mark":"*"}]}`, false},
		{"calls at without line", `{"id":"c","type":"plan.calls","calls":[{"call":"a()","mark":"+","at":"web/b.ts"}]}`, false},
		{"calls multiline call", `{"id":"c","type":"plan.calls","calls":[{"call":"a()\nb()","mark":"+"}]}`, false},
		{"machine grid", `{"id":"m","type":"plan.machine","states":[{"id":"a"},{"id":"b","final":true,"screen":{"md":"x"}}],"grid":[["a","b"],[null,null]],"transitions":[{"from":"a","event":"go","to":"b","mark":"?"}]}`, true},
		{"machine mock screen", `{"id":"m","type":"plan.machine","states":[{"id":"a","screen":{"mock":{"html":"<p>x</p>","frame":"phone"}}}],"transitions":[]}`, true},
		{"machine screen both", `{"id":"m","type":"plan.machine","states":[{"id":"a","screen":{"md":"x","mock":{"html":"x"}}}],"transitions":[]}`, false},
		{"machine screen pins", `{"id":"m","type":"plan.machine","states":[{"id":"a","screen":{"mock":{"html":"x","pins":[]}}}],"transitions":[]}`, false},
		{"machine state mark ask", `{"id":"m","type":"plan.machine","states":[{"id":"a","mark":"?"}],"transitions":[]}`, false},
		{"machine bad state id", `{"id":"m","type":"plan.machine","states":[{"id":"a b"}],"transitions":[]}`, false},
		{"mock pins", `{"id":"k","type":"plan.mock","html":"<b data-ref=\"x\">x</b>","w":440,"frame":"browser","url":"https://a.test","pins":[{"ref":"x","title":"New"}]}`, true},
		{"mock narrow", `{"id":"k","type":"plan.mock","html":"x","w":100}`, false},
		{"mock unknown frame", `{"id":"k","type":"plan.mock","html":"x","frame":"watch"}`, false},
		{"mock bad ref", `{"id":"k","type":"plan.mock","html":"x","pins":[{"ref":"1x","title":"t"}]}`, false},
	}
	for _, tt := range blocks {
		t.Run(tt.name, func(t *testing.T) {
			var typ struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal([]byte(tt.block), &typ); err != nil {
				t.Fatal(err)
			}
			err := reg.ValidateBlock(typ.Type, json.RawMessage(tt.block))
			if (err == nil) != tt.ok {
				t.Fatalf("ValidateBlock err = %v, want ok=%v", err, tt.ok)
			}
		})
	}

	interactions := []struct {
		name, typ, payload string
		ok                 bool
	}{
		{"calls struck", "plan.calls", `{"struck":["b","0.1"]}`, true},
		{"calls duplicate", "plan.calls", `{"struck":["b","b"]}`, false},
		{"calls extra key", "plan.calls", `{"struck":[],"note":"x"}`, false},
		{"mock comments", "plan.mock", `{"comments":{"later":"split it"}}`, true},
		{"mock empty comment", "plan.mock", `{"comments":{"later":""}}`, false},
		{"mock bad ref", "plan.mock", `{"comments":{"1x":"y"}}`, false},
		{"machine read-only", "plan.machine", `{}`, false},
	}
	for _, tt := range interactions {
		t.Run(tt.name, func(t *testing.T) {
			err := reg.ValidateInteraction(tt.typ, json.RawMessage(tt.payload))
			if (err == nil) != tt.ok {
				t.Fatalf("ValidateInteraction err = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}

func TestLintUiPack(t *testing.T) {
	src := filepath.Join("..", "..", "plugin", ".claude", "components", "ui")
	dir := t.TempDir()
	copyPackTree(t, src, dir)
	writeTreeInto(t, dir, map[string]string{"dist/pack.js": "0", "dist/pack.css": ""})

	p, err := Lint(t.Context(), dir)
	if err != nil {
		t.Fatalf("Lint(ui pack): %v", err)
	}
	if p.Name != "ui" {
		t.Errorf("pack name = %q, want %q", p.Name, "ui")
	}
	got := blockNames(p)
	slices.Sort(got)
	if want := []string{"page"}; !slices.Equal(got, want) {
		t.Fatalf("blocks = %v, want %v", got, want)
	}
	for _, bt := range p.Blocks {
		if !bt.Interactive() || !bt.Optional {
			t.Errorf("%s interactive=%v optional=%v, want both true", bt.Name, bt.Interactive(), bt.Optional)
		}
	}
}

func TestUiPackSchemas(t *testing.T) {
	src := filepath.Join("..", "..", "plugin", ".claude", "components", "ui")
	dir := t.TempDir()
	copyPackTree(t, src, dir)
	writeTreeInto(t, dir, map[string]string{"dist/pack.js": "0", "dist/pack.css": ""})
	reg := buildRegistry([]packRoot{{dir: dir, tier: tierDev}}, nil, nil, syncBuilds{ctx: t.Context()})
	if len(reg.Dropped) != 0 {
		t.Fatalf("dropped = %+v", reg.Dropped)
	}

	blocks := []struct {
		name, block string
		ok          bool
	}{
		{"page options", `{"id":"p","type":"ui.page","title":"Rollout","blocks":[{"kind":"options","card":"rollout","options":[{"label":"Canary"},{"label":"Full"}]}]}`, true},
		{"page rows and headless", `{"id":"p","type":"ui.page","title":"Queue","headless":true,"rows":{"all":{"decisions":[]}},"blocks":[{"kind":"cards","scope":"all"}]}`, true},
		{"page mermaid diagram", `{"id":"p","type":"ui.page","title":"Flow","blocks":[{"kind":"diagram","source":"flowchart LR\n  a --> b"}]}`, true},
		{"page video block", `{"id":"p","type":"ui.page","title":"Demo","blocks":[{"kind":"video","src":"https://cdn.example.com/demo.webm"}]}`, true},
		{"page extended change card", `{"id":"p","type":"ui.page","title":"PR","blocks":[{"kind":"change","number":41,"repo":"acme/app","media":[{"kind":"video","src":"https://cdn.example.com/demo.webm"}],"diagrams":[{"format":"mermaid","source":"graph LR\n  A-->B"}]}]}`, true},
		{"page v0.6 inline forms", `{"id":"p","type":"ui.page","title":"Rollout","blocks":[{"kind":"path","title":"Try it","steps":[{"label":"Run proofs","state":"done","text":"Run verifier."},{"label":"Inspect snapshot","state":"working","image":{"src":"./metrics.png","alt":"Metrics","caption":"See [report](./report.md)."}}]},{"kind":"tasks","title":"Checklist","tasks":[{"title":"Split core","state":"done","role":"Builder"},{"title":"Flip canary","state":"working","detail":"Watching p99"}]},{"kind":"progress","title":"Stages","steps":[{"label":"Schema","state":"done","done":3,"total":3},{"label":"Cutover","state":"waiting"}]},{"kind":"timeline","title":"Log","events":[{"at":"2026-12-16","kind":"live","tone":"good","text":"Replay clean"},{"at":"Day 1","text":"Started"}]},{"kind":"status","title":"Checks","items":[{"label":"Core","state":"done","text":"14 proofs green"},{"state":"working","text":"Replaying"}]},{"kind":"table","title":"Canary","group":"Health","tab":"Services","columns":["Service","State"],"rows":[["checkout-api",{"text":"Healthy","tone":"good"}],{"cells":["search-index",{"text":"Held","tone":"bad"}],"tone":"bad"}]}]}`, true},
		{"page v0.6.1 shared states and info tone", `{"id":"p","type":"ui.page","title":"Checklist","glance":{"tone":"info","status":"Queued","next":"Start rollout"},"blocks":[{"kind":"callout","tone":"info","text":"Dry run scheduled."},{"kind":"tasks","title":"Checklist","tasks":[{"title":"Draft notes","state":"todo","role":"Writer"},{"title":"Await window","state":"pending"},{"title":"Old migration","state":"skipped"}]},{"kind":"path","title":"Steps","steps":[{"label":"Prepare","state":"todo"},{"label":"Legacy hook","state":"skipped"},{"label":"Abort path","state":"stopped"}]},{"kind":"progress","title":"Stages","steps":[{"label":"Warmup","state":"pending","done":0,"total":2},{"label":"Optional","state":"skipped"}]},{"kind":"status","state":"todo","text":"Rollout queued"},{"kind":"status","title":"Checks","items":[{"label":"Canary","state":"pending","text":"Waiting for slot"},{"label":"Backfill","state":"skipped","text":"Not needed"},{"label":"Shadow","state":"stopped","text":"Halted"}]},{"kind":"timeline","title":"Log","events":[{"at":"2026-12-16","tone":"info","text":"Queued rollout"}]},{"kind":"table","title":"Regions","columns":["Region","Note"],"rows":[["us-east",{"text":"Scheduled","tone":"info"}],{"cells":["eu-west",{"text":"Queued","tone":"info"}],"tone":"info"}]},{"kind":"change","number":42,"repo":"acme/app","tone":"info","review":"pending"}]}`, true},
		{"page empty status items", `{"id":"p","type":"ui.page","title":"Bad","blocks":[{"kind":"status","items":[]}]}`, false},
		{"page removed waits kind", `{"id":"p","type":"ui.page","title":"Queue","blocks":[{"kind":"waits","scope":"all"}]}`, false},
		{"page removed visual kind", `{"id":"p","type":"ui.page","title":"Flow","blocks":[{"kind":"visual","source":"flowchart LR"}]}`, false},
		{"page missing blocks", `{"id":"p","type":"ui.page","title":"Empty"}`, false},
		{"page empty blocks", `{"id":"p","type":"ui.page","title":"Empty","blocks":[]}`, false},
		{"page unknown kind", `{"id":"p","type":"ui.page","title":"Bad","blocks":[{"kind":"widget"}]}`, false},
		{"page extra key", `{"id":"p","type":"ui.page","title":"Bad","extra":1,"blocks":[{"kind":"text","text":"hi"}]}`, false},
	}
	for _, tt := range blocks {
		t.Run(tt.name, func(t *testing.T) {
			var typ struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal([]byte(tt.block), &typ); err != nil {
				t.Fatal(err)
			}
			err := reg.ValidateBlock(typ.Type, json.RawMessage(tt.block))
			if (err == nil) != tt.ok {
				t.Fatalf("ValidateBlock err = %v, want ok=%v", err, tt.ok)
			}
		})
	}

	interactions := []struct {
		name, typ, payload string
		ok                 bool
	}{
		{"answer", "ui.page", `{"last":{"type":"cc-answer","card":"rollout","label":"Canary 10%"},"answers":{"rollout":{"label":"Canary 10%"}}}`, true},
		{"answer with head", "ui.page", `{"last":{"type":"cc-answer","card":"pr-1","label":"Approve","head":"abc1234"},"answers":{"pr-1":{"label":"Approve","head":"abc1234"}}}`, true},
		{"answers batch", "ui.page", `{"last":{"type":"cc-answers","picks":[{"card":"pr-1","label":"Approve"},{"card":"pr-2","label":"Approve"}]},"answers":{"pr-1":{"label":"Approve"},"pr-2":{"label":"Approve"}}}`, true},
		{"ask", "ui.page", `{"last":{"type":"cc-ask","text":"why canary?","about":"rollout"},"asks":[{"text":"why canary?","about":"rollout"}]}`, true},
		{"input empty", "ui.page", `{"last":{"type":"cc-input","name":"pct","value":"","blockId":"cfg"},"inputs":{"pct":{"value":"","blockId":"cfg"}}}`, true},
		{"missing last", "ui.page", `{"answers":{"rollout":{"label":"Canary"}}}`, false},
		{"unknown event", "ui.page", `{"last":{"type":"cc-open","route":"/x"}}`, false},
		{"empty picks", "ui.page", `{"last":{"type":"cc-answers","picks":[]}}`, false},
		{"empty ask text", "ui.page", `{"last":{"type":"cc-ask","text":""}}`, false},
		{"extra key", "ui.page", `{"last":{"type":"cc-answer","card":"c","label":"x"},"extra":true}`, false},
	}
	for _, tt := range interactions {
		t.Run(tt.name, func(t *testing.T) {
			err := reg.ValidateInteraction(tt.typ, json.RawMessage(tt.payload))
			if (err == nil) != tt.ok {
				t.Fatalf("ValidateInteraction err = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}
