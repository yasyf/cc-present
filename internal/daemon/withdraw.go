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
	defaultResolvedReason  = "resolved on the board"
	deletedFromSlackPrefix = "Deleted from Slack: "
	slackCallTimeout       = 30 * time.Second
)

var mirrors sync.Map

type slackWithdrawer func(ctx context.Context, waits, card, reason, via string) error

func ccSlackCardWithdraw(ctx context.Context, waits, card, reason, via string) error {
	_, err := slackcards.CCSlack(ctx, "card-answer", "--waits", waits, "--card", card, "--label", reason, "--withdrawn", "--via", via)
	return err
}

type slackMirror struct {
	mu       sync.Mutex
	append   ccd.AppendFunc
	withdraw slackWithdrawer
	timeout  time.Duration
}

type owedCard struct {
	seq  int64
	card string
}

type withdrawal struct {
	slack, reason, replacedBy string
}

type droppedCard struct {
	ID     string `json:"id"`
	Slack  string `json:"slack"`
	Reason string `json:"reason,omitempty"`
}

func mirroredCopy(b doc.Block, withdrawn map[string]bool) string {
	if card, ok := b.(*doc.Card); ok && card.Slack != nil && !withdrawn[card.Slack.URL] {
		return card.Slack.URL
	}
	return ""
}

