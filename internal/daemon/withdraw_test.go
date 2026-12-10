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
)

type withdrawCall struct {
	waits, card, reason, via string
}

type fakeWithdrawer struct {
	mu    sync.Mutex
	calls []withdrawCall
	fail  int
}

func (f *fakeWithdrawer) withdraw(_ context.Context, waits, card, reason, via string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, withdrawCall{waits, card, reason, via})
	if f.fail > 0 {
		f.fail--
		return errors.New("cc-slack is not running")
	}
	return nil
}

func (f *fakeWithdrawer) made() []withdrawCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]withdrawCall(nil), f.calls...)
}

func mirrorStore(t *testing.T, cc *ccstore.Store, f *fakeWithdrawer) {
	t.Helper()
	mirrors.Store(cc.DB(), &slackMirror{append: cc.AppendEvent, withdraw: f.withdraw, timeout: slackCallTimeout})
	t.Cleanup(func() { mirrors.Delete(cc.DB()) })
}

func mirrorTo(t *testing.T, h *harness, f *fakeWithdrawer) {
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
			Withdrew int64  `json:"withdrew"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, replyRecord{ev.Seq, p.BlockID, p.Md, p.Slack, p.Withdrew})
	}
	return out
}

func withdrawnRepliesFrom(t *testing.T, cc *ccstore.Store, subjectID string) []string {
	t.Helper()
	var mds []string
	for _, r := range replyRecordsFrom(t, cc, subjectID) {
		if r.withdrew != 0 {
			mds = append(mds, r.md)
		}
	}
	return mds
}

func withdrawnReplies(t *testing.T, h *harness, subjectID string) []string {
	t.Helper()
	return withdrawnRepliesFrom(t, h.cc, subjectID)
}

func postSynced(t *testing.T, h *harness, card string) string {
	t.Helper()
	r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(card)}), doc.NoPacks, nilDisplay)
	if !r.OK {
		t.Fatal(r.Error)
	}
	return r.SubjectID
}

func seedDeletedCard(t *testing.T, h *harness, session, cardJSON string) string {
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
	settleSeq, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
		SubjectID: r.SubjectID, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
		Payload: blockUpsertedPayload(json.RawMessage(resolved), "", Writer{Lane: slackAnswerLane, keepOwner: true}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
		SubjectID: r.SubjectID, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
		Payload: mustJSON(map[string]any{"id": "del1", "blockId": "step-3:merge", "md": deletedFromSlackPrefix + "answered", "withdrew": settleSeq, "slack": slackPermalink}),
	}); err != nil {
		t.Fatal(err)
	}
	forgetBoardsExcept(h.cc.DB(), nil)
	return r.SubjectID
}

func TestRemovingASlackCardWithdrawsItsSlackCardOnceAcrossARestart(t *testing.T) {
	h := newHarness(t)
	f := &fakeWithdrawer{}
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
	want := withdrawCall{"step-3:merge", slackPermalink, "superseded by step 4", slackPermalink}
	if got := f.made(); !slices.Equal(got, []withdrawCall{want}) {
		t.Fatalf("withdrawals = %+v, want only %+v", got, want)
	}
	wantMd := "Withdrawn on [Slack](" + slackPermalink + "): superseded by step 4"
	if got := withdrawnReplies(t, h, sub); !slices.Equal(got, []string{wantMd}) {
		t.Fatalf("withdrawn replies = %q, want %q", got, wantMd)
	}

	forgetBoardsExcept(h.cc.DB(), nil)
	board, err := caughtUp(context.Background(), h.cc.DB(), sub)
	if err != nil {
		t.Fatal(err)
	}
	board.mu.Unlock()
	settled(t, h, sub)
	if got := f.made(); len(got) != 1 {
		t.Fatalf("withdrawals after a restart = %+v, want the card withdrawn once", got)
	}
}

func TestACardReplacedByANewOneNamesItAsWhatReplacedIt(t *testing.T) {
	h := newHarness(t)
	f := &fakeWithdrawer{}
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
	want := withdrawCall{"step-3:merge", slackPermalink, "a new version asks again", next}
	if got := f.made(); !slices.Equal(got, []withdrawCall{want}) {
		t.Fatalf("withdrawals = %+v, want %+v", got, want)
	}
}

func TestAFailedWithdrawalRetriesOnTheBoardsNextEvent(t *testing.T) {
	h := newHarness(t)
	f := &fakeWithdrawer{fail: 1}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge"})); !r.OK {
		t.Fatalf("a failed Slack edit blocked the removal: %s", r.Error)
	}
	settled(t, h, sub)
	if got := withdrawnReplies(t, h, sub); len(got) != 0 {
		t.Fatalf("a failed edit was recorded as withdrawn: %q", got)
	}
	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	postSynced(t, h, strings.Replace(strings.ReplaceAll(syncedCardJSON, "step-3:merge", "step-4:release"), slackPermalink, secondPermalink, 1))
	board, err := caughtUp(context.Background(), h.cc.DB(), sub)
	if err != nil {
		t.Fatal(err)
	}
	board.mu.Unlock()
	settled(t, h, sub)
	want := withdrawCall{"step-3:merge", slackPermalink, defaultWithdrawReason, slackPermalink}
	if got := f.made(); len(got) != 2 || got[1] != want {
		t.Fatalf("withdrawals = %+v, want a retry of %+v", got, want)
	}
	if got := withdrawnReplies(t, h, sub); len(got) != 1 {
		t.Fatalf("withdrawn replies = %q, want one after the retry", got)
	}
}

func TestAnAnsweredSlackCardNeverWithdrawsAndKeepsItsBinding(t *testing.T) {
	t.Run("answered in Slack then removed", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)
		answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
		if r := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals after answer = %+v, want none", got)
		}
		st := reduceSubject(t, h, sub)
		card := cardOf(t, st, "step-3:merge")
		if card.Status != slackcards.Resolved || card.Slack == nil || card.Slack.URL != slackPermalink {
			t.Fatalf("card = %+v, want resolved keeping %q", card, slackPermalink)
		}
		if sel := st.Interactions.Choices["step-3:merge-answer"]; !slices.Equal(sel.OptionIDs, []string{"answer-2"}) {
			t.Fatalf("selection = %v, want Hold recorded", sel.OptionIDs)
		}
		replies := st.Interactions.Replies["step-3:merge"]
		if len(replies) != 1 || !strings.Contains(replies[0].Md, "Answered on [Slack]("+slackPermalink+")") {
			t.Fatalf("replies = %+v, want only the Slack answer note", replies)
		}

		submitRevision(t, h, sub, 1)
		if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge", Reason: "done"})); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals after removing answered card = %+v, want none", got)
		}
	})

	t.Run("answered in Slack then dropped by push", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)
		answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
		if r := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !r.OK {
			t.Fatal(r.Error)
		}
		submitRevision(t, h, sub, 1)
		dropped := `{"version":1,"title":"Board","blocks":[{"id":"note","type":"markdown","md":"context"}]}`
		if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(dropped), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals after push dropping answered card = %+v, want none", got)
		}
	})

	t.Run("answered on the board keeps its Slack ref and a correction touches nothing", func(t *testing.T) {
		answerCalls := 0
		h := newSyncedRestHarness(t, func(_ context.Context, _, _, label string, _ bool, _, _ string) (slackcards.SlackAnswer, error) {
			answerCalls++
			return slackcards.SlackAnswer{Answered: true, Label: label}, nil
		})
		f := &fakeWithdrawer{}
		mirrorStore(t, h.cc, f)
		if w := h.post(t, `{"subject":"board--abcd0000","nonce":"pick","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`); w.Code != http.StatusOK {
			t.Fatalf("pick = %d %s", w.Code, w.Body)
		}
		settledStore(t, h.cc, h.id)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none", got)
		}
		card := cardOf(t, h.reduce(t), "step-3:merge")
		if card.Status != slackcards.Resolved || card.Slack == nil || card.Slack.URL != slackPermalink {
			t.Fatalf("card = %+v, want resolved keeping %q", card, slackPermalink)
		}
		if w := h.post(t, `{"subject":"board--abcd0000","nonce":"repick","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-2"]}}`); w.Code != http.StatusOK {
			t.Fatalf("correction = %d %s", w.Code, w.Body)
		}
		settledStore(t, h.cc, h.id)
		if answerCalls != 1 || len(f.made()) != 0 {
			t.Fatalf("cc-slack calls = %d answer, %d withdraw; want 1 and 0", answerCalls, len(f.made()))
		}
		if sel := h.reduce(t).Interactions.Choices["step-3:merge-answer"]; !slices.Equal(sel.OptionIDs, []string{"answer-2"}) {
			t.Fatalf("selection = %v, want the corrected pick", sel.OptionIDs)
		}
	})
}

