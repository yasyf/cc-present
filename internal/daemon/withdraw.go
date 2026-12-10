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
	"strings"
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
	deletedFromSlackPrefix = "Deleted from Slack: "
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

type blockHeader struct {
	ID     string          `json:"id"`
	Type   string          `json:"type"`
	Status json.RawMessage `json:"status"`
	Slack  json.RawMessage `json:"slack"`
}

type docHeader struct {
	Blocks []blockHeader `json:"blocks"`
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

func cardSlack(b blockHeader) (string, string, error) {
	if b.Type != "card" || len(b.Slack) == 0 {
		return "", "", nil
	}
	var s doc.CardSlack
	if err := json.Unmarshal(b.Slack, &s); err != nil {
		return "", "", err
	}
	if s.URL == "" {
		return "", "", nil
	}
	var status string
	if len(b.Status) > 0 {
		if err := json.Unmarshal(b.Status, &status); err != nil {
			return "", "", err
		}
	}
	return s.URL, status, nil
}

func recordSeen(seen map[string]owedCard, url string, seq int64, cardID, status string, retained bool) {
	prev, ok := seen[url]
	if ok && retained && prev.card == cardID {
		return
	}
	if ok && status == slackcards.Resolved && prev.card != cardID {
		return
	}
	seen[url] = owedCard{seq: seq, card: cardID}
}

func trackWithdrawals(events []state.Event, owed map[owedCard]withdrawal, withdrawn map[string]bool, seen map[string]owedCard) error {
	for _, ev := range events {
		var p struct {
			ID       string        `json:"id"`
			BlockID  string        `json:"blockId"`
			Md       string        `json:"md"`
			Block    blockHeader   `json:"block"`
			Doc      docHeader     `json:"doc"`
			Retained []string      `json:"retained"`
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
			if _, ok := seen[p.Slack]; !ok {
				seen[p.Slack] = owedCard{ev.Seq, p.ID}
			}
			if !withdrawn[p.Slack] && !owedHasSlack(owed, p.Slack) {
				owed[owedCard{ev.Seq, p.ID}] = withdrawal{slack: p.Slack, reason: p.Reason}
			}
		case ev.Type == EventBlockUpserted:
			url, status, err := cardSlack(p.Block)
			if err != nil {
				return fmt.Errorf("decode %s at seq %d: %w", ev.Type, ev.Seq, err)
			}
			if url != "" {
				recordSeen(seen, url, ev.Seq, p.Block.ID, status, false)
			}
			if p.Slack != "" {
				recordSeen(seen, p.Slack, ev.Seq, p.Block.ID, slackcards.Resolved, false)
				if !withdrawn[p.Slack] && !owedHasSlack(owed, p.Slack) {
					owed[owedCard{ev.Seq, p.Block.ID}] = withdrawal{slack: p.Slack, reason: p.Reason, answered: true}
				}
			}
		case ev.Type == EventDocReplaced:
			for _, b := range p.Doc.Blocks {
				url, status, err := cardSlack(b)
				if err != nil {
					return fmt.Errorf("decode %s at seq %d: %w", ev.Type, ev.Seq, err)
				}
				if url != "" {
					recordSeen(seen, url, ev.Seq, b.ID, status, slices.Contains(p.Retained, b.ID))
				}
			}
			for _, d := range p.Dropped {
				if d.Slack == "" {
					continue
				}
				if _, ok := seen[d.Slack]; !ok {
					seen[d.Slack] = owedCard{ev.Seq, d.ID}
				}
				if !withdrawn[d.Slack] && !owedHasSlack(owed, d.Slack) {
					owed[owedCard{ev.Seq, d.ID}] = withdrawal{slack: d.Slack}
				}
			}
		case ev.Type == EventReplyCreated && p.Withdrew != 0:
			if !strings.HasPrefix(p.Md, deletedFromSlackPrefix) {
				continue
			}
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

func settledCardReason(d *doc.Doc, cardID string) (string, bool) {
	loc, ok := doc.Locate(d, cardID)
	if !ok {
		return defaultWithdrawReason, true
	}
	card, ok := loc.Block.(*doc.Card)
	if !ok || loc.Kind != doc.TopLevel || card.Status != slackcards.Resolved {
		return "", false
	}
	return answeredWithdrawReason, true
}

func reconcileOwed(st *state.State, owed map[owedCard]withdrawal, withdrawn map[string]bool, seen map[string]owedCard) {
	live := liveOpenSlack(st.Doc)
	for key, w := range owed {
		if withdrawn[w.slack] || !stillOwed(st, key, w, live) {
			delete(owed, key)
		}
	}
	for url, ref := range seen {
		if withdrawn[url] || owedHasSlack(owed, url) || live[url] {
			continue
		}
		reason, ok := settledCardReason(st.Doc, ref.card)
		if !ok {
			continue
		}
		owed[ref] = withdrawal{slack: url, reason: reason, answered: true}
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
	if live[w.slack] {
		return false
	}
	if !w.answered {
		return true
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
	_, ok := settledCardReason(st.Doc, key.card)
	return ok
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
		}{randomHex(4), key.card, deletedFromSlackPrefix + cmp.Or(w.reason, defaultWithdrawReason), key.seq, w.slack, w.waits}),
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
