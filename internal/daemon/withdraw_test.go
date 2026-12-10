package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ccd "github.com/yasyf/cc-interact/daemon"
	ccevent "github.com/yasyf/cc-interact/event"
	ccstore "github.com/yasyf/cc-interact/store"

	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/slackcards"
	"github.com/yasyf/cc-present/internal/state"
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

type lookupCall struct {
	session, thread string
	card            slackcards.StatusCard
}

type fakeLookup struct {
	mu        sync.Mutex
	calls     []lookupCall
	fail      int
	permalink string
	fn        func(session, thread string, card slackcards.StatusCard) (string, error)
}

func (f *fakeLookup) lookup(_ context.Context, session, thread string, card slackcards.StatusCard) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, lookupCall{session, thread, card})
	fn := f.fn
	if fn == nil {
		if f.fail > 0 {
			f.fail--
			f.mu.Unlock()
			return "", errors.New("cc-slack is not running")
		}
		permalink := f.permalink
		f.mu.Unlock()
		return permalink, nil
	}
	f.mu.Unlock()
	return fn(session, thread, card)
}

func (f *fakeLookup) made() []lookupCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]lookupCall(nil), f.calls...)
}

func mirrorStore(t *testing.T, cc *ccstore.Store, f *fakeDeleter) {
	t.Helper()
	mirrors.Store(cc.DB(), &slackMirror{append: cc.AppendEvent, delete: f.delete, timeout: slackCallTimeout})
	t.Cleanup(func() { mirrors.Delete(cc.DB()) })
}