func TestAPushThatDropsAnOpenCardWithdrawsItAndOneThatKeepsItDoesNot(t *testing.T) {
	h := newHarness(t)
	f := &fakeWithdrawer{}
	mirrorTo(t, h, f)
	sub := postSynced(t, h, syncedCardJSON)
	kept := `{"version":1,"title":"Board","blocks":[` + syncedCardJSON + `,{"id":"note","type":"markdown","md":"context"}]}`
	if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(kept), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	if got := f.made(); len(got) != 0 {
		t.Fatalf("withdrawals = %+v after a push that kept the card, want none", got)
	}
	dropped := `{"version":1,"title":"Board","blocks":[{"id":"note","type":"markdown","md":"context"}]}`
	if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(dropped), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
		t.Fatal(r.Error)
	}
	settled(t, h, sub)
	want := withdrawCall{"step-3:merge", slackPermalink, defaultWithdrawReason, slackPermalink}
	if got := f.made(); !slices.Equal(got, []withdrawCall{want}) {
		t.Fatalf("withdrawals = %+v, want the dropped card %+v", got, want)
	}
	wantMd := "Withdrawn on [Slack](" + slackPermalink + "): " + defaultWithdrawReason
	if got := withdrawnReplies(t, h, sub); !slices.Equal(got, []string{wantMd}) {
		t.Fatalf("withdrawn replies = %q, want %q", got, wantMd)
	}
}

