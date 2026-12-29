package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ccd "github.com/yasyf/cc-interact/daemon"
	ccevent "github.com/yasyf/cc-interact/event"
	ccstore "github.com/yasyf/cc-interact/store"
	"github.com/yasyf/cc-interact/subject"
	"golang.org/x/sync/errgroup"

	"github.com/yasyf/cc-present/internal/assets"
	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/state"
)

// harness assembles the pieces the cc-interact daemon would, so an artifact op
// can be driven directly and asserted through a Reply, on a real ephemeral store.
type harness struct {
	cc       *ccstore.Store
	resolver subject.Resolver
	activity *ccd.Activity
	assets   *assets.Store
	cursors  string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	cc, err := ccstore.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"), ccstore.Schema{})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	ast := assets.New(filepath.Join(t.TempDir(), "assets"))
	if err := ast.Prepare(); err != nil {
		t.Fatalf("prepare assets: %v", err)
	}
	return &harness{
		cc:       cc,
		cursors:  t.TempDir(),
		activity: ccd.NewActivity(),
		assets:   ast,
		resolver: subject.Resolver{
			Store:  ccstore.NewSubjectStore(cc.DB()),
			Policy: subject.Policy{Active: func(s subject.Subject) bool { return s.Status == statusOpen }},
		},
	}
}

func (h *harness) hc(b body) ccd.HandlerCtx {
	raw, _ := json.Marshal(b)
	return ccd.HandlerCtx{
		Ctx:      context.Background(),
		Env:      ccd.Envelope{Session: "s1", ClaudePID: 100, Scope: scopeSentinel, Body: raw},
		Window:   subject.Window{Session: "s1", ClaudePID: 100},
		Scope:    scopeSentinel,
		Subjects: h.resolver,
		DB:       h.cc.DB(),
		Append:   h.cc.AppendEvent,
		HTTPPort: 8080,
		Activity: h.activity,
	}
}

func (h *harness) eventsOfType(t *testing.T, subjectID, typ string) []ccevent.Event {
	t.Helper()
	all, err := h.cc.EventsSince(context.Background(), subjectID, 0, "")
	if err != nil {
		t.Fatalf("EventsSince: %v", err)
	}
	var out []ccevent.Event
	for _, e := range all {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

const approvalDoc = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"approval"}]}`

// cardDoc nests an input and markdown inside a card and keeps another markdown
// at the top level, so addressing tests can distinguish both levels and order.
const cardDoc = `{"version":1,"title":"Board","blocks":[{"id":"c1","type":"card","children":[{"id":"in1","type":"input","label":"Name"},{"id":"m2","type":"markdown","md":"child"}]},{"id":"m1","type":"markdown","md":"note"}]}`

const choiceVisualDoc = `{"version":1,"title":"Board","blocks":[{"id":"ch1","type":"choice","options":[{"id":"o1","label":"One","visual":{"id":"v1","type":"code","lang":"go","code":"x"}}]}]}`

// twoApprovalDoc holds two top-level approvals so a round-intent test can answer
// one and leave the other awaiting, exercising the carry/freeze split.
const twoApprovalDoc = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"approval"},{"id":"a2","type":"approval"}]}`

const triageVisualDoc = `{"version":1,"title":"Board","blocks":[{"id":"t1","type":"triage","items":[{"id":"i1","label":"One","visual":{"id":"tv1","type":"code","lang":"go","code":"x"}}]}]}`

const storedLegacyDoc = `{"version":1,"title":"Legacy","legacy":true,"blocks":[{"id":"c1","type":"card","children":[{"id":"a1","type":"approval","allowFeedback":false}]},{"id":"a2","type":"approval","allowFeedback":true}]}`

// nilDisplay is the no-trust display func the handler tests pass by default: a
// start or push then carries no tailnet URLs.
func nilDisplay(context.Context, string, int) []string { return nil }

func noChannel(ccd.HandlerCtx, string, string) ccd.ChannelState { return ccd.ChannelInactive }

// fakeDisplay stands in for the mesh-trust display closure, echoing its slug so
// a test can assert the URLs reached the reply.
func fakeDisplay(_ context.Context, slug string, _ int) []string {
	return []string{"https://host.ts.net:8080/p/" + slug}
}

const displayDoc = `{"version":1,"title":"probe.html","blocks":[{"id":"artifact","type":"display.artifact","kind":"html","source":"probe"}]}`

type displayPacks struct{}

func (displayPacks) ValidateBlock(typeName string, _ json.RawMessage) error {
	if strings.HasPrefix(typeName, displayPackPrefix) {
		return nil
	}
	return fmt.Errorf("pack block type %q is not installed", typeName)
}

func (displayPacks) Interactive(string) bool { return false }

func childOf(h *harness, b body, session string) ccd.HandlerCtx {
	hc := h.hc(b)
	hc.Env.Session, hc.Window.Session = session, session
	return hc
}

func TestStart(t *testing.T) {
	t.Run("fresh start reports its url", func(t *testing.T) {
		h := newHarness(t)
		reply := handleStart(h.hc(body{Title: "My Board"}), doc.NoPacks, nilDisplay, noChannel)
		if !reply.OK {
			t.Fatalf("start not ok: %s", reply.Error)
		}
		if reply.SubjectID == "" {
			t.Fatal("start returned no subject id")
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if !strings.Contains(res.URL, "/p/my-board--") {
			t.Fatalf("url = %q, want /p/my-board--<hash>", res.URL)
		}
		if got := h.eventsOfType(t, reply.SubjectID, EventDocReplaced); len(got) != 0 {
			t.Fatalf("no-doc start appended %d doc.replaced, want 0", len(got))
		}
	})

	t.Run("start with a doc appends revision 1", func(t *testing.T) {
		h := newHarness(t)
		reply := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		if !reply.OK {
			t.Fatalf("start not ok: %s", reply.Error)
		}
		docs := h.eventsOfType(t, reply.SubjectID, EventDocReplaced)
		if len(docs) != 1 {
			t.Fatalf("got %d doc.replaced, want 1", len(docs))
		}
		if rev := revisionOf(t, docs[0]); rev != 1 {
			t.Fatalf("initial revision = %d, want 1", rev)
		}
	})

	t.Run("fresh start under another session keeps the window's open artifact", func(t *testing.T) {
		h := newHarness(t)
		parent := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		child := h.hc(body{Title: "Child", New: true})
		child.Env.Session, child.Window.Session = "s2", "s2"
		reply := handleStart(child, doc.NoPacks, nilDisplay, noChannel)
		if !reply.OK {
			t.Fatalf("child start not ok: %s", reply.Error)
		}
		if reply.SubjectID == parent.SubjectID {
			t.Fatal("child start resumed the parent's artifact")
		}
		sub, ok, err := h.resolver.Find(context.Background(), h.hc(body{}).Window, scopeSentinel)
		if err != nil || !ok || sub.ID != parent.SubjectID {
			t.Fatalf("parent session resolves to %q (ok=%v err=%v), want %q", sub.ID, ok, err, parent.SubjectID)
		}
		if sub.Status != statusOpen {
			t.Fatalf("parent status = %q, want open", sub.Status)
		}
	})

	t.Run("new start refuses while the session's artifact is open", func(t *testing.T) {
		h := newHarness(t)
		open := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		reply := handleStart(h.hc(body{Title: "Again", New: true}), doc.NoPacks, nilDisplay, noChannel)
		if reply.OK {
			t.Fatal("new start over an open artifact succeeded")
		}
		sub, _, err := h.resolver.Find(context.Background(), h.hc(body{}).Window, scopeSentinel)
		if err != nil {
			t.Fatalf("find: %v", err)
		}
		for _, want := range []string{sub.Slug, open.SubjectID, "--replace"} {
			if !strings.Contains(reply.Error, want) {
				t.Fatalf("refusal %q does not name %q", reply.Error, want)
			}
		}
		if sub.ID != open.SubjectID || sub.Status != statusOpen {
			t.Fatalf("session resolves to %q (%s), want the open %q", sub.ID, sub.Status, open.SubjectID)
		}
	})

	t.Run("replace start closes the session's open artifact", func(t *testing.T) {
		h := newHarness(t)
		old := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		reply := handleStart(h.hc(body{Title: "Again", Replace: true}), doc.NoPacks, nilDisplay, noChannel)
		if !reply.OK {
			t.Fatalf("replace start not ok: %s", reply.Error)
		}
		if reply.SubjectID == old.SubjectID {
			t.Fatal("replace start resumed the open artifact")
		}
		prior, err := h.resolver.Store.Get(context.Background(), old.SubjectID)
		if err != nil || prior.Status != statusClosed {
			t.Fatalf("prior status = %q (err %v), want closed", prior.Status, err)
		}
	})

	t.Run("start after close creates a fresh subject", func(t *testing.T) {
		h := newHarness(t)
		first := handleStart(h.hc(body{Title: "One"}), doc.NoPacks, nilDisplay, noChannel)
		if reply := handleClose(h.hc(body{}), h.assets); !reply.OK {
			t.Fatalf("close not ok: %s", reply.Error)
		}
		second := handleStart(h.hc(body{Title: "One"}), doc.NoPacks, nilDisplay, noChannel)
		if !second.OK {
			t.Fatalf("second start not ok: %s", second.Error)
		}
		if second.SubjectID == first.SubjectID {
			t.Fatal("start after close resumed the closed subject instead of creating fresh")
		}
	})

	t.Run("display page refuses to replace a board document", func(t *testing.T) {
		h := newHarness(t)
		board := handleStart(h.hc(body{Doc: json.RawMessage(twoApprovalDoc)}), displayPacks{}, nilDisplay, noChannel)
		reply := handleStart(h.hc(body{Doc: json.RawMessage(displayDoc)}), displayPacks{}, nilDisplay, noChannel)
		if reply.OK {
			t.Fatal("display page replaced the board document")
		}
		sub, _, err := h.resolver.Find(context.Background(), h.hc(body{}).Window, scopeSentinel)
		if err != nil {
			t.Fatalf("find: %v", err)
		}
		for _, want := range []string{sub.Slug, `"Board"`, board.SubjectID, "--replace"} {
			if !strings.Contains(reply.Error, want) {
				t.Fatalf("refusal %q does not name %q", reply.Error, want)
			}
		}
		if got := h.eventsOfType(t, board.SubjectID, EventDocReplaced); len(got) != 1 {
			t.Fatalf("board has %d doc.replaced, want only its seed", len(got))
		}
		replaced := handleStart(h.hc(body{Doc: json.RawMessage(displayDoc), Replace: true}), displayPacks{}, nilDisplay, noChannel)
		if !replaced.OK || replaced.SubjectID == board.SubjectID {
			t.Fatalf("replace show = %+v, want a fresh artifact", replaced)
		}
		again := handleStart(h.hc(body{Doc: json.RawMessage(displayDoc)}), displayPacks{}, nilDisplay, noChannel)
		if !again.OK || again.SubjectID != replaced.SubjectID {
			t.Fatalf("display over display = %+v, want a resume of %q", again, replaced.SubjectID)
		}
	})

	t.Run("start naming another session never rebinds the window's artifact", func(t *testing.T) {
		h := newHarness(t)
		parent := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), displayPacks{}, nilDisplay, noChannel)
		reply := handleStart(childOf(h, body{Title: "Probe", Named: true}, "s2"), displayPacks{}, nilDisplay, noChannel)
		if reply.OK {
			t.Fatal("named start rebound the parent's artifact")
		}
		for _, want := range []string{"s1", "s2", parent.SubjectID, "--new"} {
			if !strings.Contains(reply.Error, want) {
				t.Fatalf("refusal %q does not name %q", reply.Error, want)
			}
		}
		owned, ok, err := h.resolver.Store.FindBySessionScope(context.Background(), "s1", scopeSentinel)
		if err != nil || !ok || owned.ID != parent.SubjectID {
			t.Fatalf("s1 binds %q (ok=%v err=%v), want %q", owned.ID, ok, err, parent.SubjectID)
		}
		fresh := handleStart(childOf(h, body{Title: "Probe", Named: true, New: true}, "s2"), displayPacks{}, nilDisplay, noChannel)
		if !fresh.OK || fresh.SubjectID == parent.SubjectID {
			t.Fatalf("named --new = %+v, want a fresh artifact", fresh)
		}
		mine, ok, err := h.resolver.Store.FindBySessionScope(context.Background(), "s2", scopeSentinel)
		if err != nil || !ok || mine.ID != fresh.SubjectID {
			t.Fatalf("s2 binds %q (ok=%v err=%v), want %q", mine.ID, ok, err, fresh.SubjectID)
		}
	})

	t.Run("subagent show under its own session leaves the parent's board intact", func(t *testing.T) {
		h := newHarness(t)
		parent := handleStart(h.hc(body{Doc: json.RawMessage(twoApprovalDoc)}), displayPacks{}, nilDisplay, noChannel)
		reply := handleStart(childOf(h, body{Doc: json.RawMessage(displayDoc), Named: true}, "probe"), displayPacks{}, nilDisplay, noChannel)
		if reply.OK {
			t.Fatal("subagent show took over the parent's board")
		}
		prior, err := h.resolver.Store.Get(context.Background(), parent.SubjectID)
		if err != nil || prior.SessionID != "s1" || prior.Status != statusOpen {
			t.Fatalf("parent = %+v (err %v), want open and bound to s1", prior, err)
		}
		if got := h.eventsOfType(t, parent.SubjectID, EventDocReplaced); len(got) != 1 {
			t.Fatalf("parent has %d doc.replaced, want only its seed", len(got))
		}
	})

	t.Run("rotated session resumes the window's artifact", func(t *testing.T) {
		h := newHarness(t)
		parent := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), displayPacks{}, nilDisplay, noChannel)
		reply := handleStart(childOf(h, body{Title: "Again"}, "s2"), displayPacks{}, nilDisplay, noChannel)
		if !reply.OK || reply.SubjectID != parent.SubjectID {
			t.Fatalf("rotated start = %+v, want a resume of %q", reply, parent.SubjectID)
		}
	})

	t.Run("mesh trust surfaces tailnet urls in the reply", func(t *testing.T) {
		h := newHarness(t)
		reply := handleStart(h.hc(body{Title: "Mesh"}), doc.NoPacks, fakeDisplay, noChannel)
		if !reply.OK {
			t.Fatalf("start not ok: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		want := []string{"https://host.ts.net:8080/p/" + res.Slug}
		if !slices.Equal(res.TailnetURLs, want) {
			t.Fatalf("tailnetUrls = %v, want %v", res.TailnetURLs, want)
		}
	})
}

func TestPush(t *testing.T) {
	t.Run("push increments revision", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
		if rev := pushRev(t, h, approvalDoc); rev != 1 {
			t.Fatalf("first push revision = %d, want 1", rev)
		}
		if rev := pushRev(t, h, approvalDoc); rev != 2 {
			t.Fatalf("second push revision = %d, want 2", rev)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventDocReplaced); len(got) != 2 {
			t.Fatalf("got %d doc.replaced, want 2", len(got))
		}
	})

	t.Run("push surfaces the loopback and tailnet urls", func(t *testing.T) {
		h := newHarness(t)
		handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
		reply := handlePush(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, fakeDisplay)
		if !reply.OK {
			t.Fatalf("push not ok: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		const prefix = "http://127.0.0.1:8080/p/"
		if !strings.HasPrefix(res.URL, prefix) {
			t.Fatalf("url = %q, want prefix %q", res.URL, prefix)
		}
		want := []string{"https://host.ts.net:8080/p/" + strings.TrimPrefix(res.URL, prefix)}
		if !slices.Equal(res.TailnetURLs, want) {
			t.Fatalf("tailnetUrls = %v, want %v", res.TailnetURLs, want)
		}
	})

	t.Run("push without a subject is rejected", func(t *testing.T) {
		h := newHarness(t)
		reply := handlePush(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay)
		if reply.OK || !strings.Contains(reply.Error, "no cc-present artifact") {
			t.Fatalf("push without subject: ok=%v err=%q", reply.OK, reply.Error)
		}
	})

	t.Run("push to a closed artifact is rejected", func(t *testing.T) {
		h := newHarness(t)
		handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
		handleClose(h.hc(body{}), h.assets)
		reply := handlePush(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay)
		if reply.OK || !strings.Contains(reply.Error, "closed") {
			t.Fatalf("push when closed: ok=%v err=%q", reply.OK, reply.Error)
		}
	})

	t.Run("push rejects an invalid document", func(t *testing.T) {
		h := newHarness(t)
		handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
		reply := handlePush(h.hc(body{Doc: json.RawMessage(`{"version":1,"title":"","blocks":[]}`)}), doc.NoPacks, nilDisplay)
		if reply.OK || !strings.Contains(reply.Error, "title") {
			t.Fatalf("push invalid doc: ok=%v err=%q", reply.OK, reply.Error)
		}
	})
}

func TestUpsertBlock(t *testing.T) {
	tests := []struct {
		name    string
		block   string
		wantErr string
	}{
		{"valid markdown", `{"id":"m1","type":"markdown","md":"hi"}`, ""},
		{"unknown type", `{"id":"x","type":"bogus"}`, "unknown type"},
		{"missing required field", `{"id":"m2","type":"markdown","md":""}`, "md must not be empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			start := handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
			reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(tt.block)}), doc.NoPacks)
			if tt.wantErr == "" {
				if !reply.OK {
					t.Fatalf("upsert not ok: %s", reply.Error)
				}
				if got := h.eventsOfType(t, start.SubjectID, EventBlockUpserted); len(got) != 1 {
					t.Fatalf("got %d block.upserted, want 1", len(got))
				}
				return
			}
			if reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
				t.Fatalf("upsert %s: ok=%v err=%q, want %q", tt.name, reply.OK, reply.Error, tt.wantErr)
			}
		})
	}
}

