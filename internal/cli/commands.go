package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yasyf/cc-interact/cmd"

	"github.com/yasyf/cc-present/internal/app"
	ccdaemon "github.com/yasyf/cc-present/internal/daemon"
	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/docprep"
	"github.com/yasyf/cc-present/internal/packs"
	"github.com/yasyf/cc-present/internal/slackcards"
	"github.com/yasyf/cc-present/internal/version"
)

func mustCwd(cwd string) string {
	return resolveScope(cwd)
}

func requireSession(d cmd.Deps, c *cobra.Command) *cobra.Command {
	c.PreRunE = func(c *cobra.Command, _ []string) error {
		session, _ := c.Flags().GetString("session")
		if session == "" {
			return nil
		}
		ctx := c.Context()
		if err := d.EnsureCurrent(ctx); err != nil {
			return err
		}
		cl, err := client(ctx, d)
		if err != nil {
			return err
		}
		defer func() { _ = cl.CloseSession() }()
		cwd, _ := c.Flags().GetString("cwd")
		subjectID, _, err := cl.Resolve(ctx, session, mustCwd(cwd), 0)
		if err != nil {
			return err
		}
		if subjectID == "" {
			return ccdaemon.NoArtifact(session)
		}
		return nil
	}
	return c
}

// readInput reads a document/block argument from a file, or from in for "-".
func readInput(arg string, in io.Reader) ([]byte, error) {
	if arg == "-" {
		return io.ReadAll(in)
	}
	//nolint:gosec // G304: reading the document/block file the user named is the command's purpose.
	return os.ReadFile(arg)
}

func client(ctx context.Context, d cmd.Deps) (*ccdaemon.Client, error) {
	raw, err := d.NewClient(ctx)
	if err != nil {
		return nil, err
	}
	return ccdaemon.NewClient(raw), nil
}

func dryRunReport(ctx context.Context, dd *doc.Doc, pt doc.PackTypes, root string) (string, bool) {
	if err := docprep.FillCode(ctx, dd.Blocks, root); err != nil {
		return err.Error(), false
	}
	unresolved, err := docprep.LinkRefs(ctx, root, dd.Sources, dd.Blocks, docprep.LocalSnippetStore)
	if err != nil {
		return err.Error(), false
	}
	if err := docprep.InlineImages(dd.Blocks, docprep.LocalUploader); err != nil {
		return err.Error(), false
	}
	if err := dd.Validate(pt); err != nil {
		return err.Error(), false
	}
	lines := []string{"ok"}
	if hint := docprep.UnresolvedRefsHint(unresolved); hint != "" {
		lines = append(lines, hint)
	}
	for _, b := range dd.Blocks {
		if nudge := slackcards.Nudge(b); nudge != "" {
			lines = append(lines, "warning: "+nudge)
		}
	}
	return strings.Join(lines, "\n"), true
}

