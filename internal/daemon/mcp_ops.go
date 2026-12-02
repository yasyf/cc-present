package daemon

import (
	"context"
	"encoding/json"
	"log/slog"

	ccd "github.com/yasyf/cc-interact/daemon"
)

// handleControlSnapshot returns the full reduced board state, event sequence,
// revision, slug, and URL for a subject named by body.ID (subject id or slug)
// or the caller's active window subject when body.ID is empty.
func (rs *restServer) handleControlSnapshot(ctx context.Context, hc ccd.HandlerCtx) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	id, err := rs.resolveControlSubject(ctx, hc, b.ID)
	if err != nil {
		return errReply(err.Error())
	}
	board, err := caughtUp(ctx, hc.DB, id)
	if err != nil {
		return errReply(err.Error())
	}
	stateJSON, err := json.Marshal(&board.st)
	seq, rev := board.seq, board.revision
	board.mu.Unlock()
	if err != nil {
		return errReply(err.Error())
	}
	slug, err := subjectSlug(ctx, hc.DB, id)
	if err != nil {
		return errReply(err.Error())
	}
	raw, _ := json.Marshal(result{
		Slug:     slug,
		Rev:      seq,
		Revision: rev,
		State:    stateJSON,
		URL:      artifactURL(hc.HTTPPort, slug),
	})
	return ccd.Reply{OK: true, SubjectID: id, HTTPPort: hc.HTTPPort, Body: raw}
}

// handleControlInteract validates and appends one human interaction through the
// exact same validation, SQLite event log, and Slack mirror pipeline as POST
// /api/interactions. MCP App tools/call interactions ride this control-plane op
// so browser tabs, iOS clients, Slack mirrors, and Cloud steer sinks stay in sync.
func (rs *restServer) handleControlInteract(ctx context.Context, hc ccd.HandlerCtx) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	if len(b.Interaction) == 0 {
		return errReply("interact requires an interaction payload")
	}
	if len(b.Interaction) > maxInteractionBytes {
		return errReply("interaction exceeds max size")
	}
	var it interaction
	if err := json.Unmarshal(b.Interaction, &it); err != nil {
		return errReply("decode interaction: " + err.Error())
	}
	id, err := rs.resolveControlSubject(ctx, hc, b.ID)
	if err != nil {
		return errReply(err.Error())
	}
	nonce := b.Nonce
	if nonce == "" {
		nonce = randomHex(8)
	}
	req := interactionReq{
		Subject:     id,
		Nonce:       nonce,
		Interaction: it,
	}
	board := boardFor(rs.db(), id)
	board.answering.Lock()
	defer board.answering.Unlock()

	seq, card, q, _, err := rs.recordInteraction(ctx, board, id, &req, "127.0.0.1:0")
	if err != nil {
		return errReply(err.Error())
	}
	slug, err := subjectSlug(ctx, rs.db(), id)
	if err != nil {
		return errReply(err.Error())
	}
	if it.Type == EventTriageDecided {
		go func(bgCtx context.Context, copyIt interaction) {
			if err := rs.redrawGroupCards(bgCtx, id, &copyIt); err != nil {
				slog.Error("redraw pr-groups slack cards", "subject", id, "block", copyIt.BlockID, "err", err)
			}
		}(context.WithoutCancel(ctx), it)
	}
	if card != nil {
		if err := rs.answerOnSlack(context.WithoutCancel(ctx), board, id, card, q, &it, artifactURL(hc.HTTPPort, slug)); err != nil {
			return errReply(err.Error())
		}
	}
	raw, _ := json.Marshal(result{
		Rev:      seq,
		Slug:     slug,
		Revision: board.revision,
		URL:      artifactURL(hc.HTTPPort, slug),
	})
	return ccd.Reply{OK: true, SubjectID: id, HTTPPort: hc.HTTPPort, Body: raw}
}

func (rs *restServer) resolveControlSubject(ctx context.Context, hc ccd.HandlerCtx, ref string) (string, error) {
	if ref != "" {
		id, ok, err := rs.resolve(ctx, ref)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", NoArtifact(ref)
		}
		return id, nil
	}
	sub, err := resolve(hc)
	if err != nil {
		return "", err
	}
	return sub.ID, nil
}
