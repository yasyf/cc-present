package cli

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yasyf/cc-interact/delivery"
	"github.com/yasyf/cc-interact/procs"
)

func startFakeCursorAgentSocket(t *testing.T, agentID string) string {
	t.Helper()
	sockPath := filepath.Join(t.TempDir(), "api.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/meta-data/agent/id", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(agentID + "\n"))
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = os.Remove(sockPath)
	})
	return sockPath
}

func writeCLISessionEntry(t *testing.T, dir string, entry delivery.SessionEntry) {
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

func TestResolveSessionPriorityChain(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	sock := startFakeCursorAgentSocket(t, "bc-cloud-agent-123")

	clearEnv := func(t *testing.T) {
		t.Helper()
		t.Setenv("CC_PRESENT_SESSION_ID", "")
		t.Setenv(delivery.PiSessionEnv, "")
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		t.Setenv("GROK_SESSION_ID", "")
		t.Setenv(delivery.CursorAgentSocketEnv, "")
		t.Setenv("CURSOR_SESSION_ID", "")
		t.Setenv(delivery.AgentCoreSessionsDirEnv, t.TempDir())
	}

	t.Run("flag wins over everything", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("CC_PRESENT_SESSION_ID", "env-present")
		t.Setenv(delivery.PiSessionEnv, "env-pi")
		t.Setenv("CLAUDE_CODE_SESSION_ID", "env-claude")
		t.Setenv("GROK_SESSION_ID", "env-grok")
		t.Setenv(delivery.CursorAgentSocketEnv, sock)

		if got := resolveSession(ctx, "flag-sess", ws, 0); got != "flag-sess" {
			t.Fatalf("resolveSession = %q, want flag-sess", got)
		}
	})

	t.Run("CC_PRESENT_SESSION_ID wins over other envs and socket", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("CC_PRESENT_SESSION_ID", "env-present")
		t.Setenv(delivery.PiSessionEnv, "env-pi")
		t.Setenv("CLAUDE_CODE_SESSION_ID", "env-claude")
		t.Setenv("GROK_SESSION_ID", "env-grok")
		t.Setenv(delivery.CursorAgentSocketEnv, sock)

		if got := resolveSession(ctx, "", ws, 0); got != "env-present" {
			t.Fatalf("resolveSession = %q, want env-present", got)
		}
	})

	t.Run("PI_SESSION_ID wins over CLAUDE_CODE_SESSION_ID, GROK, and socket", func(t *testing.T) {
		clearEnv(t)
		t.Setenv(delivery.PiSessionEnv, "env-pi")
		t.Setenv("CLAUDE_CODE_SESSION_ID", "env-claude")
		t.Setenv("GROK_SESSION_ID", "env-grok")
		t.Setenv(delivery.CursorAgentSocketEnv, sock)

		if got := resolveSession(ctx, "", ws, 0); got != "env-pi" {
			t.Fatalf("resolveSession = %q, want env-pi", got)
		}
	})

	t.Run("CLAUDE_CODE_SESSION_ID wins over GROK and socket", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "env-claude")
		t.Setenv("GROK_SESSION_ID", "env-grok")
		t.Setenv(delivery.CursorAgentSocketEnv, sock)

		if got := resolveSession(ctx, "", ws, 0); got != "env-claude" {
			t.Fatalf("resolveSession = %q, want env-claude", got)
		}
	})

	t.Run("GROK_SESSION_ID wins over socket", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("GROK_SESSION_ID", "env-grok")
		t.Setenv(delivery.CursorAgentSocketEnv, sock)

		if got := resolveSession(ctx, "", ws, 0); got != "env-grok" {
			t.Fatalf("resolveSession = %q, want env-grok", got)
		}
	})

	t.Run("CURSOR_AGENT_SOCKET reads agent/id when no env session set", func(t *testing.T) {
		clearEnv(t)
		t.Setenv(delivery.CursorAgentSocketEnv, sock)

		if got := resolveSession(ctx, "", ws, 0); got != "bc-cloud-agent-123" {
			t.Fatalf("resolveSession = %q, want bc-cloud-agent-123", got)
		}
	})

	t.Run("workspace fallback when non-Claude and no env or socket", func(t *testing.T) {
		clearEnv(t)
		got := resolveSession(ctx, "", ws, 0)
		if !strings.HasPrefix(got, "workspace:") {
			t.Fatalf("resolveSession = %q, want workspace:<hash>", got)
		}
		if got2 := resolveSession(ctx, "", ws, 0); got != got2 {
			t.Fatalf("workspace session not deterministic: %q != %q", got, got2)
		}
	})

	t.Run("session registry resolves newest live pi session by window PID", func(t *testing.T) {
		clearEnv(t)
		sessionsDir := t.TempDir()
		t.Setenv(delivery.AgentCoreSessionsDirEnv, sessionsDir)

		pid := os.Getpid()
		startedMs, err := procs.StartTime(pid)
		if err != nil {
			t.Fatalf("start time: %v", err)
		}

		writeCLISessionEntry(t, sessionsDir, delivery.SessionEntry{
			V:            delivery.ProtocolVersion,
			ID:           "pi-older",
			Harness:      string(delivery.HarnessPi),
			PID:          pid,
			PIDStartedMs: startedMs,
			Cwd:          ws,
			StartedAt:    "2026-12-27T01:00:00Z",
		})
		writeCLISessionEntry(t, sessionsDir, delivery.SessionEntry{
			V:            delivery.ProtocolVersion,
			ID:           "pi-newest",
			Harness:      string(delivery.HarnessPi),
			PID:          pid,
			PIDStartedMs: startedMs,
			Cwd:          ws,
			StartedAt:    "2026-12-27T01:00:00Z",
			UpdatedAt:    "2026-12-27T02:00:00Z",
		})
		writeCLISessionEntry(t, sessionsDir, delivery.SessionEntry{
			V:            delivery.ProtocolVersion,
			ID:           "pi-stale",
			Harness:      string(delivery.HarnessPi),
			PID:          pid,
			PIDStartedMs: startedMs - 60_000,
			Cwd:          ws,
			StartedAt:    "2026-12-27T03:00:00Z",
		})

		if got := resolveSession(ctx, "", ws, pid); got != "pi-newest" {
			t.Fatalf("resolveSession(pid=%d) = %q, want pi-newest", pid, got)
		}
	})

	t.Run("preserves Claude PID lookup when claudePID > 0 and no env or registry entry", func(t *testing.T) {
		clearEnv(t)
		if got := resolveSession(ctx, "", ws, 4242); got != "" {
			t.Fatalf("resolveSession(claudePID=4242) = %q, want empty string for PID lookup", got)
		}
	})
}

func TestResolvePiProjectDir(t *testing.T) {
	piDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(piDir, ".git"), 0o700); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	t.Setenv(delivery.PiProjectDirEnv, piDir)
	t.Setenv("CURSOR_PROJECT_DIR", t.TempDir())
	t.Setenv("CLAUDE_PROJECT_DIR", t.TempDir())

	if got := resolveScope(""); got != piDir {
		t.Fatalf("resolveScope = %q, want %q", got, piDir)
	}
	if got := resolveWorkspaceRoot(context.Background(), "", defaultSessionDeps()); got != filepath.Clean(piDir) {
		t.Fatalf("resolveWorkspaceRoot = %q, want %q", got, filepath.Clean(piDir))
	}
}