func TestUpsertBlockDocValidation(t *testing.T) {
	t.Run("option visual id colliding with an existing block id is rejected", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		// ch1's option visual reuses "a1", the existing top-level approval's id; the
		// upserted document would carry two "a1"s, which the whole-doc check rejects.
		dup := `{"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"a1","type":"code","lang":"go","code":"x"}}]}`
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(dup)}), doc.NoPacks)
		if reply.OK || !strings.Contains(reply.Error, "duplicate block id") {
			t.Fatalf("dup visual id: ok=%v err=%q, want a duplicate-id rejection", reply.OK, reply.Error)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventBlockUpserted); len(got) != 0 {
			t.Fatalf("rejected upsert appended %d block.upserted, want 0", len(got))
		}
	})

	t.Run("upsert growing the doc past the size cap is rejected", func(t *testing.T) {
		h := newHarness(t)
		big := strings.Repeat("x", (doc.MaxDocBytes*3)/4)
		seed := `{"version":1,"title":"Board","blocks":[{"id":"m1","type":"markdown","md":"` + big + `"}]}`
		start := handleStart(h.hc(body{Doc: json.RawMessage(seed)}), doc.NoPacks, nilDisplay, noChannel)
		if !start.OK {
			t.Fatalf("seed start not ok: %s", start.Error)
		}
		block := `{"id":"m2","type":"markdown","md":"` + big + `"}`
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(block)}), doc.NoPacks)
		if reply.OK || !strings.Contains(reply.Error, "exceeds") {
			t.Fatalf("oversized upsert: ok=%v err=%q, want a size rejection", reply.OK, reply.Error)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventBlockUpserted); len(got) != 0 {
			t.Fatalf("rejected upsert appended %d block.upserted, want 0", len(got))
		}
	})

	t.Run("untouched pack block whose pack is unresolvable does not block an update", func(t *testing.T) {
		h := newHarness(t)
		seed := `{"version":1,"title":"Board","blocks":[{"id":"card-merge-triage","type":"card","title":"Merge triage","children":[{"id":"page","type":"display.page","source":"triage"}]}]}`
		start := handleStart(h.hc(body{Doc: json.RawMessage(seed)}), displayPacks{}, nilDisplay, noChannel)
		if !start.OK {
			t.Fatalf("seed start not ok: %s", start.Error)
		}
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(`{"id":"m1","type":"markdown","md":"row"}`)}), doc.NoPacks)
		if !reply.OK {
			t.Fatalf("upsert beside an unresolvable pack block not ok: %s", reply.Error)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventBlockUpserted); len(got) != 1 {
			t.Fatalf("got %d block.upserted, want 1", len(got))
		}
		submitted := handleUpsertBlock(h.hc(body{Block: json.RawMessage(`{"id":"page2","type":"display.page","source":"triage"}`)}), doc.NoPacks)
		if submitted.OK || !strings.Contains(submitted.Error, `pack block type "display.page" is not installed`) {
			t.Fatalf("submitted unresolvable pack block: ok=%v err=%q, want not-installed rejection", submitted.OK, submitted.Error)
		}
	})

	t.Run("same-id replacement upsert still passes", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(`{"id":"a1","type":"markdown","md":"replaced"}`)}), doc.NoPacks)
		if !reply.OK {
			t.Fatalf("same-id replacement upsert not ok: %s", reply.Error)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventBlockUpserted); len(got) != 1 {
			t.Fatalf("got %d block.upserted, want 1", len(got))
		}
	})
}

func TestUpsertBlockAddressing(t *testing.T) {
	tests := []struct {
		name         string
		seed         string
		block        string
		after        string
		wantErr      string
		wantTop      []string
		wantChildren []string
		wantTypes    []string
	}{
		{
			name:         "replace child in place with a different type",
			seed:         cardDoc,
			block:        `{"id":"in1","type":"markdown","md":"replaced"}`,
			wantTop:      []string{"c1", "m1"},
			wantChildren: []string{"in1", "m2"},
			wantTypes:    []string{"markdown", "markdown"},
		},
		{
			name:         "insert new child after addressed child",
			seed:         cardDoc,
			block:        `{"id":"a2","type":"approval"}`,
			after:        "in1",
			wantTop:      []string{"c1", "m1"},
			wantChildren: []string{"in1", "a2", "m2"},
			wantTypes:    []string{"input", "approval", "markdown"},
		},
		{
			name:    "visual id cannot be upserted directly",
			seed:    choiceVisualDoc,
			block:   `{"id":"v1","type":"code","lang":"go","code":"changed"}`,
			wantErr: `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`,
		},
		{
			name:    "triage visual id cannot be upserted directly",
			seed:    triageVisualDoc,
			block:   `{"id":"tv1","type":"code","lang":"go","code":"changed"}`,
			wantErr: `block "tv1" is the visual of item "i1" on triage "t1"; address the triage`,
		},
		{
			name:    "visual id cannot be an insertion point",
			seed:    choiceVisualDoc,
			block:   `{"id":"a2","type":"approval"}`,
			after:   "v1",
			wantErr: `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`,
		},
		{
			name:    "unknown after id is rejected",
			seed:    cardDoc,
			block:   `{"id":"a2","type":"approval"}`,
			after:   "nope",
			wantErr: `--after names "nope", not in the current document; omit --after to append at the end`,
		},
		{
			name:    "top-level-only section cannot be inserted as a child",
			seed:    cardDoc,
			block:   `{"id":"s1","type":"section","title":"Section"}`,
			after:   "in1",
			wantErr: `card "c1": child "s1" may not be a section`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			start := handleStart(h.hc(body{Doc: json.RawMessage(tt.seed)}), doc.NoPacks, nilDisplay, noChannel)
			if !start.OK {
				t.Fatalf("start not ok: %s", start.Error)
			}
			reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(tt.block), After: tt.after}), doc.NoPacks)
			events := h.eventsOfType(t, start.SubjectID, EventBlockUpserted)
			if tt.wantErr != "" {
				if reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
					t.Fatalf("upsert: ok=%v err=%q, want %q", reply.OK, reply.Error, tt.wantErr)
				}
				if len(events) != 0 {
					t.Fatalf("rejected upsert appended %d block.upserted, want 0", len(events))
				}
				return
			}
			if !reply.OK {
				t.Fatalf("upsert not ok: %s", reply.Error)
			}
			if len(events) != 1 {
				t.Fatalf("block.upserted events = %d, want 1", len(events))
			}
			st := reduceSubject(t, h, start.SubjectID)
			gotTop := make([]string, len(st.Doc.Blocks))
			for i, blk := range st.Doc.Blocks {
				gotTop[i] = blk.BlockID()
			}
			if !slices.Equal(gotTop, tt.wantTop) {
				t.Fatalf("top-level ids = %v, want %v", gotTop, tt.wantTop)
			}
			children := doc.Children(st.Doc.Blocks[0])
			gotChildren := make([]string, len(children))
			gotTypes := make([]string, len(children))
			for i, child := range children {
				gotChildren[i] = child.BlockID()
				gotTypes[i] = child.BlockType()
			}
			if !slices.Equal(gotChildren, tt.wantChildren) {
				t.Fatalf("child ids = %v, want %v", gotChildren, tt.wantChildren)
			}
			if !slices.Equal(gotTypes, tt.wantTypes) {
				t.Fatalf("child types = %v, want %v", gotTypes, tt.wantTypes)
			}
		})
	}
}