func liveSources(ctx context.Context, cl *ccdaemon.Client, sess, scope string, pid int) (map[string]string, error) {
	raw, _, err := cl.Outcomes(ctx, sess, scope, pid, ccdaemon.OutcomeLive)
	if err != nil {
		return nil, err
	}
	var st struct {
		Doc struct {
			Sources map[string]string `json:"sources"`
		} `json:"doc"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("decode live doc: %w", err)
	}
	return st.Doc.Sources, nil
}

func blockDoc(b doc.Block) *doc.Doc {
	return &doc.Doc{Version: 1, Title: "dry-run", Blocks: []doc.Block{b}}
}

func startMode(fresh, replace bool) ccdaemon.StartMode {
	switch {
	case replace:
		return ccdaemon.StartReplace
	case fresh:
		return ccdaemon.StartNew
	default:
		return ccdaemon.StartResume
	}
}

// newStartCmd creates or resumes this window's artifact and prints its ref, URL,
// and channel state, one per line.
func newStartCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, title, docPath, root, reason string
	var fresh, replace bool
	var reopen []string
	var reask ccdaemon.Reask
	var w ccdaemon.Writer
	c := &cobra.Command{
		Use:   "start",
		Short: "Create or resume this window's cc-present artifact and print its URL",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			ctx := c.Context()
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			scope := mustCwd(cwd)
			pid := d.ClaudePID()
			sess := sessionOr(ctx, session, scope, pid)
			var docJSON json.RawMessage
			var blocks []doc.Block
			before := &sendBoard{}
			if docPath != "" {
				raw, err := readInput(docPath, c.InOrStdin())
				if err != nil {
					return err
				}
				dd := &doc.Doc{}
				if err := json.Unmarshal(raw, dd); err != nil {
					return fmt.Errorf("decode doc: %w", err)
				}
				if err := docprep.FillCode(ctx, dd.Blocks, root); err != nil {
					return err
				}
				subjectID, port, err := cl.Resolve(ctx, sess, scope, pid)
				if err != nil {
					return err
				}
				unresolved, err := docprep.LinkRefs(ctx, root, dd.Sources, dd.Blocks, docprep.HTTPSnippetStore(port))
				if err != nil {
					return err
				}
				if hint := docprep.UnresolvedRefsHint(unresolved); hint != "" {
					_, _ = fmt.Fprintln(c.ErrOrStderr(), hint)
				}
				if err := docprep.InlineImages(dd.Blocks, docprep.HTTPUploader(port)); err != nil {
					return err
				}
				if docJSON, err = json.Marshal(dd); err != nil {
					return err
				}
				blocks = dd.Blocks
				if subjectID != "" && !replace && !fresh {
					if before, err = readBoard(ctx, cl, board{sess, scope, pid, w}); err != nil {
						return err
					}
				}
			}
			withdrawReason := splitReason(&reask, reason)
			res, err := cl.Start(ctx, sess, scope, pid, w, startMode(fresh, replace), namedOther(ctx, session, scope, pid), reopen, reask, withdrawReason, title, docJSON)
			if err != nil {
				return err
			}
			printStart(c, res.SubjectID, res.URL, res.TailnetURLs, res.ChannelState)
			printWarnings(c, res.Warnings)
			if len(blocks) == 0 {
				return nil
			}
			_, _ = fmt.Fprintf(c.OutOrStdout(), "rev: %d\n", res.Rev)
			if err := syncSlack(ctx, cl, board{sess, scope, pid, w}, c.OutOrStdout(), c.ErrOrStderr(), before, blocks, nil); err != nil {
				return fmt.Errorf("started the board, but Slack did not take all of it: %w", err)
			}
			return nil
		},
	}
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	c.Flags().StringVar(&title, "title", "", "artifact title used for the URL slug when no --doc is given")
	c.Flags().BoolVar(&fresh, "new", false, "start a fresh artifact; refuses while this session has an open one")
	c.Flags().BoolVar(&replace, "replace", false, "close this session's open artifact and start a fresh one")
	c.Flags().StringVar(&docPath, "doc", "", "seed the artifact with a document from a file (- for stdin)")
	c.Flags().StringSliceVar(&reopen, "reopen", nil, reopenUsage)
	writeReasonFlags(c, &reask, &reason)
	writerFlags(c, &w)
	c.Flags().StringVar(&root, "root", "", "checkout that code block src paths and markdown code cites resolve under (defaults to the git toplevel of the current directory)")
	return c
}

const reopenUsage = "block id to ask again although the human already answered it (repeatable)"

// writerFlags names the lane making a board write, the board rev the read it
// was built from printed, and whether it takes over another lane's cards.
func writerFlags(c *cobra.Command, w *ccdaemon.Writer) {
	c.Flags().StringVar(&w.Lane, "lane", defaultLane(), "lane making this write (defaults to $CC_PRESENT_LANE, then $CLAUDE_LONG_RUNNING_LANE); the first lane to write a card owns it, and another lane's write to it is refused")
	c.Flags().Int64Var(&w.Rev, "rev", 0, "board rev printed by the read this write was built from (outcomes, block show, or an earlier write); refused when a block it changes was written after that rev")
	c.Flags().BoolVar(&w.TakeOver, "take-over", false, "as the successor of the lane that owns the cards this write changes, take them over; needs --lane")
}

func defaultLane() string {
	if lane := os.Getenv("CC_PRESENT_LANE"); lane != "" {
		return lane
	}
	return os.Getenv("CLAUDE_LONG_RUNNING_LANE")
}

func reaskFlags(c *cobra.Command, reask *ccdaemon.Reask) {
	c.Flags().StringSliceVar(&reask.PRs, "owner-reask", nil, "pull request number to put back in front of the owner although they approved it at an earlier head, only when the owner asked to see it again (repeatable; needs --reason)")
	c.Flags().StringVar(&reask.Reason, "reason", "", "why the owner asked to see the --owner-reask pull requests again")
}

func writeReasonFlags(c *cobra.Command, reask *ccdaemon.Reask, reason *string) {
	c.Flags().StringSliceVar(&reask.PRs, "owner-reask", nil, "pull request number to put back in front of the owner although they approved it at an earlier head, only when the owner asked to see it again (repeatable; needs --reason)")
	c.Flags().StringVar(reason, "reason", "", `why a Slack-bound card stops asking (shown as "Withdrawn: <reason>"), or why the owner asked to see --owner-reask pull requests again`)
}

func splitReason(reask *ccdaemon.Reask, reason string) string {
	if len(reask.PRs) > 0 {
		reask.Reason = reason
		return ""
	}
	return reason
}

func printWarnings(c *cobra.Command, warnings []string) {
	for _, w := range warnings {
		_, _ = fmt.Fprintf(c.ErrOrStderr(), "warning: %s\n", w)
	}
}

func printStart(c *cobra.Command, subjectID, url string, tailnet []string, channel string) {
	out := c.OutOrStdout()
	_, _ = fmt.Fprintf(out, "session: %s\n", subjectID)
	_, _ = fmt.Fprintf(out, "url: %s\n", url)
	for _, u := range tailnet {
		_, _ = fmt.Fprintf(out, "tailnet: %s\n", u)
	}
	_, _ = fmt.Fprintf(out, "channel: %s\n", channel)
}

// newPushCmd replaces the artifact's document. --dry-run validates the document
// locally and exits non-zero with the validation error on stdout. --round
// current|new declares intent when the push adds a top-level block to an engaged
// round, and --round-title titles a round --round new opens.
func newPushCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, round, roundTitle, root, reason string
	var dryRun bool
	var reopen []string
	var reask ccdaemon.Reask
	var w ccdaemon.Writer
	c := &cobra.Command{
		Use:   "push <file|->",
		Short: "Replace the artifact's document",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if err := docprep.ValidateRoundFlags(round, roundTitle); err != nil {
				return err
			}
			raw, err := readInput(args[0], c.InOrStdin())
			if err != nil {
				return err
			}
			dd := &doc.Doc{}
			if err := json.Unmarshal(raw, dd); err != nil {
				return fmt.Errorf("decode doc: %w", docprep.JSONErrorAt(raw, err))
			}
			if dryRun {
				cfg, err := app.ReadConfig()
				if err != nil {
					return err
				}
				msg, ok := dryRunReport(c.Context(), dd, packs.Load(c.Context(), cfg.PackDirs, cfg.DisabledPacks), root)
				if hint := docprep.LongCodeNudge(dd.Blocks); hint != "" {
					_, _ = fmt.Fprintln(c.ErrOrStderr(), hint)
				}
				_, _ = fmt.Fprintln(c.OutOrStdout(), msg)
				if !ok {
					os.Exit(1)
				}
				return nil
			}
			ctx := c.Context()
			if err := docprep.FillCode(ctx, dd.Blocks, root); err != nil {
				return err
			}
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			scope := mustCwd(cwd)
			subjectID, port, err := cl.Resolve(ctx, sess, scope, pid)
			if err != nil {
				return err
			}
			if subjectID == "" {
				return ccdaemon.NoArtifact(sess)
			}
			unresolved, err := docprep.LinkRefs(ctx, root, dd.Sources, dd.Blocks, docprep.HTTPSnippetStore(port))
			if err != nil {
				return err
			}
			if err := docprep.InlineImages(dd.Blocks, docprep.HTTPUploader(port)); err != nil {
				return err
			}
			docJSON, err := json.Marshal(dd)
			if err != nil {
				return err
			}
			before, err := readBoard(ctx, cl, board{sess, scope, pid, w})
			if err != nil {
				return err
			}
			withdrawReason := splitReason(&reask, reason)
			res, err := cl.Push(ctx, sess, scope, pid, w, docJSON, reopen, reask, withdrawReason, round, roundTitle)
			if err != nil {
				return err
			}
			printWarnings(c, res.Warnings)
			out := c.OutOrStdout()
			_, _ = fmt.Fprintf(out, "revision: %d\n", res.Revision)
			_, _ = fmt.Fprintf(out, "rev: %d\n", res.Rev)
			if res.Round > 0 {
				_, _ = fmt.Fprintf(out, "round: %d\n", res.Round)
			}
			_, _ = fmt.Fprintf(out, "url: %s\n", res.URL)
			for _, u := range res.TailnetURLs {
				_, _ = fmt.Fprintf(out, "tailnet: %s\n", u)
			}
			if hint := docprep.LongCodeNudge(dd.Blocks); hint != "" {
				_, _ = fmt.Fprintln(c.ErrOrStderr(), hint)
			}
			if hint := docprep.UnresolvedRefsHint(unresolved); hint != "" {
				_, _ = fmt.Fprintln(c.ErrOrStderr(), hint)
			}
			if err := syncSlack(ctx, cl, board{sess, scope, pid, w}, out, c.ErrOrStderr(), before, dd.Blocks, nil); err != nil {
				return fmt.Errorf("pushed revision %d, but Slack did not take all of it: %w", res.Revision, err)
			}
			return nil
		},
	}
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "validate the document only; print every violation and exit non-zero")
	c.Flags().StringSliceVar(&reopen, "reopen", nil, reopenUsage)
	writeReasonFlags(c, &reask, &reason)
	c.Flags().StringVar(&root, "root", "", "checkout that code block src paths and markdown code cites resolve under (defaults to the git toplevel of the current directory)")
	c.Flags().StringVar(&round, "round", "", `round intent when a new top-level block lands in an engaged round: "current" (add to it) or "new" (close it and open the next)`)
	c.Flags().StringVar(&roundTitle, "round-title", "", "title for the round opened by --round new")
	writerFlags(c, &w)
	return c
}

// newUpdateBlockCmd inserts or replaces a single block, optionally after another.
// --round current|new declares intent when the upsert adds a top-level block to
// an engaged round, and --round-title titles a round --round new opens; it prints
// round: N only when the upsert opened round N.
func newUpdateBlockCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, after, round, roundTitle, root, reason string
	var dryRun bool
	var reopen []string
	var reask ccdaemon.Reask
	var w ccdaemon.Writer
	c := &cobra.Command{
		Use:   "update-block <file|->",
		Short: "Insert or replace a single block",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if err := docprep.ValidateRoundFlags(round, roundTitle); err != nil {
				return err
			}
			raw, err := readInput(args[0], c.InOrStdin())
			if err != nil {
				return err
			}
			blk, err := doc.DecodeBlock(raw)
			if err != nil {
				return docprep.JSONErrorAt(raw, err)
			}
			if dryRun {
				cfg, err := app.ReadConfig()
				if err != nil {
					return err
				}
				msg, ok := dryRunReport(c.Context(), blockDoc(blk), packs.Load(c.Context(), cfg.PackDirs, cfg.DisabledPacks), root)
				if hint := docprep.LongCodeNudge([]doc.Block{blk}); hint != "" {
					_, _ = fmt.Fprintln(c.ErrOrStderr(), hint)
				}
				_, _ = fmt.Fprintln(c.OutOrStdout(), msg)
				if !ok {
					os.Exit(1)
				}
				return nil
			}
			ctx := c.Context()
			if err := docprep.FillCode(ctx, []doc.Block{blk}, root); err != nil {
				return err
			}
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			scope := mustCwd(cwd)
			subjectID, port, err := cl.Resolve(ctx, sess, scope, pid)
			if err != nil {
				return err
			}
			if subjectID == "" {
				return ccdaemon.NoArtifact(sess)
			}
			sources, err := liveSources(ctx, cl, sess, scope, pid)
			if err != nil {
				return err
			}
			unresolved, err := docprep.LinkRefs(ctx, root, sources, []doc.Block{blk}, docprep.HTTPSnippetStore(port))
			if err != nil {
				return err
			}
			if err := docprep.InlineImages([]doc.Block{blk}, docprep.HTTPUploader(port)); err != nil {
				return err
			}
			blockJSON, err := json.Marshal(blk)
			if err != nil {
				return err
			}
			before, err := readBoard(ctx, cl, board{sess, scope, pid, w})
			if err != nil {
				return err
			}
			withdrawReason := splitReason(&reask, reason)
			res, err := cl.UpsertBlock(ctx, sess, scope, pid, w, blockJSON, reopen, reask, withdrawReason, after, round, roundTitle)
			if err != nil {
				return err
			}
			printWarnings(c, res.Warnings)
			if res.Round > 0 {
				_, _ = fmt.Fprintf(c.OutOrStdout(), "round: %d\n", res.Round)
			}
			if res.Rev > 0 {
				_, _ = fmt.Fprintf(c.OutOrStdout(), "rev: %d\n", res.Rev)
			}
			if hint := docprep.LongCodeNudge([]doc.Block{blk}); hint != "" {
				_, _ = fmt.Fprintln(c.ErrOrStderr(), hint)
			}
			if hint := docprep.UnresolvedRefsHint(unresolved); hint != "" {
				_, _ = fmt.Fprintln(c.ErrOrStderr(), hint)
			}
			if err := syncSlack(ctx, cl, board{sess, scope, pid, w}, c.OutOrStdout(), c.ErrOrStderr(), before, []doc.Block{blk}, res.Reworded); err != nil {
				return fmt.Errorf("updated %q, but Slack did not take all of it: %w", blk.BlockID(), err)
			}
			return nil
		},
	}
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	c.Flags().StringVar(&after, "after", "", "insert a new block after a top-level block, or into a card after a child (unknown ids error)")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "validate the single block only; print every violation and exit non-zero")
	c.Flags().StringSliceVar(&reopen, "reopen", nil, reopenUsage)
	writeReasonFlags(c, &reask, &reason)
	c.Flags().StringVar(&root, "root", "", "checkout that code block src paths and markdown code cites resolve under (defaults to the git toplevel of the current directory)")
	c.Flags().StringVar(&round, "round", "", `round intent when the block is a new top-level block in an engaged round: "current" (add to it) or "new" (close it and open the next)`)
	c.Flags().StringVar(&roundTitle, "round-title", "", "title for the round opened by --round new")
	writerFlags(c, &w)
	return c
}

// newRemoveBlockCmd removes a block by id.
func newRemoveBlockCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, reason, replacedBy, ownerOrder string
	var w ccdaemon.Writer
	c := &cobra.Command{
		Use:   "remove-block <id>",
		Short: "Remove a block by id",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			ctx := c.Context()
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			rev, err := cl.RemoveBlock(ctx, sess, mustCwd(cwd), pid, w, args[0], reason, replacedBy, ownerOrder)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(c.OutOrStdout(), "rev: %d\n", rev)
			return nil
		},
	}
	c.Flags().StringVar(&ownerOrder, "owner-order", "", "the human's message ordering this block off the board; passes the hold on a block he just touched, though never while his page reports him working on it, and only his explicit order may use it")
	c.Flags().StringVar(&reason, "reason", "", "why the block leaves the board; a card synced with Slack shows it as \"Withdrawn: <reason>\" in place of its buttons")
	c.Flags().StringVar(&replacedBy, "replaced-by", "", "the https permalink of the Slack message that replaces this card; its Slack card then says \"Replaced: <reason>\" and links that message")
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	writerFlags(c, &w)
	return c
}

// newMoveBlockCmd moves a top-level block to the top, or after another one.
func newMoveBlockCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, after string
	var w ccdaemon.Writer
	c := &cobra.Command{
		Use:   "move-block <id>",
		Short: "Move a top-level block to the top of the board, or after another, keeping its Slack card",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			ctx := c.Context()
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			rev, err := cl.MoveBlock(ctx, sess, mustCwd(cwd), pid, w, args[0], after)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(c.OutOrStdout(), "rev: %d\n", rev)
			return nil
		},
	}
	c.Flags().StringVar(&after, "after", "", "the top-level block it moves right after; without it, it moves to the top")
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	writerFlags(c, &w)
	return c
}

// newReplyCmd appends an agent reply to a block's thread, under the note --re
// names when set.
func newReplyCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, block, re, bodyMd string
	c := &cobra.Command{
		Use:   "reply",
		Short: "Append an agent reply to a block's thread",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if block == "" {
				return errors.New("reply requires --block")
			}
			if bodyMd == "" {
				return errors.New("reply requires --body")
			}
			ctx := c.Context()
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			waits, err := cl.Reply(ctx, sess, mustCwd(cwd), pid, block, re, bodyMd)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(c.OutOrStdout(), "replied: %s\n", block)
			if waits == "" {
				return nil
			}
			if _, err := slackcards.CCSlack(ctx, "dm-status", bodyMd, "--about", waits, "--session", sess); err != nil {
				return fmt.Errorf("replied on the board, but not under the Slack card %q: %w", waits, err)
			}
			_, _ = fmt.Fprintf(c.OutOrStdout(), "slack: replied under %s\n", waits)
			return nil
		},
	}
	c.Flags().StringVar(&block, "block", "", "block id to reply under")
	c.Flags().StringVar(&re, "re", "", "feedback id (from the feedback.created event) this reply answers; the board threads the reply under that note (default: the newest unanswered note on the block)")
	c.Flags().StringVar(&bodyMd, "body", "", "reply markdown")
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	return c
}

// newRoundCmd force-advances the round or titles the current one, printing the
// resulting round number.
func newRoundCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, title string
	c := &cobra.Command{
		Use:   "round",
		Short: "Force-advance the round or title the current one",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			ctx := c.Context()
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			n, err := cl.Round(ctx, sess, mustCwd(cwd), pid, title)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(c.OutOrStdout(), "round: %d\n", n)
			return nil
		},
	}
	c.Flags().StringVar(&title, "title", "", "title for the round (optional)")
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	return c
}

// newRevisingCmd declares the block ids the agent is revising, with an optional
// note. Child ids resolve to their enclosing cards. No ids and no note — or
// --clear — abandons the announcement; no ids with a note is the doc-level
// drafting state. --clear rejects block ids and --note.
func newRevisingCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, note string
	var clearFlag bool
	c := &cobra.Command{
		Use:   "revising [blockId...]",
		Short: "Declare the block ids the agent is revising, or abandon the announcement",
		Args:  cobra.ArbitraryArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if clearFlag && (len(args) > 0 || note != "") {
				return errors.New("--clear takes no block ids and no --note")
			}
			ctx := c.Context()
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			return cl.Revising(ctx, sess, mustCwd(cwd), pid, args, note)
		},
	}
	c.Flags().StringVar(&note, "note", "", "note shown with the revising announcement")
	c.Flags().BoolVar(&clearFlag, "clear", false, "abandon the announcement — sends the empty set with no note (same as a bare call with no ids)")
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	return c
}

// newOutcomesCmd prints the human interactions since the last submit once the
// board has one, and the artifact's reduced state as JSON before that or with
// --all — the post-submit drain.
func newOutcomesCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, block, since string
	var noDoc, all, fresh bool
	c := &cobra.Command{
		Use:   "outcomes",
		Short: "Print the human interactions since the last submit, or the artifact's reduced state, as JSON",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			ctx := c.Context()
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			view := ccdaemon.OutcomeFull
			if noDoc && block == "" {
				view = ccdaemon.OutcomeNoDoc
			}
			switch {
			case fresh:
				since = ccdaemon.SinceNew
			case all || block != "":
				since = ccdaemon.SinceAll
			case since == "":
				since = ccdaemon.SinceAuto
			}
			read, err := cl.OutcomesSince(ctx, sess, mustCwd(cwd), pid, view, since)
			if err != nil {
				return err
			}
			if read.Delta, err = ccdaemon.WithRev(read.Delta, read.Rev); err != nil {
				return err
			}
			raw := read.Delta
			if raw == nil {
				var show *ccdaemon.BlockShow
				if block != "" {
					found, err := cl.BlockShow(ctx, sess, mustCwd(cwd), pid, block)
					if err != nil {
						return err
					}
					show = &found
				}
				if raw, err = ccdaemon.ShapeState(read, show, block, noDoc); err != nil {
					return err
				}
				if raw, err = ccdaemon.WithRev(raw, read.Rev); err != nil {
					return err
				}
			}
			var buf bytes.Buffer
			if err := json.Indent(&buf, raw, "", "  "); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(c.OutOrStdout(), buf.String())
			return nil
		},
	}
	c.Flags().StringVar(&since, "since", "", "print only the human interactions after an event seq, an RFC 3339 time, or last-submit (what the newest submit delivered, and everything after); the default once the board has a submit is last-submit")
	c.Flags().BoolVar(&fresh, "new", false, "print only the human interactions since the previous outcomes read of this board")
	c.Flags().BoolVar(&all, "all", false, "print the whole reduced state, as before the first submit")
	c.Flags().BoolVar(&noDoc, "no-doc", false, "omit the reduced document and cut closed rounds to their block ids, printing only the human interactions, the rounds, and under removed every answered block no longer on the board")
	c.Flags().StringVar(&block, "block", "", "filter the whole state to one block id ever on the board, removed or superseded ones included, adding onBoard and its answers with round and time (a card id keeps its children's entries; a child id filters to its own; the doc keeps the enclosing card as last shown)")
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	c.MarkFlagsMutuallyExclusive("since", "new", "all", "block")
	return c
}

// newVersionCmd prints the build version — the same string as --version.
func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the build version",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			_, _ = fmt.Fprintln(c.OutOrStdout(), version.String())
			return nil
		},
	}
}

// newCloseCmd terminally closes this window's artifact.
func newCloseCmd(d cmd.Deps) *cobra.Command {
	var session, cwd, summary string
	c := &cobra.Command{
		Use:   "close",
		Short: "Terminally close this window's artifact",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			ctx := c.Context()
			if err := d.EnsureCurrent(ctx); err != nil {
				return err
			}
			cl, err := client(ctx, d)
			if err != nil {
				return err
			}
			defer func() { _ = cl.CloseSession() }()
			sess, pid := artifactWindow(ctx, d, session, mustCwd(cwd))
			slug, err := cl.Close(ctx, sess, mustCwd(cwd), pid, summary)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(c.OutOrStdout(), "closed: %s\n", slug)
			return nil
		},
	}
	c.Flags().StringVar(&summary, "summary", "", "closing summary recorded on the present.closed event")
	c.Flags().StringVar(&session, "session", "", "Claude session id (defaults to $CLAUDE_CODE_SESSION_ID)")
	c.Flags().StringVar(&cwd, "cwd", "", "working directory (recorded on the request; artifacts are per-window, not resolved by directory)")
	return c
}
