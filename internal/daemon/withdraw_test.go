package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ccstore "github.com/yasyf/cc-interact/store"

	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/slackcards"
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

func mirrorStore(t *testing.T, cc *ccstore.Store, f *fakeDeleter) {
	t.Helper()
	mirrors.Store(cc.DB(), &slackMirror{append: cc.AppendEvent, delete: f.delete})
	t.Cleanup(func() { mirrors.Delete(cc.DB()) })
}

func mirrorTo(t *testing.T, h *harness, f *fakeDeleter) {
	t.Helper()
	mirrorStore(t, h.cc, f)
}

func waitFor(t *testing.T, what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatal(what)
}

func settledStore(t *testing.T, cc *ccstore.Store, subjectID string) {
	t.Helper()
	board := boardFor(cc.DB(), subjectID)
	waitFor(t, "the Slack mirror never finished", func() bool {
		board.mu.Lock()
		busy := board.settling
		board.mu.Unlock()
		return !busy
	})
}

func settled(t *testing.T, h *harness, subjectID string) {
	t.Helper()
	settledStore(t, h.cc, subjectID)
}

func deletedRepliesFrom(t *testing.T, cc *ccstore.Store, subjectID string) []string {
	t.Helper()
	all, err := cc.EventsSince(context.Background(), subjectID, 0, "")
	if err != nil {
		t.Fatalf("EventsSince: %v", err)
	}
	var mds []string
	for _, ev := range all {
		if ev.Type != EventReplyCreated {
			continue
		}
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

func deletedReplies(t *testing.T, h *harness, subjectID string) []string {
	t.Helper()
	return deletedRepliesFrom(t, h.cc, subjectID)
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

func TestASlackTapDeletesItsSlackCardOnceAndKeepsItResolvedOnTheBoard(t *testing.T) {
	h := newHarness(t)
	f := &fakeDeleter{}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
	if r := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	want := deleteCall{"step-3:merge", slackPermalink}
	if got := f.made(); !slices.Equal(got, []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want only %+v", got, want)
	}
	if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{"Deleted from Slack: answered"}) {
		t.Fatalf("deleted replies = %q, want one answering deletion", got)
	}
	st := reduceSubject(t, h, sub)
	card := cardOf(t, st, "step-3:merge")
	if card.Status != slackcards.Resolved || card.Slack != nil {
		t.Fatalf("card = %+v, want resolved on the board with no Slack ref", card)
	}
	if sel := st.Interactions.Choices["step-3:merge-answer"]; !slices.Equal(sel.OptionIDs, []string{"answer-2"}) {
		t.Fatalf("selection = %v, want Hold recorded", sel.OptionIDs)
	}
	replies := st.Interactions.Replies["step-3:merge"]
	if len(replies) != 2 || !strings.Contains(replies[0].Md, "Answered on [Slack]("+slackPermalink+")") || replies[1].Md != "Deleted from Slack: answered" {
		t.Fatalf("replies = %+v, want the Slack answer and the deletion note", replies)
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

func TestABoardAnswerDeletesItsSlackCardOnceAndACorrectionTouchesNothing(t *testing.T) {
	answerCalls := 0
	h := newSyncedRestHarness(t, func(_ context.Context, _, _, label string, _ bool, _ string) (slackcards.SlackAnswer, error) {
		answerCalls++
		return slackcards.SlackAnswer{Answered: true, Label: label}, nil
	})
	f := &fakeDeleter{}
	mirrorStore(t, h.cc, f)
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"pick","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`); w.Code != http.StatusOK {
		t.Fatalf("pick = %d %s", w.Code, w.Body)
	}
	settledStore(t, h.cc, h.id)
	want := deleteCall{"step-3:merge", slackPermalink}
	if got := f.made(); !slices.Equal(got, []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want only %+v", got, want)
	}
	if got := deletedRepliesFrom(t, h.cc, h.id); !slices.Equal(got, []string{"Deleted from Slack: answered"}) {
		t.Fatalf("deleted replies = %q, want one answering deletion", got)
	}
	st := h.reduce(t)
	card := cardOf(t, st, "step-3:merge")
	if card.Status != slackcards.Resolved || card.Slack != nil {
		t.Fatalf("card = %+v, want resolved on the board with no Slack ref", card)
	}
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"repick","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-2"]}}`); w.Code != http.StatusOK {
		t.Fatalf("correction = %d %s", w.Code, w.Body)
	}
	settledStore(t, h.cc, h.id)
	if answerCalls != 1 || len(f.made()) != 1 {
		t.Fatalf("cc-slack calls = %d answer, %d delete; want 1 each", answerCalls, len(f.made()))
	}
	if sel := h.reduce(t).Interactions.Choices["step-3:merge-answer"]; !slices.Equal(sel.OptionIDs, []string{"answer-2"}) {
		t.Fatalf("selection = %v, want the corrected pick", sel.OptionIDs)
	}
}

func TestAFailedDeleteOnAnAnsweredCardRetriesOnTheBoardsNextEvent(t *testing.T) {
	h := newHarness(t)
	f := &fakeDeleter{fail: 1}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
	if r := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !r.OK {
		t.Fatal(r.Error)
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
	if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{"Deleted from Slack: answered"}) {
		t.Fatalf("deleted replies = %q, want one after the retry", got)
	}
}