func TestUpsertBlockPack(t *testing.T) {
	reg := packLoader(t, writePackTree(t)).Current()
	tests := []struct {
		name    string
		block   string
		wantErr string
	}{
		{"declared pack block", `{"id":"c1","type":"example.callout","tone":"warn"}`, ""},
		{"undeclared dotted type", `{"id":"g1","type":"ghost.thing"}`, "not installed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			handleStart(h.hc(body{Title: "T"}), reg, nilDisplay, noChannel)
			reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(tt.block)}), reg)
			if tt.wantErr == "" {
				if !reply.OK {
					t.Fatalf("upsert not ok: %s", reply.Error)
				}
				return
			}
			if reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
				t.Fatalf("upsert %s: ok=%v err=%q, want %q", tt.name, reply.OK, reply.Error, tt.wantErr)
			}
		})
	}
}

func TestRemoveBlock(t *testing.T) {
	tests := []struct {
		name         string
		seed         string
		id           string
		close        bool
		wantErr      string
		wantTop      []string
		wantChildren []string
	}{
		{
			name:         "remove top-level block",
			seed:         cardDoc,
			id:           "m1",
			wantTop:      []string{"c1"},
			wantChildren: []string{"in1", "m2"},
		},
		{
			name:         "remove card child",
			seed:         cardDoc,
			id:           "in1",
			wantTop:      []string{"c1", "m1"},
			wantChildren: []string{"m2"},
		},
		{
			name:    "unknown block",
			seed:    cardDoc,
			id:      "nope",
			wantErr: `no block "nope" in the current document`,
		},
		{
			name:    "option visual",
			seed:    choiceVisualDoc,
			id:      "v1",
			wantErr: `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`,
		},
		{
			name:    "triage item visual",
			seed:    triageVisualDoc,
			id:      "tv1",
			wantErr: `block "tv1" is the visual of item "i1" on triage "t1"; address the triage`,
		},
		{
			name:    "closed artifact",
			seed:    approvalDoc,
			id:      "a1",
			close:   true,
			wantErr: "closed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			start := handleStart(h.hc(body{Doc: json.RawMessage(tt.seed)}), doc.NoPacks, nilDisplay, noChannel)
			if !start.OK {
				t.Fatalf("start not ok: %s", start.Error)
			}
			if tt.close {
				if reply := handleClose(h.hc(body{}), h.assets); !reply.OK {
					t.Fatalf("close not ok: %s", reply.Error)
				}
			}
			reply := handleRemoveBlock(h.hc(body{ID: tt.id}))
			events := h.eventsOfType(t, start.SubjectID, EventBlockRemoved)
			if tt.wantErr != "" {
				if reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
					t.Fatalf("remove: ok=%v err=%q, want %q", reply.OK, reply.Error, tt.wantErr)
				}
				if len(events) != 0 {
					t.Fatalf("rejected remove appended %d block.removed, want 0", len(events))
				}
				return
			}
			if !reply.OK {
				t.Fatalf("remove not ok: %s", reply.Error)
			}
			if len(events) != 1 {
				t.Fatalf("block.removed events = %d, want 1", len(events))
			}
			st := reduceSubject(t, h, start.SubjectID)
			gotTop := make([]string, len(st.Doc.Blocks))
			for i, blk := range st.Doc.Blocks {
				gotTop[i] = blk.BlockID()
			}
			if !slices.Equal(gotTop, tt.wantTop) {
				t.Fatalf("top-level ids = %v, want %v", gotTop, tt.wantTop)
			}
			children := doc.Children(st.Doc.Blocks[0])
			gotChildren := make([]string, len(children))
			for i, child := range children {
				gotChildren[i] = child.BlockID()
			}
			if !slices.Equal(gotChildren, tt.wantChildren) {
				t.Fatalf("child ids = %v, want %v", gotChildren, tt.wantChildren)
			}
		})
	}
}

func TestPushPack(t *testing.T) {
	reg := packLoader(t, writePackTree(t)).Current()
	h := newHarness(t)
	handleStart(h.hc(body{Title: "T"}), reg, nilDisplay, noChannel)
	declared := `{"version":1,"title":"T","blocks":[{"id":"c1","type":"example.callout","tone":"warn"}]}`
	if reply := handlePush(h.hc(body{Doc: json.RawMessage(declared)}), reg, nilDisplay); !reply.OK {
		t.Fatalf("push declared pack block: %s", reply.Error)
	}
	undeclared := `{"version":1,"title":"T","blocks":[{"id":"g1","type":"ghost.thing"}]}`
	reply := handlePush(h.hc(body{Doc: json.RawMessage(undeclared)}), reg, nilDisplay)
	if reply.OK || !strings.Contains(reply.Error, "not installed") {
		t.Fatalf("push undeclared dotted type: ok=%v err=%q, want 'not installed'", reply.OK, reply.Error)
	}
}

func TestClose(t *testing.T) {
	h := newHarness(t)
	start := handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
	if reply := handleClose(h.hc(body{Summary: "done"}), h.assets); !reply.OK {
		t.Fatalf("close not ok: %s", reply.Error)
	}
	if got := h.eventsOfType(t, start.SubjectID, EventPresentClosed); len(got) != 1 {
		t.Fatalf("got %d present.closed, want 1", len(got))
	}
	sub, err := h.resolver.Store.Get(context.Background(), start.SubjectID)
	if err != nil {
		t.Fatalf("get subject: %v", err)
	}
	if sub.Status != statusClosed {
		t.Fatalf("status = %q, want closed", sub.Status)
	}
	if reply := handleClose(h.hc(body{}), h.assets); reply.OK || !strings.Contains(reply.Error, "already closed") {
		t.Fatalf("re-close: ok=%v err=%q", reply.OK, reply.Error)
	}
}

