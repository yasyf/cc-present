// Package daemon wires cc-present's domain onto cc-interact's daemon substrate:
// it builds the daemon.Config (presence via channel.Connectivity, no edit gate,
// window-owned scope), registers the artifact ops as handlers, and mounts the REST
// plane (human interactions + the content-addressed asset store). Client is the
// typed control client the CLI speaks through.
package daemon

import (
	"encoding/json"

	ccd "github.com/yasyf/cc-interact/daemon"
)

// Artifact control-plane operations, registered on the daemon by name.
const (
	OpStart          ccd.Op = "start"
	OpPush           ccd.Op = "push"
	OpUpsertBlock    ccd.Op = "upsert-block"
	OpRemoveBlock    ccd.Op = "remove-block"
	OpMoveBlock      ccd.Op = "move-block"
	OpReply          ccd.Op = "reply"
	OpRound          ccd.Op = "round"
	OpRevising       ccd.Op = "revising"
	OpClose          ccd.Op = "close"
	OpOutcomes       ccd.Op = "outcomes"
	OpSlackCard      ccd.Op = "slack-card"
	OpSlackCardCheck ccd.Op = "slack-card-check"
	OpSlackAnswer    ccd.Op = "slack-answer"
	OpSlackDecided   ccd.Op = "slack-decided"
	OpSlackUndone    ccd.Op = "slack-undone"
	OpImportVerdicts ccd.Op = "import-verdicts"
	OpMoveVerdicts   ccd.Op = "move-verdicts"
	OpCarryVerdict   ccd.Op = "carry-verdict"
	OpBlockShow      ccd.Op = "block-show"
	OpSnapshot       ccd.Op = "snapshot"
	OpInteract       ccd.Op = "interact"
)

// Event types appended to a subject's log. The agent-side ops append the agent
// types; the REST interaction handler appends the human types. The reducer in
// package state is the single authority on how each folds into document and
// interaction state.
const (
	EventDocReplaced       = "doc.replaced"
	EventBlockUpserted     = "block.upserted"
	EventBlockRemoved      = "block.removed"
	EventReplyCreated      = "reply.created"
	EventRoundStarted      = "round.started"
	EventPresentClosed     = "present.closed"
	EventDecisionCreated   = "decision.created"
	EventChoiceSelected    = "choice.selected"
	EventFeedbackCreated   = "feedback.created"
	EventInputSubmitted    = "input.submitted"
	EventPackInteraction   = "pack.interaction"
	EventAnnotationCreated = "annotation.created"
	EventAnnotationRemoved = "annotation.removed"
	EventTriageDecided     = "triage.decided"
	EventSubmit            = "submit"
	EventRevisingChanged   = "revising.changed"
)

// body is the domain payload carried in an Envelope.Body; each handler reads
// only the fields its op uses. The window (session, pid) and scope ride on the
// envelope itself.
type body struct {
	Writer
	Posted      bool            `json:"posted,omitempty"`     // slack-card: the card's Slack post is out; bind it to the card as it now stands
	New         bool            `json:"new,omitempty"`        // start
	Replace     bool            `json:"replace,omitempty"`    // start | import-verdicts
	Title       string          `json:"title,omitempty"`      // start | round | push,upsert-block round-title
	Doc         json.RawMessage `json:"doc,omitempty"`        // start | push
	Block       json.RawMessage `json:"block,omitempty"`      // upsert-block
	After       string          `json:"after,omitempty"`      // upsert-block | move-block
	ID          string          `json:"id,omitempty"`         // remove-block | reply | block-show
	Reason      string          `json:"reason,omitempty"`     // remove-block
	ReplacedBy  string          `json:"replacedBy,omitempty"` // remove-block
	OwnerOrder  string          `json:"ownerOrder,omitempty"` // remove-block
	BlockID     string          `json:"blockId,omitempty"`    // reply
	Md          string          `json:"md,omitempty"`         // reply
	Re          string          `json:"re,omitempty"`         // reply
	Summary     string          `json:"summary,omitempty"`    // close
	BlockIDs    []string        `json:"blockIds,omitempty"`   // revising
	Note        string          `json:"note,omitempty"`       // revising
	Round       string          `json:"round,omitempty"`      // push | upsert-block ("" | "current" | "new")
	Answer      json.RawMessage `json:"answer,omitempty"`     // slack-answer | slack-decided | slack-undone
	Verdicts    json.RawMessage `json:"verdicts,omitempty"`   // import-verdicts | move-verdicts | carry-verdict
	Named       bool            `json:"named,omitempty"`
	Reopen      []string        `json:"reopen,omitempty"`
	Reask       Reask           `json:"reask,omitempty"`       // start | push | upsert-block | import-verdicts | move-verdicts | carry-verdict
	View        OutcomeView     `json:"view,omitempty"`        // outcomes
	Since       string          `json:"since,omitempty"`       // outcomes
	Nonce       string          `json:"nonce,omitempty"`       // interact
	Interaction json.RawMessage `json:"interaction,omitempty"` // interact
}

// result is the domain payload a handler returns in Reply.Body. Envelope-level
// outputs (subject id, http port) ride on the Reply itself.
type result struct {
	URL          string            `json:"url,omitempty"`          // start | push
	TailnetURLs  []string          `json:"tailnetUrls,omitempty"`  // start | push
	Slug         string            `json:"slug,omitempty"`         // start | close
	ChannelState string            `json:"channelState,omitempty"` // start
	Revision     int               `json:"revision,omitempty"`     // push
	Rev          int64             `json:"rev,omitempty"`          // start | push | upsert-block | remove-block | slack-card | outcomes | block-show
	Round        int               `json:"round,omitempty"`        // round
	State        json.RawMessage   `json:"state,omitempty"`        // outcomes | import-verdicts | carry-verdict | block-show
	Delta        json.RawMessage   `json:"delta,omitempty"`        // outcomes
	Waits        string            `json:"waits,omitempty"`        // reply
	Warnings     []string          `json:"warnings,omitempty"`
	Retired      []string          `json:"retired,omitempty"`
	Owners       map[string]string `json:"owners,omitempty"` // outcomes
	Reworded     json.RawMessage   `json:"reworded,omitempty"`
}

func decodeBody(raw json.RawMessage) body {
	var b body
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &b)
	}
	return b
}

func okReply(r result) ccd.Reply {
	raw, _ := json.Marshal(r)
	return ccd.Reply{OK: true, Body: raw}
}

func errReply(msg string) ccd.Reply { return ccd.Reply{OK: false, Error: msg} }
