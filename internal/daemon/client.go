package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	ccd "github.com/yasyf/cc-interact/daemon"

	"github.com/yasyf/cc-present/internal/doc"
)

// resolveConsumer names the CLI's resolve poll, distinct from the stream
// consumers (watch, channel) so their presence cursors never contend.
const resolveConsumer = "cli"

type envelopeCaller interface {
	Do(ctx context.Context, env ccd.Envelope) (ccd.Reply, error)
}

type serverCaller struct{ s *ccd.Server }

func (c serverCaller) Do(ctx context.Context, env ccd.Envelope) (ccd.Reply, error) {
	return c.s.Dispatch(ctx, env), nil
}

// Client is the typed control client the CLI speaks through. It wraps the
// substrate control client and marshals each op's body.
type Client struct {
	c     envelopeCaller
	close func() error
}

// NewClient wraps a substrate control client.
func NewClient(c *ccd.Client) *Client { return &Client{c: c, close: c.Close} }

func NewServerClient(s *ccd.Server) *Client { return &Client{c: serverCaller{s: s}} }

// CloseSession closes the persistent control session.
func (cl *Client) CloseSession() error {
	if cl.close == nil {
		return nil
	}
	return cl.close()
}

// StartResult is what a start reports back to the CLI.
type StartResult struct {
	SubjectID    string
	Rev          int64
	URL          string
	ChannelState string
	TailnetURLs  []string
	Warnings     []string
}

// PushResult is what a push reports back to the CLI. Round is the round the push
// advanced into (0 when it did not open a new round).
type PushResult struct {
	Revision    int
	Rev         int64
	URL         string
	TailnetURLs []string
	Round       int
	Warnings    []string
}

func (cl *Client) do(ctx context.Context, op ccd.Op, session, scope string, pid int, b body) (ccd.Reply, result, error) {
	raw, err := json.Marshal(b)
	if err != nil {
		return ccd.Reply{}, result{}, err
	}
	reply, err := cl.c.Do(ctx, ccd.Envelope{Op: op, Session: session, ClaudePID: pid, Scope: scope, Body: raw})
	if err != nil {
		return ccd.Reply{}, result{}, err
	}
	if !reply.OK {
		return reply, result{}, errors.New(reply.Error)
	}
	var res result
	if len(reply.Body) > 0 {
		if err := json.Unmarshal(reply.Body, &res); err != nil {
			return reply, result{}, err
		}
	}
	return reply, res, nil
}

// Resolve returns the window's subject id (empty when none) and the daemon's
// HTTP port — the port the CLI needs to upload inlined image assets.
func (cl *Client) Resolve(ctx context.Context, session, scope string, pid int) (subjectID string, port int, err error) {
	reply, err := cl.c.Do(ctx, ccd.Envelope{
		Op: ccd.OpResolve, Session: session, ClaudePID: pid, Scope: scope, Consumer: resolveConsumer,
	})
	if err != nil {
		return "", 0, err
	}
	if !reply.OK {
		return "", 0, errors.New(reply.Error)
	}
	return reply.SubjectID, reply.HTTPPort, nil
}

// StartMode is how a start treats the session's existing artifact.
type StartMode int

const (
	// StartResume resumes the session's artifact, creating one when none is open.
	StartResume StartMode = iota
	// StartNew creates a fresh artifact and refuses while the session has an open one.
	StartNew
	// StartReplace closes the session's open artifact and creates a fresh one.
	StartReplace
)

// Start creates or resumes the window's artifact, optionally seeding it with a
// document w writes.
func (cl *Client) Start(ctx context.Context, session, scope string, pid int, w Writer, mode StartMode, named bool, reopen []string, reask Reask, reason, title string, docJSON json.RawMessage) (StartResult, error) {
	reply, res, err := cl.do(ctx, OpStart, session, scope, pid, body{Writer: w, New: mode == StartNew, Replace: mode == StartReplace, Named: named, Reopen: reopen, Reask: reask, Reason: reason, Title: title, Doc: docJSON})
	if err != nil {
		return StartResult{}, err
	}
	return StartResult{SubjectID: reply.SubjectID, Rev: res.Rev, URL: res.URL, ChannelState: res.ChannelState, TailnetURLs: res.TailnetURLs, Warnings: res.Warnings}, nil
}

