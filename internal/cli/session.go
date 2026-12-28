package cli

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yasyf/cc-interact/cmd"
	"github.com/yasyf/cc-interact/delivery"
)

const (
	sessionEnvCCPresent  = "CC_PRESENT_SESSION_ID"
	sessionEnvClaude     = "CLAUDE_CODE_SESSION_ID"
	sessionEnvGrok       = "GROK_SESSION_ID"
	sessionFlagUsage     = "session id (defaults to $CC_PRESENT_SESSION_ID, host session env, or workspace)"
	cursorAgentIDTimeout = 2 * time.Second
)

type sessionDeps struct {
	getenv      func(string) string
	getwd       func() (string, error)
	readAgentID func(context.Context, string) (string, error)
	lookupPID   func(int) string
	gitToplevel func(context.Context, string) string
}

func defaultSessionDeps() sessionDeps {
	return sessionDeps{
		getenv:      os.Getenv,
		getwd:       os.Getwd,
		readAgentID: delivery.ReadCursorAgentID,
		lookupPID:   lookupRegistrySessionByPID,
		gitToplevel: gitToplevelDir,
	}
}

func resolveSession(ctx context.Context, flagSession, cwd string, claudePID int) string {
	return resolveSessionWith(ctx, flagSession, cwd, claudePID, defaultSessionDeps())
}

func resolveSessionWith(ctx context.Context, flagSession, cwd string, claudePID int, deps sessionDeps) string {
	if s := strings.TrimSpace(flagSession); s != "" {
		return s
	}
	for _, key := range []string{sessionEnvCCPresent, sessionEnvClaude, delivery.PiSessionEnv, sessionEnvGrok} {
		if s := strings.TrimSpace(deps.getenv(key)); s != "" {
			return s
		}
	}
	if sock := strings.TrimSpace(deps.getenv(delivery.CursorAgentSocketEnv)); sock != "" {
		reqCtx, cancel := context.WithTimeout(ctx, cursorAgentIDTimeout)
		defer cancel()
		if id, err := deps.readAgentID(reqCtx, sock); err == nil && strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}
	if claudePID > 0 {
		if id := deps.lookupPID(claudePID); id != "" {
			return id
		}
		return ""
	}
	root := resolveWorkspaceRoot(ctx, cwd, deps)
	if root == "" {
		return ""
	}
	return workspaceSessionID(root)
}

func lookupRegistrySessionByPID(pid int) string {
	if pid <= 0 {
		return ""
	}
	dir, err := delivery.AgentCoreSessionsDir()
	if err != nil {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var bestID, bestTS string
	for _, de := range entries {
		name := de.Name()
		if de.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue
		}
		stem := strings.TrimSuffix(name, ".json")
		entry, ok, err := delivery.LookupSession(dir, stem)
		if err != nil || !ok || entry.PID != pid || !entry.Alive() {
			continue
		}
		ts := cmp.Or(entry.UpdatedAt, entry.StartedAt)
		if bestID == "" || ts > bestTS {
			bestID = entry.ID
			bestTS = ts
		}
	}
	return bestID
}

func resolveWorkspaceRoot(ctx context.Context, cwd string, deps sessionDeps) string {
	dir := strings.TrimSpace(cwd)
	if dir == "" {
		dir = strings.TrimSpace(deps.getenv(delivery.PiProjectDirEnv))
	}
	if dir == "" {
		dir = strings.TrimSpace(deps.getenv("CURSOR_PROJECT_DIR"))
	}
	if dir == "" {
		dir = strings.TrimSpace(deps.getenv("CLAUDE_PROJECT_DIR"))
	}
	if dir == "" {
		dir, _ = deps.getwd()
	}
	if dir == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err == nil {
		dir = abs
	}
	if top := deps.gitToplevel(ctx, dir); top != "" {
		return filepath.Clean(top)
	}
	return filepath.Clean(dir)
}

func workspaceSessionID(root string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return "workspace:" + hex.EncodeToString(sum[:8])
}

func gitToplevelDir(_ context.Context, dir string) string {
	cur := filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func resolveScope(cwd string) string {
	if s := strings.TrimSpace(cwd); s != "" {
		return s
	}
	if s := strings.TrimSpace(os.Getenv(delivery.PiProjectDirEnv)); s != "" {
		return s
	}
	if s := strings.TrimSpace(os.Getenv("CURSOR_PROJECT_DIR")); s != "" {
		return s
	}
	if s := strings.TrimSpace(os.Getenv("CLAUDE_PROJECT_DIR")); s != "" {
		return s
	}
	d, _ := os.Getwd()
	return d
}

func sessionOr(ctx context.Context, flagSession, cwd string, claudePID int) string {
	return resolveSession(ctx, flagSession, cwd, claudePID)
}

func namedOther(ctx context.Context, flagSession, cwd string, claudePID int) bool {
	if strings.TrimSpace(flagSession) == "" {
		return false
	}
	return strings.TrimSpace(flagSession) != resolveSession(ctx, "", cwd, claudePID)
}

func artifactWindow(ctx context.Context, d cmd.Deps, flagSession, cwd string) (string, int) {
	if strings.TrimSpace(flagSession) != "" {
		return strings.TrimSpace(flagSession), 0
	}
	pid := 0
	if d.ClaudePID != nil {
		pid = d.ClaudePID()
	}
	return resolveSession(ctx, "", cwd, pid), pid
}
