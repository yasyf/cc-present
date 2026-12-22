package daemon

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/yasyf/cc-interact/channel"
	ccd "github.com/yasyf/cc-interact/daemon"
	ccevent "github.com/yasyf/cc-interact/event"
	"github.com/yasyf/cc-interact/subject"
	"github.com/yasyf/cc-interact/tailnet"
	"github.com/yasyf/cc-interact/toolserver"
	"github.com/yasyf/daemonkit"
	"github.com/yasyf/daemonkit/paths"
	"github.com/yasyf/synckit/meshtrust"

	"github.com/yasyf/cc-present/internal/assets"
	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/packs"
	"github.com/yasyf/cc-present/internal/state"
)

const (
	appName      = "cc-present"
	statusOpen   = "open"
	statusClosed = "closed"

	displayPackPrefix = "display."
	uiPageType        = "ui.page"

	// channelConsumer is the stream-consumer name the channel server registers
	// under; ChannelState keys presence to it.
	channelConsumer = "channel"
)

// scopeSentinel is the constant ownership scope every envelope's raw scope
// (a cwd) canonicalizes to. A cc-present artifact belongs to a Claude window
// (session id + claude pid), never to the directory a CLI command ran from,
// so resolution is cwd-independent by construction.
const scopeSentinel = "cc-present"

func resolveScope(_ context.Context, _ string) string { return scopeSentinel }

// lifecycle names the subject statuses the resolver writes: a fresh artifact is
// born open; a fresh start closes the window's prior artifact.
var lifecycle = subject.Lifecycle{Initial: statusOpen, Closed: statusClosed}

var slugStrip = regexp.MustCompile(`[^a-z0-9]+`)

// writeMu serializes the load-derive-append critical section of the round-aware
// mutating ops (push, upsert-block, round), so a concurrent pair cannot both read
// the same revision count or round guard and then race their appends past it.
var writeMu sync.Mutex

// BuildServer composes the cc-present daemon: presence via channel.Connectivity,
// no edit gate, window-owned scope, and optional mesh trust tp (nil =
// token/loopback auth only; with trust on and a loopback bind the daemon also
// listens on its own tailnet addresses). spec is the shared daemon identity the
// launcher half declares; Serve derives the socket and every lane's trust from it.
func BuildServer(ctx context.Context, p paths.Paths, spec daemonkit.Daemon, runtimeBuild, bind string, port int, token string, loader *packs.Loader, tp *meshtrust.Provider) (*ccd.Server, error) {
	c := channel.Connectivity{}
	ast := assets.New(filepath.Join(p.StateDir(), "assets"))
	v1 := newV1Relay(p, c.Type())
	cfg := ccd.Config{
		AppName:        appName,
		Paths:          p,
		Daemon:         spec,
		RuntimeBuild:   runtimeBuild,
		ActiveStatuses: []string{statusOpen},
		// c.Type() (not c.EventType) so the SSE plane filters the same presence type
		// the hooks emit — correct even for the Connectivity zero value.
		PresenceEventType: c.Type(),
		OnPresenceChange:  c.OnPresenceChange,
		WithholdFrame:     isSlackMirrorFrame,
		ToolServer: &ccd.ToolServerConfig{
			Name:         appName,
			Description:  "Interactive multi-round approval boards where every human click streams back to the agent.",
			Instructions: MCPServerNotesText,
			Tools: func(s *ccd.Server) []toolserver.Tool {
				return NewToolRuntime(ToolRuntimeConfig{
					OpenClient: func(_ context.Context) (*Client, error) {
						return NewServerClient(s), nil
					},
					Assets: ast,
				}).Tools()
			},
		},
		BootReconcile: func(ctx context.Context, s *ccd.Server) error {
			if err := ast.Prepare(); err != nil {
				return err
			}
			mirrors.Store(s.DB(), &slackMirror{append: s.Append, withdraw: ccSlackCardWithdraw, timeout: slackCallTimeout})
			s.Background(func(ctx context.Context) {
				if err := warmBoards(ctx, s.DB()); err != nil {
					slog.Warn("warm board cache", "err", err)
				}
			})
			v1.boot(ctx)
			return c.BootReconcile(ctx, s)
		},
		// bind/token expose the plane to the LAN; bonjourHook advertises it over
		// mDNS only when the bind is non-loopback (nil otherwise).
		BindAddr:    bind,
		FixedPort:   port,
		HTTPToken:   token,
		OnHTTPStart: bonjourHook(bind),
		// There is no edit gate or domain schema: document and interaction state
		// are a pure reduction of the event log. ScopeResolve canonicalizes every
		// raw cwd to the window sentinel.
		ScopeResolve: resolveScope,
	}
	s, tn, err := tailnet.NewServer(ctx, cfg, tp)
	if err != nil {
		return nil, err
	}
	v1.bind(s)
	display := displayFunc(func(ctx context.Context, slug string, port int) []string {
		return tn.URLs(ctx, port, "/p/"+slug)
	})
	s.Register(OpStart, func(hc ccd.HandlerCtx) ccd.Reply {
		r := handleStart(hc, loader.Settled(hc.Ctx), display, s.ChannelState)
		if r.OK {
			v1.ensure(hc.Ctx, r.SubjectID, hc.Window.Session)
		}
		return r
	})
	s.Register(OpShow, func(hc ccd.HandlerCtx) ccd.Reply {
		r := handleShow(hc, loader.Settled(hc.Ctx), display, s.ChannelState)
		if r.OK {
			v1.ensure(hc.Ctx, r.SubjectID, hc.Window.Session)
		}
		return r
	})
	s.Register(OpPush, func(hc ccd.HandlerCtx) ccd.Reply { return handlePush(hc, loader.Settled(hc.Ctx), display) })
	s.Register(OpUpsertBlock, func(hc ccd.HandlerCtx) ccd.Reply { return handleUpsertBlock(hc, loader.Settled(hc.Ctx)) })
	s.Register(OpRemoveBlock, handleRemoveBlock)
	s.Register(OpMoveBlock, handleMoveBlock)
	s.Register(OpReply, handleReply)
	s.Register(OpRound, handleRound)
	s.Register(OpRevising, handleRevising)
	s.Register(OpClose, func(hc ccd.HandlerCtx) ccd.Reply {
		r := handleClose(hc, ast)
		if r.OK {
			v1.ensure(hc.Ctx, r.SubjectID, "")
		}
		return r
	})
	s.Register(OpOutcomes, func(hc ccd.HandlerCtx) ccd.Reply { return handleOutcomes(hc, filepath.Join(p.StateDir(), "outcomes")) })
	s.Register(OpSlackCard, func(hc ccd.HandlerCtx) ccd.Reply { return handleSlackCard(hc, loader.Settled(hc.Ctx), display) })
	s.Register(OpSlackCardCheck, func(hc ccd.HandlerCtx) ccd.Reply { return handleSlackCardCheck(hc, loader.Settled(hc.Ctx)) })
	s.Register(OpSlackAnswer, handleSlackAnswer)
	s.Register(OpSlackDecided, func(hc ccd.HandlerCtx) ccd.Reply {
		r := handleSlackDecided(hc)
		if r.OK {
			v1.ensureWindow(hc)
		}
		return r
	})
	s.Register(OpSlackUndone, handleSlackUndone)
	s.Register(OpImportVerdicts, handleImportVerdicts)
	s.Register(OpMoveVerdicts, handleMoveVerdicts)
	s.Register(OpCarryVerdict, handleCarryVerdict)
	s.Register(OpBlockShow, handleBlockShow)
	rs := mountREST(s, ast, loader, runtimeBuild, tp)
	rs.onEvent = func(ctx context.Context, subID string) { v1.ensure(ctx, subID, "") }
	s.Register(OpSnapshot, func(hc ccd.HandlerCtx) ccd.Reply { return rs.handleControlSnapshot(hc.Ctx, hc) })
	s.Register(OpInteract, func(hc ccd.HandlerCtx) ccd.Reply { return rs.handleControlInteract(hc.Ctx, hc) })
	return s, nil
}