func withdrawnCopy(st *state.State, b doc.Block, withdrawn map[string]bool) string {
	url := mirroredCopy(b, withdrawn)
	if url == "" {
		return ""
	}
	card := b.(*doc.Card)
	if card.Status == slackcards.Resolved {
		return ""
	}
	if _, answered := st.AnsweredBy(card); answered {
		return ""
	}
	q, ok := slackcards.Question(card)
	if _, rows := q.(*doc.Triage); !ok || rows {
		return ""
	}
	return url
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

func resolvedCard(b doc.Block) bool {
	card, ok := b.(*doc.Card)
	return ok && card.Status == slackcards.Resolved
}

func resolvedWithdrawal(st *state.State, prev, next doc.Block, withdrawn map[string]bool, reason string) *droppedCard {
	if !resolvedCard(next) {
		return nil
	}
	url := withdrawnCopy(st, prev, withdrawn)
	if url == "" {
		return nil
	}
	return &droppedCard{ID: prev.BlockID(), Slack: url, Reason: cmp.Or(reason, defaultResolvedReason)}
}

func droppedCards(st *state.State, after *doc.Doc, withdrawn map[string]bool, reason string) []droppedCard {
	var dropped []droppedCard
	for _, b := range st.Doc.Blocks {
		url := withdrawnCopy(st, b, withdrawn)
		if url == "" {
			continue
		}
		loc, kept := doc.Locate(after, b.BlockID())
		switch {
		case !kept:
			dropped = append(dropped, droppedCard{ID: b.BlockID(), Slack: url, Reason: reason})
		case loc.Kind == doc.TopLevel && resolvedCard(loc.Block):
			dropped = append(dropped, droppedCard{ID: b.BlockID(), Slack: url, Reason: cmp.Or(reason, defaultResolvedReason)})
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

func trackWithdrawals(events []state.Event, owed map[owedCard]withdrawal, withdrawn map[string]bool) error {
	for _, ev := range events {
		var p struct {
			ID         string        `json:"id"`
			BlockID    string        `json:"blockId"`
			Md         string        `json:"md"`
			Slack      string        `json:"slack"`
			Reason     string        `json:"reason"`
			ReplacedBy string        `json:"replacedBy"`
			Dropped    []droppedCard `json:"dropped"`
			Withdraw   *droppedCard  `json:"withdraw"`
			Withdrew   int64         `json:"withdrew"`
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
				owed[owedCard{ev.Seq, p.ID}] = withdrawal{slack: p.Slack, reason: p.Reason, replacedBy: p.ReplacedBy}
			}
		case ev.Type == EventBlockUpserted && p.Withdraw != nil && p.Withdraw.Slack != "":
			if !withdrawn[p.Withdraw.Slack] && !owedHasSlack(owed, p.Withdraw.Slack) {
				owed[owedCard{ev.Seq, p.Withdraw.ID}] = withdrawal{slack: p.Withdraw.Slack, reason: p.Withdraw.Reason}
			}
		case ev.Type == EventDocReplaced:
			for _, d := range p.Dropped {
				if d.Slack != "" && !withdrawn[d.Slack] && !owedHasSlack(owed, d.Slack) {
					owed[owedCard{ev.Seq, d.ID}] = withdrawal{slack: d.Slack, reason: d.Reason}
				}
			}
		case ev.Type == EventReplyCreated && p.Withdrew != 0:
			key := owedCard{p.Withdrew, p.BlockID}
			url := cmp.Or(p.Slack, owed[key].slack)
			delete(owed, key)
			if strings.HasPrefix(p.Md, deletedFromSlackPrefix) && url != "" {
				withdrawn[url] = true
				dropOwedSlack(owed, url)
			}
		}
	}
	return nil
}

func reconcileOwed(st *state.State, owed map[owedCard]withdrawal, withdrawn map[string]bool) {
	live := liveOpenSlack(st.Doc)
	answered := answeredSlack(st)
	for key, w := range owed {
		if withdrawn[w.slack] || live[w.slack] || answered[w.slack] {
			delete(owed, key)
		}
	}
}

func answeredSlack(st *state.State) map[string]bool {
	var answered map[string]bool
	for _, b := range st.Doc.Blocks {
		card, ok := b.(*doc.Card)
		if !ok || card.Slack == nil {
			continue
		}
		if _, yes := st.AnsweredBy(card); yes {
			if answered == nil {
				answered = map[string]bool{}
			}
			answered[card.Slack.URL] = true
		}
	}
	return answered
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

func (m *slackMirror) tryWithdraw(ctx context.Context, db *sql.DB, subID string, board *reducedBoard, key owedCard) {
	m.mu.Lock()
	defer m.mu.Unlock()
	board.mu.Lock()
	defer board.mu.Unlock()
	if err := board.catchUp(ctx, db, subID); err != nil {
		slog.Warn("slack card still open after its card left the board; retrying on the board's next event", "subject", subID, "card", key.card, "err", err)
		return
	}
	w, ok := board.owed[key]
	if !ok {
		return
	}
	reason := cmp.Or(w.reason, defaultWithdrawReason)
	withdrawCtx, cancel := context.WithTimeout(ctx, m.timeout)
	err := m.withdraw(withdrawCtx, key.card, w.slack, reason, cmp.Or(w.replacedBy, w.slack))
	cancel()
	if err != nil {
		slog.Warn("slack card still open after its card left the board; retrying on the board's next event", "subject", subID, "card", key.card, "slack", w.slack, "err", err)
		return
	}
	doneSeq, err := appendEvent(ctx, m.append, &ccevent.Event{
		SubjectID: subID, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
		Payload: mustJSON(map[string]any{"id": randomHex(4), "blockId": key.card, "md": fmt.Sprintf("Withdrawn on [Slack](%s): %s", w.slack, reason), "withdrew": key.seq}),
	})
	if err != nil {
		slog.Warn("slack card withdrawn but not recorded on the board", "subject", subID, "card", key.card, "err", err)
		return
	}
	delete(board.owed, key)
	dropOwedSlack(board.owed, w.slack)
	events, err := board.applyNew(ctx, db, subID)
	if err != nil {
		slog.Warn("refresh board after recording slack withdrawal", "subject", subID, "card", key.card, "err", err)
		return
	}
	if slices.ContainsFunc(events, func(ev state.Event) bool { return ev.Seq != doneSeq }) {
		board.settleOwed(ctx, db, subID)
	}
}

func (m *slackMirror) settle(ctx context.Context, db *sql.DB, subID string, board *reducedBoard, owed map[owedCard]withdrawal) {
	byEvent := func(a, b owedCard) int { return cmp.Or(cmp.Compare(a.seq, b.seq), cmp.Compare(a.card, b.card)) }
	for _, key := range slices.SortedFunc(maps.Keys(owed), byEvent) {
		m.tryWithdraw(ctx, db, subID, board, key)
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