// Show displays a ui.page block as this window's artifact, replacing an open
// shown or display page and appending or updating in place on an open board.
func (cl *Client) Show(ctx context.Context, session, scope string, pid int, w Writer, mode StartMode, named bool, title string, blockJSON json.RawMessage) (StartResult, error) {
	reply, res, err := cl.do(ctx, OpShow, session, scope, pid, body{Writer: w, New: mode == StartNew, Replace: mode == StartReplace, Named: named, Title: title, Block: blockJSON})
	if err != nil {
		return StartResult{}, err
	}
	return StartResult{SubjectID: reply.SubjectID, Rev: res.Rev, URL: res.URL, ChannelState: res.ChannelState, TailnetURLs: res.TailnetURLs, Warnings: res.Warnings}, nil
}

// Push replaces the document as w and returns the new revision, the board
// revision the write landed at, the artifact's display URLs, and the round it
// advanced into. round is the caller's declared round intent ("", "current", or
// "new"); roundTitle titles a newly opened round.
func (cl *Client) Push(ctx context.Context, session, scope string, pid int, w Writer, docJSON json.RawMessage, reopen []string, reask Reask, reason, round, roundTitle string) (PushResult, error) {
	_, res, err := cl.do(ctx, OpPush, session, scope, pid, body{Writer: w, Doc: docJSON, Reopen: reopen, Reask: reask, Reason: reason, Round: round, Title: roundTitle})
	if err != nil {
		return PushResult{}, err
	}
	return PushResult{Revision: res.Revision, Rev: res.Rev, URL: res.URL, TailnetURLs: res.TailnetURLs, Round: res.Round, Warnings: res.Warnings}, nil
}

// UpsertResult is what an upsert reports back: the round an advance opened (0
// if none), the board revision the write landed at (0 when the answer gate
// dropped the block), the gate's warnings, and Reworded, the answered card the
// write gave new words as the board now holds it, on the board or off it, nil
// for any other write.
type UpsertResult struct {
	Round    int
	Rev      int64
	Warnings []string
	Reworded doc.Block
}

// UpsertBlock inserts or replaces a single block as w, optionally after another.
// round is the caller's declared round intent ("", "current", or "new") and
// roundTitle titles a newly opened round.
func (cl *Client) UpsertBlock(ctx context.Context, session, scope string, pid int, w Writer, blockJSON json.RawMessage, reopen []string, reask Reask, reason, after, round, roundTitle string) (UpsertResult, error) {
	_, res, err := cl.do(ctx, OpUpsertBlock, session, scope, pid, body{Writer: w, Block: blockJSON, Reopen: reopen, Reask: reask, Reason: reason, After: after, Round: round, Title: roundTitle})
	out := UpsertResult{Round: res.Round, Rev: res.Rev, Warnings: res.Warnings}
	if err != nil || res.Reworded == nil {
		return out, err
	}
	out.Reworded, err = doc.DecodeStoredBlock(res.Reworded)
	return out, err
}

// RemoveBlock removes a block by id as w and returns the board revision the
// removal landed at. A card synced with Slack shows reason on its Slack card. A
// non-empty ownerOrder names the human's order and passes the hold on a block he
// just touched.
func (cl *Client) RemoveBlock(ctx context.Context, session, scope string, pid int, w Writer, id, reason, replacedBy, ownerOrder string) (int64, error) {
	_, res, err := cl.do(ctx, OpRemoveBlock, session, scope, pid, body{Writer: w, ID: id, Reason: reason, ReplacedBy: replacedBy, OwnerOrder: ownerOrder})
	return res.Rev, err
}

// MoveBlock moves the top-level block id right after the top-level block after,
// or to the top when after is empty, as w, keeping every card and its Slack
// message, and returns the board revision the move landed at.
func (cl *Client) MoveBlock(ctx context.Context, session, scope string, pid int, w Writer, id, after string) (int64, error) {
	_, res, err := cl.do(ctx, OpMoveBlock, session, scope, pid, body{Writer: w, ID: id, After: after})
	return res.Rev, err
}

// Reply appends an agent reply to a block's thread, under the feedback entry re
// names when re is set, returning the waits id of the Slack ask card the block's
// card is synced with, if any.
func (cl *Client) Reply(ctx context.Context, session, scope string, pid int, blockID, re, md string) (string, error) {
	_, res, err := cl.do(ctx, OpReply, session, scope, pid, body{BlockID: blockID, Re: re, Md: md})
	return res.Waits, err
}

// Round force-advances the round when the current one is dirty, or titles the
// current round when clean, returning the resulting current round.
func (cl *Client) Round(ctx context.Context, session, scope string, pid int, title string) (int, error) {
	_, res, err := cl.do(ctx, OpRound, session, scope, pid, body{Title: title})
	return res.Round, err
}

// Revising declares the agent's revising working set plus an optional shared
// note. Child ids resolve to their enclosing cards. No ids and no note abandons
// the announcement; no ids with a note is the doc-level drafting state.
func (cl *Client) Revising(ctx context.Context, session, scope string, pid int, blockIDs []string, note string) error {
	_, _, err := cl.do(ctx, OpRevising, session, scope, pid, body{BlockIDs: blockIDs, Note: note})
	return err
}

