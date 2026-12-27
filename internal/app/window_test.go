package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yasyf/cc-interact/delivery"
	"github.com/yasyf/cc-interact/procs"
)

func writeAppSessionEntry(t *testing.T, dir string, entry delivery.SessionEntry) {
	t.Helper()
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal session entry: %v", err)
	}
	path := filepath.Join(dir, delivery.SanitizeSessionID(entry.ID)+".json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write session entry: %v", err)
	}
}

func TestWindowPIDWithRegistry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(delivery.AgentCoreSessionsDirEnv, dir)

	pid := os.Getpid()
	startedMs, err := procs.StartTime(pid)
	if err != nil {
		t.Fatalf("start time for current pid: %v", err)
	}

	writeAppSessionEntry(t, dir, delivery.SessionEntry{
		V:            delivery.ProtocolVersion,
		ID:           "pi-live",
		Harness:      string(delivery.HarnessPi),
		PID:          pid,
		PIDStartedMs: startedMs,
		Cwd:          dir,
		StartedAt:    time.Now().UTC().Format(time.RFC3339Nano),
	})
	writeAppSessionEntry(t, dir, delivery.SessionEntry{
		V:            delivery.ProtocolVersion,
		ID:           "pi-stale",
		Harness:      string(delivery.HarnessPi),
		PID:          pid,
		PIDStartedMs: startedMs - 60_000,
		Cwd:          dir,
		StartedAt:    time.Now().UTC().Format(time.RFC3339Nano),
	})

	t.Run("prefers process ancestry pid when present", func(t *testing.T) {
		t.Setenv(delivery.PiSessionEnv, "pi-live")
		if got := windowPIDWith(func() int { return 4242 }); got != 4242 {
			t.Fatalf("windowPIDWith = %d, want 4242", got)
		}
	})

	t.Run("resolves live pid from session registry when ancestry pid is zero", func(t *testing.T) {
		t.Setenv(delivery.PiSessionEnv, "pi-live")
		if got := windowPIDWith(func() int { return 0 }); got != pid {
			t.Fatalf("windowPIDWith = %d, want %d", got, pid)
		}
	})

	t.Run("ignores stale session registry entry", func(t *testing.T) {
		t.Setenv(delivery.PiSessionEnv, "pi-stale")
		if got := windowPIDWith(func() int { return 0 }); got != 0 {
			t.Fatalf("windowPIDWith = %d, want 0", got)
		}
	})

	t.Run("returns zero without PI_SESSION_ID", func(t *testing.T) {
		t.Setenv(delivery.PiSessionEnv, "")
		if got := windowPIDWith(func() int { return 0 }); got != 0 {
			t.Fatalf("windowPIDWith = %d, want 0", got)
		}
	})
}