func mirrorStoreWithLookup(t *testing.T, cc *ccstore.Store, f *fakeDeleter, l groupPoster) {
	t.Helper()
	mirrors.Store(cc.DB(), &slackMirror{append: cc.AppendEvent, delete: f.delete, lookup: l, timeout: slackCallTimeout})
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

func settledBoard(t *testing.T, board *reducedBoard) {
	t.Helper()
	waitFor(t, "the Slack mirror never finished", func() bool {
		board.mu.Lock()
		busy := board.settling
		board.mu.Unlock()
		return !busy
	})
}

func settledStore(t *testing.T, cc *ccstore.Store, subjectID string) {
	t.Helper()
	settledBoard(t, boardFor(cc.DB(), subjectID))
}

func settled(t *testing.T, h *harness, subjectID string) {
	t.Helper()
	settledStore(t, h.cc, subjectID)
}

type replyRecord struct {
	seq      int64
	blockID  string
	md       string
	slack    string
	waits    string
	withdrew int64
}

func replyRecordsFrom(t *testing.T, cc *ccstore.Store, subjectID string) []replyRecord {
	t.Helper()
	all, err := cc.EventsSince(context.Background(), subjectID, 0, "")
	if err != nil {
		t.Fatalf("EventsSince: %v", err)
	}
	var out []replyRecord
	for _, ev := range all {
		if ev.Type != EventReplyCreated {
			continue
		}
		var p struct {
			BlockID  string `json:"blockId"`
			Md       string `json:"md"`
			Slack    string `json:"slack"`
			Waits    string `json:"waits"`
			Withdrew int64  `json:"withdrew"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, replyRecord{ev.Seq, p.BlockID, p.Md, p.Slack, p.Waits, p.Withdrew})
	}
	return out
}

func deletedRepliesFrom(t *testing.T, cc *ccstore.Store, subjectID string) []string {
	t.Helper()
	var mds []string
	for _, r := range replyRecordsFrom(t, cc, subjectID) {
		if r.withdrew != 0 {
			mds = append(mds, r.md)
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
	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	postSynced(t, h, strings.Replace(strings.ReplaceAll(syncedCardJSON, "step-3:merge", "step-4:release"), slackPermalink, secondPermalink, 1))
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
	if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(`{"id":"note","type":"markdown","md":"context"}`), Round: "current"}), doc.NoPacks); !r.OK {
		t.Fatal(r.Error)
	}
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

func seedOldShapeResolve(t *testing.T, h *harness, session, cardJSON string) (string, int64) {
	t.Helper()
	hc := slackWindow(h, body{Block: json.RawMessage(cardJSON)})
	hc.Env.Session, hc.Window.Session = session, session
	r := handleSlackCard(hc, doc.NoPacks, nilDisplay)
	if !r.OK {
		t.Fatal(r.Error)
	}
	if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
		SubjectID: r.SubjectID, Origin: ccevent.OriginHuman, Type: EventChoiceSelected,
		Payload: mustJSON(map[string]any{"blockId": "step-3:merge-answer", "optionIds": []string{"answer-2"}}),
	}); err != nil {
		t.Fatal(err)
	}
	resolved := strings.Replace(cardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1)
	seq, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
		SubjectID: r.SubjectID, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
		Payload: blockUpsertedPayload(json.RawMessage(resolved), "", Writer{Lane: slackAnswerLane, keepOwner: true}),
	})
	if err != nil {
		t.Fatal(err)
	}
	forgetBoardsExcept(h.cc.DB(), nil)
	return r.SubjectID, seq
}

func TestAnOldResolvedCardIsDeletedOnceOnReplayAndNotAgain(t *testing.T) {
	h := newHarness(t)
	sub, settleSeq := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
	f := &fakeDeleter{}
	mirrorTo(t, h, f)
	if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
		t.Fatal(err)
	}
	settled(t, h, sub)
	want := deleteCall{"step-3:merge", slackPermalink}
	if got := f.made(); !slices.Equal(got, []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want only %+v", got, want)
	}
	var withdrew []replyRecord
	for _, r := range replyRecordsFrom(t, h.cc, sub) {
		if r.withdrew != 0 {
			withdrew = append(withdrew, r)
		}
	}
	if len(withdrew) != 1 || withdrew[0].blockID != "step-3:merge" || withdrew[0].md != "Deleted from Slack: answered" || withdrew[0].withdrew != settleSeq || withdrew[0].slack != slackPermalink {
		t.Fatalf("withdrew replies = %+v, want one answered deletion carrying %q for seq %d", withdrew, slackPermalink, settleSeq)
	}
	if upserts := h.eventsOfType(t, sub, EventBlockUpserted); len(upserts) != 1 {
		t.Fatalf("upserts = %d, want no re-stamping upsert for old cards", len(upserts))
	}

	forgetBoardsExcept(h.cc.DB(), nil)
	if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
		t.Fatal(err)
	}
	settled(t, h, sub)
	if got := f.made(); len(got) != 1 {
		t.Fatalf("deletes after second replay = %+v, want still 1", got)
	}
}

func TestAnOldResolvedCardReopenedOnTheSameURLIsNotDeleted(t *testing.T) {
	t.Run("old shape", func(t *testing.T) {
		h := newHarness(t)
		sub, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: blockUpsertedPayload(json.RawMessage(syncedCardJSON), "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)
		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("deletes = %+v, want none when the card reopened on the same URL", got)
		}
		if got := deletedReplies(t, h, sub); len(got) != 0 {
			t.Fatalf("deleted replies = %q, want none", got)
		}
	})

	t.Run("new shape", func(t *testing.T) {
		h := newHarness(t)
		sub := postSynced(t, h, syncedCardJSON)
		resolved := strings.Replace(strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, "", 1), `"type":"card",`, `"type":"card","status":"resolved",`, 1)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: cardSettledPayload(json.RawMessage(resolved), slackPermalink, answeredWithdrawReason, Writer{Lane: slackAnswerLane, keepOwner: true}),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: blockUpsertedPayload(json.RawMessage(syncedCardJSON), "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)
		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("deletes = %+v, want none when the card reopened on the same URL", got)
		}
	})
}

func TestAnOpenCardReplacingAURLPreventsDeletingTheResolvedCard(t *testing.T) {
	replacing := strings.ReplaceAll(strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, `"replaces":"`+slackPermalink+`",`, 1), "step-3:merge", "step-4:release")
	t.Run("old shape", func(t *testing.T) {
		h := newHarness(t)
		sub, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: blockUpsertedPayload(json.RawMessage(replacing), "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)
		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("deletes = %+v, want none when an open card replaces %q", got, slackPermalink)
		}
		if got := deletedReplies(t, h, sub); len(got) != 0 {
			t.Fatalf("deleted replies = %q, want none", got)
		}
	})

	t.Run("new shape", func(t *testing.T) {
		h := newHarness(t)
		sub := postSynced(t, h, syncedCardJSON)
		resolved := strings.Replace(strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, "", 1), `"type":"card",`, `"type":"card","status":"resolved",`, 1)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: cardSettledPayload(json.RawMessage(resolved), slackPermalink, answeredWithdrawReason, Writer{Lane: slackAnswerLane, keepOwner: true}),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: blockUpsertedPayload(json.RawMessage(replacing), "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)
		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("deletes = %+v, want none when an open card replaces %q", got, slackPermalink)
		}
		if got := deletedReplies(t, h, sub); len(got) != 0 {
			t.Fatalf("deleted replies = %q, want none", got)
		}
	})
}

func TestAfterAnOldCardsDeleteUpdateBlockDropsSlackAndRemoveBlockDoesNotDeleteAgain(t *testing.T) {
	for _, tc := range []struct {
		name  string
		block string
	}{
		{"update-block drops withdrawn slack", strings.Replace(strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1), "Merge #41 now?", "Merge #41 today?", 1)},
		{"update-block omitting slack does not restore withdrawn slack", strings.Replace(strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, `"status":"resolved",`, 1), "Merge #41 now?", "Merge #41 today?", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			sub, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
			f := &fakeDeleter{}
			mirrorTo(t, h, f)
			if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
				t.Fatal(err)
			}
			settled(t, h, sub)
			if len(f.made()) != 1 {
				t.Fatalf("initial deletes = %+v, want 1", f.made())
			}
			u := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(tc.block)}), doc.NoPacks)
			if !u.OK {
				t.Fatal(u.Error)
			}
			var res result
			if err := json.Unmarshal(u.Body, &res); err != nil {
				t.Fatal(err)
			}
			blk, err := doc.DecodeBlock(res.Reworded)
			if err != nil {
				t.Fatalf("decode reworded %s: %v", res.Reworded, err)
			}
			rewordedCard, ok := blk.(*doc.Card)
			if !ok || rewordedCard.Title != "Merge #41 today?" || rewordedCard.Status != slackcards.Resolved || rewordedCard.Slack != nil {
				t.Fatalf("reworded card = %+v, want updated title, resolved, and no Slack ref", rewordedCard)
			}
			card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge")
			if card.Title != "Merge #41 today?" || card.Slack != nil {
				t.Fatalf("board card = %+v, want updated title and no Slack ref", card)
			}
			r := handleReply(slackWindow(h, body{BlockID: "step-3:merge", Md: "Noted."}))
			var replyRes result
			if err := json.Unmarshal(r.Body, &replyRes); err != nil || !r.OK || replyRes.Waits != "" {
				t.Fatalf("reply = %+v (%s), want no Slack card waits id", replyRes, r.Error)
			}
			if len(f.made()) != 1 {
				t.Fatalf("deletes = %+v, want still 1", f.made())
			}
		})
	}

	t.Run("remove-block makes no second delete", func(t *testing.T) {
		h := newHarness(t)
		sub, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if len(f.made()) != 1 {
			t.Fatalf("initial deletes = %+v, want 1", f.made())
		}
		if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge", Reason: "done"})); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if len(f.made()) != 1 {
			t.Fatalf("deletes after remove-block = %+v, want still 1", f.made())
		}
		if got := deletedReplies(t, h, sub); len(got) != 1 {
			t.Fatalf("deleted replies = %q, want still 1", got)
		}
	})

	t.Run("push dropping old card makes no second delete", func(t *testing.T) {
		h := newHarness(t)
		sub, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if len(f.made()) != 1 {
			t.Fatalf("initial deletes = %+v, want 1", f.made())
		}
		dropped := `{"version":1,"title":"Board","blocks":[{"id":"note","type":"markdown","md":"context"}]}`
		if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(dropped), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if len(f.made()) != 1 {
			t.Fatalf("deletes after push drop = %+v, want still 1", f.made())
		}
	})
}

func TestTwoBoardsSettlingAtOnceSerializeDeletes(t *testing.T) {
	h := newHarness(t)
	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	secondCard := strings.Replace(syncedCardJSON, slackPermalink, secondPermalink, 1)
	sub1, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
	sub2, _ := seedOldShapeResolve(t, h, "s2", secondCard)

	var inFlight atomic.Int32
	var overlap atomic.Bool
	entered := make(chan string, 4)
	release := make(chan struct{})
	done := make(chan struct{})

	var mu sync.Mutex
	var calls []deleteCall
	mirrors.Store(h.cc.DB(), &slackMirror{
		append:  h.cc.AppendEvent,
		timeout: slackCallTimeout,
		delete: func(_ context.Context, waits, card string) error {
			if inFlight.Add(1) > 1 {
				overlap.Store(true)
			}
			mu.Lock()
			calls = append(calls, deleteCall{waits, card})
			mu.Unlock()
			entered <- card
			select {
			case <-release:
			case <-done:
			}
			inFlight.Add(-1)
			return nil
		},
	})
	t.Cleanup(func() { mirrors.Delete(h.cc.DB()) })
	t.Cleanup(func() { close(done) })

	if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first board delete never started")
	}
	select {
	case second := <-entered:
		t.Fatalf("second delete %q overlapped with the first", second)
	case <-time.After(50 * time.Millisecond):
	}
	release <- struct{}{}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("second board delete never started")
	}
	release <- struct{}{}

	settled(t, h, sub1)
	settled(t, h, sub2)
	if overlap.Load() {
		t.Fatal("two boards overlapped in the deleter")
	}
	mu.Lock()
	got := len(calls)
	mu.Unlock()
	if got != 2 {
		t.Fatalf("deletes = %d, want 2", got)
	}
	if got := deletedReplies(t, h, sub1); !slices.Equal(got, []string{"Deleted from Slack: answered"}) {
		t.Fatalf("board 1 deleted replies = %q, want one answered deletion", got)
	}
	if got := deletedReplies(t, h, sub2); !slices.Equal(got, []string{"Deleted from Slack: answered"}) {
		t.Fatalf("board 2 deleted replies = %q, want one answered deletion", got)
	}
}

func TestReopenWaitsForInFlightDelete(t *testing.T) {
	h := newHarness(t)
	sub, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
	submitRevision(t, h, sub, 1)
	forgetBoardsExcept(h.cc.DB(), nil)

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	done := make(chan struct{})
	var mu sync.Mutex
	var calls []deleteCall
	mirrors.Store(h.cc.DB(), &slackMirror{
		append:  h.cc.AppendEvent,
		timeout: slackCallTimeout,
		delete: func(_ context.Context, waits, card string) error {
			mu.Lock()
			calls = append(calls, deleteCall{waits, card})
			mu.Unlock()
			entered <- struct{}{}
			select {
			case <-release:
			case <-done:
			}
			return nil
		},
	})
	t.Cleanup(func() { mirrors.Delete(h.cc.DB()) })
	t.Cleanup(func() { close(done) })

	if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("delete never started")
	}

	reopened := make(chan ccd.Reply, 1)
	go func() {
		reopened <- handleUpsertBlock(slackWindow(h, body{
			Block:  json.RawMessage(syncedCardJSON),
			Reopen: []string{"step-3:merge"},
		}), doc.NoPacks)
	}()

	select {
	case r := <-reopened:
		t.Fatalf("reopen completed while delete was in flight: %+v", r)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	select {
	case r := <-reopened:
		if !r.OK {
			t.Fatalf("reopen failed: %s", r.Error)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reopen never completed after delete finished")
	}
	settled(t, h, sub)

	mu.Lock()
	gotCalls := append([]deleteCall(nil), calls...)
	mu.Unlock()
	want := deleteCall{"step-3:merge", slackPermalink}
	if !slices.Equal(gotCalls, []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want only %+v", gotCalls, want)
	}
	if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{"Deleted from Slack: answered"}) {
		t.Fatalf("deleted replies = %q, want one answered deletion", got)
	}
	card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge")
	if card.Status == slackcards.Resolved || card.Slack != nil {
		t.Fatalf("reopened card = %+v, want open with no withdrawn Slack ref", card)
	}
}

func TestReopenBeforeFinalCheckMakesZeroDeletes(t *testing.T) {
	h := newHarness(t)
	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	secondCard := strings.Replace(syncedCardJSON, slackPermalink, secondPermalink, 1)
	sub1, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
	sub2, _ := seedOldShapeResolve(t, h, "s2", secondCard)
	submitRevision(t, h, sub2, 1)
	forgetBoardsExcept(h.cc.DB(), nil)

	entered := make(chan string, 2)
	release := make(chan struct{})
	done := make(chan struct{})
	var mu sync.Mutex
	var calls []deleteCall
	mirrors.Store(h.cc.DB(), &slackMirror{
		append:  h.cc.AppendEvent,
		timeout: slackCallTimeout,
		delete: func(_ context.Context, waits, card string) error {
			mu.Lock()
			calls = append(calls, deleteCall{waits, card})
			mu.Unlock()
			entered <- card
			if card == slackPermalink {
				select {
				case <-release:
				case <-done:
				}
			}
			return nil
		},
	})
	t.Cleanup(func() { mirrors.Delete(h.cc.DB()) })
	t.Cleanup(func() { close(done) })

	b1, err := caughtUp(context.Background(), h.cc.DB(), sub1)
	if err != nil {
		t.Fatal(err)
	}
	b1.mu.Unlock()
	select {
	case got := <-entered:
		if got != slackPermalink {
			t.Fatalf("first delete = %q, want %q", got, slackPermalink)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first board delete never started")
	}

	b2, err := caughtUp(context.Background(), h.cc.DB(), sub2)
	if err != nil {
		t.Fatal(err)
	}
	if !b2.settling {
		b2.mu.Unlock()
		t.Fatal("second board did not schedule a settle")
	}
	b2.mu.Unlock()

	hc := slackWindow(h, body{
		Block:  json.RawMessage(secondCard),
		Reopen: []string{"step-3:merge"},
	})
	hc.Env.Session, hc.Window.Session = "s2", "s2"
	if r := handleUpsertBlock(hc, doc.NoPacks); !r.OK {
		t.Fatalf("reopen on second board failed: %s", r.Error)
	}

	close(release)
	settled(t, h, sub1)
	settled(t, h, sub2)

	mu.Lock()
	gotCalls := append([]deleteCall(nil), calls...)
	mu.Unlock()
	want := deleteCall{"step-3:merge", slackPermalink}
	if !slices.Equal(gotCalls, []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want only %+v", gotCalls, want)
	}
	if got := deletedReplies(t, h, sub2); len(got) != 0 {
		t.Fatalf("second board deleted replies = %q, want none", got)
	}
	card := cardOf(t, reduceSubject(t, h, sub2), "step-3:merge")
	if card.Status == slackcards.Resolved || card.Slack == nil || card.Slack.URL != secondPermalink {
		t.Fatalf("reopened card = %+v, want open and still bound to %q", card, secondPermalink)
	}
}

func TestClosedBoardTouchedTwiceDeletesAndRecordsOnce(t *testing.T) {
	h := newHarness(t)
	sub, _ := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
	if r := handleClose(slackWindow(h, body{}), h.assets); !r.OK {
		t.Fatal(r.Error)
	}
	forgetBoardsExcept(h.cc.DB(), nil)

	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan struct{})
	var mu sync.Mutex
	var calls []deleteCall
	mirrors.Store(h.cc.DB(), &slackMirror{
		append:  h.cc.AppendEvent,
		timeout: slackCallTimeout,
		delete: func(_ context.Context, waits, card string) error {
			mu.Lock()
			calls = append(calls, deleteCall{waits, card})
			mu.Unlock()
			entered <- struct{}{}
			select {
			case <-release:
			case <-done:
			}
			return nil
		},
	})
	t.Cleanup(func() { mirrors.Delete(h.cc.DB()) })
	t.Cleanup(func() { close(done) })

	b1, err := caughtUp(context.Background(), h.cc.DB(), sub)
	if err != nil {
		t.Fatal(err)
	}
	if !b1.settling {
		b1.mu.Unlock()
		t.Fatal("first touch did not start a settle")
	}
	b1.mu.Unlock()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first settle never entered delete")
	}

	b2, err := caughtUp(context.Background(), h.cc.DB(), sub)
	if err != nil {
		t.Fatal(err)
	}
	if b2 == b1 {
		b2.mu.Unlock()
		t.Fatal("closed board was not evicted between touches")
	}
	if !b2.settling {
		b2.mu.Unlock()
		t.Fatal("second touch did not start a settle")
	}
	b2.mu.Unlock()

	close(release)
	settledBoard(t, b1)
	settledBoard(t, b2)

	mu.Lock()
	gotCalls := append([]deleteCall(nil), calls...)
	mu.Unlock()
	want := deleteCall{"step-3:merge", slackPermalink}
	if !slices.Equal(gotCalls, []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want only %+v", gotCalls, want)
	}
	if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{"Deleted from Slack: answered"}) {
		t.Fatalf("deleted replies = %q, want one answered deletion", got)
	}
}

func TestAnEventMidSettleRetriesAFailedDelete(t *testing.T) {
	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	secondCard := strings.Replace(strings.ReplaceAll(syncedCardJSON, "step-3:merge", "step-4:release"), slackPermalink, secondPermalink, 1)

	seedTwoOwed := func(t *testing.T, h *harness) string {
		t.Helper()
		sub := postSynced(t, h, syncedCardJSON)
		postSynced(t, h, secondCard)
		answerA := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
		if r := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answerA)})); !r.OK {
			t.Fatal(r.Error)
		}
		answerB := `{"waits":"step-4:release","label":"Merge","at":"2026-10-23T17:22:00Z","permalink":"` + secondPermalink + `"}`
		if r := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answerB)})); !r.OK {
			t.Fatal(r.Error)
		}
		forgetBoardsExcept(h.cc.DB(), nil)
		return sub
	}

	t.Run("event while second delete is in flight retries the first once", func(t *testing.T) {
		h := newHarness(t)
		sub := seedTwoOwed(t, h)

		inFlight := make(chan struct{}, 1)
		release := make(chan struct{})
		done := make(chan struct{})
		var mu sync.Mutex
		var calls []deleteCall
		firstFails := 1
		mirrors.Store(h.cc.DB(), &slackMirror{
			append:  h.cc.AppendEvent,
			timeout: slackCallTimeout,
			delete: func(_ context.Context, waits, card string) error {
				mu.Lock()
				calls = append(calls, deleteCall{waits, card})
				shouldFail := card == slackPermalink && firstFails > 0
				if shouldFail {
					firstFails--
				}
				mu.Unlock()
				if shouldFail {
					return errors.New("cc-slack is not running")
				}
				if card == secondPermalink {
					inFlight <- struct{}{}
					select {
					case <-release:
					case <-done:
					}
				}
				return nil
			},
		})
		t.Cleanup(func() { mirrors.Delete(h.cc.DB()) })
		t.Cleanup(func() { close(done) })

		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		select {
		case <-inFlight:
		case <-time.After(5 * time.Second):
			t.Fatal("second delete never started")
		}

		roundDone := make(chan ccd.Reply, 1)
		go func() {
			roundDone <- handleRound(slackWindow(h, body{Title: "next"}))
		}()
		waitFor(t, "mid-settle event never landed", func() bool {
			return len(h.eventsOfType(t, sub, EventRoundStarted)) == 1
		})

		close(release)
		select {
		case r := <-roundDone:
			if !r.OK {
				t.Fatalf("mid-settle round failed: %s", r.Error)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("mid-settle round never completed")
		}
		settled(t, h, sub)

		mu.Lock()
		gotCalls := append([]deleteCall(nil), calls...)
		mu.Unlock()
		want := []deleteCall{
			{"step-3:merge", slackPermalink},
			{"step-4:release", secondPermalink},
			{"step-3:merge", slackPermalink},
		}
		if !slices.Equal(gotCalls, want) {
			t.Fatalf("deletes = %+v, want %+v", gotCalls, want)
		}
		var firstReplies, secondReplies int
		for _, r := range replyRecordsFrom(t, h.cc, sub) {
			if r.withdrew == 0 {
				continue
			}
			switch r.blockID {
			case "step-3:merge":
				firstReplies++
			case "step-4:release":
				secondReplies++
			}
		}
		if firstReplies != 1 || secondReplies != 1 {
			t.Fatalf("done replies = %d first, %d second; want 1 each", firstReplies, secondReplies)
		}
	})

	t.Run("a failing card without a new event is not retried in a loop", func(t *testing.T) {
		h := newHarness(t)
		sub := seedTwoOwed(t, h)

		var mu sync.Mutex
		var calls []deleteCall
		mirrors.Store(h.cc.DB(), &slackMirror{
			append:  h.cc.AppendEvent,
			timeout: slackCallTimeout,
			delete: func(_ context.Context, waits, card string) error {
				mu.Lock()
				calls = append(calls, deleteCall{waits, card})
				mu.Unlock()
				if card == slackPermalink {
					return errors.New("cc-slack is not running")
				}
				return nil
			},
		})
		t.Cleanup(func() { mirrors.Delete(h.cc.DB()) })

		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)

		mu.Lock()
		gotCalls := append([]deleteCall(nil), calls...)
		mu.Unlock()
		want := []deleteCall{
			{"step-3:merge", slackPermalink},
			{"step-4:release", secondPermalink},
		}
		if !slices.Equal(gotCalls, want) {
			t.Fatalf("deletes = %+v, want %+v with no retry loop", gotCalls, want)
		}
		if got := deletedReplies(t, h, sub); len(got) != 1 {
			t.Fatalf("deleted replies = %q, want only the second card recorded", got)
		}
	})
}

func TestSlackCardDropsWithdrawnBindingAndStoresANewPermalink(t *testing.T) {
	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	secondCard := strings.Replace(syncedCardJSON, slackPermalink, secondPermalink, 1)

	t.Run("unposted replay", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)
		if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge"})); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := deletedReplies(t, h, sub); len(got) != 1 {
			t.Fatalf("deleted replies = %q, want 1", got)
		}

		if r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedCardJSON)}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		if card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge"); card.Slack != nil {
			t.Fatalf("card = %+v, want no Slack ref after replaying withdrawn URL", card)
		}

		if r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(secondCard)}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		if card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge"); card.Slack == nil || card.Slack.URL != secondPermalink {
			t.Fatalf("card = %+v, want Slack ref %q", card, secondPermalink)
		}
	})

	t.Run("posted replay", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)
		if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge"})); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		unlinked := strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, "", 1)
		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(unlinked)}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}

		if r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedCardJSON), Posted: true}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		if card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge"); card.Slack != nil {
			t.Fatalf("card = %+v, want no Slack ref after replaying withdrawn URL", card)
		}

		if r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(secondCard), Posted: true}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		if card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge"); card.Slack == nil || card.Slack.URL != secondPermalink {
			t.Fatalf("card = %+v, want Slack ref %q", card, secondPermalink)
		}

		if r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedCardJSON), Posted: true}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		if card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge"); card.Slack == nil || card.Slack.URL != secondPermalink {
			t.Fatalf("card = %+v, want live Slack ref %q kept after delayed withdrawn replay", card, secondPermalink)
		}
	})
}

func TestTrackWithdrawalsDedupesWaitsWithoutSlack(t *testing.T) {
	owed := map[owedCard]withdrawal{}
	withdrawn := map[string]bool{}
	seen := map[string]owedCard{}
	events := []state.Event{
		{Seq: 1, Type: EventReplyCreated, Payload: mustJSON(map[string]any{"id": "r1", "blockId": "pg", "md": "Answered on the board", "waits": "pg:g1", "reason": answeredWithdrawReason})},
		{Seq: 2, Type: EventReplyCreated, Payload: mustJSON(map[string]any{"id": "r2", "blockId": "pg", "md": "Answered on the board", "waits": "pg:g1", "reason": answeredWithdrawReason})},
	}
	if err := trackWithdrawals(events, owed, withdrawn, seen); err != nil {
		t.Fatal(err)
	}
	want := owedCard{seq: 1, card: "pg"}
	if len(owed) != 1 || owed[want] != (withdrawal{waits: "pg:g1", reason: answeredWithdrawReason, answered: true}) {
		t.Fatalf("owed = %+v, want single entry at %+v", owed, want)
	}
	done := []state.Event{
		{Seq: 3, Type: EventReplyCreated, Payload: mustJSON(map[string]any{"id": "r3", "blockId": "pg", "md": "Deleted from Slack: answered", "withdrew": 1, "slack": slackPermalink, "waits": "pg:g1"})},
	}
	if err := trackWithdrawals(done, owed, withdrawn, seen); err != nil {
		t.Fatal(err)
	}
	if len(owed) != 0 || !withdrawn[slackPermalink] {
		t.Fatalf("after done: owed = %+v, withdrawn = %+v; want empty owed and %q withdrawn", owed, withdrawn, slackPermalink)
	}
	reclosed := []state.Event{
		{Seq: 4, Type: EventReplyCreated, Payload: mustJSON(map[string]any{"id": "r4", "blockId": "pg", "md": "Answered on the board", "waits": "pg:g1", "reason": answeredWithdrawReason})},
	}
	if err := trackWithdrawals(reclosed, owed, withdrawn, seen); err != nil {
		t.Fatal(err)
	}
	wantNext := owedCard{seq: 4, card: "pg"}
	if len(owed) != 1 || owed[wantNext] != (withdrawal{waits: "pg:g1", reason: answeredWithdrawReason, answered: true}) {
		t.Fatalf("after reclose: owed = %+v, want single entry at %+v", owed, wantNext)
	}
}

func TestAHungDeleteTimesOutAndRetriesOnTheBoardsNextEvent(t *testing.T) {
	h := newHarness(t)
	sub, settleSeq := seedOldShapeResolve(t, h, "s1", syncedCardJSON)

	var hang atomic.Bool
	hang.Store(true)
	var timedOut atomic.Bool
	entered := make(chan struct{}, 2)
	errCh := make(chan error, 1)
	var mu sync.Mutex
	var calls []deleteCall
	mirrors.Store(h.cc.DB(), &slackMirror{
		append:  h.cc.AppendEvent,
		timeout: 50 * time.Millisecond,
		delete: func(ctx context.Context, waits, card string) error {
			mu.Lock()
			calls = append(calls, deleteCall{waits, card})
			mu.Unlock()
			if hang.Load() {
				entered <- struct{}{}
				<-ctx.Done()
				timedOut.Store(true)
				errCh <- ctx.Err()
				return ctx.Err()
			}
			return nil
		},
	})
	t.Cleanup(func() { mirrors.Delete(h.cc.DB()) })

	if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("delete never started")
	}

	type writeResult struct {
		reply         ccd.Reply
		afterDeadline bool
	}
	wrote := make(chan writeResult, 1)
	go func() {
		r := handleUpsertBlock(slackWindow(h, body{
			Block: json.RawMessage(`{"id":"note","type":"markdown","md":"context"}`),
			Round: "current",
		}), doc.NoPacks)
		wrote <- writeResult{reply: r, afterDeadline: timedOut.Load()}
	}()

	select {
	case res := <-wrote:
		if !res.reply.OK {
			t.Fatalf("board write failed: %s", res.reply.Error)
		}
		if !res.afterDeadline {
			t.Fatal("board write completed before delete timed out")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("board write never completed after delete timed out")
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("delete ctx err = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delete never timed out")
	}
	settled(t, h, sub)

	if got := deletedReplies(t, h, sub); len(got) != 0 {
		t.Fatalf("deleted replies after timeout = %q, want none", got)
	}
	board := boardFor(h.cc.DB(), sub)
	board.mu.Lock()
	_, stillOwed := board.owed[owedCard{settleSeq, "step-3:merge"}]
	board.mu.Unlock()
	if !stillOwed {
		t.Fatal("timed-out card did not stay owed")
	}

	hang.Store(false)
	if r := handleRound(slackWindow(h, body{Title: "next"})); !r.OK {
		t.Fatalf("next event failed: %s", r.Error)
	}
	settled(t, h, sub)

	mu.Lock()
	gotCalls := append([]deleteCall(nil), calls...)
	mu.Unlock()
	want := []deleteCall{
		{"step-3:merge", slackPermalink},
		{"step-3:merge", slackPermalink},
	}
	if !slices.Equal(gotCalls, want) {
		t.Fatalf("deletes = %+v, want %+v", gotCalls, want)
	}
	if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{"Deleted from Slack: answered"}) {
		t.Fatalf("deleted replies = %q, want one answered deletion", got)
	}
}

func TestALegacyDocReplaceDroppingAResolvedCardDeletesItOnce(t *testing.T) {
	h := newHarness(t)
	sub, settleSeq := seedOldShapeResolve(t, h, "s1", syncedCardJSON)
	replacement := json.RawMessage(`{"version":1,"title":"Board","blocks":[{"id":"note","type":"markdown","md":"next round"}]}`)
	if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
		SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: docReplacedPayload(replacement, 2, nil, nil, Writer{}),
	}); err != nil {
		t.Fatal(err)
	}
	forgetBoardsExcept(h.cc.DB(), nil)

	f := &fakeDeleter{}
	mirrorTo(t, h, f)
	if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
		t.Fatal(err)
	}
	settled(t, h, sub)
	want := deleteCall{"step-3:merge", slackPermalink}
	if got := f.made(); !slices.Equal(got, []deleteCall{want}) {
		t.Fatalf("deletes = %+v, want only %+v", got, want)
	}
	var withdrew []replyRecord
	for _, r := range replyRecordsFrom(t, h.cc, sub) {
		if r.withdrew != 0 {
			withdrew = append(withdrew, r)
		}
	}
	if len(withdrew) != 1 || withdrew[0].blockID != "step-3:merge" || withdrew[0].md != deletedFromSlackPrefix+defaultWithdrawReason || withdrew[0].withdrew != settleSeq || withdrew[0].slack != slackPermalink {
		t.Fatalf("withdrew replies = %+v, want one deletion carrying %q for seq %d", withdrew, slackPermalink, settleSeq)
	}
	if upserts := h.eventsOfType(t, sub, EventBlockUpserted); len(upserts) != 1 {
		t.Fatalf("upserts = %d, want no re-stamping upsert for old cards", len(upserts))
	}

	forgetBoardsExcept(h.cc.DB(), nil)
	if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
		t.Fatal(err)
	}
	settled(t, h, sub)
	if got := f.made(); len(got) != 1 {
		t.Fatalf("deletes after second replay = %+v, want still 1", got)
	}
}

func TestALegacyWithdrawnMarkerLeavesACardOwedAndADeletedMarkerSettlesIt(t *testing.T) {
	t.Run("legacy withdrawn marker stays owed", func(t *testing.T) {
		h := newHarness(t)
		sub := postSynced(t, h, syncedCardJSON)
		removeSeq, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
			Payload: blockRemovedPayload("step-3:merge", slackPermalink, "superseded", "", Writer{}),
		})
		if err != nil {
			t.Fatal(err)
		}
		legacyMd := "Withdrawn on [Slack](" + slackPermalink + "): superseded"
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
			Payload: mustJSON(map[string]any{"id": "r1", "blockId": "step-3:merge", "md": legacyMd, "withdrew": removeSeq}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)

		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		want := deleteCall{"step-3:merge", slackPermalink}
		if got := f.made(); !slices.Equal(got, []deleteCall{want}) {
			t.Fatalf("deletes = %+v, want only %+v", got, want)
		}
		wantReplies := []string{legacyMd, deletedFromSlackPrefix + "superseded"}
		if got := deletedReplies(t, h, sub); !slices.Equal(got, wantReplies) {
			t.Fatalf("withdrew replies = %q, want %q", got, wantReplies)
		}

		forgetBoardsExcept(h.cc.DB(), nil)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("deletes after second replay = %+v, want still 1", got)
		}
	})

	t.Run("deleted marker settles it", func(t *testing.T) {
		h := newHarness(t)
		sub := postSynced(t, h, syncedCardJSON)
		removeSeq, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
			Payload: blockRemovedPayload("step-3:merge", slackPermalink, "superseded", "", Writer{}),
		})
		if err != nil {
			t.Fatal(err)
		}
		deletedMd := deletedFromSlackPrefix + "superseded"
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
			Payload: mustJSON(map[string]any{"id": "r1", "blockId": "step-3:merge", "md": deletedMd, "withdrew": removeSeq}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)

		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("deletes = %+v, want none when a Deleted from Slack marker already exists", got)
		}
		if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{deletedMd}) {
			t.Fatalf("withdrew replies = %q, want only %q", got, deletedMd)
		}
	})
}

func TestADroppedOrWithdrawnURLStillHeldByAnOpenCardIsNotDeleted(t *testing.T) {
	openWithSlack := strings.ReplaceAll(syncedCardJSON, "step-3:merge", "step-4:release")
	openWithReplaces := strings.ReplaceAll(strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, `"replaces":"`+slackPermalink+`",`, 1), "step-3:merge", "step-4:release")

	for _, holder := range []struct {
		name string
		card string
	}{
		{"open card slack", openWithSlack},
		{"open card replaces", openWithReplaces},
	} {
		t.Run("legacy drop held by "+holder.name, func(t *testing.T) {
			h := newHarness(t)
			sub := postSynced(t, h, syncedCardJSON)
			replacement := json.RawMessage(`{"version":1,"title":"Board","blocks":[` + holder.card + `]}`)
			if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
				SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
				Payload: docReplacedPayload(replacement, 2, nil, nil, Writer{}),
			}); err != nil {
				t.Fatal(err)
			}
			forgetBoardsExcept(h.cc.DB(), nil)

			f := &fakeDeleter{}
			mirrorTo(t, h, f)
			if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
				t.Fatal(err)
			}
			settled(t, h, sub)
			if got := f.made(); len(got) != 0 {
				t.Fatalf("deletes = %+v, want none while %s holds %q", got, holder.name, slackPermalink)
			}
			if got := deletedReplies(t, h, sub); len(got) != 0 {
				t.Fatalf("deleted replies = %q, want none", got)
			}
		})

		t.Run("legacy withdrawn held by "+holder.name, func(t *testing.T) {
			h := newHarness(t)
			sub := postSynced(t, h, syncedCardJSON)
			removeSeq, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
				SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
				Payload: blockRemovedPayload("step-3:merge", slackPermalink, "superseded", "", Writer{}),
			})
			if err != nil {
				t.Fatal(err)
			}
			legacyMd := "Withdrawn on [Slack](" + slackPermalink + "): superseded"
			if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
				SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
				Payload: mustJSON(map[string]any{"id": "r1", "blockId": "step-3:merge", "md": legacyMd, "withdrew": removeSeq}),
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
				SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
				Payload: blockUpsertedPayload(json.RawMessage(holder.card), "", Writer{}),
			}); err != nil {
				t.Fatal(err)
			}
			forgetBoardsExcept(h.cc.DB(), nil)

			f := &fakeDeleter{}
			mirrorTo(t, h, f)
			if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
				t.Fatal(err)
			}
			settled(t, h, sub)
			if got := f.made(); len(got) != 0 {
				t.Fatalf("deletes = %+v, want none while %s holds %q", got, holder.name, slackPermalink)
			}
			if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{legacyMd}) {
				t.Fatalf("withdrew replies = %q, want only %q", got, legacyMd)
			}
		})
	}
}

func TestADroppedOpenCardNeverResolvedIsDeletedOnce(t *testing.T) {
	startWithOpenCard := func(t *testing.T, h *harness) string {
		t.Helper()
		initial := `{"version":1,"title":"Board","blocks":[{"id":"note","type":"markdown","md":"context"}]}`
		if r := handleStart(slackWindow(h, body{Doc: json.RawMessage(initial)}), doc.NoPacks, nilDisplay, noChannel); !r.OK {
			t.Fatal(r.Error)
		}
		return postSynced(t, h, syncedCardJSON)
	}

	t.Run("dropped by legacy doc.replaced", func(t *testing.T) {
		h := newHarness(t)
		sub := startWithOpenCard(t, h)
		replacement := json.RawMessage(`{"version":1,"title":"Board","blocks":[{"id":"note","type":"markdown","md":"next round"}]}`)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
			Payload: docReplacedPayload(replacement, 2, nil, nil, Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)

		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		want := deleteCall{"step-3:merge", slackPermalink}
		if got := f.made(); !slices.Equal(got, []deleteCall{want}) {
			t.Fatalf("deletes = %+v, want only %+v", got, want)
		}
		if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{deletedFromSlackPrefix + defaultWithdrawReason}) {
			t.Fatalf("deleted replies = %q, want one deletion", got)
		}

		forgetBoardsExcept(h.cc.DB(), nil)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("deletes after second replay = %+v, want still 1", got)
		}
	})

	t.Run("removed without slack field", func(t *testing.T) {
		h := newHarness(t)
		sub := startWithOpenCard(t, h)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
			Payload: blockRemovedPayload("step-3:merge", "", "", "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)

		f := &fakeDeleter{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		want := deleteCall{"step-3:merge", slackPermalink}
		if got := f.made(); !slices.Equal(got, []deleteCall{want}) {
			t.Fatalf("deletes = %+v, want only %+v", got, want)
		}
		if got := deletedReplies(t, h, sub); !slices.Equal(got, []string{deletedFromSlackPrefix + defaultWithdrawReason}) {
			t.Fatalf("deleted replies = %q, want one deletion", got)
		}

		forgetBoardsExcept(h.cc.DB(), nil)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("deletes after second replay = %+v, want still 1", got)
		}
	})
}