// displayFunc renders an artifact's tailnet display URLs from its slug and the
// primary HTTP port, or nil when the daemon has no mesh trust. BuildServer
// injects it into the start and push handlers.
type displayFunc func(ctx context.Context, slug string, port int) []string

// Serve builds the daemon and runs it until ctx is cancelled. bind is the HTTP
// plane's bind address (empty = loopback), port its pinned port (0 = unpinned),
// and token the optional LAN bearer token; the caller reads all three from the
// host config and supplies the pack loader and the optional mesh trust.
func Serve(ctx context.Context, p paths.Paths, spec daemonkit.Daemon, runtimeBuild, bind string, port int, token string, loader *packs.Loader, tp *meshtrust.Provider) error {
	s, err := BuildServer(ctx, p, spec, runtimeBuild, bind, port, token, loader, tp)
	if err != nil {
		return err
	}
	return s.Serve(ctx)
}

// handleStart creates or resumes the window's artifact subject, optionally
// appending an initial doc.replaced, and reports the URL and channel state. A
// prior close is terminal, so a resume that would land on a closed subject is
// forced fresh instead. A new start refuses while the session's own artifact is
// open; only a replace closes it.
func handleStart(hc ccd.HandlerCtx, pt doc.PackTypes, display displayFunc, channel func(ccd.HandlerCtx, string, string) ccd.ChannelState) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	var d *doc.Doc
	if len(b.Doc) > 0 {
		d = &doc.Doc{}
		if err := json.Unmarshal(b.Doc, d); err != nil {
			return errReply("decode doc: " + err.Error())
		}
		if err := d.Validate(pt); err != nil {
			return errReply(err.Error())
		}
	}
	titleBase := b.Title
	if d != nil {
		titleBase = d.Title
	}
	if b.New {
		if cur, ok, err := hc.Subjects.Store.FindBySessionScope(hc.Ctx, hc.Window.Session, hc.Scope); err != nil {
			return errReply(err.Error())
		} else if ok && cur.Status != statusClosed {
			return errReply(fmt.Sprintf("session %s already has open artifact %s (%s, subject %s); pass --replace to close it and start fresh",
				hc.Window.Session, cur.Slug, artifactURL(hc.HTTPPort, cur.Slug), cur.ID))
		}
	}
	fresh := b.New || b.Replace
	if !fresh {
		cur, ok, err := hc.Subjects.Find(hc.Ctx, hc.Window, hc.Scope)
		switch {
		case err != nil:
			return errReply(err.Error())
		case ok && cur.Status == statusClosed:
			fresh = true
		case ok:
			if err := resumeGuard(hc, cur, b.Named, d); err != nil {
				return errReply(err.Error())
			}
		}
	}
	slug := slugify(titleBase) + "--" + randomHex(4)
	writeMu.Lock()
	if b.Replace {
		if err := admitReplace(hc, b.Writer); err != nil {
			writeMu.Unlock()
			return errReply(err.Error())
		}
	}
	sub, _, err := hc.Subjects.Start(hc.Ctx, hc.Window, hc.Scope, slug, lifecycle, fresh)
	writeMu.Unlock()
	if err != nil {
		return errReply(err.Error())
	}
	seedWriter := b.Writer
	if fresh {
		seedWriter.Rev = 0
	}
	var warnings []string
	var seq int64
	if d != nil {
		if warnings, seq, err = appendSeedDoc(hc, sub.ID, b.Doc, d, seedWriter, b.Reopen, b.Reask, b.Reason); err != nil {
			return errReply(err.Error())
		}
	}
	res := result{URL: artifactURL(hc.HTTPPort, sub.Slug), TailnetURLs: display(hc.Ctx, sub.Slug, hc.HTTPPort), Slug: sub.Slug, ChannelState: string(channel(hc, sub.ID, channelConsumer)), Warnings: warnings, Rev: seq}
	raw, _ := json.Marshal(res)
	return ccd.Reply{OK: true, SubjectID: sub.ID, HTTPPort: hc.HTTPPort, Body: raw}
}