func TestReply(t *testing.T) {
	tests := []struct {
		name    string
		doc     string // seeds start; empty starts a subject with no document
		note    string // block a human note "f1" is filed on before the reply
		blockID string
		re      string
		md      string
		wantErr string
	}{
		{name: "top-level approval", doc: approvalDoc, blockID: "a1", md: "answered"},
		{name: "answers a note", doc: approvalDoc, note: "a1", blockID: "a1", re: "f1", md: "fixed"},
		{name: "unknown note", doc: approvalDoc, note: "a1", blockID: "a1", re: "f9", md: "x", wantErr: `no feedback "f9" on this artifact`},
		{name: "card child input", doc: cardDoc, blockID: "in1", md: "noted"},
		{name: "non-interactive markdown", doc: cardDoc, blockID: "m1", md: "fyi"},
		{name: "option visual", doc: choiceVisualDoc, blockID: "v1", md: "x", wantErr: `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`},
		{name: "unknown block", doc: approvalDoc, blockID: "nope", md: "x", wantErr: `unknown block "nope"`},
		{name: "reply before any doc", doc: "", blockID: "a1", md: "x", wantErr: `unknown block "a1"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			seed := body{Title: "T"}
			if tt.doc != "" {
				seed = body{Doc: json.RawMessage(tt.doc)}
			}
			start := handleStart(h.hc(seed), doc.NoPacks, nilDisplay, noChannel)
			if !start.OK {
				t.Fatalf("start not ok: %s", start.Error)
			}
			if tt.note != "" {
				fileNote(t, h, start.SubjectID, tt.note, "f1")
			}
			reply := handleReply(h.hc(body{BlockID: tt.blockID, Re: tt.re, Md: tt.md}))
			got := h.eventsOfType(t, start.SubjectID, EventReplyCreated)
			if tt.wantErr != "" {
				if reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
					t.Fatalf("reply %s: ok=%v err=%q, want %q", tt.name, reply.OK, reply.Error, tt.wantErr)
				}
				if len(got) != 0 {
					t.Fatalf("rejected reply appended %d reply.created, want 0", len(got))
				}
				return
			}
			if !reply.OK {
				t.Fatalf("reply not ok: %s", reply.Error)
			}
			if len(got) != 1 {
				t.Fatalf("got %d reply.created, want 1", len(got))
			}
			var p struct{ BlockID, Md, Re string }
			if err := json.Unmarshal(got[0].Payload, &p); err != nil {
				t.Fatalf("decode reply payload: %v", err)
			}
			if p.BlockID != tt.blockID || p.Md != tt.md || p.Re != tt.re {
				t.Fatalf("reply payload = %+v, want blockId=%q md=%q re=%q", p, tt.blockID, tt.md, tt.re)
			}
		})
	}
}

func TestAReplyWithoutReAnswersTheNewestUnansweredNote(t *testing.T) {
	type note struct{ block, id string }
	tests := []struct {
		name     string
		doc      string
		notes    []note
		answered []note
		blockID  string
		wantRe   string
	}{
		{name: "no note stays a block reply", doc: approvalDoc, blockID: "a1"},
		{name: "newest note", doc: approvalDoc, notes: []note{{"a1", "f1"}, {"a1", "f2"}}, blockID: "a1", wantRe: "f2"},
		{
			name: "skips an answered note", doc: approvalDoc,
			notes: []note{{"a1", "f1"}, {"a1", "f2"}}, answered: []note{{"a1", "f2"}}, blockID: "a1", wantRe: "f1",
		},
		{
			name: "every note answered stays a block reply", doc: approvalDoc,
			notes: []note{{"a1", "f1"}}, answered: []note{{"a1", "f1"}}, blockID: "a1",
		},
		{
			name: "a card takes the newest note on its children", doc: cardDoc,
			notes: []note{{"c1", "f1"}, {"in1", "f2"}, {"m1", "f3"}}, blockID: "c1", wantRe: "f2",
		},
		{name: "a note on another block is not this block's", doc: cardDoc, notes: []note{{"m1", "f1"}}, blockID: "c1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			start := handleStart(h.hc(body{Doc: json.RawMessage(tt.doc)}), doc.NoPacks, nilDisplay, noChannel)
			if !start.OK {
				t.Fatalf("start not ok: %s", start.Error)
			}
			for _, n := range tt.notes {
				fileNote(t, h, start.SubjectID, n.block, n.id)
			}
			for _, n := range tt.answered {
				if r := handleReply(h.hc(body{BlockID: n.block, Re: n.id, Md: "done"})); !r.OK {
					t.Fatalf("answer %s: %s", n.id, r.Error)
				}
			}
			if r := handleReply(h.hc(body{BlockID: tt.blockID, Md: "reply"})); !r.OK {
				t.Fatalf("reply not ok: %s", r.Error)
			}
			got := h.eventsOfType(t, start.SubjectID, EventReplyCreated)
			var p struct{ Re string }
			if err := json.Unmarshal(got[len(got)-1].Payload, &p); err != nil {
				t.Fatalf("decode reply payload: %v", err)
			}
			if p.Re != tt.wantRe {
				t.Fatalf("re = %q, want %q", p.Re, tt.wantRe)
			}
		})
	}
}

func TestRound(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(t *testing.T, h *harness)
		title     string
		wantErr   string
		wantRound int
	}{
		{
			name: "advance on a dirty round",
			setup: func(t *testing.T, h *harness) {
				if r := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel); !r.OK {
					t.Fatalf("start not ok: %s", r.Error)
				}
			},
			wantRound: 2,
		},
		{
			name: "title-only on a clean round after submit",
			setup: func(t *testing.T, h *harness) {
				start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
				// A submit on the dirty round closes it and advances to round 2; the
				// live block keeps its round-1 stamp, so round 2 is clean.
				if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
					SubjectID: start.SubjectID, Origin: ccevent.OriginHuman, Type: EventSubmit,
					Payload: injectIdentity(EventSubmit, json.RawMessage(`{"revision":1}`)),
				}); err != nil {
					t.Fatalf("append submit: %v", err)
				}
			},
			title:     "Round Two",
			wantRound: 2,
		},
		{
			name: "rejected on a closed artifact",
			setup: func(_ *testing.T, h *harness) {
				handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
				handleClose(h.hc(body{}), h.assets)
			},
			wantErr: "closed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			tt.setup(t, h)
			reply := handleRound(h.hc(body{Title: tt.title}))
			if tt.wantErr != "" {
				if reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
					t.Fatalf("round: ok=%v err=%q, want %q", reply.OK, reply.Error, tt.wantErr)
				}
				return
			}
			if !reply.OK {
				t.Fatalf("round not ok: %s", reply.Error)
			}
			var res result
			if err := json.Unmarshal(reply.Body, &res); err != nil {
				t.Fatalf("decode result: %v", err)
			}
			if res.Round != tt.wantRound {
				t.Fatalf("round = %d, want %d", res.Round, tt.wantRound)
			}
		})
	}

	t.Run("advance freezes all tops and emits no carry", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(twoApprovalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1")
		reply := handleRound(h.hc(body{}))
		if !reply.OK {
			t.Fatalf("round not ok: %s", reply.Error)
		}
		starts := h.eventsOfType(t, start.SubjectID, EventRoundStarted)
		if len(starts) != 1 {
			t.Fatalf("round.started events = %d, want 1", len(starts))
		}
		if strings.Contains(string(starts[0].Payload), "carry") {
			t.Fatalf("round.started carries ids: %s", starts[0].Payload)
		}
		st := reduceSubject(t, h, start.SubjectID)
		if got := st.Rounds.BlockRounds["a1"]; got != 1 {
			t.Fatalf("a1 round = %d, want 1 (frozen)", got)
		}
		if got := st.Rounds.BlockRounds["a2"]; got != 1 {
			t.Fatalf("a2 round = %d, want 1 (frozen; no carry)", got)
		}
		if st.Rounds.Current != 2 {
			t.Fatalf("current = %d, want 2", st.Rounds.Current)
		}
		if len(st.Rounds.History) != 1 {
			t.Fatalf("history len = %d, want 1", len(st.Rounds.History))
		}
	})
}

func TestRevising(t *testing.T) {
	tests := []struct {
		name     string
		seed     string
		blockIDs []string
		note     string
		close    bool
		wantErr  string
		wantIDs  []string
	}{
		{
			name:     "announce top-level id records the working set",
			seed:     approvalDoc,
			blockIDs: []string{"a1"},
			note:     "reworking",
			wantIDs:  []string{"a1"},
		},
		{
			name:     "child id resolves to enclosing card",
			seed:     cardDoc,
			blockIDs: []string{"in1"},
			wantIDs:  []string{"c1"},
		},
		{
			name:     "child and card ids dedupe in first-seen order",
			seed:     cardDoc,
			blockIDs: []string{"in1", "m1", "c1"},
			wantIDs:  []string{"c1", "m1"},
		},
		{
			name:     "visual id points to its choice",
			seed:     choiceVisualDoc,
			blockIDs: []string{"v1"},
			wantErr:  `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`,
		},
		{
			name:     "unknown id is rejected",
			seed:     approvalDoc,
			blockIDs: []string{"nope"},
			wantErr:  `revising names "nope", which is not in the current document`,
		},
		{
			name:    "doc-level note with no ids skips id validation",
			seed:    approvalDoc,
			note:    "drafting a new step",
			wantIDs: []string{},
		},
		{
			name:    "bare clear records an empty set with no note",
			seed:    approvalDoc,
			wantIDs: []string{},
		},
		{
			name:     "rejected on a closed artifact",
			seed:     approvalDoc,
			blockIDs: []string{"a1"},
			close:    true,
			wantErr:  "closed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			start := handleStart(h.hc(body{Doc: json.RawMessage(tt.seed)}), doc.NoPacks, nilDisplay, noChannel)
			if !start.OK {
				t.Fatalf("start not ok: %s", start.Error)
			}
			if tt.close {
				if reply := handleClose(h.hc(body{}), h.assets); !reply.OK {
					t.Fatalf("close not ok: %s", reply.Error)
				}
			}
			reply := handleRevising(h.hc(body{BlockIDs: tt.blockIDs, Note: tt.note}))
			events := h.eventsOfType(t, start.SubjectID, EventRevisingChanged)
			if tt.wantErr != "" {
				if reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
					t.Fatalf("revising: ok=%v err=%q, want %q", reply.OK, reply.Error, tt.wantErr)
				}
				if len(events) != 0 {
					t.Fatalf("rejected revising appended %d revising.changed, want 0", len(events))
				}
				return
			}
			if !reply.OK {
				t.Fatalf("revising not ok: %s", reply.Error)
			}
			if len(events) != 1 {
				t.Fatalf("revising.changed events = %d, want 1", len(events))
			}
			var payload struct {
				BlockIDs []string `json:"blockIds"`
				Note     *string  `json:"note"`
			}
			if err := json.Unmarshal(events[0].Payload, &payload); err != nil {
				t.Fatalf("decode revising payload: %v", err)
			}
			if !slices.Equal(payload.BlockIDs, tt.wantIDs) {
				t.Fatalf("event blockIds = %v, want %v", payload.BlockIDs, tt.wantIDs)
			}
			if tt.note == "" && payload.Note != nil {
				t.Fatalf("event note = %q, want absent", *payload.Note)
			}
			if tt.note != "" && (payload.Note == nil || *payload.Note != tt.note) {
				t.Fatalf("event note = %v, want %q", payload.Note, tt.note)
			}
			st := reduceSubject(t, h, start.SubjectID)
			if !slices.Equal(st.Revising.BlockIDs, tt.wantIDs) {
				t.Fatalf("revising.blockIds = %v, want %v", st.Revising.BlockIDs, tt.wantIDs)
			}
			if st.Revising.Note != tt.note {
				t.Fatalf("revising.note = %q, want %q", st.Revising.Note, tt.note)
			}
		})
	}
}

func reduceSubject(t *testing.T, h *harness, subjectID string) state.State {
	t.Helper()
	events, err := loadEvents(context.Background(), h.cc.DB(), subjectID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	st, err := state.Reduce(events)
	if err != nil {
		t.Fatalf("reduce: %v", err)
	}
	return st
}

// engageDecision records a human approval on blockID directly on the log, as the
// REST plane would, so the block's round counts as engaged.
func engageDecision(t *testing.T, h *harness, subjectID, blockID string) {
	t.Helper()
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: subjectID, Origin: ccevent.OriginHuman, Type: EventDecisionCreated,
		Payload: injectIdentity(EventDecisionCreated, json.RawMessage(fmt.Sprintf(`{"blockId":%q,"verdict":"approved"}`, blockID))),
	}); err != nil {
		t.Fatalf("append decision: %v", err)
	}
	ageEvents(t, h, subjectID)
}

// fileNote records a human note id on blockID directly on the log, as the REST
// plane would.
func fileNote(t *testing.T, h *harness, subjectID, blockID, id string) {
	t.Helper()
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: subjectID, Origin: ccevent.OriginHuman, Type: EventFeedbackCreated,
		Payload: injectIdentity(EventFeedbackCreated, json.RawMessage(fmt.Sprintf(`{"id":%q,"blockId":%q,"text":"a note"}`, id, blockID))),
	}); err != nil {
		t.Fatalf("append feedback: %v", err)
	}
}

// submitRevision records a human submit on rev, closing the dirty round it names
// and advancing to the next (clean) round.
func submitRevision(t *testing.T, h *harness, subjectID string, rev int) {
	t.Helper()
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: subjectID, Origin: ccevent.OriginHuman, Type: EventSubmit,
		Payload: injectIdentity(EventSubmit, json.RawMessage(fmt.Sprintf(`{"revision":%d}`, rev))),
	}); err != nil {
		t.Fatalf("append submit: %v", err)
	}
}

func TestUpsertBlockRoundIntent(t *testing.T) {
	const newTop = `{"id":"b1","type":"approval"}`

	t.Run("engaged round demands an explicit intent", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1")
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(newTop)}), doc.NoPacks)
		if reply.OK {
			t.Fatalf("engaged upsert without intent: ok=%v", reply.OK)
		}
		for _, want := range []string{"--round current", "--round new", "freeze read-only"} {
			if !strings.Contains(reply.Error, want) {
				t.Fatalf("error %q missing %q", reply.Error, want)
			}
		}
		if got := h.eventsOfType(t, start.SubjectID, EventBlockUpserted); len(got) != 0 {
			t.Fatalf("rejected upsert appended %d block.upserted, want 0", len(got))
		}
	})

	t.Run("current joins the engaged round", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1")
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(newTop), Round: "current"}), doc.NoPacks)
		if !reply.OK {
			t.Fatalf("current upsert not ok: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if res.Round != 0 {
			t.Fatalf("round = %d, want 0 (no advance)", res.Round)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventRoundStarted); len(got) != 0 {
			t.Fatalf("current appended %d round.started, want 0", len(got))
		}
		st := reduceSubject(t, h, start.SubjectID)
		if got := st.Rounds.BlockRounds["b1"]; got != 1 {
			t.Fatalf("b1 round = %d, want 1 (joined current)", got)
		}
		if len(st.Rounds.History) != 0 {
			t.Fatalf("history len = %d, want 0", len(st.Rounds.History))
		}
	})

	t.Run("new closes the engaged round; new top enters, prior tops freeze", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(twoApprovalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1") // a1 answered; a2 still awaiting
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(newTop), Round: "new", Title: "Round Two"}), doc.NoPacks)
		if !reply.OK {
			t.Fatalf("new upsert not ok: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if res.Round != 2 {
			t.Fatalf("round = %d, want 2", res.Round)
		}
		starts := h.eventsOfType(t, start.SubjectID, EventRoundStarted)
		if len(starts) != 1 {
			t.Fatalf("round.started events = %d, want 1", len(starts))
		}
		var payload struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal(starts[0].Payload, &payload); err != nil {
			t.Fatalf("decode round.started: %v", err)
		}
		if payload.Title != "Round Two" {
			t.Fatalf("title = %q, want %q", payload.Title, "Round Two")
		}
		if strings.Contains(string(starts[0].Payload), "carry") {
			t.Fatalf("round.started carries ids: %s", starts[0].Payload)
		}
		st := reduceSubject(t, h, start.SubjectID)
		if got := st.Rounds.BlockRounds["a1"]; got != 1 {
			t.Fatalf("a1 round = %d, want 1 (answered, frozen)", got)
		}
		if got := st.Rounds.BlockRounds["a2"]; got != 1 {
			t.Fatalf("a2 round = %d, want 1 (frozen; no carry)", got)
		}
		if got := st.Rounds.BlockRounds["b1"]; got != 2 {
			t.Fatalf("b1 round = %d, want 2 (new top, upserted into current)", got)
		}
		if len(st.Rounds.History) != 1 {
			t.Fatalf("history len = %d, want 1", len(st.Rounds.History))
		}
	})

	t.Run("re-upsert of an existing id while engaged needs no intent", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1")
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(`{"id":"a1","type":"markdown","md":"replaced"}`), Reopen: []string{"a1"}}), doc.NoPacks)
		if !reply.OK {
			t.Fatalf("re-upsert of existing id not ok: %s", reply.Error)
		}
	})

	t.Run("new top on a dirty but unengaged round needs no intent", func(t *testing.T) {
		h := newHarness(t)
		handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(newTop)}), doc.NoPacks)
		if !reply.OK {
			t.Fatalf("unengaged upsert not ok: %s", reply.Error)
		}
	})

	t.Run("new top on a clean round needs no intent", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		submitRevision(t, h, start.SubjectID, 1)
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(newTop)}), doc.NoPacks)
		if !reply.OK {
			t.Fatalf("clean-round upsert not ok: %s", reply.Error)
		}
	})

	t.Run("an unknown round intent is rejected", func(t *testing.T) {
		h := newHarness(t)
		handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(newTop), Round: "bogus"}), doc.NoPacks)
		if reply.OK || !strings.Contains(reply.Error, "unknown round intent") {
			t.Fatalf("bogus intent: ok=%v err=%q", reply.OK, reply.Error)
		}
	})

	t.Run("new on a clean round appends no round.started", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		submitRevision(t, h, start.SubjectID, 1)
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(newTop), Round: "new"}), doc.NoPacks)
		if !reply.OK {
			t.Fatalf("new on clean round not ok: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if res.Round != 0 {
			t.Fatalf("round = %d, want 0 (no-op on clean round)", res.Round)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventRoundStarted); len(got) != 0 {
			t.Fatalf("clean-round --round new appended %d round.started, want 0", len(got))
		}
	})
}

func TestPushRoundIntent(t *testing.T) {
	const newTopDoc = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"approval"},{"id":"b1","type":"approval"}]}`
	const sameIDDoc = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"markdown","md":"same"}]}`
	const childApprovalDoc = `{"version":1,"title":"Board","blocks":[{"id":"c1","type":"card","children":[{"id":"a1","type":"approval"}]}]}`
	const promotedChildDoc = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"approval"}]}`

	push := func(h *harness, docJSON, round, title string) ccd.Reply {
		return handlePush(h.hc(body{Doc: json.RawMessage(docJSON), Round: round, Title: title}), doc.NoPacks, nilDisplay)
	}

	t.Run("engaged round demands an explicit intent", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1")
		reply := push(h, newTopDoc, "", "")
		if reply.OK {
			t.Fatalf("engaged push without intent: ok=%v", reply.OK)
		}
		for _, want := range []string{"--round current", "--round new", "freeze read-only"} {
			if !strings.Contains(reply.Error, want) {
				t.Fatalf("error %q missing %q", reply.Error, want)
			}
		}
		if got := h.eventsOfType(t, start.SubjectID, EventDocReplaced); len(got) != 1 {
			t.Fatalf("rejected push changed doc.replaced count to %d, want 1 (seed only)", len(got))
		}
	})

	t.Run("current joins the engaged round", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1")
		reply := push(h, newTopDoc, "current", "")
		if !reply.OK {
			t.Fatalf("current push not ok: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if res.Round != 0 {
			t.Fatalf("round = %d, want 0 (no advance)", res.Round)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventRoundStarted); len(got) != 0 {
			t.Fatalf("current appended %d round.started, want 0", len(got))
		}
		st := reduceSubject(t, h, start.SubjectID)
		if got := st.Rounds.BlockRounds["b1"]; got != 1 {
			t.Fatalf("b1 round = %d, want 1 (joined current)", got)
		}
		if len(st.Rounds.History) != 0 {
			t.Fatalf("history len = %d, want 0", len(st.Rounds.History))
		}
	})

	t.Run("new closes the engaged round; unchanged tops stay, new tops enter", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1")
		reply := push(h, newTopDoc, "new", "Round Two")
		if !reply.OK {
			t.Fatalf("new push not ok: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if res.Round != 2 {
			t.Fatalf("round = %d, want 2", res.Round)
		}
		starts := h.eventsOfType(t, start.SubjectID, EventRoundStarted)
		if len(starts) != 1 {
			t.Fatalf("round.started events = %d, want 1", len(starts))
		}
		if strings.Contains(string(starts[0].Payload), "carry") {
			t.Fatalf("push round.started carries ids: %s", starts[0].Payload)
		}
		st := reduceSubject(t, h, start.SubjectID)
		if got := st.Rounds.BlockRounds["a1"]; got != 1 {
			t.Fatalf("a1 round = %d, want 1 (unchanged, retained in closed round)", got)
		}
		if got := st.Rounds.BlockRounds["b1"]; got != 2 {
			t.Fatalf("b1 round = %d, want 2 (new top enters current)", got)
		}
		if len(st.Rounds.History) != 1 {
			t.Fatalf("history len = %d, want 1", len(st.Rounds.History))
		}
	})

	t.Run("a push with no new top while engaged needs no intent", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		engageDecision(t, h, start.SubjectID, "a1")
		if reply := handlePush(h.hc(body{Doc: json.RawMessage(sameIDDoc), Reopen: []string{"a1"}}), doc.NoPacks, nilDisplay); !reply.OK {
			t.Fatalf("same-id push not ok: %s", reply.Error)
		}
	})

	t.Run("promoting a card child to top level requires intent", func(t *testing.T) {
		tests := []struct {
			name   string
			round  string
			wantOK bool
		}{
			{name: "unspecified is rejected"},
			{name: "current is accepted", round: "current", wantOK: true},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				h := newHarness(t)
				start := handleStart(h.hc(body{Doc: json.RawMessage(childApprovalDoc)}), doc.NoPacks, nilDisplay, noChannel)
				engageDecision(t, h, start.SubjectID, "a1")
				reply := handlePush(h.hc(body{Doc: json.RawMessage(promotedChildDoc), Round: tt.round, Reopen: []string{"a1"}}), doc.NoPacks, nilDisplay)
				if reply.OK != tt.wantOK {
					t.Fatalf("push: ok=%v err=%q, want ok=%v", reply.OK, reply.Error, tt.wantOK)
				}
				if !tt.wantOK {
					for _, want := range []string{"--round current", "--round new", "freeze read-only"} {
						if !strings.Contains(reply.Error, want) {
							t.Fatalf("error %q missing %q", reply.Error, want)
						}
					}
					if got := h.eventsOfType(t, start.SubjectID, EventDocReplaced); len(got) != 1 {
						t.Fatalf("rejected push changed doc.replaced count to %d, want 1 (seed only)", len(got))
					}
					return
				}
				st := reduceSubject(t, h, start.SubjectID)
				loc, ok := doc.Locate(st.Doc, "a1")
				if !ok || loc.Kind != doc.TopLevel {
					t.Fatalf("promoted a1 location = %+v, found=%v; want top level", loc, ok)
				}
			})
		}
	})

	t.Run("new top on a dirty but unengaged round needs no intent", func(t *testing.T) {
		h := newHarness(t)
		handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		if reply := push(h, newTopDoc, "", ""); !reply.OK {
			t.Fatalf("unengaged push not ok: %s", reply.Error)
		}
	})

	t.Run("new top on a clean round needs no intent", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		submitRevision(t, h, start.SubjectID, 1)
		if reply := push(h, newTopDoc, "", ""); !reply.OK {
			t.Fatalf("clean-round push not ok: %s", reply.Error)
		}
	})

	t.Run("an unknown round intent is rejected", func(t *testing.T) {
		h := newHarness(t)
		handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		reply := push(h, newTopDoc, "bogus", "")
		if reply.OK || !strings.Contains(reply.Error, "unknown round intent") {
			t.Fatalf("bogus intent: ok=%v err=%q", reply.OK, reply.Error)
		}
	})

	t.Run("new on a clean round appends no round.started", func(t *testing.T) {
		h := newHarness(t)
		start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
		submitRevision(t, h, start.SubjectID, 1)
		reply := push(h, newTopDoc, "new", "")
		if !reply.OK {
			t.Fatalf("new on clean round not ok: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if res.Round != 0 {
			t.Fatalf("round = %d, want 0 (no-op on clean round)", res.Round)
		}
		if got := h.eventsOfType(t, start.SubjectID, EventRoundStarted); len(got) != 0 {
			t.Fatalf("clean-round --round new appended %d round.started, want 0", len(got))
		}
	})
}

