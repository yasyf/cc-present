package daemon

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	ccd "github.com/yasyf/cc-interact/daemon"
	ccevent "github.com/yasyf/cc-interact/event"

	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/slackcards"
	"github.com/yasyf/cc-present/internal/state"
)

const (
	defaultWithdrawReason  = "removed from the board"
	answeredWithdrawReason = "answered"
	slackCallTimeout       = 30 * time.Second
)

var mirrors sync.Map

type slackDeleter func(ctx context.Context, waits, card string) error

func ccSlackCardDelete(ctx context.Context, waits, card string) error {
	_, err := slackcards.CCSlack(ctx, "card-delete", "--waits", waits, "--card", card)
	return err
}

type slackMirror struct {
	mu      sync.Mutex
	append  ccd.AppendFunc
	delete  slackDeleter
	lookup  groupPoster
	timeout time.Duration
}

type owedCard struct {
	seq  int64
	card string
}

type withdrawal struct {
	slack, reason, waits string
	answered             bool
}

type droppedCard struct {
	ID    string `json:"id"`
	Slack string `json:"slack"`
}

func mirroredCopy(b doc.Block, withdrawn map[string]bool) string {
	if card, ok := b.(*doc.Card); ok && card.Slack != nil && !withdrawn[card.Slack.URL] {
		return card.Slack.URL
	}
	return ""
}

func stripWithdrawnSlack(blocks []doc.Block, withdrawn map[string]bool) bool {
	if len(withdrawn) == 0 {
		return false
	}
	stripped := false
	for _, b := range blocks {
		doc.Walk(b, func(b doc.Block) {
			if card, ok := b.(*doc.Card); ok && card.Slack != nil && withdrawn[card.Slack.URL] {
				card.Slack, stripped = nil, true
			}
		})
	}
	return stripped
}

func keepLiveSlack(cur *doc.Doc, blocks []doc.Block, withdrawn map[string]bool) bool {
	kept := doc.KeepSlack(cur, blocks)
	return stripWithdrawnSlack(blocks, withdrawn) || kept
}

func withoutWithdrawn(b doc.Block, withdrawn map[string]bool) doc.Block {
	if len(withdrawn) == 0 {
		return b
	}
	if card, ok := b.(*doc.Card); ok && card.Slack != nil && withdrawn[card.Slack.URL] {
		c := *card
		c.Slack = nil
		return &c
	}
	return b
}

func droppedCards(before, after *doc.Doc, withdrawn map[string]bool) []droppedCard {
	var dropped []droppedCard
	for _, b := range before.Blocks {
		if _, kept := doc.Locate(after, b.BlockID()); !kept && mirroredCopy(b, withdrawn) != "" {
			dropped = append(dropped, droppedCard{ID: b.BlockID(), Slack: mirroredCopy(b, withdrawn)})
		}
	}
	return dropped
}

func owedHasSlack(owed map[owedCard]withdrawal, url string) bool {
	for _, w := range owed {
		if w.slack == url {
			return true
		}
	}
	return false
}

func dropOwedSlack(owed map[owedCard]withdrawal, url string) {
	for key, w := range owed {
		if w.slack == url {
			delete(owed, key)
		}
	}
}

func owedHasWaits(owed map[owedCard]withdrawal, waits string) bool {
	for _, w := range owed {
		if w.waits == waits {
			return true
		}
	}
	return false
}

func dropOwedWaits(owed map[owedCard]withdrawal, waits string) {
	for key, w := range owed {
		if w.waits == waits {
			delete(owed, key)
		}
	}
}

