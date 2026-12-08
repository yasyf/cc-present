package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yasyf/cc-present/internal/doc"
)

type deleteCall struct {
	waits, card string
}

type fakeDeleter struct {
	mu    sync.Mutex
	calls []deleteCall
	fail  int
}

func (f *fakeDeleter) delete(_ context.Context, waits, card string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, deleteCall{waits, card})
	if f.fail > 0 {
		f.fail--
		return errors.New("cc-slack is not running")
	}
	return nil
}

func (f *fakeDeleter) made() []deleteCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]deleteCall(nil), f.calls...)
}

func mirrorTo(t *testing.T, h *harness, f *fakeDeleter) {
	t.Helper()
	mirrors.Store(h.cc.DB(), &slackMirror{append: h.cc.AppendEvent, delete: f.delete})
	t.Cleanup(func() { mirrors.Delete(h.cc.DB()) })
}

func settled(t *testing.T, h *harness, subjectID string) {
	t.Helper()
	board := boardFor(h.cc.DB(), subjectID)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		board.mu.Lock()
		busy := board.settling
		board.mu.Unlock()
		if !busy {
			return
		}
	}
	t.Fatal("the Slack mirror never finished")
}

func deletedReplies(t *testing.T, h *harness, subjectID string) []string {
	t.Helper()
	var mds []string
	for _, ev := range h.eventsOfType(t, subjectID, EventReplyCreated) {
		var p struct {
			Md       string `json:"md"`
			Withdrew int64  `json:"withdrew"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.Withdrew != 0 {
			mds = append(mds, p.Md)
		}
	}
	return mds
}

func postSynced(t *testing.T, h *harness, card string) string {
	t.Helper()
	r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(card)}), doc.NoPacks, nilDisplay)
	if !r.OK {
		t.Fatal(r.Error)
	}
	return r.SubjectID
}

func TestRemovingASlackCardDeletesItsSlackCardOnceAcrossARestart(t *testing.T) {
	h := newHarness(t)
	f := &fakeDeleter{}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(`{"id":"note","type":"markdown","md":"context"}`)}), doc.NoPacks); !r.OK {
		t.Fatal(r.Error)
	}
	if r := handleRemoveBlock(slackWindow(h, body{ID: "note", Reason: "stale"})); !r.OK {
		t.Fatal(r.Error)
	}
	if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge", Reason: "superseded by step 4"})); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	want := deleteCall{"step-3:merge", slackPermalink}
	if got := f.made(); len(got) != 1 || got[0] != want {
		t.Fatalf("deletes = %+v, want only %+v", got, want)
	}
	if got := deletedReplies(t, h, sub); len(got) != 1 || !strings.Contains(got[0], "superseded by step 4") {
		t.Fatalf("deleted replies = %q, want one naming the reason", got)
	}

	forgetBoardsExcept(h.cc.DB(), nil)
	board, err := caughtUp(context.Background(), h.cc.DB(), sub)
	if err != nil {
		t.Fatal(err)
	}
	board.mu.Unlock()
	settled(t, h, sub)
	if got := f.made(); len(got) != 1 {
		t.Fatalf("deletes after a restart = %+v, want the card deleted once", got)
	}
}

func TestACardReplacedByANewOneIsDeletedAndItsReplacementMustBeAPermalink(t *testing.T) {
	h := newHarness(t)
	f := &fakeDeleter{}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	const next = "https://example.slack.com/archives/D1/p1800000009000100"
	if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge", Reason: "a new version asks again", ReplacedBy: "slack.com/no-scheme"})); r.OK {
		t.Fatal("remove-block took a --replaced-by that is no https permalink")
	}
	if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge", Reason: "a new version asks again", ReplacedBy: next})); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	want := deleteCall{"step-3:merge", slackPermalink}
	if got := f.made(); len(got) != 1 || got[0] != want {
		t.Fatalf("deletes = %+v, want %+v", got, want)
	}
}

func TestAFailedDeleteRetriesOnTheBoardsNextEvent(t *testing.T) {
	h := newHarness(t)
	f := &fakeDeleter{fail: 1}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge"})); !r.OK {
		t.Fatalf("a failed Slack edit blocked the removal: %s", r.Error)
	}
	settled(t, h, sub)
	if got := deletedReplies(t, h, sub); len(got) != 0 {
		t.Fatalf("a failed delete was recorded as deleted: %q", got)
	}
	postSynced(t, h, strings.ReplaceAll(syncedCardJSON, "step-3:merge", "step-4:release"))
	board, err := caughtUp(context.Background(), h.cc.DB(), sub)
	if err != nil {
		t.Fatal(err)
	}
	board.mu.Unlock()
	settled(t, h, sub)
	want := deleteCall{"step-3:merge", slackPermalink}
	if got := f.made(); len(got) != 2 || got[1] != want {
		t.Fatalf("deletes = %+v, want a retry of %+v", got, want)
	}
	if got := deletedReplies(t, h, sub); len(got) != 1 {
		t.Fatalf("deleted replies = %q, want one after the retry", got)
	}
}

func TestAnAnsweredSlackCardLeavesSlackWithTheBoard(t *testing.T) {
	h := newHarness(t)
	f := &fakeDeleter{}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
	if r := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !r.OK {
		t.Fatal(r.Error)
	}
	submitRevision(t, h, sub, 1)
	if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge", Reason: "done"})); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	if want := (deleteCall{"step-3:merge", slackPermalink}); !slices.Equal(f.made(), []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want the answered card gone from Slack too: %+v", f.made(), want)
	}
}

func TestATriageCardSplitIntoPagesLeavesSlackWithTheBoardByItsOwnID(t *testing.T) {
	h := newHarness(t)
	f := &fakeDeleter{}
	mirrorTo(t, h, f)
	items := `[{"id":"i1","label":"One"},{"id":"i2","label":"Two"},{"id":"i3","label":"Three"}]`
	sub := postSynced(t, h, `{"id":"rows","type":"card","title":"Approve these","slack":{"url":"`+slackPermalink+`"},"children":[{"id":"rows-items","type":"triage","items":`+items+`}]}`)
	if r := handleRemoveBlock(slackWindow(h, body{ID: "rows"})); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	if want := (deleteCall{"rows", slackPermalink}); !slices.Equal(f.made(), []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want %+v: cc-slack card-delete takes every page posted under rows:<n> with the first", f.made(), want)
	}
}

func TestAPushThatDropsAMirroredCardDeletesItFromSlackAndOneThatKeepsItDoesNot(t *testing.T) {
	h := newHarness(t)
	f := &fakeDeleter{}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	kept := `{"version":1,"title":"Board","blocks":[` + syncedCardJSON + `,{"id":"note","type":"markdown","md":"context"}]}`
	if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(kept), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	if got := f.made(); len(got) != 0 {
		t.Fatalf("deletes = %+v after a push that kept the card, want none", got)
	}
	dropped := `{"version":1,"title":"Board","blocks":[{"id":"note","type":"markdown","md":"context"}]}`
	if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(dropped), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	if want := (deleteCall{"step-3:merge", slackPermalink}); !slices.Equal(f.made(), []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want the dropped card %+v", f.made(), want)
	}
}
