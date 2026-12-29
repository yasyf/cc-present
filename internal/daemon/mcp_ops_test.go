package daemon

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yasyf/cc-present/internal/state"
)

func TestControlSnapshotAndInteract(t *testing.T) {
	ctx := context.Background()
	cl := startTestDaemon(ctx, t)
	dir := t.TempDir()

	docJSON := json.RawMessage(`{"version":1,"title":"MCP Board","blocks":[{"id":"ship","type":"approval","prompt":"Ship it?"}]}`)
	started, err := cl.Start(ctx, "sess-mcp", dir, 0, Writer{}, StartReplace, false, nil, Reask{}, "", "", docJSON)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	snap, err := cl.Snapshot(ctx, "sess-mcp", dir, 0, started.SubjectID)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snap.SubjectID != started.SubjectID {
		t.Fatalf("SubjectID = %q, want %q", snap.SubjectID, started.SubjectID)
	}
	var st state.State
	if err := json.Unmarshal(snap.State, &st); err != nil {
		t.Fatalf("unmarshal snapshot state: %v", err)
	}
	if st.Doc.Title != "MCP Board" {
		t.Fatalf("Doc.Title = %q, want MCP Board", st.Doc.Title)
	}

	res, err := cl.Interact(ctx, "sess-mcp", dir, 0, started.SubjectID, "n-1", json.RawMessage(`{"type":"decision.created","blockId":"ship","verdict":"approved","note":"lgtm"}`))
	if err != nil {
		t.Fatalf("Interact(decision): %v", err)
	}
	if res.Seq <= snap.Seq {
		t.Fatalf("Interact(decision) seq = %d, want > %d", res.Seq, snap.Seq)
	}

	sub, err := cl.Interact(ctx, "sess-mcp", dir, 0, started.SubjectID, "n-2", json.RawMessage(`{"type":"submit","revision":0}`))
	if err != nil {
		t.Fatalf("Interact(submit): %v", err)
	}
	if sub.Seq <= res.Seq {
		t.Fatalf("Interact(submit) seq = %d, want > %d", sub.Seq, res.Seq)
	}

	after, err := cl.Snapshot(ctx, "sess-mcp", dir, 0, started.SubjectID)
	if err != nil {
		t.Fatalf("Snapshot after interact: %v", err)
	}
	var afterState state.State
	if err := json.Unmarshal(after.State, &afterState); err != nil {
		t.Fatalf("unmarshal after snapshot: %v", err)
	}
	if got := afterState.Interactions.Decisions["ship"].Verdict; got != "approved" {
		t.Fatalf("Decisions[ship].Verdict = %q, want approved", got)
	}
	if !afterState.Interactions.Submitted.Value {
		t.Fatalf("Submitted.Value = false, want true")
	}

	// Outcomes reads the exact same SQLite event log.
	outRaw, _, err := cl.Outcomes(ctx, "sess-mcp", dir, 0, OutcomeFull)
	if err != nil {
		t.Fatalf("Outcomes: %v", err)
	}
	var outState state.State
	if err := json.Unmarshal(outRaw, &outState); err != nil {
		t.Fatalf("unmarshal outcomes state: %v", err)
	}
	if got := outState.Interactions.Decisions["ship"].Verdict; got != "approved" {
		t.Fatalf("Outcomes Decisions[ship].Verdict = %q, want approved", got)
	}

	// Invalid interaction fails cleanly.
	if _, err := cl.Interact(ctx, "sess-mcp", dir, 0, started.SubjectID, "n-3", json.RawMessage(`{"type":"decision.created","blockId":"missing","verdict":"approved"}`)); err == nil {
		t.Fatal("expected error for unknown blockId, got nil")
	}
}

func TestToolDefaultLaneFallback(t *testing.T) {
	t.Setenv("CC_PRESENT_LANE", "")
	t.Setenv("CLAUDE_LONG_RUNNING_LANE", "drive-lane")
	if got := toolDefaultLane(); got != "drive-lane" {
		t.Fatalf("toolDefaultLane fallback = %q, want drive-lane", got)
	}
	t.Setenv("CC_PRESENT_LANE", "explicit-lane")
	if got := toolDefaultLane(); got != "explicit-lane" {
		t.Fatalf("toolDefaultLane explicit = %q, want explicit-lane", got)
	}
}