func TestOldResolvedAndLegacyMarkersAreNeverOwedOnReplay(t *testing.T) {
	t.Run("old resolved card owes nothing", func(t *testing.T) {
		h := newHarness(t)
		sub := postSynced(t, h, syncedCardJSON)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginHuman, Type: EventChoiceSelected,
			Payload: mustJSON(map[string]any{"blockId": "step-3:merge-answer", "optionIds": []string{"answer-2"}}),
		}); err != nil {
			t.Fatal(err)
		}
		resolved := strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: mustJSON(map[string]any{"block": json.RawMessage(resolved), "slack": slackPermalink, "reason": "answered", "lane": slackAnswerLane, "keepOwner": true}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)

		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none for resolved card", got)
		}
	})

	t.Run("legacy withdrawn marker settles removal", func(t *testing.T) {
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

		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none when Withdrawn on Slack marker exists", got)
		}
		board := boardFor(h.cc.DB(), sub)
		board.mu.Lock()
		deleted := board.withdrawn[slackPermalink]
		board.mu.Unlock()
		if deleted {
			t.Fatalf("withdrawn[%q] = true, want false for in-place withdrawal", slackPermalink)
		}
	})

	t.Run("deleted marker settles removal and marks URL withdrawn", func(t *testing.T) {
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

		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
			t.Fatal(err)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none when Deleted from Slack marker exists", got)
		}
		board := boardFor(h.cc.DB(), sub)
		board.mu.Lock()
		deleted := board.withdrawn[slackPermalink]
		board.mu.Unlock()
		if !deleted {
			t.Fatalf("withdrawn[%q] = false, want true for Deleted from Slack marker", slackPermalink)
		}
	})
}

func TestADeletedURLIsStrippedAndNeverReused(t *testing.T) {
	for _, tc := range []struct {
		name  string
		block string
	}{
		{"update-block drops deleted slack", strings.Replace(strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1), "Merge #41 now?", "Merge #41 today?", 1)},
		{"update-block omitting slack does not restore deleted slack", strings.Replace(strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, `"status":"resolved",`, 1), "Merge #41 now?", "Merge #41 today?", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			sub := seedDeletedCard(t, h, "s1", syncedCardJSON)
			f := &fakeWithdrawer{}
			mirrorTo(t, h, f)
			if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
				t.Fatal(err)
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
			if got := f.made(); len(got) != 0 {
				t.Fatalf("withdrawals = %+v, want none", got)
			}
		})
	}

	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	secondCard := strings.Replace(syncedCardJSON, slackPermalink, secondPermalink, 1)

	t.Run("slack-card strips deleted URL and stores a new permalink", func(t *testing.T) {
		h := newHarness(t)
		sub := postSynced(t, h, syncedCardJSON)
		removeSeq, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
			Payload: blockRemovedPayload("step-3:merge", slackPermalink, "superseded", "", Writer{}),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
			Payload: mustJSON(map[string]any{"id": "del1", "blockId": "step-3:merge", "md": deletedFromSlackPrefix + "superseded", "withdrew": removeSeq, "slack": slackPermalink}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)

		if r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedCardJSON)}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		if card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge"); card.Slack != nil {
			t.Fatalf("card = %+v, want no Slack ref after replaying deleted URL", card)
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
			t.Fatalf("card = %+v, want live Slack ref %q kept after delayed deleted replay", card, secondPermalink)
		}
	})
}