func handleShow(hc ccd.HandlerCtx, pt doc.PackTypes, display displayFunc, channel func(ccd.HandlerCtx, string, string) ccd.ChannelState) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	blk, err := doc.DecodeBlock(b.Block)
	if err != nil {
		return errReply(err.Error())
	}
	pb, ok := blk.(*doc.PackBlock)
	if !ok || pb.Type != uiPageType {
		return errReply(fmt.Sprintf("show expects a %s block, got %q", uiPageType, blk.BlockType()))
	}
	if err := validateBlock(pb, pt); err != nil {
		return errReply(err.Error())
	}
	standalone := standalonePageDoc(pb, b.Title)
	if err := standalone.Validate(pt); err != nil {
		return errReply(err.Error())
	}
	if b.New {
		if cur, ok, err := hc.Subjects.Store.FindBySessionScope(hc.Ctx, hc.Window.Session, hc.Scope); err != nil {
			return errReply(err.Error())
		} else if ok && cur.Status != statusClosed {
			return errReply(fmt.Sprintf("session %s already has open artifact %s (%s, subject %s); pass --replace to close it and start fresh",
				hc.Window.Session, cur.Slug, artifactURL(hc.HTTPPort, cur.Slug), cur.ID))
		}
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	fresh := b.New || b.Replace
	if !fresh {
		cur, ok, err := hc.Subjects.Find(hc.Ctx, hc.Window, hc.Scope)
		switch {
		case err != nil:
			return errReply(err.Error())
		case ok && cur.Status == statusClosed:
			fresh = true
		case ok:
			if b.Named && cur.SessionID != hc.Window.Session {
				return errReply(fmt.Sprintf("session %s has no artifact, and this window's artifact %s (subject %s) belongs to session %s; start will not rebind it, pass --new to start a fresh artifact for session %s",
					hc.Window.Session, cur.Slug, cur.ID, cur.SessionID, hc.Window.Session))
			}
			return showOnOpen(hc, cur, pb, b.Block, standalone, b.Writer, display, channel)
		}
	}
	if b.Replace {
		if err := admitReplace(hc, b.Writer); err != nil {
			return errReply(err.Error())
		}
	}
	slug := slugify(standalone.Title) + "--" + randomHex(4)
	sub, _, err := hc.Subjects.Start(hc.Ctx, hc.Window, hc.Scope, slug, lifecycle, fresh)
	if err != nil {
		return errReply(err.Error())
	}
	raw, err := json.Marshal(standalone)
	if err != nil {
		return errReply(err.Error())
	}
	rev, err := nextRevision(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	w := b.Writer
	w.Rev = 0
	seq, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: docReplacedPayload(raw, rev, nil, nil, w),
	})
	if err != nil {
		return errReply(err.Error())
	}
	board, err := caughtUp(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	board.mu.Unlock()
	return showReply(hc, sub, seq, display, channel)
}

func showOnOpen(hc ccd.HandlerCtx, cur subject.Subject, pb *doc.PackBlock, blockRaw json.RawMessage, standalone *doc.Doc, w Writer, display displayFunc, channel func(ccd.HandlerCtx, string, string) ccd.ChannelState) ccd.Reply {
	board, err := caughtUp(hc.Ctx, hc.DB, cur.ID)
	if err != nil {
		return errReply(err.Error())
	}
	defer board.mu.Unlock()
	st := &board.st
	if st.Doc != nil && len(st.Doc.Blocks) > 0 && !shownPage(st.Doc) {
		if shown, onBoard := doc.Locate(st.Doc, pb.BlockID()); onBoard && shown.Visual() {
			return errReply(pointingError(pb.BlockID(), shown).Error())
		}
		if err := upsertedDoc(st.Doc, pb, "").ValidateLayout(); err != nil {
			return errReply(err.Error())
		}
		if err := w.admit(st, board.seq, st.UpsertTop(pb, "")); err != nil {
			return errReply(err.Error())
		}
		seq, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
			SubjectID: cur.ID, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: blockUpsertedPayload(blockRaw, "", w),
		})
		if err != nil {
			return errReply(err.Error())
		}
		if err := board.catchUp(hc.Ctx, hc.DB, cur.ID); err != nil {
			return errReply(err.Error())
		}
		return showReply(hc, cur, seq, display, channel)
	}
	if err := w.admit(st, board.seq); err != nil {
		return errReply(err.Error())
	}
	raw, err := json.Marshal(standalone)
	if err != nil {
		return errReply(err.Error())
	}
	rev, err := nextRevision(hc.Ctx, hc.DB, cur.ID)
	if err != nil {
		return errReply(err.Error())
	}
	seq, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: cur.ID, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: docReplacedPayload(raw, rev, nil, nil, w),
	})
	if err != nil {
		return errReply(err.Error())
	}
	if err := board.catchUp(hc.Ctx, hc.DB, cur.ID); err != nil {
		return errReply(err.Error())
	}
	return showReply(hc, cur, seq, display, channel)
}

func showReply(hc ccd.HandlerCtx, sub subject.Subject, seq int64, display displayFunc, channel func(ccd.HandlerCtx, string, string) ccd.ChannelState) ccd.Reply {
	res := result{
		URL:          artifactURL(hc.HTTPPort, sub.Slug),
		TailnetURLs:  display(hc.Ctx, sub.Slug, hc.HTTPPort),
		Slug:         sub.Slug,
		ChannelState: string(channel(hc, sub.ID, channelConsumer)),
		Rev:          seq,
	}
	raw, _ := json.Marshal(res)
	return ccd.Reply{OK: true, SubjectID: sub.ID, HTTPPort: hc.HTTPPort, Body: raw}
}

func standalonePageDoc(pb *doc.PackBlock, title string) *doc.Doc {
	docTitle := title
	if docTitle == "" {
		_ = json.Unmarshal(pb.Fields["title"], &docTitle)
	}
	blk := clonePackBlock(pb)
	if _, has := blk.Fields["headless"]; !has {
		blk.Fields["headless"] = json.RawMessage("true")
	}
	presentation := "board"
	return &doc.Doc{
		Version:      1,
		Title:        docTitle,
		Presentation: &presentation,
		Blocks:       []doc.Block{blk},
	}
}

func clonePackBlock(pb *doc.PackBlock) *doc.PackBlock {
	fields := make(map[string]json.RawMessage, len(pb.Fields)+1)
	maps.Copy(fields, pb.Fields)
	cp := *pb
	cp.Fields = fields
	return &cp
}