func trackWithdrawals(events []state.Event, owed map[owedCard]withdrawal, withdrawn map[string]bool) error {
	for _, ev := range events {
		var p struct {
			ID      string `json:"id"`
			BlockID string `json:"blockId"`
			Block   struct {
				ID string `json:"id"`
			} `json:"block"`
			Slack    string        `json:"slack"`
			Waits    string        `json:"waits"`
			Reason   string        `json:"reason"`
			Dropped  []droppedCard `json:"dropped"`
			Withdrew int64         `json:"withdrew"`
		}
		switch ev.Type {
		case EventBlockRemoved, EventBlockUpserted, EventReplyCreated, EventDocReplaced:
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return fmt.Errorf("decode %s at seq %d: %w", ev.Type, ev.Seq, err)
			}
		default:
			continue
		}
		switch {
		case ev.Type == EventBlockRemoved && p.Slack != "":
			if !withdrawn[p.Slack] && !owedHasSlack(owed, p.Slack) {
				owed[owedCard{ev.Seq, p.ID}] = withdrawal{slack: p.Slack, reason: p.Reason}
			}
		case ev.Type == EventBlockUpserted && p.Slack != "":
			if !withdrawn[p.Slack] && !owedHasSlack(owed, p.Slack) {
				owed[owedCard{ev.Seq, p.Block.ID}] = withdrawal{slack: p.Slack, reason: p.Reason, answered: true}
			}
		case ev.Type == EventDocReplaced:
			for _, d := range p.Dropped {
				if d.Slack != "" && !withdrawn[d.Slack] && !owedHasSlack(owed, d.Slack) {
					owed[owedCard{ev.Seq, d.ID}] = withdrawal{slack: d.Slack}
				}
			}
		case ev.Type == EventReplyCreated && p.Withdrew != 0:
			key := owedCard{p.Withdrew, p.BlockID}
			url := cmp.Or(p.Slack, owed[key].slack)
			waits := cmp.Or(p.Waits, owed[key].waits)
			delete(owed, key)
			if url != "" {
				withdrawn[url] = true
				dropOwedSlack(owed, url)
			}
			if waits != "" {
				dropOwedWaits(owed, waits)
			}
		case ev.Type == EventReplyCreated && p.Slack != "" && p.Waits != "":
			if !withdrawn[p.Slack] && !owedHasSlack(owed, p.Slack) {
				owed[owedCard{ev.Seq, p.BlockID}] = withdrawal{slack: p.Slack, waits: p.Waits, reason: cmp.Or(p.Reason, answeredWithdrawReason), answered: true}
			}
		case ev.Type == EventReplyCreated && p.Waits != "":
			if !owedHasWaits(owed, p.Waits) {
				owed[owedCard{ev.Seq, p.BlockID}] = withdrawal{waits: p.Waits, reason: cmp.Or(p.Reason, answeredWithdrawReason), answered: true}
			}
		}
	}
	return nil
}

func reconcileOwed(st *state.State, owed map[owedCard]withdrawal, withdrawn map[string]bool) {
	live := liveOpenSlack(st.Doc)
	for key, w := range owed {
		if withdrawn[w.slack] || !stillOwed(st, key, w, live) {
			delete(owed, key)
		}
	}
	for _, b := range st.Doc.Blocks {
		card, ok := b.(*doc.Card)
		if !ok || card.Status != slackcards.Resolved || card.Slack == nil {
			continue
		}
		if withdrawn[card.Slack.URL] || owedHasSlack(owed, card.Slack.URL) || live[card.Slack.URL] {
			continue
		}
		w, _ := st.Written(card.ID)
		owed[owedCard{w.Rev, card.ID}] = withdrawal{slack: card.Slack.URL, reason: answeredWithdrawReason, answered: true}
	}
}

func liveOpenSlack(d *doc.Doc) map[string]bool {
	var live map[string]bool
	add := func(url string) {
		if url == "" {
			return
		}
		if live == nil {
			live = map[string]bool{}
		}
		live[url] = true
	}
	for _, b := range d.Blocks {
		card, ok := b.(*doc.Card)
		if !ok || card.Status == slackcards.Resolved {
			continue
		}
		if card.Slack != nil {
			add(card.Slack.URL)
		}
		add(card.Replaces)
	}
	return live
}

func closedGroupCard(st *state.State, blockID, waits string) (string, slackcards.StatusCard, bool) {
	loc, ok := doc.Locate(st.Doc, blockID)
	if !ok {
		return "", slackcards.StatusCard{}, false
	}
	g, ok := loc.Block.(*doc.PRGroups)
	if !ok || g.Thread() == "" {
		return "", slackcards.StatusCard{}, false
	}
	for _, group := range g.Groups {
		if g.ID+":"+group.ID == waits {
			cards := slackcards.GroupCard(g, group, st.Interactions.Triage[g.ID], true, 0)
			if groupOpen(cards) {
				return "", slackcards.StatusCard{}, false
			}
			return g.Thread(), cards[0], true
		}
	}
	return "", slackcards.StatusCard{}, false
}