func TestARemovedURLStillHeldByAnOpenCardIsNotWithdrawn(t *testing.T) {
	openWithSlack := strings.ReplaceAll(syncedCardJSON, "step-3:merge", "step-4:release")
	openWithReplaces := strings.ReplaceAll(strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, `"replaces":"`+slackPermalink+`",`, 1), "step-3:merge", "step-4:release")

	for _, holder := range []struct {
		name string
		card string
	}{
		{"open card slack", openWithSlack},
		{"open card replaces", openWithReplaces},
	} {
		t.Run(holder.name, func(t *testing.T) {
			h := newHarness(t)
			sub := postSynced(t, h, syncedCardJSON)
			if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
				SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
				Payload: blockRemovedPayload("step-3:merge", slackPermalink, "superseded", "", Writer{}),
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

			f := &fakeWithdrawer{}
			mirrorTo(t, h, f)
			if err := warmBoards(context.Background(), h.cc.DB()); err != nil {
				t.Fatal(err)
			}
			settled(t, h, sub)
			if got := f.made(); len(got) != 0 {
				t.Fatalf("withdrawals = %+v, want none while %s holds %q", got, holder.name, slackPermalink)
			}
		})
	}
}

func TestTwoBoardsSettlingAtOnceSerializeWithdrawals(t *testing.T) {
	h := newHarness(t)
	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	secondCard := strings.Replace(syncedCardJSON, slackPermalink, secondPermalink, 1)
	seedRemoved := func(session, cardJSON, url string) string {
		hc := slackWindow(h, body{Block: json.RawMessage(cardJSON)})
		hc.Env.Session, hc.Window.Session = session, session
		r := handleSlackCard(hc, doc.NoPacks, nilDisplay)
		if !r.OK {
			t.Fatal(r.Error)
		}
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: r.SubjectID, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
			Payload: blockRemovedPayload("step-3:merge", url, "stale", "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		return r.SubjectID
	}
	sub1 := seedRemoved("s1", syncedCardJSON, slackPermalink)
	sub2 := seedRemoved("s2", secondCard, secondPermalink)
	forgetBoardsExcept(h.cc.DB(), nil)

	var inFlight atomic.Int32
	var overlap atomic.Bool
	entered := make(chan string, 4)
	release := make(chan struct{})
	done := make(chan struct{})

	var mu sync.Mutex
	var calls []withdrawCall
	mirrors.Store(h.cc.DB(), &slackMirror{
		append:  h.cc.AppendEvent,
		timeout: slackCallTimeout,
		withdraw: func(_ context.Context, waits, card, reason, via string) error {
			if inFlight.Add(1) > 1 {
				overlap.Store(true)
			}
			mu.Lock()
			calls = append(calls, withdrawCall{waits, card, reason, via})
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
		t.Fatal("first board withdrawal never started")
	}
	select {
	case second := <-entered:
		t.Fatalf("second withdrawal %q overlapped with the first", second)
	case <-time.After(50 * time.Millisecond):
	}
	release <- struct{}{}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("second board withdrawal never started")
	}
	release <- struct{}{}

	settled(t, h, sub1)
	settled(t, h, sub2)
	if overlap.Load() {
		t.Fatal("two boards overlapped in the withdrawer")
	}
	mu.Lock()
	got := len(calls)
	mu.Unlock()
	if got != 2 {
		t.Fatalf("withdrawals = %d, want 2", got)
	}
}

func TestClosedBoardTouchedTwiceWithdrawsAndRecordsOnce(t *testing.T) {
	h := newHarness(t)
	sub := postSynced(t, h, syncedCardJSON)
	if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
		SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
		Payload: blockRemovedPayload("step-3:merge", slackPermalink, "stale", "", Writer{}),
	}); err != nil {
		t.Fatal(err)
	}
	if r := handleClose(slackWindow(h, body{}), h.assets); !r.OK {
		t.Fatal(r.Error)
	}
	forgetBoardsExcept(h.cc.DB(), nil)

	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan struct{})
	var mu sync.Mutex
	var calls []withdrawCall
	mirrors.Store(h.cc.DB(), &slackMirror{
		append:  h.cc.AppendEvent,
		timeout: slackCallTimeout,
		withdraw: func(_ context.Context, waits, card, reason, via string) error {
			mu.Lock()
			calls = append(calls, withdrawCall{waits, card, reason, via})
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
		t.Fatal("first settle never entered withdraw")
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
	gotCalls := append([]withdrawCall(nil), calls...)
	mu.Unlock()
	want := withdrawCall{"step-3:merge", slackPermalink, "stale", slackPermalink}
	if !slices.Equal(gotCalls, []withdrawCall{want}) {
		t.Fatalf("withdrawals = %+v, want only %+v", gotCalls, want)
	}
	if got := withdrawnReplies(t, h, sub); len(got) != 1 {
		t.Fatalf("withdrawn replies = %q, want one", got)
	}
}

func TestAnEventMidSettleRetriesAFailedWithdrawal(t *testing.T) {
	const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
	secondCard := strings.Replace(strings.ReplaceAll(syncedCardJSON, "step-3:merge", "step-4:release"), slackPermalink, secondPermalink, 1)

	seedTwoOwed := func(t *testing.T, h *harness) string {
		t.Helper()
		sub := postSynced(t, h, syncedCardJSON)
		postSynced(t, h, secondCard)
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
			Payload: blockRemovedPayload("step-3:merge", slackPermalink, "stale", "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
			Payload: blockRemovedPayload("step-4:release", secondPermalink, "stale", "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
		forgetBoardsExcept(h.cc.DB(), nil)
		return sub
	}

	t.Run("event while second withdrawal is in flight retries the first once", func(t *testing.T) {
		h := newHarness(t)
		sub := seedTwoOwed(t, h)

		inFlight := make(chan struct{}, 1)
		release := make(chan struct{})
		done := make(chan struct{})
		var mu sync.Mutex
		var calls []withdrawCall
		firstFails := 1
		mirrors.Store(h.cc.DB(), &slackMirror{
			append:  h.cc.AppendEvent,
			timeout: slackCallTimeout,
			withdraw: func(_ context.Context, waits, card, reason, via string) error {
				mu.Lock()
				calls = append(calls, withdrawCall{waits, card, reason, via})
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
			t.Fatal("second withdrawal never started")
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
		gotCalls := append([]withdrawCall(nil), calls...)
		mu.Unlock()
		want := []withdrawCall{
			{"step-3:merge", slackPermalink, "stale", slackPermalink},
			{"step-4:release", secondPermalink, "stale", secondPermalink},
			{"step-3:merge", slackPermalink, "stale", slackPermalink},
		}
		if !slices.Equal(gotCalls, want) {
			t.Fatalf("withdrawals = %+v, want %+v", gotCalls, want)
		}
	})

	t.Run("a failing card without a new event is not retried in a loop", func(t *testing.T) {
		h := newHarness(t)
		sub := seedTwoOwed(t, h)

		var mu sync.Mutex
		var calls []withdrawCall
		mirrors.Store(h.cc.DB(), &slackMirror{
			append:  h.cc.AppendEvent,
			timeout: slackCallTimeout,
			withdraw: func(_ context.Context, waits, card, reason, via string) error {
				mu.Lock()
				calls = append(calls, withdrawCall{waits, card, reason, via})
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
		gotCalls := append([]withdrawCall(nil), calls...)
		mu.Unlock()
		want := []withdrawCall{
			{"step-3:merge", slackPermalink, "stale", slackPermalink},
			{"step-4:release", secondPermalink, "stale", secondPermalink},
		}
		if !slices.Equal(gotCalls, want) {
			t.Fatalf("withdrawals = %+v, want %+v with no retry loop", gotCalls, want)
		}
		if got := withdrawnReplies(t, h, sub); len(got) != 1 {
			t.Fatalf("withdrawn replies = %q, want only the second card recorded", got)
		}
	})
}

func TestAHungWithdrawalTimesOutAndRetriesOnTheBoardsNextEvent(t *testing.T) {
	h := newHarness(t)
	sub := postSynced(t, h, syncedCardJSON)
	removeSeq, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
		SubjectID: sub, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
		Payload: blockRemovedPayload("step-3:merge", slackPermalink, "stale", "", Writer{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	forgetBoardsExcept(h.cc.DB(), nil)

	var hang atomic.Bool
	hang.Store(true)
	var timedOut atomic.Bool
	entered := make(chan struct{}, 2)
	errCh := make(chan error, 1)
	var mu sync.Mutex
	var calls []withdrawCall
	mirrors.Store(h.cc.DB(), &slackMirror{
		append:  h.cc.AppendEvent,
		timeout: 50 * time.Millisecond,
		withdraw: func(ctx context.Context, waits, card, reason, via string) error {
			mu.Lock()
			calls = append(calls, withdrawCall{waits, card, reason, via})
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
		t.Fatal("withdrawal never started")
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
			t.Fatal("board write completed before withdrawal timed out")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("board write never completed after withdrawal timed out")
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("withdraw ctx err = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("withdrawal never timed out")
	}
	settled(t, h, sub)

	if got := withdrawnReplies(t, h, sub); len(got) != 0 {
		t.Fatalf("withdrawn replies after timeout = %q, want none", got)
	}
	board := boardFor(h.cc.DB(), sub)
	board.mu.Lock()
	_, stillOwed := board.owed[owedCard{removeSeq, "step-3:merge"}]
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
	gotCalls := append([]withdrawCall(nil), calls...)
	mu.Unlock()
	want := []withdrawCall{
		{"step-3:merge", slackPermalink, "stale", slackPermalink},
		{"step-3:merge", slackPermalink, "stale", slackPermalink},
		{"step-3:merge", slackPermalink, "stale", slackPermalink},
	}
	if !slices.Equal(gotCalls, want) {
		t.Fatalf("withdrawals = %+v, want %+v", gotCalls, want)
	}
	if got := withdrawnReplies(t, h, sub); len(got) != 1 {
		t.Fatalf("withdrawn replies = %q, want one after retry", got)
	}
}

func TestResolvingAnOpenCardViaUpdateBlockWithdrawsItsSlackCardOnce(t *testing.T) {
	resolvedCard := strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1)
	resolvedWithoutSlack := strings.Replace(resolvedCard, `"slack":{"url":"`+slackPermalink+`"},`, "", 1)

	t.Run("explicit reason and omitted slack keeps binding and pays once across restart", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(resolvedWithoutSlack), Reason: "no longer needed"}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)

		want := withdrawCall{"step-3:merge", slackPermalink, "no longer needed", slackPermalink}
		if got := f.made(); !slices.Equal(got, []withdrawCall{want}) {
			t.Fatalf("withdrawals = %+v, want %+v", got, want)
		}
		wantMd := "Withdrawn on [Slack](" + slackPermalink + "): no longer needed"
		if got := withdrawnReplies(t, h, sub); !slices.Equal(got, []string{wantMd}) {
			t.Fatalf("withdrawn replies = %q, want %q", got, wantMd)
		}

		st := reduceSubject(t, h, sub)
		card := cardOf(t, st, "step-3:merge")
		if card.Status != slackcards.Resolved || card.Slack == nil || card.Slack.URL != slackPermalink {
			t.Fatalf("card = %+v, want resolved keeping %q", card, slackPermalink)
		}

		all, err := h.cc.EventsSince(context.Background(), sub, 0, "")
		if err != nil {
			t.Fatalf("EventsSince: %v", err)
		}
		for _, ev := range all {
			if ev.Origin != ccevent.OriginAgent {
				t.Fatalf("event %d (%s) origin = %q, want %q", ev.Seq, ev.Type, ev.Origin, ccevent.OriginAgent)
			}
		}

		forgetBoardsExcept(h.cc.DB(), nil)
		board, err := caughtUp(context.Background(), h.cc.DB(), sub)
		if err != nil {
			t.Fatal(err)
		}
		board.mu.Unlock()
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("withdrawals after restart = %+v, want one", got)
		}

		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(resolvedCard), Reason: "again"}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		if r := handleRemoveBlock(slackWindow(h, body{ID: "step-3:merge", Reason: "cleanup"})); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("withdrawals after follow-up upsert and remove = %+v, want one", got)
		}
	})

	t.Run("default reason when omitted", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(resolvedCard)}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)

		want := withdrawCall{"step-3:merge", slackPermalink, defaultResolvedReason, slackPermalink}
		if got := f.made(); !slices.Equal(got, []withdrawCall{want}) {
			t.Fatalf("withdrawals = %+v, want %+v", got, want)
		}
		wantMd := "Withdrawn on [Slack](" + slackPermalink + "): " + defaultResolvedReason
		if got := withdrawnReplies(t, h, sub); !slices.Equal(got, []string{wantMd}) {
			t.Fatalf("withdrawn replies = %q, want %q", got, wantMd)
		}
	})
}

func TestResolvingAnOpenCardViaPushWithdrawsItsSlackCardOnce(t *testing.T) {
	resolvedCard := strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1)

	t.Run("default reason keeps card resolved on board and pays once across restart", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		pushed := `{"version":1,"title":"Board","blocks":[` + resolvedCard + `]}`
		if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(pushed), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)

		want := withdrawCall{"step-3:merge", slackPermalink, defaultResolvedReason, slackPermalink}
		if got := f.made(); !slices.Equal(got, []withdrawCall{want}) {
			t.Fatalf("withdrawals = %+v, want %+v", got, want)
		}
		wantMd := "Withdrawn on [Slack](" + slackPermalink + "): " + defaultResolvedReason
		if got := withdrawnReplies(t, h, sub); !slices.Equal(got, []string{wantMd}) {
			t.Fatalf("withdrawn replies = %q, want %q", got, wantMd)
		}
		card := cardOf(t, reduceSubject(t, h, sub), "step-3:merge")
		if card.Status != slackcards.Resolved || card.Slack == nil || card.Slack.URL != slackPermalink {
			t.Fatalf("card = %+v, want resolved keeping %q", card, slackPermalink)
		}

		forgetBoardsExcept(h.cc.DB(), nil)
		board, err := caughtUp(context.Background(), h.cc.DB(), sub)
		if err != nil {
			t.Fatal(err)
		}
		board.mu.Unlock()
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("withdrawals after restart = %+v, want one", got)
		}

		dropped := `{"version":1,"title":"Board","blocks":[{"id":"note","type":"markdown","md":"context"}]}`
		if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(dropped), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("withdrawals after dropping resolved card = %+v, want one", got)
		}
	})

	t.Run("explicit reason applies to resolved and dropped cards in one push", func(t *testing.T) {
		const secondPermalink = "https://example.slack.com/archives/D1/p1800000002000200"
		secondCard := strings.Replace(strings.ReplaceAll(syncedCardJSON, "step-3:merge", "step-4:release"), slackPermalink, secondPermalink, 1)

		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)
		postSynced(t, h, secondCard)

		pushed := `{"version":1,"title":"Board","blocks":[` + resolvedCard + `]}`
		if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(pushed), Round: "current", Reason: "lane cancelled"}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)

		want := []withdrawCall{
			{"step-3:merge", slackPermalink, "lane cancelled", slackPermalink},
			{"step-4:release", secondPermalink, "lane cancelled", secondPermalink},
		}
		if got := f.made(); !slices.Equal(got, want) {
			t.Fatalf("withdrawals = %+v, want %+v", got, want)
		}
	})
}