func resumeGuard(hc ccd.HandlerCtx, cur subject.Subject, named bool, seed *doc.Doc) error {
	if named && cur.SessionID != hc.Window.Session {
		return fmt.Errorf("session %s has no artifact, and this window's artifact %s (subject %s) belongs to session %s; start will not rebind it, pass --new to start a fresh artifact for session %s",
			hc.Window.Session, cur.Slug, cur.ID, cur.SessionID, hc.Window.Session)
	}
	if !displayPage(seed) {
		return nil
	}
	board, err := caughtUp(hc.Ctx, hc.DB, cur.ID)
	if err != nil {
		return err
	}
	defer board.mu.Unlock()
	st := &board.st
	if st.Doc == nil || len(st.Doc.Blocks) == 0 || shownPage(st.Doc) {
		return nil
	}
	return fmt.Errorf("refusing to replace artifact %s %q (subject %s, %d blocks) with a display page; pass --replace to close it and show this file in a fresh artifact",
		cur.Slug, st.Doc.Title, cur.ID, len(st.Doc.Blocks))
}

func displayPage(d *doc.Doc) bool {
	return d != nil && len(d.Blocks) == 1 && strings.HasPrefix(d.Blocks[0].BlockType(), displayPackPrefix)
}

func shownPage(d *doc.Doc) bool {
	if d == nil || len(d.Blocks) != 1 {
		return false
	}
	t := d.Blocks[0].BlockType()
	return strings.HasPrefix(t, displayPackPrefix) || (t == uiPageType && d.Submit == nil)
}

// handlePush validates the document, then replaces it with an incremented
// revision. A closed artifact rejects the push. When the push adds a new
// top-level block to a round the human has engaged, an unspecified round intent
// is rejected; --round new closes the dirty round into history and opens the
// next before the replacement lands.
func appendSeedDoc(hc ccd.HandlerCtx, subID string, raw json.RawMessage, d *doc.Doc, w Writer, reopen []string, reask Reask, reason string) ([]string, int64, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	board, err := caughtUp(hc.Ctx, hc.DB, subID)
	if err != nil {
		return nil, 0, err
	}
	defer board.mu.Unlock()
	st := &board.st
	if stripWithdrawnSlack(d.Blocks, board.withdrawn) {
		if raw, err = json.Marshal(d); err != nil {
			return nil, 0, err
		}
	}
	if err := claimThreads(hc.Ctx, hc.DB, subID, st.Doc, d.Blocks); err != nil {
		return nil, 0, err
	}
	gate, err := newAdmitGate(hc.Ctx, hc.DB, subID, st, board.retired, reopen, reask)
	if err != nil {
		return nil, 0, err
	}
	gate.touching, gate.withdrawn = board.touching, board.withdrawn
	if displayPage(d) && shownPage(st.Doc) {
		gate.touches, gate.touching = nil, nil
	}
	raw, warnings, err := gate.admitDoc(d, raw)
	if err != nil {
		return nil, 0, err
	}
	retained := retainedTopIDs(st, d, board.withdrawn)
	if err := w.admitDoc(st, board.seq, d, retained); err != nil {
		return nil, 0, err
	}
	rev, err := nextRevision(hc.Ctx, hc.DB, subID)
	if err != nil {
		return nil, 0, err
	}
	seq, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: subID, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: docReplacedPayload(raw, rev, retained, droppedCards(st, d, board.withdrawn, reason), w),
	})
	if err != nil {
		return nil, 0, err
	}
	return warnings, seq, board.catchUp(hc.Ctx, hc.DB, subID)
}

func handlePush(hc ccd.HandlerCtx, pt doc.PackTypes, display displayFunc) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	intent, err := parseRoundIntent(b.Round)
	if err != nil {
		return errReply(err.Error())
	}
	d := &doc.Doc{}
	if err := json.Unmarshal(b.Doc, d); err != nil {
		return errReply("decode doc: " + err.Error())
	}
	if err := d.Validate(pt); err != nil {
		return errReply(err.Error())
	}
	sub, err := resolveOpen(hc)
	if err != nil {
		return errReply(err.Error())
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	board, err := caughtUp(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	defer board.mu.Unlock()
	st := &board.st
	if keepLiveSlack(st.Doc, d.Blocks, board.withdrawn) {
		if b.Doc, err = json.Marshal(d); err != nil {
			return errReply(err.Error())
		}
	}
	if err := claimThreads(hc.Ctx, hc.DB, sub.ID, st.Doc, d.Blocks); err != nil {
		return errReply(err.Error())
	}
	gate, err := newAdmitGate(hc.Ctx, hc.DB, sub.ID, st, board.retired, b.Reopen, b.Reask)
	if err != nil {
		return errReply(err.Error())
	}
	gate.touching, gate.withdrawn = board.touching, board.withdrawn
	raw, warnings, err := gate.admitDoc(d, b.Doc)
	if err != nil {
		return errReply(err.Error())
	}
	if err := roundGuard(st, intent, "push", newTopIDs(st, d)); err != nil {
		return errReply(err.Error())
	}
	retained := retainedTopIDs(st, d, board.withdrawn)
	if err := b.admitDoc(st, board.seq, d, retained); err != nil {
		return errReply(err.Error())
	}
	round := 0
	if intent == roundNew && roundDirty(st) {
		if _, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
			SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventRoundStarted,
			Payload: roundStartedPayload(b.Title),
		}); err != nil {
			return errReply(err.Error())
		}
		round = st.Rounds.Current + 1
	}
	rev, err := nextRevision(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	seq, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: docReplacedPayload(raw, rev, retained, droppedCards(st, d, board.withdrawn, b.Reason), b.Writer),
	})
	if err != nil {
		return errReply(err.Error())
	}
	if err := board.catchUp(hc.Ctx, hc.DB, sub.ID); err != nil {
		return errReply(err.Error())
	}
	return okReply(result{Revision: rev, Rev: seq, URL: artifactURL(hc.HTTPPort, sub.Slug), TailnetURLs: display(hc.Ctx, sub.Slug, hc.HTTPPort), Round: round, Warnings: warnings})
}

