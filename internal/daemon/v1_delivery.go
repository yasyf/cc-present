package daemon

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	ccd "github.com/yasyf/cc-interact/daemon"
	"github.com/yasyf/cc-interact/delivery"
	ccevent "github.com/yasyf/cc-interact/event"
	"github.com/yasyf/daemonkit/durable"
	"github.com/yasyf/daemonkit/paths"
)

const v1RetryDelay = 250 * time.Millisecond

type v1Relay struct {
	server   *ccd.Server
	paths    paths.Paths
	presence string

	mu       sync.Mutex
	watching map[string]struct{}
}

func newV1Relay(p paths.Paths, presenceEventType string) *v1Relay {
	return &v1Relay{
		paths:    p,
		presence: presenceEventType,
		watching: make(map[string]struct{}),
	}
}

func (r *v1Relay) bind(s *ccd.Server) {
	r.server = s
}

func (r *v1Relay) boot(ctx context.Context) {
	rows, err := r.server.DB().QueryContext(ctx, `SELECT id, session_id FROM subjects WHERE status = ? AND session_id != ''`, statusOpen)
	if err != nil {
		slog.Warn("v1 relay boot scan", "err", err)
		return
	}
	var pending [][2]string
	for rows.Next() {
		var id, sess string
		if err := rows.Scan(&id, &sess); err != nil {
			_ = rows.Close()
			slog.Warn("v1 relay boot scan row", "err", err)
			return
		}
		pending = append(pending, [2]string{id, sess})
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		slog.Warn("v1 relay boot scan iterate", "err", err)
		return
	}
	for _, pair := range pending {
		r.ensure(ctx, pair[0], pair[1])
	}
}

func (r *v1Relay) ensureWindow(hc ccd.HandlerCtx) {
	if sub, ok, err := hc.Subjects.Find(hc.Ctx, hc.Window, hc.Scope); err == nil && ok {
		r.ensure(hc.Ctx, sub.ID, sub.SessionID)
	}
}

func (r *v1Relay) ensure(ctx context.Context, subjectID, sessionID string) {
	if r == nil || r.server == nil || subjectID == "" {
		return
	}
	if sessionID == "" {
		sessionID = r.sessionForSubject(ctx, subjectID)
	}
	if sessionID == "" {
		return
	}
	entry, ok, err := delivery.LookupSession("", sessionID)
	if err != nil || !ok || entry.DeliverSocketPath() == "" || !entry.Alive() {
		return
	}
	r.mu.Lock()
	if _, exists := r.watching[subjectID]; exists {
		r.mu.Unlock()
		return
	}
	r.watching[subjectID] = struct{}{}
	r.mu.Unlock()

	r.server.Background(func(bgCtx context.Context) {
		defer r.drop(subjectID)
		r.run(bgCtx, subjectID, sessionID)
	})
}

func (r *v1Relay) drop(subjectID string) {
	r.mu.Lock()
	delete(r.watching, subjectID)
	r.mu.Unlock()
}

func (r *v1Relay) sessionForSubject(ctx context.Context, subjectID string) string {
	db := r.server.DB()
	if db == nil {
		return ""
	}
	var sess string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(session_id, '') FROM subjects WHERE id = ?`, subjectID).Scan(&sess); err != nil {
		return ""
	}
	return sess
}

func (r *v1Relay) run(ctx context.Context, subjectID, sessionID string) {
	sink, err := delivery.NewAgentCoreSink(delivery.AgentCoreConfig{
		Source:    appName,
		SessionID: sessionID,
	})
	if err != nil {
		return
	}
	cursor := readV1Cursor(r.paths, subjectID)
	signal, unsub := r.server.Subscribe(subjectID)
	defer unsub()

	for {
		done, retry := r.flush(ctx, subjectID, sessionID, sink, &cursor)
		if done || ctx.Err() != nil {
			return
		}
		if retry {
			select {
			case <-ctx.Done():
				return
			case <-time.After(v1RetryDelay):
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-signal:
		}
	}
}

func (r *v1Relay) flush(ctx context.Context, subjectID, sessionID string, sink *delivery.AgentCoreSink, cursor *int64) (done, retry bool) {
	evs, err := r.server.EventsSince(ctx, subjectID, *cursor, ccevent.OriginAgent)
	if err != nil {
		return false, true
	}
	for _, ev := range evs {
		if ev.Type == r.presence || isSlackMirrorFrame(subjectID, ev) || r.server.ConsumerConnected(subjectID) {
			*cursor = ev.Seq
			writeV1Cursor(r.paths, subjectID, *cursor)
			if ev.Type == EventPresentClosed {
				return true, false
			}
			continue
		}
		entry, ok, err := delivery.LookupSession("", sessionID)
		if err != nil || !ok || entry.DeliverSocketPath() == "" || !entry.Alive() {
			return true, false
		}
		if err := sink.Deliver(ctx, delivery.Event{
			SubjectID: subjectID,
			Seq:       ev.Seq,
			Type:      ev.Type,
			Data:      string(ev.Payload),
		}); err != nil {
			slog.Warn("v1 delivery failed", "subject", subjectID, "session", sessionID, "seq", ev.Seq, "type", ev.Type, "err", err)
			return false, true
		}
		*cursor = ev.Seq
		writeV1Cursor(r.paths, subjectID, *cursor)
		if ev.Type == EventPresentClosed {
			return true, false
		}
	}
	return false, false
}

func v1CursorPath(p paths.Paths, subjectID string) string {
	return filepath.Join(p.StateDir(), "subjects", subjectID, "agent-core.cursor")
}

func readV1Cursor(p paths.Paths, subjectID string) int64 {
	//nolint:gosec // G304: cursor path is constructed from state dir and canonical subject id.
	raw, err := os.ReadFile(v1CursorPath(p, subjectID))
	if err != nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func writeV1Cursor(p paths.Paths, subjectID string, seq int64) {
	path := v1CursorPath(p, subjectID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	_ = durable.WriteFile(path, []byte(strconv.FormatInt(seq, 10)), 0o600)
}
