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

	ccd "github.com/yasyf/cc-interact/daemon"
	ccevent "github.com/yasyf/cc-interact/event"

	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/slackcards"
	"github.com/yasyf/cc-present/internal/state"
)

const (
	defaultWithdrawReason  = "removed from the board"
	answeredWithdrawReason = "answered"
)

var mirrors sync.Map

type slackDeleter func(ctx context.Context, waits, card string) error

func ccSlackCardDelete(ctx context.Context, waits, card string) error {
	_, err := slackcards.CCSlack(ctx, "card-delete", "--waits", waits, "--card", card)
	return err
}

type slackMirror struct {
	append ccd.AppendFunc
	delete slackDeleter
}

type owedCard struct {
	seq  int64
	card string
}

type withdrawal struct {
	slack, reason string
}

type droppedCard struct {
	ID    string `json:"id"`
	Slack string `json:"slack"`
}

func mirroredCopy(b doc.Block) string {
	if card, ok := b.(*doc.Card); ok && card.Slack != nil {
		return card.Slack.URL
	}
	return ""
}

func droppedCards(before, after *doc.Doc) []droppedCard {
	var dropped []droppedCard
	for _, b := range before.Blocks {
		if _, kept := doc.Locate(after, b.BlockID()); !kept && mirroredCopy(b) != "" {
			dropped = append(dropped, droppedCard{ID: b.BlockID(), Slack: mirroredCopy(b)})
		}
	}
	return dropped
}

func trackWithdrawals(events []state.Event, owed map[owedCard]withdrawal) error {
	for _, ev := range events {
		var p struct {
			ID      string `json:"id"`
			BlockID string `json:"blockId"`
			Block   struct {
				ID string `json:"id"`
			} `json:"block"`
			Slack    string        `json:"slack"`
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
			owed[owedCard{ev.Seq, p.ID}] = withdrawal{slack: p.Slack, reason: p.Reason}
		case ev.Type == EventBlockUpserted && p.Slack != "":
			owed[owedCard{ev.Seq, p.Block.ID}] = withdrawal{slack: p.Slack, reason: p.Reason}
		case ev.Type == EventDocReplaced:
			for _, d := range p.Dropped {
				owed[owedCard{ev.Seq, d.ID}] = withdrawal{slack: d.Slack}
			}
		case ev.Type == EventReplyCreated && p.Withdrew != 0:
			delete(owed, owedCard{p.Withdrew, p.BlockID})
		}
	}
	return nil
}

func (m *slackMirror) settle(ctx context.Context, db *sql.DB, subID string, owed map[owedCard]withdrawal) {
	byEvent := func(a, b owedCard) int { return cmp.Or(cmp.Compare(a.seq, b.seq), cmp.Compare(a.card, b.card)) }
	var recorded []owedCard
	for _, key := range slices.SortedFunc(maps.Keys(owed), byEvent) {
		w := owed[key]
		if err := m.delete(ctx, key.card, w.slack); err != nil {
			slog.Warn("slack card still posted; retrying on the board's next event", "subject", subID, "card", key.card, "slack", w.slack, "err", err)
			continue
		}
		if _, err := appendEvent(ctx, m.append, &ccevent.Event{
			SubjectID: subID, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
			Payload: mustJSON(map[string]any{"id": randomHex(4), "blockId": key.card, "md": "Deleted from Slack: " + cmp.Or(w.reason, defaultWithdrawReason), "withdrew": key.seq}),
		}); err != nil {
			slog.Warn("slack card deleted but not recorded on the board", "subject", subID, "card", key.card, "err", err)
			continue
		}
		recorded = append(recorded, key)
	}
	board := boardFor(db, subID)
	board.mu.Lock()
	defer board.mu.Unlock()
	for _, key := range recorded {
		delete(board.owed, key)
	}
	board.settling = false
	if slices.ContainsFunc(slices.Collect(maps.Keys(board.owed)), func(key owedCard) bool { _, tried := owed[key]; return !tried }) {
		board.settleOwed(ctx, db, subID)
	}
}

func deleteMirroredGroup(ctx context.Context, db *sql.DB, waits, permalink string) error {
	m, ok := mirrors.Load(db)
	if !ok {
		return nil
	}
	return m.(*slackMirror).delete(ctx, waits, permalink)
}
