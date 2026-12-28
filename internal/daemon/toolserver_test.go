package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/yasyf/cc-interact/channel"
	"github.com/yasyf/cc-interact/cmd"
	ccd "github.com/yasyf/cc-interact/daemon"
	"github.com/yasyf/cc-interact/delivery"
	"github.com/yasyf/cc-interact/toolserver"
	"github.com/yasyf/daemonkit"
	"github.com/yasyf/daemonkit/paths"

	"github.com/yasyf/cc-present/internal/assets"
	"github.com/yasyf/cc-present/internal/packs"
)

func startToolServerTestDaemon(ctx context.Context, t *testing.T) (toolsDir, sessionsDir string, p paths.Paths, spec daemonkit.Daemon) {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "ccpts")
	if err != nil {
		t.Fatalf("temp home: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })

	toolsDir = filepath.Join(home, "tools")
	sessionsDir = filepath.Join(home, "sessions")
	t.Setenv("HOME", home)
	t.Setenv("DAEMONKIT_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(toolserver.ToolsDirEnv, toolsDir)
	t.Setenv(delivery.AgentCoreSessionsDirEnv, sessionsDir)

	p = paths.Paths{App: "d"}
	spec = ccd.Spec(daemonkit.Daemon{Label: "ccp-ts-test"})
	dCtx, cancel := context.WithCancel(ctx)
	errCh := make(chan error, 1)
	go func() {
		errCh <- Serve(dCtx, p, spec, "v1.0.0", "", 0, "", packs.NewLoader(dCtx, nil, nil), nil)
		close(errCh)
	}()
	t.Cleanup(func() {
		cancel()
		for range errCh {
		}
	})

	sockPath := filepath.Join(toolsDir, "cc-present.sock")
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case err := <-errCh:
			t.Fatalf("daemon exited before tool server ready: %v", err)
		default:
		}
		conn, err := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return toolsDir, sessionsDir, p, spec
		}
		if time.Now().After(deadline) {
			t.Fatalf("tool server socket %s not ready within 5s: %v", sockPath, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func sendToolFrame(t *testing.T, conn net.Conn, msg any) {
	t.Helper()
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal tool frame: %v", err)
	}
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set write deadline: %v", err)
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		t.Fatalf("write tool frame: %v", err)
	}
}

func recvToolFrame(t *testing.T, conn net.Conn, r *bufio.Reader) []byte {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	line, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read tool frame: %v", err)
	}
	return line
}

func callToolOverSocket(t *testing.T, conn net.Conn, r *bufio.Reader, id, name string, args any, callCtx toolserver.ToolCallContext) toolserver.ToolsResultMessage {
	t.Helper()
	rawArgs, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args for %s: %v", name, err)
	}
	sendToolFrame(t, conn, toolserver.ToolsCallRequest{
		V:         toolserver.ProtocolVersion,
		Type:      "tools.call",
		ID:        id,
		Name:      name,
		Arguments: rawArgs,
		Context:   callCtx,
	})
	var resp toolserver.ToolsResultMessage
	if err := json.Unmarshal(recvToolFrame(t, conn, r), &resp); err != nil {
		t.Fatalf("decode tools.result for %s: %v", name, err)
	}
	if resp.Type != "tools.result" || resp.ID != id {
		t.Fatalf("unexpected tools.result for %s: %+v", name, resp)
	}
	return resp
}