func TestOutcomes(t *testing.T) {
	h := newHarness(t)
	start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
	// A human decision lands directly on the log, as the REST plane would append it.
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: start.SubjectID, Origin: ccevent.OriginHuman, Type: EventDecisionCreated,
		Payload: injectIdentity(EventDecisionCreated, json.RawMessage(`{"blockId":"a1","verdict":"approved"}`)),
	}); err != nil {
		t.Fatalf("append decision: %v", err)
	}
	reply := handleOutcomes(h.hc(body{}), h.cursors)
	if !reply.OK {
		t.Fatalf("outcomes not ok: %s", reply.Error)
	}
	var res result
	if err := json.Unmarshal(reply.Body, &res); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	var st state.State
	if err := json.Unmarshal(res.State, &st); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if d, ok := st.Interactions.Decisions["a1"]; !ok || d.Verdict != "approved" {
		t.Fatalf("decisions = %+v, want a1 approved", st.Interactions.Decisions)
	}
	if st.Doc.Title != "Board" {
		t.Fatalf("reduced doc title = %q, want Board", st.Doc.Title)
	}
}

func TestNamedSessionNeverFallsBackToTheWindow(t *testing.T) {
	h := newHarness(t)
	start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
	if !start.OK {
		t.Fatalf("start not ok: %s", start.Error)
	}
	named := func(session string, b body) ccd.HandlerCtx {
		hc := h.hc(b)
		hc.Env.Session, hc.Env.ClaudePID = session, 0
		hc.Window = subject.Window{Session: session}
		return hc
	}

	if reply := handleOutcomes(named("s1", body{}), h.cursors); !reply.OK {
		t.Fatalf("outcomes for the bound session: %s", reply.Error)
	}
	for name, reply := range map[string]ccd.Reply{
		"outcomes": handleOutcomes(named("s-unknown", body{}), h.cursors),
		"reply":    handleReply(named("s-unknown", body{BlockID: "a1", Md: "hi"})),
		"close":    handleClose(named("s-unknown", body{}), h.assets),
	} {
		if reply.OK || !strings.Contains(reply.Error, `session "s-unknown"`) {
			t.Fatalf("%s for an unbound session = %+v, want an error naming s-unknown", name, reply)
		}
	}
}