// Close terminally closes the window's artifact and returns its slug.
func (cl *Client) Close(ctx context.Context, session, scope string, pid int, summary string) (string, error) {
	_, res, err := cl.do(ctx, OpClose, session, scope, pid, body{Summary: summary})
	return res.Slug, err
}

// OutcomeView is how much of the reduced state an outcomes read returns.
type OutcomeView string

const (
	// OutcomeFull is the whole reduced state.
	OutcomeFull OutcomeView = ""
	// OutcomeNoDoc drops the document and cuts each closed round's frozen blocks
	// to a blockIds list, the shape outcomes --no-doc prints.
	OutcomeNoDoc OutcomeView = "no-doc"
	// OutcomeLive drops the closed rounds, keeping the current document, the
	// interactions and the current round.
	OutcomeLive OutcomeView = "live"
)

// Outcomes returns the reduced state of the window's artifact as JSON, cut to
// view. It never moves the board's outcomes cursor.
func (cl *Client) Outcomes(ctx context.Context, session, scope string, pid int, view OutcomeView) (json.RawMessage, []string, error) {
	_, res, err := cl.do(ctx, OpOutcomes, session, scope, pid, body{View: view})
	return res.State, res.Retired, err
}

// OutcomesRead is an outcomes read for a caller draining the board: the
// reduced state cut to its view, or, when since selected a delta, the Delta
// JSON with State empty.
type OutcomesRead struct {
	State   json.RawMessage
	Retired []string
	Delta   json.RawMessage
	Rev     int64
	Owners  map[string]string
}

// OutcomesSince reads the window's artifact for a caller draining it, as a
// delta since the point since names (an event seq, an RFC 3339 time,
// SinceLastSubmit or SinceNew), or the whole state under SinceAll; SinceAuto
// reads SinceLastSubmit once the board has a submit and the whole state before.
// Every read moves the board's cursor to the log's head.
func (cl *Client) OutcomesSince(ctx context.Context, session, scope string, pid int, view OutcomeView, since string) (OutcomesRead, error) {
	_, res, err := cl.do(ctx, OpOutcomes, session, scope, pid, body{View: view, Since: since})
	return OutcomesRead{State: res.State, Retired: res.Retired, Delta: res.Delta, Rev: res.Rev, Owners: res.Owners}, err
}

// SlackCard puts a card synced with a Slack ask card on the window's board as
// w, starting the board when the window has none open. A posted card was read
// off the board and its Slack post is out: the board binds the post to the card
// as it now stands, whatever changed during the post.
func (cl *Client) SlackCard(ctx context.Context, session, scope string, pid int, w Writer, posted bool, blockJSON json.RawMessage) (StartResult, error) {
	reply, res, err := cl.do(ctx, OpSlackCard, session, scope, pid, body{Writer: w, Posted: posted, Block: blockJSON})
	if err != nil {
		return StartResult{}, err
	}
	return StartResult{SubjectID: reply.SubjectID, Rev: res.Rev, URL: res.URL, TailnetURLs: res.TailnetURLs}, nil
}

// SlackCardCheck refuses a card the window's board would refuse from w, before
// its Slack card is posted; it writes nothing.
func (cl *Client) SlackCardCheck(ctx context.Context, session, scope string, pid int, w Writer, blockJSON json.RawMessage) error {
	_, _, err := cl.do(ctx, OpSlackCardCheck, session, scope, pid, body{Writer: w, Block: blockJSON})
	return err
}

// SlackDecided records a verdict tapped on a pr-groups row's Slack card.
func (cl *Client) SlackDecided(ctx context.Context, session, scope string, pid int, decidedJSON json.RawMessage) error {
	_, _, err := cl.do(ctx, OpSlackDecided, session, scope, pid, body{Answer: decidedJSON})
	return err
}

// SlackAnswer records an answer given on a synced card's Slack ask card.
func (cl *Client) SlackAnswer(ctx context.Context, session, scope string, pid int, answerJSON json.RawMessage) error {
	_, _, err := cl.do(ctx, OpSlackAnswer, session, scope, pid, body{Answer: answerJSON})
	return err
}

// SlackUndone clears a synced card's recorded answer and reopens it after an
// Undo in Slack.
func (cl *Client) SlackUndone(ctx context.Context, session, scope string, pid int, answerJSON json.RawMessage) error {
	_, _, err := cl.do(ctx, OpSlackUndone, session, scope, pid, body{Answer: answerJSON})
	return err
}