func TestToolServerStartTwoCWDs(t *testing.T) {
	ctx := t.Context()
	toolsDir, _, _, _ := startToolServerTestDaemon(ctx, t)

	sockPath := filepath.Join(toolsDir, "cc-present.sock")
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", sockPath, err)
	}
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)

	sendToolFrame(t, conn, toolserver.HelloRequest{
		V:    toolserver.ProtocolVersion,
		Type: "hello",
		ID:   "h1",
		MinV: 1,
		MaxV: 1,
		Client: toolserver.HelloClient{
			Name:      "pi-test",
			Version:   "1.0.0",
			Harness:   "pi",
			SessionID: "pi-sess-a",
			PID:       os.Getpid(),
		},
	})
	var helloResp toolserver.HelloResponse
	if err := json.Unmarshal(recvToolFrame(t, conn, r), &helloResp); err != nil {
		t.Fatalf("decode hello.ok: %v", err)
	}
	if helloResp.Type != "hello.ok" || helloResp.Server.Name != appName {
		t.Fatalf("unexpected hello response: %+v", helloResp)
	}

	sendToolFrame(t, conn, toolserver.ToolsListRequest{
		V:    toolserver.ProtocolVersion,
		Type: "tools.list",
		ID:   "l1",
	})
	var listResp toolserver.ToolsListResponse
	if err := json.Unmarshal(recvToolFrame(t, conn, r), &listResp); err != nil {
		t.Fatalf("decode tools.list.ok: %v", err)
	}
	if listResp.Type != "tools.list.ok" || listResp.Namespace.Name != appName {
		t.Fatalf("unexpected tools.list response: %+v", listResp)
	}
	if n := len(listResp.Namespace.Instructions); n == 0 || n > 600 {
		t.Fatalf("tool server instructions = %d UTF-8 bytes, want 1..600", n)
	}

	gotNames := make([]string, 0, len(listResp.Tools))
	for _, td := range listResp.Tools {
		gotNames = append(gotNames, td.Name)
	}
	mcpTools := NewToolRuntime(ToolRuntimeConfig{}).Tools()
	wantNames := make([]string, 0, len(mcpTools))
	for _, tool := range mcpTools {
		wantNames = append(wantNames, tool.Name)
	}
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("tool server list = %v, want MCP list %v", gotNames, wantNames)
	}

	makeBoardDir := func(label string) (dir string, png []byte) {
		t.Helper()
		dir = t.TempDir()
		png = append([]byte("\x89PNG\r\n\x1a\n"), []byte("payload-"+label)...)
		if err := os.WriteFile(filepath.Join(dir, "pic.png"), png, 0o600); err != nil {
			t.Fatal(err)
		}
		src := fmt.Sprintf("package sample\n\nconst Label = %q\n", label)
		if err := os.WriteFile(filepath.Join(dir, "snippet.go"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		boardDoc := map[string]any{
			"version": 1,
			"title":   "Board " + label,
			"blocks": []any{
				map[string]any{"id": "code1", "type": "code", "src": "snippet.go"},
				map[string]any{"id": "img1", "type": "image", "src": "pic.png", "alt": "shot " + label},
			},
		}
		raw, err := json.Marshal(boardDoc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "board.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return dir, png
	}

	cwdA, pngA := makeBoardDir("A")
	cwdB, pngB := makeBoardDir("B")

	ctxA := toolserver.ToolCallContext{Harness: "pi", SessionID: "pi-sess-a", CWD: cwdA}
	ctxB := toolserver.ToolCallContext{Harness: "pi", SessionID: "pi-sess-b", CWD: cwdB}

	resA := callToolOverSocket(t, conn, r, "c1", "present_start", map[string]any{"doc": "board.json"}, ctxA)
	if resA.IsError || len(resA.Content) == 0 {
		t.Fatalf("present_start(A) failed: %+v", resA)
	}
	resB := callToolOverSocket(t, conn, r, "c2", "present_start", map[string]any{"doc": "board.json"}, ctxB)
	if resB.IsError || len(resB.Content) == 0 {
		t.Fatalf("present_start(B) failed: %+v", resB)
	}

	var startA, startB struct {
		SubjectID string `json:"subject_id"`
	}
	if err := json.Unmarshal([]byte(resA.Content[0].Text), &startA); err != nil {
		t.Fatalf("decode startA: %v", err)
	}
	if err := json.Unmarshal([]byte(resB.Content[0].Text), &startB); err != nil {
		t.Fatalf("decode startB: %v", err)
	}
	if startA.SubjectID == "" || startB.SubjectID == "" || startA.SubjectID == startB.SubjectID {
		t.Fatalf("expected distinct non-empty subject ids, got A=%q B=%q", startA.SubjectID, startB.SubjectID)
	}

	assertBoard := func(id, label string, png []byte, callCtx toolserver.ToolCallContext) {
		t.Helper()
		out := callToolOverSocket(t, conn, r, id, "present_outcomes", map[string]any{"all": true}, callCtx)
		if out.IsError || len(out.Content) == 0 {
			t.Fatalf("present_outcomes(%s) failed: %+v", label, out)
		}
		text := out.Content[0].Text
		wantAsset := "asset:" + assets.SHA(png)
		for _, want := range []string{
			`"title":"Board ` + label + `"`,
			`const Label = \"` + label + `\"`,
			wantAsset,
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("board %s outcomes missing %q:\n%s", label, want, text)
			}
		}
	}

	assertBoard("o1", "A", pngA, ctxA)
	assertBoard("o2", "B", pngB, ctxB)
}

func TestChannelV1DeliveryToPiSession(t *testing.T) {
	ctx := t.Context()
	toolsDir, sessionsDir, p, spec := startToolServerTestDaemon(ctx, t)

	deliverDir, err := os.MkdirTemp("/tmp", "ccppi")
	if err != nil {
		t.Fatalf("temp deliver dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(deliverDir) })
	deliverSock := filepath.Join(deliverDir, "pi.sock")

	ln, err := net.Listen("unix", deliverSock)
	if err != nil {
		t.Fatalf("listen mock pi socket: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	var mu sync.Mutex
	var received []delivery.MessageDeliver
	gotEvent := make(chan struct{}, 16)

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer func() { _ = conn.Close() }()
				line, err := bufio.NewReader(conn).ReadBytes('\n')
				if err != nil {
					return
				}
				var req delivery.MessageDeliver
				if err := json.Unmarshal(line, &req); err != nil {
					return
				}
				ack := delivery.MessageAck{
					V:            delivery.ProtocolVersion,
					Type:         "message.ack",
					ID:           req.ID,
					OK:           true,
					DeliveredAs:  delivery.DeliverFollowUp,
					Idle:         true,
					SessionID:    req.SessionID,
					ReceivedAtMs: time.Now().UnixMilli(),
				}
				raw, err := json.Marshal(ack)
				if err != nil {
					return
				}
				if _, err := conn.Write(append(raw, '\n')); err != nil {
					return
				}
				mu.Lock()
				received = append(received, req)
				mu.Unlock()
				select {
				case gotEvent <- struct{}{}:
				default:
				}
			}(c)
		}
	}()

	sessionID := "pi-deliver-1"
	cwd := t.TempDir()
	t.Setenv(delivery.PiSessionEnv, sessionID)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if err := os.MkdirAll(sessionsDir, 0o700); err != nil {
		t.Fatalf("mkdir sessionsDir: %v", err)
	}
	entryBytes, err := json.Marshal(delivery.SessionEntry{
		V:             delivery.ProtocolVersion,
		ID:            sessionID,
		Harness:       "pi",
		PID:           os.Getpid(),
		Cwd:           cwd,
		DeliverSocket: &deliverSock,
		StartedAt:     time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		t.Fatalf("marshal session entry: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionsDir, delivery.SanitizeSessionID(sessionID)+".json"), entryBytes, 0o600); err != nil {
		t.Fatalf("write session registry: %v", err)
	}

	sockPath := filepath.Join(toolsDir, "cc-present.sock")
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", sockPath, err)
	}
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)

	startRes := callToolOverSocket(t, conn, r, "s1", "present_start", map[string]any{
		"doc": map[string]any{
			"version": 1,
			"title":   "Pi Delivery Board",
			"blocks": []any{
				map[string]any{
					"id":     "q1",
					"type":   "choice",
					"prompt": "Pick one",
					"options": []any{
						map[string]any{"id": "opt-a", "label": "Option A"},
						map[string]any{"id": "opt-b", "label": "Option B"},
					},
				},
				map[string]any{
					"id":     "a1",
					"type":   "approval",
					"prompt": "Approve rollout?",
				},
			},
		},
	}, toolserver.ToolCallContext{
		Harness:   "pi",
		SessionID: sessionID,
		CWD:       cwd,
	})
	if startRes.IsError || len(startRes.Content) == 0 {
		t.Fatalf("present_start failed: %+v", startRes)
	}
	var started struct {
		SubjectID string `json:"subject_id"`
		URL       string `json:"url"`
	}
	if err := json.Unmarshal([]byte(startRes.Content[0].Text), &started); err != nil {
		t.Fatalf("decode start response: %v", err)
	}

	root := &cobra.Command{Use: appName}
	root.AddCommand(cmd.ChannelCmd(cmd.Deps{
		Paths:   p,
		Version: "v1.0.0",
		NewClient: func(context.Context) (*ccd.Client, error) {
			return ccd.NewClient(spec)
		},
		ClaudePID:   os.Getpid,
		WindowAlive: nil,
		ChannelTools: func(context.Context, string, string) ([]channel.Tool, string, string, error) {
			return nil, "notifications/claude/channel", "", nil
		},
	}))
	root.SetArgs([]string{"channel", "--cwd", cwd})
	inR, inW := io.Pipe()
	root.SetIn(inR)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	chCtx, cancelChannel := context.WithCancel(ctx)
	t.Cleanup(cancelChannel)
	chDone := make(chan error, 1)
	go func() {
		chDone <- root.ExecuteContext(chCtx)
	}()
	var chErr error
	var chTimedOut bool
	waitChannel := sync.OnceFunc(func() {
		_ = inW.Close()
		cancelChannel()
		select {
		case chErr = <-chDone:
		case <-time.After(5 * time.Second):
			chTimedOut = true
		}
	})
	t.Cleanup(waitChannel)

	parsedURL, err := url.Parse(started.URL)
	if err != nil {
		t.Fatalf("parse board url %q: %v", started.URL, err)
	}
	apiURL := fmt.Sprintf("%s://%s/api/interactions", parsedURL.Scheme, parsedURL.Host)

	postInteraction := func(nonce string, it interaction) {
		t.Helper()
		body, err := json.Marshal(interactionReq{
			Subject:     started.SubjectID,
			Nonce:       nonce,
			Interaction: it,
		})
		if err != nil {
			t.Fatalf("marshal interaction: %v", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(body))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		//nolint:gosec // G704: request targets the test daemon's loopback HTTP listener.
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", apiURL, err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s (%s) status = %d, want 200", apiURL, it.Type, resp.StatusCode)
		}
	}

	postInteraction("n-choice", interaction{Type: EventChoiceSelected, BlockID: "q1", OptionIDs: []string{"opt-a"}})
	postInteraction("n-decision", interaction{Type: EventDecisionCreated, BlockID: "a1", Verdict: "approved", Note: "looks good"})
	postInteraction("n-feedback", interaction{Type: EventFeedbackCreated, BlockID: "a1", ID: "fb1", Text: "ship it"})
	postInteraction("n-submit", interaction{Type: EventSubmit, Revision: 1, Viewed: []string{"q1", "a1"}})

	deadline := time.After(5 * time.Second)
	for {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n >= 4 {
			break
		}
		select {
		case <-gotEvent:
		case <-deadline:
			mu.Lock()
			snapshot := slices.Clone(received)
			mu.Unlock()
			t.Fatalf("received %d/4 v1 deliveries within 5s: %+v", len(snapshot), snapshot)
		}
	}

	mu.Lock()
	got := slices.Clone(received)
	mu.Unlock()

	wantTypes := []string{EventChoiceSelected, EventDecisionCreated, EventFeedbackCreated, EventSubmit}
	gotTypes := make([]string, 0, len(got))
	for _, msg := range got {
		if msg.Source != appName {
			t.Fatalf("delivery source = %q, want %q", msg.Source, appName)
		}
		if msg.SubjectID != started.SubjectID {
			t.Fatalf("delivery subject_id = %q, want %q", msg.SubjectID, started.SubjectID)
		}
		if msg.SessionID != sessionID {
			t.Fatalf("delivery session_id = %q, want %q", msg.SessionID, sessionID)
		}
		if msg.Seq == nil || *msg.Seq <= 0 {
			t.Fatalf("delivery seq = %v, want > 0", msg.Seq)
		}
		gotTypes = append(gotTypes, msg.EventType)
	}
	if !slices.Equal(gotTypes, wantTypes) {
		t.Fatalf("delivered event types = %v, want %v", gotTypes, wantTypes)
	}
	if !strings.Contains(got[0].Content, `"opt-a"`) {
		t.Fatalf("choice content missing opt-a: %s", got[0].Content)
	}
	if !strings.Contains(got[1].Content, `"approved"`) {
		t.Fatalf("decision content missing approved: %s", got[1].Content)
	}
	if !strings.Contains(got[2].Content, `"ship it"`) {
		t.Fatalf("feedback content missing ship it: %s", got[2].Content)
	}

	waitChannel()
	if chTimedOut {
		t.Fatal("cc-present channel did not exit after stdin EOF")
	}
	if chErr != nil {
		t.Fatalf("cc-present channel returned %v", chErr)
	}
}

func TestToolDefaultLaneFallback(t *testing.T) {
	t.Setenv("CC_PRESENT_LANE", "")
	t.Setenv("CLAUDE_LONG_RUNNING_LANE", "drive-lane")
	if got := toolDefaultLane(context.Background()); got != "drive-lane" {
		t.Fatalf("toolDefaultLane fallback = %q, want drive-lane", got)
	}
	t.Setenv("CC_PRESENT_LANE", "explicit-lane")
	if got := toolDefaultLane(context.Background()); got != "explicit-lane" {
		t.Fatalf("toolDefaultLane explicit = %q, want explicit-lane", got)
	}
}