// handleUpsertBlock inserts or replaces a single block. An unknown type, a block
// failing per-type validation, or a closed artifact is rejected, and the whole
// document is validated so an invalid child, duplicate id, or oversized document
// fails before append. Adding a new top-level block to an engaged round demands
// an explicit round intent; --round new opens the next round first.
func handleUpsertBlock(hc ccd.HandlerCtx, pt doc.PackTypes) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	intent, err := parseRoundIntent(b.Round)
	if err != nil {
		return errReply(err.Error())
	}
	blk, err := doc.DecodeBlock(b.Block)
	if err != nil {
		return errReply(err.Error())
	}
	if err := validateBlock(blk, pt); err != nil {
		return errReply(err.Error())
	}
	sub, err := resolveOpen(hc)
	if err != nil {
		return errReply(err.Error())
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	board, err := caughtUp(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	defer board.mu.Unlock()
	st := &board.st
	shown, onBoard := doc.Locate(st.Doc, blk.BlockID())
	if onBoard && shown.Visual() {
		return errReply(pointingError(blk.BlockID(), shown).Error())
	}
	if keepLiveSlack(st.Doc, []doc.Block{blk}, board.withdrawn) {
		if b.Block, err = json.Marshal(blk); err != nil {
			return errReply(err.Error())
		}
	}
	if err := claimThreads(hc.Ctx, hc.DB, sub.ID, st.Doc, []doc.Block{blk}); err != nil {
		return errReply(err.Error())
	}
	gate, err := newAdmitGate(hc.Ctx, hc.DB, sub.ID, st, board.retired, b.Reopen, b.Reask)
	if err != nil {
		return errReply(err.Error())
	}
	gate.touching, gate.withdrawn = board.touching, board.withdrawn
	if reply, reworded := redrawRemoved(hc, sub.ID, board, gate, b, blk); reworded {
		return reply
	}
	kept, warnings := gate.strip([]doc.Block{blk})
	if len(kept) == 0 {
		return okReply(result{Warnings: warnings})
	}
	blockJSON := b.Block
	if len(warnings) > 0 {
		blk = kept[0]
		if blockJSON, err = json.Marshal(blk); err != nil {
			return errReply(err.Error())
		}
	}
	redraw := onBoard && shown.Kind == doc.TopLevel && b.After == "" && gate.redraws(shown.Block, blk)
	if !redraw {
		if err := gate.check(blk); err != nil {
			return errReply(err.Error())
		}
	}
	if b.After != "" {
		loc, ok := doc.Locate(st.Doc, b.After)
		if !ok {
			return errReply(fmt.Sprintf("--after names %q, not in the current document; omit --after to append at the end", b.After))
		}
		if loc.Visual() {
			return errReply(pointingError(b.After, loc).Error())
		}
	}
	if err := upsertedDoc(st.Doc, blk, b.After).ValidateLayout(); err != nil {
		return errReply(err.Error())
	}
	var newTops []string
	if upsertNewTop(st, blk, b.After) {
		newTops = []string{blk.BlockID()}
	}
	if err := roundGuard(st, intent, "update-block", newTops); err != nil {
		return errReply(err.Error())
	}
	w := b.Writer
	w.keepOwner = !w.TakeOver && b.After == "" && headOnly(st, blk)
	if err := w.admit(st, board.seq, st.UpsertTop(blk, b.After)); err != nil {
		return errReply(err.Error())
	}
	// Validation is done; only appends follow. A clean round skips round.started,
	// so a post-submit --round new stays a no-op.
	round := 0
	if intent == roundNew && roundDirty(st) {
		if _, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
			SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventRoundStarted,
			Payload: roundStartedPayload(b.Title),
		}); err != nil {
			return errReply(err.Error())
		}
		round = st.Rounds.Current + 1
	}
	if redraw {
		seq, err := appendRedraw(hc, sub.ID, st.Doc, blk, w)
		if err != nil {
			return errReply(err.Error())
		}
		return okReply(result{Round: round, Rev: seq, Warnings: warnings, Reworded: blockJSON})
	}
	payload := blockUpsertedPayload(blockJSON, b.After, w)
	if onBoard && shown.Kind == doc.TopLevel {
		if withdraw := resolvedWithdrawal(st, shown.Block, blk, board.withdrawn, b.Reason); withdraw != nil {
			payload = blockResolvedPayload(blockJSON, b.After, *withdraw, w)
		}
	}
	seq, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
		Payload: payload,
	})
	if err != nil {
		return errReply(err.Error())
	}
	if err := board.catchUp(hc.Ctx, hc.DB, sub.ID); err != nil {
		return errReply(err.Error())
	}
	return okReply(result{Round: round, Rev: seq, Warnings: warnings})
}

// upsertedDoc returns the document the upsert of blk (after `after`) produces
// over cur. An untitled bootstrap doc borrows a placeholder title, since the
// upsert never owns the doc title.
func upsertedDoc(cur *doc.Doc, blk doc.Block, after string) *doc.Doc {
	next := *cur
	if next.Title == "" {
		next.Title = "block"
	}
	next.Blocks = doc.UpsertBlocks(cur.Blocks, blk, after)
	return &next
}