func appendStored(t *testing.T, h *harness, subjectID, eventType string, payload json.RawMessage) {
	t.Helper()
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: subjectID, Origin: ccevent.OriginAgent, Type: eventType,
		Payload: injectIdentity(eventType, payload),
	}); err != nil {
		t.Fatalf("append %s: %v", eventType, err)
	}
}

func TestStoredUnknownKeysLoadWhileWritesRejectThem(t *testing.T) {
	docs := []struct {
		name    string
		doc     string
		wantErr string
	}{
		{
			name:    "doc key",
			doc:     `{"version":1,"title":"Legacy","legacy":true,"blocks":[{"id":"a1","type":"approval"}]}`,
			wantErr: `unknown field "legacy"`,
		},
		{
			name:    "top-level block key",
			doc:     `{"version":1,"title":"Legacy","blocks":[{"id":"a1","type":"approval","allowFeedback":false}]}`,
			wantErr: `block "a1": decode approval block: json: unknown field "allowFeedback"`,
		},
		{
			name:    "card child key",
			doc:     `{"version":1,"title":"Legacy","blocks":[{"id":"c1","type":"card","children":[{"id":"a1","type":"approval","allowFeedback":false}]}]}`,
			wantErr: `block "c1": decode card block: block "a1": decode approval block: json: unknown field "allowFeedback"`,
		},
		{
			name:    "every level",
			doc:     storedLegacyDoc,
			wantErr: `unknown field "legacy"`,
		},
	}
	for _, tt := range docs {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			if reply := handleStart(h.hc(body{Doc: json.RawMessage(tt.doc)}), doc.NoPacks, nilDisplay, noChannel); reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
				t.Fatalf("start --doc: ok=%v err=%q, want %q", reply.OK, reply.Error, tt.wantErr)
			}
			start := handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
			appendStored(t, h, start.SubjectID, EventDocReplaced, docReplacedPayload(json.RawMessage(tt.doc), 1, nil, nil, Writer{}))
			if st := reduceSubject(t, h, start.SubjectID); st.Doc.Title != "Legacy" {
				t.Fatalf("reduced doc title = %q, want Legacy", st.Doc.Title)
			}
			if reply := handlePush(h.hc(body{Doc: json.RawMessage(tt.doc)}), doc.NoPacks, nilDisplay); reply.OK || !strings.Contains(reply.Error, tt.wantErr) {
				t.Fatalf("push: ok=%v err=%q, want %q", reply.OK, reply.Error, tt.wantErr)
			}
			if got := h.eventsOfType(t, start.SubjectID, EventDocReplaced); len(got) != 1 {
				t.Fatalf("got %d doc.replaced, want only the stored one", len(got))
			}
			reply := handleOutcomes(h.hc(body{}), h.cursors)
			if !reply.OK {
				t.Fatalf("outcomes not ok: %s", reply.Error)
			}
			var res result
			if err := json.Unmarshal(reply.Body, &res); err != nil {
				t.Fatalf("decode result: %v", err)
			}
			var st state.State
			if err := json.Unmarshal(res.State, &st); err != nil {
				t.Fatalf("decode state: %v", err)
			}
			if rev := pushRev(t, h, approvalDoc); rev != 2 {
				t.Fatalf("push over stored history revision = %d, want 2", rev)
			}
		})
	}

	blocks := []struct {
		name    string
		block   string
		wantErr string
	}{
		{
			name:    "top-level block key",
			block:   `{"id":"a9","type":"approval","allowFeedback":false}`,
			wantErr: `block "a9": decode approval block: json: unknown field "allowFeedback"`,
		},
		{
			name:    "card child key",
			block:   `{"id":"c9","type":"card","children":[{"id":"a9","type":"approval","allowFeedback":false}]}`,
			wantErr: `block "c9": decode card block: block "a9": decode approval block: json: unknown field "allowFeedback"`,
		},
	}
	for _, tt := range blocks {
		t.Run("update-block "+tt.name, func(t *testing.T) {
			h := newHarness(t)
			start := handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
			appendStored(t, h, start.SubjectID, EventDocReplaced, docReplacedPayload(json.RawMessage(storedLegacyDoc), 1, nil, nil, Writer{}))
			appendStored(t, h, start.SubjectID, EventBlockUpserted, blockUpsertedPayload(json.RawMessage(tt.block), "", Writer{}))
			st := reduceSubject(t, h, start.SubjectID)
			if _, ok := doc.Locate(st.Doc, "a9"); !ok {
				t.Fatal("stored block a9 missing from the reduced document")
			}
			reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(tt.block)}), doc.NoPacks)
			if reply.OK || reply.Error != tt.wantErr {
				t.Fatalf("update-block: ok=%v err=%q, want %q", reply.OK, reply.Error, tt.wantErr)
			}
			if got := h.eventsOfType(t, start.SubjectID, EventBlockUpserted); len(got) != 1 {
				t.Fatalf("got %d block.upserted, want only the stored one", len(got))
			}
			if reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(`{"id":"m9","type":"markdown","md":"hi"}`)}), doc.NoPacks); !reply.OK {
				t.Fatalf("update-block over stored history not ok: %s", reply.Error)
			}
		})
	}
}

func TestPushRoundRetention(t *testing.T) {
	const (
		a1v1     = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"markdown","md":"v1"}]}`
		a1v2     = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"markdown","md":"v2"}]}`
		a1v1b1   = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"markdown","md":"v1"},{"id":"b1","type":"markdown","md":"x"}]}`
		b1only   = `{"version":1,"title":"Board","blocks":[{"id":"b1","type":"markdown","md":"x"}]}`
		twoV1W1  = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"markdown","md":"v1"},{"id":"a2","type":"markdown","md":"w1"}]}`
		twoV1W2  = `{"version":1,"title":"Board","blocks":[{"id":"a1","type":"markdown","md":"v1"},{"id":"a2","type":"markdown","md":"w2"}]}`
		cardsV1  = `{"version":1,"title":"Board","blocks":[{"id":"card-a","type":"card","children":[{"id":"x1","type":"markdown","md":"v1"}]},{"id":"card-b","type":"card","children":[{"id":"y1","type":"markdown","md":"same"}]}]}`
		cardsChg = `{"version":1,"title":"Board","blocks":[{"id":"card-a","type":"card","children":[{"id":"x1","type":"markdown","md":"v2"}]},{"id":"card-b","type":"card","children":[{"id":"y1","type":"markdown","md":"same"}]}]}`
	)
	tests := []struct {
		name         string
		seed         string
		advance      bool // submit to close the seed round before the test push
		push         string
		round        string
		wantRounds   map[string]int
		wantRetained []string // nil => the retained key must be absent from the payload
	}{
		{
			name:         "unchanged block keeps its round across a submit boundary",
			seed:         a1v1,
			advance:      true,
			push:         a1v1,
			wantRounds:   map[string]int{"a1": 1},
			wantRetained: []string{"a1"},
		},
		{
			name:       "content-changed block re-enters the current round",
			seed:       a1v1,
			advance:    true,
			push:       a1v2,
			wantRounds: map[string]int{"a1": 2},
		},
		{
			name:         "new block enters while the unchanged one stays",
			seed:         a1v1,
			advance:      true,
			push:         a1v1b1,
			wantRounds:   map[string]int{"a1": 1, "b1": 2},
			wantRetained: []string{"a1"},
		},
		{
			name:         "a child-content change re-enters the parent card",
			seed:         cardsV1,
			advance:      true,
			push:         cardsChg,
			wantRounds:   map[string]int{"card-a": 2, "card-b": 1},
			wantRetained: []string{"card-b"},
		},
		{
			name:         "unchanged plus --round new stays in the old round while changed enters",
			seed:         twoV1W1,
			push:         twoV1W2,
			round:        "new",
			wantRounds:   map[string]int{"a1": 1, "a2": 2},
			wantRetained: []string{"a1"},
		},
		{
			name:         "--round current adds the new block to the current round",
			seed:         a1v1,
			advance:      true,
			push:         a1v1b1,
			round:        "current",
			wantRounds:   map[string]int{"a1": 1, "b1": 2},
			wantRetained: []string{"a1"},
		},
		{
			name:       "retained key is absent when nothing is unchanged",
			seed:       a1v1,
			advance:    true,
			push:       b1only,
			wantRounds: map[string]int{"b1": 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			start := handleStart(h.hc(body{Doc: json.RawMessage(tt.seed)}), doc.NoPacks, nilDisplay, noChannel)
			if !start.OK {
				t.Fatalf("start not ok: %s", start.Error)
			}
			if tt.advance {
				submitRevision(t, h, start.SubjectID, 1)
			}
			reply := handlePush(h.hc(body{Doc: json.RawMessage(tt.push), Round: tt.round}), doc.NoPacks, nilDisplay)
			if !reply.OK {
				t.Fatalf("push not ok: %s", reply.Error)
			}
			st := reduceSubject(t, h, start.SubjectID)
			if len(st.Rounds.BlockRounds) != len(tt.wantRounds) {
				t.Fatalf("blockRounds = %v, want %v", st.Rounds.BlockRounds, tt.wantRounds)
			}
			for id, r := range tt.wantRounds {
				if got := st.Rounds.BlockRounds[id]; got != r {
					t.Fatalf("blockRounds[%q] = %d, want %d (full %v)", id, got, r, st.Rounds.BlockRounds)
				}
			}
			docs := h.eventsOfType(t, start.SubjectID, EventDocReplaced)
			last := string(docs[len(docs)-1].Payload)
			hasKey := strings.Contains(last, `"retained"`)
			if tt.wantRetained == nil {
				if hasKey {
					t.Fatalf("retained key present, want absent: %s", last)
				}
				return
			}
			var p struct {
				Retained []string `json:"retained"`
			}
			if err := json.Unmarshal([]byte(last), &p); err != nil {
				t.Fatalf("decode doc.replaced: %v", err)
			}
			if !slices.Equal(p.Retained, tt.wantRetained) {
				t.Fatalf("retained = %v, want %v", p.Retained, tt.wantRetained)
			}
		})
	}
}