// ImportVerdicts carries verdicts given on an earlier board onto the window's
// pr-groups rows, leaving any row that already has a verdict untouched unless
// replace overwrites it.
func (cl *Client) ImportVerdicts(ctx context.Context, session, scope string, pid int, verdictsJSON json.RawMessage, replace bool, reask Reask) (ImportResult, error) {
	_, res, err := cl.do(ctx, OpImportVerdicts, session, scope, pid, body{Verdicts: verdictsJSON, Replace: replace, Reask: reask})
	if err != nil {
		return ImportResult{}, err
	}
	var out ImportResult
	if err := json.Unmarshal(res.State, &out); err != nil {
		return ImportResult{}, fmt.Errorf("decode import result: %w", err)
	}
	return out, nil
}

// MoveVerdicts re-keys recorded verdicts onto other triage items or pr-groups
// rows, clearing each source unless its move keeps it.
func (cl *Client) MoveVerdicts(ctx context.Context, session, scope string, pid int, movesJSON json.RawMessage, reask Reask) error {
	_, _, err := cl.do(ctx, OpMoveVerdicts, session, scope, pid, body{Verdicts: movesJSON, Reask: reask})
	return err
}

// CarryVerdict moves a pr-groups row's recorded verdict to a new head the agent
// judged the same change, keeping the head and time the human tapped.
func (cl *Client) CarryVerdict(ctx context.Context, session, scope string, pid int, carry VerdictCarry, reask Reask) (CarryResult, error) {
	raw, err := json.Marshal(carry)
	if err != nil {
		return CarryResult{}, err
	}
	_, res, err := cl.do(ctx, OpCarryVerdict, session, scope, pid, body{Verdicts: raw, Reask: reask})
	if err != nil {
		return CarryResult{}, err
	}
	var out CarryResult
	if err := json.Unmarshal(res.State, &out); err != nil {
		return CarryResult{}, fmt.Errorf("decode carry result: %w", err)
	}
	return out, nil
}

// BlockShow returns block id as the window's board last showed it, inside its
// card, with the interactions on it newest first, whether or not the block is
// still on the board.
func (cl *Client) BlockShow(ctx context.Context, session, scope string, pid int, id string) (BlockShow, error) {
	_, res, err := cl.do(ctx, OpBlockShow, session, scope, pid, body{ID: id})
	if err != nil {
		return BlockShow{}, err
	}
	var out BlockShow
	if err := json.Unmarshal(res.State, &out); err != nil {
		return BlockShow{}, fmt.Errorf("decode block show: %w", err)
	}
	return out, nil
}

// BoardSnapshot is the reduced board state returned by Client.Snapshot for
// inline MCP App hydration and read-only polling.
type BoardSnapshot struct {
	SubjectID string          `json:"subjectId"`
	Slug      string          `json:"slug"`
	Seq       int64           `json:"seq"`
	Revision  int             `json:"revision"`
	State     json.RawMessage `json:"state"`
	URL       string          `json:"url"`
}

// Snapshot returns the full reduced board state for subjectRef (subject id or
// slug; empty resolves the window's active board).
func (cl *Client) Snapshot(ctx context.Context, session, scope string, pid int, subjectRef string) (BoardSnapshot, error) {
	reply, res, err := cl.do(ctx, OpSnapshot, session, scope, pid, body{ID: subjectRef})
	if err != nil {
		return BoardSnapshot{}, err
	}
	return BoardSnapshot{
		SubjectID: reply.SubjectID,
		Slug:      res.Slug,
		Seq:       res.Rev,
		Revision:  res.Revision,
		State:     res.State,
		URL:       res.URL,
	}, nil
}

// InteractResult is what OpInteract returns after persisting a human
// interaction into the event log.
type InteractResult struct {
	SubjectID string
	Seq       int64
	Slug      string
	Revision  int
	URL       string
}

// Interact validates and appends one human interaction to subjectRef (or the
// window's active board when empty), sharing the exact persistence and Slack
// mirror path as POST /api/interactions.
func (cl *Client) Interact(ctx context.Context, session, scope string, pid int, subjectRef, nonce string, interactionJSON json.RawMessage) (InteractResult, error) {
	reply, res, err := cl.do(ctx, OpInteract, session, scope, pid, body{
		ID:          subjectRef,
		Nonce:       nonce,
		Interaction: interactionJSON,
	})
	if err != nil {
		return InteractResult{}, err
	}
	return InteractResult{
		SubjectID: reply.SubjectID,
		Seq:       res.Rev,
		Slug:      res.Slug,
		Revision:  res.Revision,
		URL:       res.URL,
	}, nil
}