// handleRemoveBlock removes a block by id. A closed artifact rejects the
// removal. The hold on a block the human just touched protects a question he is
// still answering from agents, so an answered block and a removal carrying his
// own order pass it.
func handleRemoveBlock(hc ccd.HandlerCtx) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	if b.ID == "" {
		return errReply("remove-block requires an id")
	}
	if b.ReplacedBy != "" && !strings.HasPrefix(b.ReplacedBy, "https://") {
		return errReply(fmt.Sprintf("remove-block --replaced-by %q must be the replacing Slack message's https permalink", b.ReplacedBy))
	}
	sub, err := resolveOpen(hc)
	if err != nil {
		return errReply(err.Error())
	}
	board, err := caughtUp(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	defer board.mu.Unlock()
	st := &board.st
	loc, ok := doc.Locate(st.Doc, b.ID)
	if !ok {
		return errReply(fmt.Sprintf("no block %q in the current document", b.ID))
	}
	if loc.Visual() {
		return errReply(pointingError(b.ID, loc).Error())
	}
	if err := board.touching.refuse(loc.TopID, "remove"); err != nil {
		return errReply(err.Error())
	}
	if _, answered := st.AnsweredBy(loc.Block); b.OwnerOrder == "" && !answered {
		held, err := recentTouches(hc.Ctx, hc.DB, sub.ID)
		if err != nil {
			return errReply(err.Error())
		}
		if err := held.refuse(loc.Block, "remove", true); err != nil {
			return errReply(err.Error())
		}
	}
	if err := b.admit(st, board.seq, loc.TopID); err != nil {
		return errReply(err.Error())
	}
	seq, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
		Payload: blockRemovedPayload(b.ID, withdrawnCopy(st, loc.Block, board.withdrawn), b.Reason, b.ReplacedBy, b.Writer),
	})
	if err != nil {
		return errReply(err.Error())
	}
	if err := board.catchUp(hc.Ctx, hc.DB, sub.ID); err != nil {
		return errReply(err.Error())
	}
	return okReply(result{Rev: seq})
}

// handleMoveBlock moves one top-level block after another, or to the top, by
// replacing the document with the same blocks in the new order. Every block is
// retained, so no card is withdrawn and each Slack card stays where it was sent.
func handleMoveBlock(hc ccd.HandlerCtx) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	if b.ID == "" {
		return errReply("move-block requires an id")
	}
	sub, err := resolveOpen(hc)
	if err != nil {
		return errReply(err.Error())
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	board, err := caughtUp(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	defer board.mu.Unlock()
	d := *board.st.Doc
	if d.Blocks, err = doc.MoveBlock(d.Blocks, b.ID, b.After); err != nil {
		return errReply(err.Error())
	}
	raw, err := json.Marshal(&d)
	if err != nil {
		return errReply(err.Error())
	}
	rev, err := nextRevision(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	retained := make([]string, len(d.Blocks))
	for i, top := range d.Blocks {
		retained[i] = top.BlockID()
	}
	seq, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: docReplacedPayload(raw, rev, retained, nil, b.Writer),
	})
	if err != nil {
		return errReply(err.Error())
	}
	return okReply(result{Revision: rev, Rev: seq})
}

// handleReply appends an agent reply to a block's thread, anchored under the
// feedback entry b.Re names when set, else under the newest note on the block's
// thread that no reply answers yet. A reply naming a block absent from the
// current document or a feedback id no human filed is rejected, as is a reply to
// a closed artifact. There is deliberately no round check: replying to a block
// whose round has already closed is a supported flow. A reply repeating the
// block's previous reply names no Slack card, so its text reaches Slack once.
func handleReply(hc ccd.HandlerCtx) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	if b.BlockID == "" {
		return errReply("reply requires a blockId")
	}
	if b.Md == "" {
		return errReply("reply requires md")
	}
	sub, err := resolveOpen(hc)
	if err != nil {
		return errReply(err.Error())
	}
	board, err := caughtUp(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	defer board.mu.Unlock()
	st := &board.st
	blk, top, err := findBlock(st.Doc, b.BlockID)
	if err != nil {
		return errReply(err.Error())
	}
	if b.Re != "" && !hasFeedback(st.Interactions.Feedback, b.Re) {
		return errReply(fmt.Sprintf("no feedback %q on this artifact; --re takes the id a feedback.created event carries", b.Re))
	}
	re := b.Re
	if re == "" {
		if re, err = newestUnansweredNote(hc.Ctx, hc.DB, sub.ID, threadBlockIDs(blk), st.Interactions.Replies); err != nil {
			return errReply(err.Error())
		}
	}
	id := b.ID
	if id == "" {
		id = randomHex(4)
	}
	if _, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventReplyCreated,
		Payload: mustJSON(struct {
			ID      string `json:"id"`
			BlockID string `json:"blockId"`
			Md      string `json:"md"`
			Re      string `json:"re,omitempty"`
		}{ID: id, BlockID: b.BlockID, Md: b.Md, Re: re}),
	}); err != nil {
		return errReply(err.Error())
	}
	var res result
	prior := st.Interactions.Replies[b.BlockID]
	if card, _, err := syncedCard(st.Doc, top, board.withdrawn); err == nil && (len(prior) == 0 || prior[len(prior)-1].Md != b.Md) {
		res.Waits = card.ID
	}
	return okReply(res)
}

func threadBlockIDs(blk doc.Block) []string {
	ids := []string{blk.BlockID()}
	if card, ok := blk.(*doc.Card); ok {
		for _, child := range card.Children {
			ids = append(ids, child.BlockID())
		}
	}
	return ids
}