func TestPushRevisionsConcurrent(t *testing.T) {
	h := newHarness(t)
	start := handleStart(h.hc(body{Title: "T"}), doc.NoPacks, nilDisplay, noChannel)
	if !start.OK {
		t.Fatalf("start not ok: %s", start.Error)
	}
	const n = 16
	revs := make([]int, n)
	var g errgroup.Group
	for i := range n {
		g.Go(func() error {
			reply := handlePush(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay)
			if !reply.OK {
				return fmt.Errorf("push %d: %s", i, reply.Error)
			}
			var res result
			if err := json.Unmarshal(reply.Body, &res); err != nil {
				return fmt.Errorf("decode push %d: %w", i, err)
			}
			revs[i] = res.Revision
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		t.Fatalf("concurrent pushes: %v", err)
	}
	got := append([]int(nil), revs...)
	slices.Sort(got)
	for i := range n {
		if got[i] != i+1 {
			t.Fatalf("revisions = %v, want exactly 1..%d with no duplicates", got, n)
		}
	}
}

func pushRev(t *testing.T, h *harness, docJSON string) int {
	t.Helper()
	reply := handlePush(h.hc(body{Doc: json.RawMessage(docJSON)}), doc.NoPacks, nilDisplay)
	if !reply.OK {
		t.Fatalf("push not ok: %s", reply.Error)
	}
	var res result
	if err := json.Unmarshal(reply.Body, &res); err != nil {
		t.Fatalf("decode push result: %v", err)
	}
	return res.Revision
}

func revisionOf(t *testing.T, e ccevent.Event) int {
	t.Helper()
	var p struct {
		Revision int `json:"revision"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		t.Fatalf("decode doc.replaced payload: %v", err)
	}
	return p.Revision
}

func TestAnOpDecodesOnlyTheEventsSinceThePreviousOp(t *testing.T) {
	h := newHarness(t)
	start := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), doc.NoPacks, nilDisplay, noChannel)
	if !start.OK {
		t.Fatalf("start: %s", start.Error)
	}
	if reply := handleOutcomes(h.hc(body{}), h.cursors); !reply.OK {
		t.Fatalf("outcomes: %s", reply.Error)
	}
	if _, err := h.cc.DB().Exec(`UPDATE events SET payload='{' WHERE subject_id=? AND seq=1`, start.SubjectID); err != nil {
		t.Fatal(err)
	}
	if reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(`{"id":"m1","type":"markdown","md":"hi"}`), Round: "current"}), doc.NoPacks); !reply.OK {
		t.Fatalf("upsert = %s, want ok without re-decoding the history outcomes reduced", reply.Error)
	}
	reply := handleOutcomes(h.hc(body{}), h.cursors)
	if !reply.OK {
		t.Fatalf("outcomes = %s, want ok from the caught-up state", reply.Error)
	}
	var res result
	if err := json.Unmarshal(reply.Body, &res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.State), `"m1"`) {
		t.Fatalf("outcomes state = %s, want the upserted m1", res.State)
	}
}

func loadEvents(ctx context.Context, db *sql.DB, subjectID string) ([]state.Event, error) {
	return loadEventsAfter(ctx, db, subjectID, 0)
}

func TestMoveBlockReordersTheBoardAndRetainsEveryCard(t *testing.T) {
	const board = `{"version":1,"title":"Board","blocks":[{"id":"a","type":"markdown","md":"a"},{"id":"b","type":"markdown","md":"b"},{"id":"c","type":"markdown","md":"c"}]}`
	for _, tt := range []struct {
		name, id, after, wantErr string
		want                     []string
	}{
		{name: "to the top", id: "c", want: []string{"c", "a", "b"}},
		{name: "after another", id: "a", after: "b", want: []string{"b", "a", "c"}},
		{name: "unknown block", id: "nope", wantErr: `no top-level block "nope" to move`},
		{name: "unknown after", id: "a", after: "nope", wantErr: `--after names "nope", not a top-level block`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			start := handleStart(h.hc(body{Doc: json.RawMessage(board)}), doc.NoPacks, nilDisplay, noChannel)
			if !start.OK {
				t.Fatalf("start not ok: %s", start.Error)
			}
			before := len(h.eventsOfType(t, start.SubjectID, EventDocReplaced))
			reply := handleMoveBlock(h.hc(body{ID: tt.id, After: tt.after}))
			replaced := h.eventsOfType(t, start.SubjectID, EventDocReplaced)
			if tt.wantErr != "" {
				if reply.OK || !strings.Contains(reply.Error, tt.wantErr) || len(replaced) != before {
					t.Fatalf("move: ok=%v err=%q, %d new doc.replaced; want %q and none", reply.OK, reply.Error, len(replaced)-before, tt.wantErr)
				}
				return
			}
			if !reply.OK || len(replaced) != before+1 {
				t.Fatalf("move: ok=%v err=%q, %d new doc.replaced; want one", reply.OK, reply.Error, len(replaced)-before)
			}
			if removed := h.eventsOfType(t, start.SubjectID, EventBlockRemoved); len(removed) != 0 {
				t.Fatalf("a move withdrew %d blocks, want none", len(removed))
			}
			var payload struct {
				Retained []string `json:"retained"`
			}
			if err := json.Unmarshal(replaced[len(replaced)-1].Payload, &payload); err != nil || !slices.Equal(payload.Retained, tt.want) {
				t.Fatalf("retained = %v, %v; want every block %v, so no Slack card is withdrawn", payload.Retained, err, tt.want)
			}
			st := reduceSubject(t, h, start.SubjectID)
			got := make([]string, len(st.Doc.Blocks))
			for i, blk := range st.Doc.Blocks {
				got[i] = blk.BlockID()
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("order = %v, want %v", got, tt.want)
			}
		})
	}
}

type showPacks struct{}

func (showPacks) ValidateBlock(typeName string, _ json.RawMessage) error {
	if typeName == uiPageType || strings.HasPrefix(typeName, displayPackPrefix) {
		return nil
	}
	return fmt.Errorf("pack block type %q is not installed", typeName)
}

func (showPacks) Interactive(typeName string) bool { return typeName == uiPageType }

func TestShow(t *testing.T) {
	const (
		pageOne   = `{"id":"page-one-11111111","type":"ui.page","title":"Storage options","blocks":[{"kind":"text","text":"v1"}]}`
		pageOneV2 = `{"id":"page-one-11111111","type":"ui.page","title":"Storage options","blocks":[{"kind":"text","text":"v2"}]}`
		pageTwo   = `{"id":"page-two-22222222","type":"ui.page","title":"Pricing notes","blocks":[{"kind":"text","text":"second"}]}`
	)
	tailnet := func(_ context.Context, slug string, port int) []string {
		return []string{fmt.Sprintf("http://host.tail.ts.net:%d/p/%s", port, slug)}
	}

	t.Run("no open artifact creates standalone board-mode headless page", func(t *testing.T) {
		h := newHarness(t)
		reply := handleShow(h.hc(body{Title: "Storage options", Block: json.RawMessage(pageOne)}), showPacks{}, tailnet, noChannel)
		if !reply.OK {
			t.Fatalf("show: %s", reply.Error)
		}
		var res result
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if !strings.Contains(res.URL, "/p/storage-options--") {
			t.Fatalf("url = %q, want /p/storage-options--<hash>", res.URL)
		}
		if len(res.TailnetURLs) != 1 || !strings.Contains(res.TailnetURLs[0], "/p/storage-options--") {
			t.Fatalf("tailnet = %v, want one tailnet url", res.TailnetURLs)
		}
		st := reduceSubject(t, h, reply.SubjectID)
		if st.Doc.Presentation == nil || *st.Doc.Presentation != "board" {
			t.Fatalf("presentation = %v, want board", st.Doc.Presentation)
		}
		if len(st.Doc.Blocks) != 1 {
			t.Fatalf("blocks = %d, want 1", len(st.Doc.Blocks))
		}
		pb, ok := st.Doc.Blocks[0].(*doc.PackBlock)
		if !ok || pb.Type != uiPageType || pb.ID != "page-one-11111111" {
			t.Fatalf("block = %#v, want ui.page page-one-11111111", st.Doc.Blocks[0])
		}
		if string(pb.Fields["headless"]) != "true" {
			t.Fatalf("headless = %s, want true", pb.Fields["headless"])
		}
	})

	t.Run("standalone page preserves explicit headless false", func(t *testing.T) {
		h := newHarness(t)
		explicit := `{"id":"page-one-11111111","type":"ui.page","title":"Storage","headless":false,"blocks":[{"kind":"text","text":"v1"}]}`
		reply := handleShow(h.hc(body{Title: "Storage", Block: json.RawMessage(explicit)}), showPacks{}, nilDisplay, noChannel)
		if !reply.OK {
			t.Fatalf("show: %s", reply.Error)
		}
		st := reduceSubject(t, h, reply.SubjectID)
		pb := st.Doc.Blocks[0].(*doc.PackBlock)
		if string(pb.Fields["headless"]) != "false" {
			t.Fatalf("headless = %s, want false", pb.Fields["headless"])
		}
	})

	t.Run("open shown page is replaced in place", func(t *testing.T) {
		h := newHarness(t)
		first := handleShow(h.hc(body{Title: "Storage options", Block: json.RawMessage(pageOne)}), showPacks{}, nilDisplay, noChannel)
		if !first.OK {
			t.Fatalf("first show: %s", first.Error)
		}
		second := handleShow(h.hc(body{Title: "Pricing notes", Block: json.RawMessage(pageTwo)}), showPacks{}, nilDisplay, noChannel)
		if !second.OK {
			t.Fatalf("second show: %s", second.Error)
		}
		if second.SubjectID != first.SubjectID {
			t.Fatalf("second subject = %q, want same %q", second.SubjectID, first.SubjectID)
		}
		st := reduceSubject(t, h, first.SubjectID)
		if st.Doc.Title != "Pricing notes" || len(st.Doc.Blocks) != 1 || st.Doc.Blocks[0].BlockID() != "page-two-22222222" {
			t.Fatalf("doc = %+v, want replaced pageTwo", st.Doc)
		}
		if len(h.eventsOfType(t, first.SubjectID, EventDocReplaced)) != 2 {
			t.Fatalf("doc.replaced count = %d, want 2", len(h.eventsOfType(t, first.SubjectID, EventDocReplaced)))
		}
	})

	t.Run("open display page is replaced by shown ui.page and vice versa even after interaction", func(t *testing.T) {
		h := newHarness(t)
		disp := handleStart(h.hc(body{Doc: json.RawMessage(displayDoc)}), showPacks{}, nilDisplay, noChannel)
		if !disp.OK {
			t.Fatalf("start display: %s", disp.Error)
		}
		page := handleShow(h.hc(body{Title: "Storage options", Block: json.RawMessage(pageOne)}), showPacks{}, nilDisplay, noChannel)
		if !page.OK || page.SubjectID != disp.SubjectID {
			t.Fatalf("show over display: ok=%v err=%q subject=%q want %q", page.OK, page.Error, page.SubjectID, disp.SubjectID)
		}
		interact := func(blockID string) {
			if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
				SubjectID: disp.SubjectID,
				Origin:    ccevent.OriginHuman,
				Type:      EventPackInteraction,
				Payload:   json.RawMessage(fmt.Sprintf(`{"blockId":%q,"payload":{"kind":"action"}}`, blockID)),
			}); err != nil {
				t.Fatalf("append interaction: %v", err)
			}
			board := boardFor(h.cc.DB(), disp.SubjectID)
			board.mu.Lock()
			board.touching[blockID] = time.Now()
			board.mu.Unlock()
		}
		interact("page-one-11111111")
		next := handleShow(h.hc(body{Title: "Pricing notes", Block: json.RawMessage(pageTwo)}), showPacks{}, nilDisplay, noChannel)
		if !next.OK || next.SubjectID != disp.SubjectID {
			t.Fatalf("show over interacted shown page: ok=%v err=%q subject=%q want %q", next.OK, next.Error, next.SubjectID, disp.SubjectID)
		}
		interact("page-two-22222222")
		back := handleStart(h.hc(body{Doc: json.RawMessage(displayDoc)}), showPacks{}, nilDisplay, noChannel)
		if !back.OK || back.SubjectID != disp.SubjectID {
			t.Fatalf("display over interacted shown page: ok=%v err=%q subject=%q want %q", back.OK, back.Error, back.SubjectID, disp.SubjectID)
		}
	})

	t.Run("open decision board appends ui.page and updates same file in place without disturbing verdicts or round", func(t *testing.T) {
		h := newHarness(t)
		board := handleStart(h.hc(body{Doc: json.RawMessage(twoApprovalDoc)}), showPacks{}, tailnet, noChannel)
		if !board.OK {
			t.Fatalf("start board: %s", board.Error)
		}
		engageDecision(t, h, board.SubjectID, "a1")

		first := handleShow(h.hc(body{Title: "Storage options", Block: json.RawMessage(pageOne)}), showPacks{}, tailnet, noChannel)
		if !first.OK {
			t.Fatalf("show on board: %s", first.Error)
		}
		if first.SubjectID != board.SubjectID {
			t.Fatalf("subject = %q, want board %q", first.SubjectID, board.SubjectID)
		}
		var res result
		if err := json.Unmarshal(first.Body, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if len(res.TailnetURLs) != 1 || !strings.Contains(res.URL, "/p/board--") {
			t.Fatalf("reply = (url=%q tailnet=%v), want board urls", res.URL, res.TailnetURLs)
		}

		st := reduceSubject(t, h, board.SubjectID)
		if len(st.Doc.Blocks) != 3 || st.Doc.Blocks[2].BlockID() != "page-one-11111111" {
			t.Fatalf("blocks = %d (last=%v), want 3 ending with pageOne", len(st.Doc.Blocks), st.Doc.Blocks[len(st.Doc.Blocks)-1].BlockID())
		}
		pb := st.Doc.Blocks[2].(*doc.PackBlock)
		if _, set := pb.Fields["headless"]; set {
			t.Fatalf("board block set headless=%s, want unset", pb.Fields["headless"])
		}
		if st.Interactions.Decisions["a1"].Verdict != "approved" {
			t.Fatalf("a1 verdict = %q, want approved", st.Interactions.Decisions["a1"].Verdict)
		}
		if st.Rounds.Current != 1 || len(st.Rounds.History) != 0 {
			t.Fatalf("rounds = (current=%d history=%d), want unchanged round 1", st.Rounds.Current, len(st.Rounds.History))
		}

		again := handleShow(h.hc(body{Title: "Storage options", Block: json.RawMessage(pageOneV2)}), showPacks{}, tailnet, noChannel)
		if !again.OK || again.SubjectID != board.SubjectID {
			t.Fatalf("re-show: ok=%v err=%q subject=%q", again.OK, again.Error, again.SubjectID)
		}
		st = reduceSubject(t, h, board.SubjectID)
		if len(st.Doc.Blocks) != 3 {
			t.Fatalf("re-show blocks = %d, want 3 (updated in place)", len(st.Doc.Blocks))
		}
		if !strings.Contains(string(st.Doc.Blocks[2].(*doc.PackBlock).PayloadJSON()), `"v2"`) {
			t.Fatalf("re-show block payload = %s, want v2", st.Doc.Blocks[2].(*doc.PackBlock).PayloadJSON())
		}
		if st.Interactions.Decisions["a1"].Verdict != "approved" || st.Rounds.Current != 1 {
			t.Fatalf("re-show disturbed board state: decision=%+v rounds=%+v", st.Interactions.Decisions["a1"], st.Rounds)
		}

		other := handleShow(h.hc(body{Title: "Pricing notes", Block: json.RawMessage(pageTwo)}), showPacks{}, tailnet, noChannel)
		if !other.OK || other.SubjectID != board.SubjectID {
			t.Fatalf("second file show: ok=%v err=%q", other.OK, other.Error)
		}
		st = reduceSubject(t, h, board.SubjectID)
		if len(st.Doc.Blocks) != 4 || st.Doc.Blocks[3].BlockID() != "page-two-22222222" {
			t.Fatalf("second file blocks = %d, want 4 ending with pageTwo", len(st.Doc.Blocks))
		}
		if len(h.eventsOfType(t, board.SubjectID, EventDocReplaced)) != 1 {
			t.Fatalf("board doc.replaced = %d, want 1 (only initial board start)", len(h.eventsOfType(t, board.SubjectID, EventDocReplaced)))
		}
	})

	t.Run("new replace closed and named subagent guards", func(t *testing.T) {
		h := newHarness(t)
		board := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), showPacks{}, nilDisplay, noChannel)
		if !board.OK {
			t.Fatalf("start board: %s", board.Error)
		}
		if reply := handleShow(h.hc(body{Title: "Storage", Block: json.RawMessage(pageOne), New: true}), showPacks{}, nilDisplay, noChannel); reply.OK || !strings.Contains(reply.Error, "--replace") {
			t.Fatalf("show --new over open = (ok=%v err=%q), want refusal naming --replace", reply.OK, reply.Error)
		}
		child := childOf(h, body{Title: "Storage", Block: json.RawMessage(pageOne), Named: true}, "s2")
		if reply := handleShow(child, showPacks{}, nilDisplay, noChannel); reply.OK || !strings.Contains(reply.Error, "--new") {
			t.Fatalf("named subagent show = (ok=%v err=%q), want refusal naming --new", reply.OK, reply.Error)
		}
		replaced := handleShow(h.hc(body{Title: "Storage", Block: json.RawMessage(pageOne), Replace: true}), showPacks{}, nilDisplay, noChannel)
		if !replaced.OK || replaced.SubjectID == board.SubjectID {
			t.Fatalf("show --replace = (ok=%v err=%q subject=%q), want fresh artifact", replaced.OK, replaced.Error, replaced.SubjectID)
		}
		if reply := handleClose(h.hc(body{}), h.assets); !reply.OK {
			t.Fatalf("close: %s", reply.Error)
		}
		afterClose := handleShow(h.hc(body{Title: "Pricing", Block: json.RawMessage(pageTwo)}), showPacks{}, nilDisplay, noChannel)
		if !afterClose.OK || afterClose.SubjectID == replaced.SubjectID {
			t.Fatalf("show after close = (ok=%v err=%q subject=%q), want fresh artifact", afterClose.OK, afterClose.Error, afterClose.SubjectID)
		}
	})
}

func TestNamedPagesSurviveWindowSettle(t *testing.T) {
	const (
		displayDocV2 = `{"version":1,"title":"probe.html","blocks":[{"id":"artifact","type":"display.artifact","kind":"html","source":"probe v2"}]}`
		pageOne      = `{"id":"page-one-11111111","type":"ui.page","title":"Storage options","blocks":[{"kind":"text","text":"v1"}]}`
		pageOneV2    = `{"id":"page-one-11111111","type":"ui.page","title":"Storage options","blocks":[{"kind":"text","text":"v2"}]}`
	)
	h := newHarness(t)
	ctx := context.Background()

	board := handleStart(h.hc(body{Doc: json.RawMessage(approvalDoc)}), showPacks{}, nilDisplay, noChannel)
	if !board.OK {
		t.Fatalf("start main board: %s", board.Error)
	}

	htmlPage := handleStart(childOf(h, body{Doc: json.RawMessage(displayDoc), Named: true, New: true}, "page-html"), showPacks{}, nilDisplay, noChannel)
	if !htmlPage.OK {
		t.Fatalf("start named html page: %s", htmlPage.Error)
	}
	var htmlRes result
	if err := json.Unmarshal(htmlPage.Body, &htmlRes); err != nil {
		t.Fatalf("decode html page result: %v", err)
	}

	jsonPage := handleShow(childOf(h, body{Title: "Storage options", Block: json.RawMessage(pageOne), Named: true, New: true}, "page-json"), showPacks{}, nilDisplay, noChannel)
	if !jsonPage.OK {
		t.Fatalf("show named json page: %s", jsonPage.Error)
	}
	var jsonRes result
	if err := json.Unmarshal(jsonPage.Body, &jsonRes); err != nil {
		t.Fatalf("decode json page result: %v", err)
	}

	for i, id := range []string{board.SubjectID, htmlPage.SubjectID, jsonPage.SubjectID} {
		if _, err := h.cc.DB().ExecContext(ctx, `UPDATE subjects SET created_at=? WHERE id=?`, int64(1000 + i*60), id); err != nil {
			t.Fatalf("set created_at for %s: %v", id, err)
		}
	}

	mainWindow := subject.Window{Session: "s1", ClaudePID: 100}
	for i := range 2 {
		boot, err := h.resolver.Settle(ctx, mainWindow, scopeSentinel)
		if err != nil {
			t.Fatalf("Settle %d: %v", i+1, err)
		}
		if boot != "" {
			t.Fatalf("Settle %d detached %q, want none", i+1, boot)
		}
	}

	for _, want := range []struct {
		session string
		id      string
		pid     int
	}{
		{session: "s1", id: board.SubjectID, pid: 100},
		{session: "page-html", id: htmlPage.SubjectID, pid: 0},
		{session: "page-json", id: jsonPage.SubjectID, pid: 0},
	} {
		sub, ok, err := h.resolver.Store.FindBySessionScope(ctx, want.session, scopeSentinel)
		if err != nil || !ok || sub.ID != want.id || sub.ClaudePID != want.pid {
			t.Fatalf("session %q = (id=%q pid=%d ok=%v err=%v), want (id=%q pid=%d ok=true)",
				want.session, sub.ID, sub.ClaudePID, ok, err, want.id, want.pid)
		}
	}

	htmlAgain := handleStart(childOf(h, body{Doc: json.RawMessage(displayDocV2), Named: true}, "page-html"), showPacks{}, nilDisplay, noChannel)
	if !htmlAgain.OK {
		t.Fatalf("re-show named html page: %s", htmlAgain.Error)
	}
	var htmlAgainRes result
	if err := json.Unmarshal(htmlAgain.Body, &htmlAgainRes); err != nil {
		t.Fatalf("decode html re-show result: %v", err)
	}
	if htmlAgain.SubjectID != htmlPage.SubjectID || htmlAgainRes.URL != htmlRes.URL {
		t.Fatalf("html re-show = (id=%q url=%q), want (id=%q url=%q)",
			htmlAgain.SubjectID, htmlAgainRes.URL, htmlPage.SubjectID, htmlRes.URL)
	}
	htmlState := reduceSubject(t, h, htmlPage.SubjectID)
	if !strings.Contains(string(htmlState.Doc.Blocks[0].(*doc.PackBlock).PayloadJSON()), `"probe v2"`) {
		t.Fatalf("html re-show payload = %s, want probe v2", htmlState.Doc.Blocks[0].(*doc.PackBlock).PayloadJSON())
	}

	jsonAgain := handleShow(childOf(h, body{Title: "Storage options", Block: json.RawMessage(pageOneV2), Named: true}, "page-json"), showPacks{}, nilDisplay, noChannel)
	if !jsonAgain.OK {
		t.Fatalf("re-show named json page: %s", jsonAgain.Error)
	}
	var jsonAgainRes result
	if err := json.Unmarshal(jsonAgain.Body, &jsonAgainRes); err != nil {
		t.Fatalf("decode json re-show result: %v", err)
	}
	if jsonAgain.SubjectID != jsonPage.SubjectID || jsonAgainRes.URL != jsonRes.URL {
		t.Fatalf("json re-show = (id=%q url=%q), want (id=%q url=%q)",
			jsonAgain.SubjectID, jsonAgainRes.URL, jsonPage.SubjectID, jsonRes.URL)
	}
	jsonState := reduceSubject(t, h, jsonPage.SubjectID)
	if !strings.Contains(string(jsonState.Doc.Blocks[0].(*doc.PackBlock).PayloadJSON()), `"v2"`) {
		t.Fatalf("json re-show payload = %s, want v2", jsonState.Doc.Blocks[0].(*doc.PackBlock).PayloadJSON())
	}

	boot, err := h.resolver.Settle(ctx, mainWindow, scopeSentinel)
	if err != nil {
		t.Fatalf("Settle after re-show: %v", err)
	}
	if boot != "" {
		t.Fatalf("Settle after re-show detached %q, want none", boot)
	}
	for _, want := range []struct {
		session string
		id      string
	}{
		{session: "page-html", id: htmlPage.SubjectID},
		{session: "page-json", id: jsonPage.SubjectID},
	} {
		sub, ok, err := h.resolver.Store.FindBySessionScope(ctx, want.session, scopeSentinel)
		if err != nil || !ok || sub.ID != want.id || sub.ClaudePID != 0 {
			t.Fatalf("after re-show session %q = (id=%q pid=%d ok=%v err=%v), want (id=%q pid=0 ok=true)",
				want.session, sub.ID, sub.ClaudePID, ok, err, want.id)
		}
	}
}