func stillOwed(st *state.State, key owedCard, w withdrawal, live map[string]bool) bool {
	if !w.answered {
		return true
	}
	if live[w.slack] {
		return false
	}
	if w.waits != "" {
		if w.slack == "" {
			_, _, ok := closedGroupCard(st, key.card, w.waits)
			return ok
		}
		loc, ok := doc.Locate(st.Doc, key.card)
		if !ok {
			return true
		}
		g, ok := loc.Block.(*doc.PRGroups)
		if !ok {
			return true
		}
		for _, group := range g.Groups {
			if g.ID+":"+group.ID == w.waits {
				return !groupOpen(slackcards.GroupCard(g, group, st.Interactions.Triage[g.ID], true, 0))
			}
		}
		return true
	}
	loc, ok := doc.Locate(st.Doc, key.card)
	if !ok {
		return true
	}
	card, ok := loc.Block.(*doc.Card)
	if !ok || loc.Kind != doc.TopLevel {
		return false
	}
	return card.Status == slackcards.Resolved && (card.Slack == nil || card.Slack.URL == w.slack)
}

func (m *slackMirror) tryDelete(ctx context.Context, db *sql.DB, subID string, board *reducedBoard, key owedCard) {
	m.mu.Lock()
	defer m.mu.Unlock()
	board.mu.Lock()
	defer board.mu.Unlock()
	if err := board.catchUp(ctx, db, subID); err != nil {
		slog.Warn("slack card still posted; retrying on the board's next event", "subject", subID, "card", key.card, "err", err)
		return
	}
	w, ok := board.owed[key]
	if !ok {
		return
	}
	if w.waits != "" && w.slack == "" {
		thread, card, _ := closedGroupCard(&board.st, key.card, w.waits)
		session, err := subjectSession(ctx, db, subID)
		if err != nil {
			slog.Warn("slack group lookup failed; retrying on the board's next event", "subject", subID, "card", key.card, "waits", w.waits, "err", err)
			return
		}
		lookupCtx, cancel := context.WithTimeout(ctx, m.timeout)
		permalink, err := m.lookup(lookupCtx, session, thread, card)
		cancel()
		if err != nil {
			slog.Warn("slack group lookup failed; retrying on the board's next event", "subject", subID, "card", key.card, "waits", w.waits, "err", err)
			return
		}
		w.slack = permalink
		if w.slack != "" && liveOpenSlack(board.st.Doc)[w.slack] {
			delete(board.owed, key)
			return
		}
	}
	if w.slack != "" && !board.withdrawn[w.slack] {
		deleteCtx, cancel := context.WithTimeout(ctx, m.timeout)
		err := m.delete(deleteCtx, cmp.Or(w.waits, key.card), w.slack)
		cancel()
		if err != nil {
			slog.Warn("slack card still posted; retrying on the board's next event", "subject", subID, "card", key.card, "slack", w.slack, "err", err)
			return
		}
	}
	doneSeq, err := appendEvent(ctx, m.append, &ccevent.Event{
		SubjectID: subID, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
		Payload: mustJSON(struct {
			ID       string `json:"id"`
			BlockID  string `json:"blockId"`
			Md       string `json:"md"`
			Withdrew int64  `json:"withdrew"`
			Slack    string `json:"slack,omitempty"`
			Waits    string `json:"waits,omitempty"`
		}{randomHex(4), key.card, "Deleted from Slack: " + cmp.Or(w.reason, defaultWithdrawReason), key.seq, w.slack, w.waits}),
	})
	if err != nil {
		slog.Warn("slack card deleted but not recorded on the board", "subject", subID, "card", key.card, "err", err)
		return
	}
	delete(board.owed, key)
	if w.slack != "" {
		board.withdrawn[w.slack] = true
		dropOwedSlack(board.owed, w.slack)
	}
	if w.waits != "" {
		dropOwedWaits(board.owed, w.waits)
	}
	events, err := board.applyNew(ctx, db, subID)
	if err != nil {
		slog.Warn("refresh board after recording slack deletion", "subject", subID, "card", key.card, "err", err)
		return
	}
	if slices.ContainsFunc(events, func(ev state.Event) bool { return ev.Seq != doneSeq }) {
		board.settleOwed(ctx, db, subID)
	}
}

func (m *slackMirror) settle(ctx context.Context, db *sql.DB, subID string, board *reducedBoard, owed map[owedCard]withdrawal) {
	byEvent := func(a, b owedCard) int { return cmp.Or(cmp.Compare(a.seq, b.seq), cmp.Compare(a.card, b.card)) }
	for _, key := range slices.SortedFunc(maps.Keys(owed), byEvent) {
		m.tryDelete(ctx, db, subID, board, key)
	}
	board.mu.Lock()
	defer board.mu.Unlock()
	board.settling = false
	retry := board.retry
	board.retry = false
	if retry {
		board.settleOwed(ctx, db, subID)
	}
}