func newestUnansweredNote(ctx context.Context, db *sql.DB, subID string, blockIDs []string, replies map[string][]state.Reply) (string, error) {
	events, err := loadEventsOfType(ctx, db, subID, EventFeedbackCreated)
	if err != nil {
		return "", err
	}
	answered := map[string]bool{}
	for _, list := range replies {
		for _, r := range list {
			answered[r.Re] = true
		}
	}
	var newest string
	for _, ev := range events {
		var p struct {
			ID      string `json:"id"`
			BlockID string `json:"blockId"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return "", err
		}
		if slices.Contains(blockIDs, p.BlockID) && !answered[p.ID] {
			newest = p.ID
		}
	}
	return newest, nil
}

func hasFeedback(feedback map[string][]state.Feedback, id string) bool {
	for _, list := range feedback {
		if slices.ContainsFunc(list, func(f state.Feedback) bool { return f.ID == id }) {
			return true
		}
	}
	return false
}

// handleRound appends an agent round.started, then re-reduces to report the
// resulting round. A dirty round force-advances and freezes ALL its blocks into
// history; a block stays live only through an explicit re-upsert. A clean round is
// merely retitled. A closed artifact is rejected. round.started carries no
// revision, so it never bumps the revision counter.
func handleRound(hc ccd.HandlerCtx) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	sub, err := resolveOpen(hc)
	if err != nil {
		return errReply(err.Error())
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	if _, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventRoundStarted,
		Payload: roundStartedPayload(b.Title),
	}); err != nil {
		return errReply(err.Error())
	}
	board, err := caughtUp(hc.Ctx, hc.DB, sub.ID)
	if err != nil {
		return errReply(err.Error())
	}
	defer board.mu.Unlock()
	st := &board.st
	return okReply(result{Round: st.Rounds.Current})
}

// handleRevising records the agent's declared revising working set plus an
// optional shared note. Child ids resolve to their enclosing card. An empty set
// — a bare clear or a doc-level note — skips id validation. It appends an
// agent-origin revising.changed event. A closed artifact rejects it.
func handleRevising(hc ccd.HandlerCtx) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	sub, err := resolveOpen(hc)
	if err != nil {
		return errReply(err.Error())
	}
	ids := b.BlockIDs
	if len(ids) > 0 {
		board, err := caughtUp(hc.Ctx, hc.DB, sub.ID)
		if err != nil {
			return errReply(err.Error())
		}
		defer board.mu.Unlock()
		st := &board.st
		resolved := make([]string, 0, len(ids))
		seen := map[string]bool{}
		for _, id := range ids {
			loc, ok := doc.Locate(st.Doc, id)
			if !ok {
				return errReply(fmt.Sprintf("revising names %q, which is not in the current document", id))
			}
			if loc.Visual() {
				return errReply(pointingError(id, loc).Error())
			}
			if !seen[loc.TopID] {
				resolved = append(resolved, loc.TopID)
				seen[loc.TopID] = true
			}
		}
		ids = resolved
	}
	if ids == nil {
		ids = []string{}
	}
	if _, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventRevisingChanged,
		Payload: revisingChangedPayload(ids, b.Note),
	}); err != nil {
		return errReply(err.Error())
	}
	return okReply(result{})
}

// handleClose terminally closes the window's artifact: it appends present.closed
// under the system origin and flips the subject to closed. A re-close is
// rejected. The close is a system lifecycle event like channel.changed, not an
// agent write, so the agent-side watch and channel (which stream
// exclude_origin=agent) still receive it and terminate on it. Once the subject
// is closed, its assets become collectable, so the close drives a GC sweep of
// the asset store; a sweep failure surfaces in the reply even though the close
// itself has already taken effect.
func closeSubject(hc ccd.HandlerCtx, subID string, payload json.RawMessage) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	if _, err := appendEvent(hc.Ctx, hc.Append, &ccevent.Event{
		SubjectID: subID, Origin: ccevent.OriginSystem, Type: EventPresentClosed, Payload: payload,
	}); err != nil {
		return err
	}
	return hc.Subjects.Store.SetStatus(hc.Ctx, subID, statusClosed)
}

func handleClose(hc ccd.HandlerCtx, ast *assets.Store) ccd.Reply {
	b := decodeBody(hc.Env.Body)
	sub, err := resolve(hc)
	if err != nil {
		return errReply(err.Error())
	}
	if sub.Status == statusClosed {
		return errReply(fmt.Sprintf("artifact %s is already closed", sub.Slug))
	}
	payload := json.RawMessage("{}")
	if b.Summary != "" {
		payload = mustJSON(map[string]string{"summary": b.Summary})
	}
	if err := closeSubject(hc, sub.ID, payload); err != nil {
		return errReply(err.Error())
	}
	if err := gcAssets(hc.Ctx, hc.DB, ast); err != nil {
		return errReply(fmt.Sprintf("artifact %s closed, but asset GC failed: %v", sub.Slug, err))
	}
	r := okReply(result{Slug: sub.Slug})
	r.SubjectID = sub.ID
	return r
}

func outcomeState(st *state.State, view OutcomeView) (json.RawMessage, error) {
	switch view {
	case OutcomeFull:
		return json.Marshal(st)
	case OutcomeLive:
		live := *st
		live.Rounds.History = nil
		return json.Marshal(&live)
	case OutcomeNoDoc:
		return noDocState(st)
	}
	return nil, fmt.Errorf("unknown outcomes view %q", view)
}

func noDocState(st *state.State) (json.RawMessage, error) {
	history := make([]map[string]json.RawMessage, len(st.Rounds.History))
	for i, r := range st.Rounds.History {
		ids := make([]string, len(r.Blocks))
		for j, b := range r.Blocks {
			ids[j] = b.BlockID()
		}
		r.Blocks = nil
		if err := remarshal(r, &history[i]); err != nil {
			return nil, err
		}
		delete(history[i], "blocks")
		history[i]["blockIds"] = mustJSON(ids)
	}
	top := *st
	top.Doc, top.Rounds.History = nil, nil
	var m, rounds map[string]json.RawMessage
	if err := remarshal(&top, &m); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(m["rounds"], &rounds); err != nil {
		return nil, err
	}
	rounds["history"] = mustJSON(history)
	m["rounds"] = mustJSON(rounds)
	delete(m, "doc")
	m["removed"] = mustJSON(st.RemovedAnswers())
	return json.Marshal(m)
}

func remarshal(v any, into *map[string]json.RawMessage) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// NoArtifact is the error every artifact command returns when session resolves
// no artifact. A named session resolves exactly, with no Claude pid on the
// envelope, so it never falls back to the window's latest artifact.
func NoArtifact(session string) error {
	return fmt.Errorf("no cc-present artifact for session %q; run `cc-present start` first", session)
}

func resolve(hc ccd.HandlerCtx) (subject.Subject, error) {
	sub, ok, err := hc.Subjects.Find(hc.Ctx, hc.Window, hc.Scope)
	if err != nil {
		return subject.Subject{}, err
	}
	if !ok {
		return subject.Subject{}, NoArtifact(hc.Window.Session)
	}
	return sub, nil
}

// resolveOpen finds the window's artifact and rejects a closed one, so a
// mutating op never appends past present.closed.
func resolveOpen(hc ccd.HandlerCtx) (subject.Subject, error) {
	sub, err := resolve(hc)
	if err != nil {
		return subject.Subject{}, err
	}
	if sub.Status == statusClosed {
		return subject.Subject{}, fmt.Errorf("artifact %s is closed", sub.Slug)
	}
	return sub, nil
}

// validateBlock validates a single block by folding it into a minimal document,
// reusing the per-type field, choice-option, card-nesting, and pack-schema rules.
func validateBlock(b doc.Block, pt doc.PackTypes) error {
	d := &doc.Doc{Version: 1, Title: "block", Blocks: []doc.Block{b}}
	return d.Validate(pt)
}

func artifactURL(port int, slug string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/p/%s", port, slug)
}

func docReplacedPayload(rawDoc json.RawMessage, revision int, retained []string, dropped []droppedCard, w Writer) json.RawMessage {
	return mustJSON(struct {
		Doc      json.RawMessage `json:"doc"`
		Revision int             `json:"revision"`
		Retained []string        `json:"retained,omitempty"`
		Dropped  []droppedCard   `json:"dropped,omitempty"`
		writtenBy
	}{rawDoc, revision, retained, dropped, by(w)})
}

func docRedrawnPayload(rawDoc json.RawMessage, revision int, retained []string, redrawn string, w Writer) json.RawMessage {
	return mustJSON(struct {
		Doc      json.RawMessage `json:"doc"`
		Revision int             `json:"revision"`
		Retained []string        `json:"retained"`
		Redrawn  string          `json:"redrawn"`
		writtenBy
	}{rawDoc, revision, retained, redrawn, by(w)})
}

func blockUpsertedPayload(rawBlock json.RawMessage, after string, w Writer) json.RawMessage {
	return mustJSON(struct {
		Block json.RawMessage `json:"block"`
		After string          `json:"after,omitempty"`
		writtenBy
	}{rawBlock, after, by(w)})
}

func blockResolvedPayload(rawBlock json.RawMessage, after string, withdraw droppedCard, w Writer) json.RawMessage {
	return mustJSON(struct {
		Block    json.RawMessage `json:"block"`
		After    string          `json:"after,omitempty"`
		Withdraw droppedCard     `json:"withdraw"`
		writtenBy
	}{rawBlock, after, withdraw, by(w)})
}

func blockRemovedPayload(id, slack, reason, replacedBy string, w Writer) json.RawMessage {
	return mustJSON(struct {
		ID         string `json:"id"`
		Slack      string `json:"slack,omitempty"`
		Reason     string `json:"reason,omitempty"`
		ReplacedBy string `json:"replacedBy,omitempty"`
		writtenBy
	}{id, slack, reason, replacedBy, by(w)})
}

func blockRewordedPayload(id string, rawBlock json.RawMessage, w Writer) json.RawMessage {
	return mustJSON(struct {
		ID    string          `json:"id"`
		Block json.RawMessage `json:"block"`
		writtenBy
	}{id, rawBlock, by(w)})
}

type writtenBy struct {
	Lane      string `json:"lane,omitempty"`
	TakeOver  bool   `json:"takeOver,omitempty"`
	KeepOwner bool   `json:"keepOwner,omitempty"`
}

func by(w Writer) writtenBy {
	return writtenBy{Lane: w.Lane, TakeOver: w.TakeOver, KeepOwner: w.keepOwner}
}

func revisingChangedPayload(blockIDs []string, note string) json.RawMessage {
	return mustJSON(struct {
		BlockIDs []string `json:"blockIds"`
		Note     string   `json:"note,omitempty"`
	}{blockIDs, note})
}

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("marshal payload: %v", err))
	}
	return raw
}

// appendEvent injects the event schema identity and Type into its payload, then
// appends it through the daemon's Append chokepoint. Every
// wire frame is thus self-describing: the browser SPA, the agent-side watch, and
// the channel all read the event discriminant out of the payload JSON, matching
// the framework's Connectivity convention (channel.changed carries its own type
// too). It is the single append path for every domain event.
func appendEvent(ctx context.Context, appendFn ccd.AppendFunc, ev *ccevent.Event) (int64, error) {
	ev.Payload = injectIdentity(ev.Type, ev.Payload)
	return appendFn(ctx, ev)
}

// injectIdentity returns the exact v1 persisted event payload.
func injectIdentity(eventType string, payload json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(payload, &obj); err != nil {
		panic(fmt.Sprintf("event payload is not a JSON object: %v", err))
	}
	obj["schemaVersion"] = mustJSON(state.SchemaVersion)
	obj["type"] = mustJSON(eventType)
	return mustJSON(obj)
}

// nextRevision is the revision the next doc.replaced takes: one past the count
// of doc.replaced events already in the log.
func nextRevision(ctx context.Context, db *sql.DB, subjectID string) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM events WHERE subject_id=? AND type=?`, subjectID, EventDocReplaced).Scan(&n); err != nil {
		return 0, fmt.Errorf("count doc.replaced: %w", err)
	}
	return n + 1, nil
}

func loadEventsAfter(ctx context.Context, db *sql.DB, subjectID string, after int64) ([]state.Event, error) {
	return queryEvents(ctx, db, `SELECT origin, type, seq, payload FROM events WHERE subject_id=? AND seq>? ORDER BY seq ASC`, subjectID, after)
}

func loadEventsOfType(ctx context.Context, db *sql.DB, subjectID string, types ...string) ([]state.Event, error) {
	args := make([]any, 0, 1+len(types))
	args = append(args, subjectID)
	for _, t := range types {
		args = append(args, t)
	}
	return queryEvents(ctx, db, `SELECT origin, type, seq, payload FROM events WHERE subject_id=? AND type IN (?`+strings.Repeat(",?", len(types)-1)+`) ORDER BY seq ASC`, args...)
}

func queryEvents(ctx context.Context, db *sql.DB, query string, args ...any) ([]state.Event, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []state.Event
	for rows.Next() {
		var (
			e       state.Event
			payload string
		)
		if err := rows.Scan(&e.Origin, &e.Type, &e.Seq, &payload); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		e.Payload = json.RawMessage(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}

// slugify lowercases s and collapses runs of non-alphanumerics to a single
// hyphen, falling back to "present" when nothing survives.
func slugify(s string) string {
	out := strings.Trim(slugStrip.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(out) > 48 {
		out = strings.Trim(out[:48], "-")
	}
	if out == "" {
		return "present"
	}
	return out
}

// randomHex returns n random bytes as 2n lowercase hex chars.
func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("read random: %v", err))
	}
	return hex.EncodeToString(b)
}