func TestResolvingAnAnsweredCardNeverWithdraws(t *testing.T) {
	resolvedCard := strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1)

	t.Run("answered in Slack then updated resolved", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
		if r := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !r.OK {
			t.Fatal(r.Error)
		}
		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(resolvedCard), Reopen: []string{"step-3:merge"}, Reason: "cleanup"}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none", got)
		}
	})

	t.Run("answered on board while still open then resolved by agent", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginHuman, Type: EventChoiceSelected,
			Payload: mustJSON(map[string]any{"blockId": "step-3:merge-answer", "optionIds": []string{"answer-1"}}),
		}); err != nil {
			t.Fatal(err)
		}
		submitRevision(t, h, sub, 1)
		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(resolvedCard), Reopen: []string{"step-3:merge"}, Reason: "cleanup"}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		pushed := `{"version":1,"title":"Board","blocks":[` + resolvedCard + `]}`
		if r := handlePush(slackWindow(h, body{Doc: json.RawMessage(pushed), Reopen: []string{"step-3:merge"}, Round: "current", Reason: "cleanup"}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none", got)
		}
	})
}

func TestFailedResolvedWithdrawalRetriesAndReconciles(t *testing.T) {
	resolvedCard := strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1)

	t.Run("failed withdrawal retries on next event and pays once", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{fail: 1}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(resolvedCard), Reason: "done elsewhere"}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := withdrawnReplies(t, h, sub); len(got) != 0 {
			t.Fatalf("withdrawn replies after failure = %q, want none", got)
		}

		if r := handleRound(slackWindow(h, body{Title: "next"})); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		want := withdrawCall{"step-3:merge", slackPermalink, "done elsewhere", slackPermalink}
		if got := f.made(); len(got) != 2 || got[1] != want {
			t.Fatalf("withdrawals = %+v, want retry of %+v", got, want)
		}
		if got := withdrawnReplies(t, h, sub); len(got) != 1 {
			t.Fatalf("withdrawn replies = %q, want one", got)
		}
	})

	t.Run("reopening card before retry drops owed withdrawal", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{fail: 1}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(resolvedCard), Reason: "done elsewhere"}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)

		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(syncedCardJSON)}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("withdrawals after reopen = %+v, want no retry", got)
		}
	})

	t.Run("human answering before retry drops owed withdrawal", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{fail: 1}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(resolvedCard), Reason: "done elsewhere"}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)

		if _, err := appendEvent(context.Background(), h.cc.AppendEvent, &ccevent.Event{
			SubjectID: sub, Origin: ccevent.OriginHuman, Type: EventChoiceSelected,
			Payload: mustJSON(map[string]any{"blockId": "step-3:merge-answer", "optionIds": []string{"answer-2"}}),
		}); err != nil {
			t.Fatal(err)
		}
		if r := handleRound(slackWindow(h, body{Title: "next"})); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 1 {
			t.Fatalf("withdrawals after human answer = %+v, want no retry", got)
		}
	})
}

func TestResolvingANonQuestionOrRedraftedCardNeverWithdraws(t *testing.T) {
	t.Run("redrafted status owes nothing", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		sub := postSynced(t, h, syncedCardJSON)

		redrafted := strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"redrafted",`, 1)
		if r := handleUpsertBlock(slackWindow(h, body{Block: json.RawMessage(redrafted)}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, sub)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none", got)
		}
	})

	t.Run("unsynced card owes nothing", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		unsynced := strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, "", 1)
		start := handleStart(h.hc(body{Doc: json.RawMessage(`{"version":1,"title":"Board","blocks":[` + unsynced + `]}`)}), doc.NoPacks, nilDisplay, noChannel)
		if !start.OK {
			t.Fatal(start.Error)
		}

		resolved := strings.Replace(unsynced, `"type":"card",`, `"type":"card","status":"resolved",`, 1)
		if r := handleUpsertBlock(h.hc(body{Block: json.RawMessage(resolved)}), doc.NoPacks); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, start.SubjectID)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none", got)
		}
	})

	t.Run("triage card owes nothing", func(t *testing.T) {
		h := newHarness(t)
		f := &fakeWithdrawer{}
		mirrorTo(t, h, f)
		start := handleStart(h.hc(body{Doc: json.RawMessage(triageCardDoc)}), doc.NoPacks, nilDisplay, noChannel)
		if !start.OK {
			t.Fatal(start.Error)
		}

		resolvedTriage := strings.Replace(triageCardDoc, `"type":"card",`, `"type":"card","status":"resolved",`, 1)
		if r := handlePush(h.hc(body{Doc: json.RawMessage(resolvedTriage), Round: "current"}), doc.NoPacks, nilDisplay); !r.OK {
			t.Fatal(r.Error)
		}
		settled(t, h, start.SubjectID)
		if got := f.made(); len(got) != 0 {
			t.Fatalf("withdrawals = %+v, want none", got)
		}
	})
}
