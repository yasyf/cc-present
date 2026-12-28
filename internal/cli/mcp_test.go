package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/yasyf/cc-interact/channel"
	"github.com/yasyf/cc-interact/cmd"
	ccd "github.com/yasyf/cc-interact/daemon"
	"github.com/yasyf/cc-interact/delivery"
	"github.com/yasyf/cc-interact/toolserver"
	"github.com/yasyf/daemonkit"
	"github.com/yasyf/daemonkit/paths"

	ccdaemon "github.com/yasyf/cc-present/internal/daemon"
	"github.com/yasyf/cc-present/internal/mcpapp"
	"github.com/yasyf/cc-present/internal/packs"
	"github.com/yasyf/cc-present/internal/state"
)

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func sendRPC(t *testing.T, w io.Writer, r *bufio.Reader, id int, method string, params any) rpcEnvelope {
	t.Helper()
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
	}
	if params != nil {
		req["params"] = params
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal rpc: %v", err)
	}
	if _, err := w.Write(append(b, '\n')); err != nil {
		t.Fatalf("write rpc: %v", err)
	}
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read rpc response for %s: %v", method, err)
		}
		var env rpcEnvelope
		if err := json.Unmarshal(line, &env); err != nil {
			t.Fatalf("unmarshal rpc response: %v (%s)", err, string(line))
		}
		if len(env.ID) == 0 {
			continue
		}
		return env
	}
}

func startMCPTestDaemon(ctx context.Context, t *testing.T, packDirs []string) (paths.Paths, daemonkit.Daemon) {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "ccpmcp")
	if err != nil {
		t.Fatalf("temp home: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("DAEMONKIT_HOME", home)
	t.Setenv(toolserver.ToolsDirEnv, filepath.Join(home, "tools"))
	t.Setenv(delivery.AgentCoreSessionsDirEnv, filepath.Join(home, "sessions"))

	p := paths.Paths{App: "d"}
	spec := ccd.Spec(daemonkit.Daemon{Label: "ccp-mcp-test"})
	dCtx, cancel := context.WithCancel(ctx)
	errCh := make(chan error, 1)
	go func() {
		errCh <- ccdaemon.Serve(dCtx, p, spec, "v1.0.0", "", 0, "", packs.NewLoader(dCtx, packDirs, nil), nil)
		close(errCh)
	}()
	t.Cleanup(func() {
		cancel()
		for range errCh {
		}
	})

	raw, err := ccd.NewClient(spec)
	if err != nil {
		t.Fatalf("open daemon client: %v", err)
	}
	defer func() { _ = raw.Close() }()
	cl := ccdaemon.NewClient(raw)
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case err := <-errCh:
			t.Fatalf("daemon exited before ready: %v", err)
		default:
		}
		probeCtx, probeCancel := context.WithTimeout(ctx, 250*time.Millisecond)
		_, _, err := cl.Resolve(probeCtx, "", "/probe", 0)
		probeCancel()
		if err == nil {
			return p, spec
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon not ready within 5s: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMCPAppServerEndToEnd(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CC_PRESENT_SESSION_ID", "cursor-conv-1")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("GROK_SESSION_ID", "")
	t.Setenv(delivery.CursorAgentSocketEnv, "")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dir := t.TempDir()
	// Workspace pack under .claude/components/demo to prove zero-rewrite pack embedding.
	packRoot := filepath.Join(dir, ".claude", "components", "demo")
	for _, sub := range []string{"dist", "schema", "examples"} {
		if err := os.MkdirAll(filepath.Join(packRoot, sub), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(packRoot, "cc-present.toml"), []byte(`
name = "demo"
version = "0.1.0"
description = "Demo workspace pack"
host_api = 1
entry = "dist/pack.js"
styles = "dist/pack.css"

[blocks.badge]
description = "Badge block"
schema = "schema/badge.json"
examples = ["examples/badge.json"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packRoot, "schema", "badge.json"), []byte(`{"type":"object"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packRoot, "examples", "badge.json"), []byte(`{"id":"b1","type":"demo.badge"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packRoot, "dist", "pack.js"), []byte(`export default { hostApi: 1, blocks: { badge: () => window.CcPresent.React.createElement('span', null, 'ok') } };`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packRoot, "dist", "pack.css"), []byte(`.demo-badge{font-weight:700;}`), 0o600); err != nil {
		t.Fatal(err)
	}

	p, spec := startMCPTestDaemon(ctx, t, []string{packRoot})

	dist := fstest.MapFS{
		"index.html":         {Data: []byte(`<!doctype html><html><head><link rel="stylesheet" href="/assets/index-1.css"><script type="module" src="/assets/index-1.js"></script></head><body><div id="root"></div></body></html>`)},
		"assets/index-1.css": {Data: []byte(`.app{color:var(--ink);}`)},
		"assets/index-1.js":  {Data: []byte(`console.log("cc-present-spa");`)},
	}

	bridge, err := buildMCPBridge(ctx, cmd.Deps{
		Version: "test",
		Paths:   p,
		NewClient: func(_ context.Context) (*ccd.Client, error) {
			return ccd.NewClient(spec)
		},
		ClaudePID: func() int { return 0 },
	}, mcpBridgeOpts{
		session:      "cursor-conv-1",
		cwd:          dir,
		noCloudSteer: true,
		dist:         dist,
		packConfig:   func() ([]string, []string) { return nil, nil },
	})
	if err != nil {
		t.Fatalf("buildMCPBridge: %v", err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	bridgeErr := make(chan error, 1)
	go func() {
		bridgeErr <- bridge.Serve(ctx, inR, outW)
	}()
	t.Cleanup(func() {
		cancel()
		_ = inW.Close()
		if err := <-bridgeErr; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("bridge.Serve: %v", err)
		}
	})

	reader := bufio.NewReader(outR)

	// 1. initialize must omit claude/channel capability and advertise tools + resources.
	initResp := sendRPC(t, inW, reader, 1, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "cursor", "version": "1.0.0"},
	})
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}
	var initResult struct {
		Capabilities map[string]any `json:"capabilities"`
		Instructions string         `json:"instructions"`
	}
	if err := json.Unmarshal(initResp.Result, &initResult); err != nil {
		t.Fatalf("unmarshal initialize result: %v", err)
	}
	if n := len(initResult.Instructions); n == 0 || n > 600 {
		t.Fatalf("initialize instructions = %d UTF-8 bytes, want 1..600", n)
	}
	if exp, ok := initResult.Capabilities["experimental"].(map[string]any); ok {
		if _, hasChannel := exp["claude/channel"]; hasChannel {
			t.Fatalf("initialize unexpectedly advertised claude/channel: %+v", initResult.Capabilities)
		}
	}
	if _, ok := initResult.Capabilities["resources"]; !ok {
		t.Fatalf("initialize missing resources capability: %+v", initResult.Capabilities)
	}

	// 2. tools/list must expose all 8 tools with proper visibility and annotations.
	listResp := sendRPC(t, inW, reader, 2, "tools/list", nil)
	if listResp.Error != nil {
		t.Fatalf("tools/list error: %+v", listResp.Error)
	}
	type wireTool struct {
		Name        string         `json:"name"`
		Annotations map[string]any `json:"annotations"`
		Meta        map[string]any `json:"_meta"`
	}
	var listResult struct {
		Tools []wireTool `json:"tools"`
	}
	if err := json.Unmarshal(listResp.Result, &listResult); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	byName := make(map[string]wireTool, len(listResult.Tools))
	for _, tool := range listResult.Tools {
		byName[tool.Name] = tool
	}
	wantTools := []string{
		"present_start", "present_push", "present_update_block", "present_reply",
		"present_outcomes", "present_close", "present_board_state", "present_interact",
	}
	for _, name := range wantTools {
		if _, ok := byName[name]; !ok {
			t.Fatalf("missing tool %q in tools/list", name)
		}
	}
	if ro, _ := byName["present_outcomes"].Annotations["readOnlyHint"].(bool); !ro {
		t.Fatalf("present_outcomes should have readOnlyHint=true, got %+v", byName["present_outcomes"].Annotations)
	}
	if ro, _ := byName["present_board_state"].Annotations["readOnlyHint"].(bool); !ro {
		t.Fatalf("present_board_state should have readOnlyHint=true, got %+v", byName["present_board_state"].Annotations)
	}
	if destr, _ := byName["present_close"].Annotations["destructiveHint"].(bool); !destr {
		t.Fatalf("present_close should have destructiveHint=true, got %+v", byName["present_close"].Annotations)
	}
	interactMeta, _ := byName["present_interact"].Meta["ui"].(map[string]any)
	if vis, _ := interactMeta["visibility"].([]any); len(vis) != 1 || vis[0] != "app" {
		t.Fatalf("present_interact _meta.ui.visibility = %#v, want [app]", interactMeta)
	}

	mcpNames := make([]string, 0, len(listResult.Tools))
	for _, tool := range listResult.Tools {
		mcpNames = append(mcpNames, tool.Name)
	}
	//nolint:gosec // G704: dialing the test daemon's own Unix tool-server socket in a temp dir.
	tsConn, err := net.DialTimeout("unix", filepath.Join(os.Getenv(toolserver.ToolsDirEnv), "cc-present.sock"), 2*time.Second)
	if err != nil {
		t.Fatalf("dial tool server socket: %v", err)
	}
	defer func() { _ = tsConn.Close() }()
	reqRaw, err := json.Marshal(toolserver.ToolsListRequest{V: toolserver.ProtocolVersion, Type: "tools.list", ID: "mcp-cmp"})
	if err != nil {
		t.Fatalf("marshal tools.list: %v", err)
	}
	if _, err := tsConn.Write(append(reqRaw, '\n')); err != nil {
		t.Fatalf("write tools.list: %v", err)
	}
	tsLine, err := bufio.NewReader(tsConn).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read tools.list.ok: %v", err)
	}
	var tsList toolserver.ToolsListResponse
	if err := json.Unmarshal(tsLine, &tsList); err != nil {
		t.Fatalf("decode tools.list.ok: %v", err)
	}
	tsNames := make([]string, 0, len(tsList.Tools))
	for _, td := range tsList.Tools {
		tsNames = append(tsNames, td.Name)
	}
	if !slices.Equal(tsNames, mcpNames) {
		t.Fatalf("tool server tools.list = %v, want MCP tools/list %v", tsNames, mcpNames)
	}

	// 3. present_start creates the board and returns ui:// resource URI.
	startResp := sendRPC(t, inW, reader, 3, "tools/call", map[string]any{
		"name": "present_start",
		"arguments": map[string]any{
			"doc": map[string]any{
				"version": 1,
				"title":   "Ship Plan",
				"blocks": []any{
					map[string]any{"id": "ship", "type": "approval", "prompt": "Deploy v2?"},
					map[string]any{"id": "b1", "type": "demo.badge"},
				},
			},
		},
	})
	if startResp.Error != nil {
		t.Fatalf("present_start rpc error: %+v", startResp.Error)
	}
	var callText struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(startResp.Result, &callText); err != nil {
		t.Fatalf("unmarshal present_start: %v", err)
	}
	if callText.IsError {
		t.Fatalf("present_start returned tool error: %+v", callText.Content)
	}
	var startPayload struct {
		SubjectID   string `json:"subject_id"`
		URL         string `json:"url"`
		ResourceURI string `json:"resource_uri"`
	}
	if err := json.Unmarshal([]byte(callText.Content[0].Text), &startPayload); err != nil {
		t.Fatalf("unmarshal present_start text: %v (%s)", err, callText.Content[0].Text)
	}
	if startPayload.SubjectID == "" || !strings.HasPrefix(startPayload.ResourceURI, "ui://cc-present/board/") {
		t.Fatalf("unexpected present_start payload: %+v", startPayload)
	}

	// 4. resources/templates/list advertises ui://cc-present/board/{subject_id}.
	tmplResp := sendRPC(t, inW, reader, 4, "resources/templates/list", nil)
	if tmplResp.Error != nil {
		t.Fatalf("resources/templates/list error: %+v", tmplResp.Error)
	}
	if !strings.Contains(string(tmplResp.Result), `ui://cc-present/board/{subject_id}`) {
		t.Fatalf("templates missing board template: %s", string(tmplResp.Result))
	}

	// 5. resources/read returns self-contained HTML (< 8 MiB) with snapshot + workspace pack.
	readResp := sendRPC(t, inW, reader, 5, "resources/read", map[string]any{
		"uri": startPayload.ResourceURI,
	})
	if readResp.Error != nil {
		t.Fatalf("resources/read error: %+v", readResp.Error)
	}
	var readResult struct {
		Contents []channel.ResourceContent `json:"contents"`
	}
	if err := json.Unmarshal(readResp.Result, &readResult); err != nil {
		t.Fatalf("unmarshal resources/read: %v", err)
	}
	if len(readResult.Contents) != 1 {
		t.Fatalf("contents len = %d, want 1", len(readResult.Contents))
	}
	rc := readResult.Contents[0]
	if rc.MimeType != channel.MCPAppMIMEType {
		t.Fatalf("mimeType = %q, want %q", rc.MimeType, channel.MCPAppMIMEType)
	}
	if len(rc.Text) >= mcpapp.MaxHTMLBytes {
		t.Fatalf("HTML payload size %d >= %d", len(rc.Text), mcpapp.MaxHTMLBytes)
	}
	for _, want := range []string{"window.__CC_PRESENT_MCP_APP__", "Ship Plan", ".demo-badge{font-weight:700;}", "cc-present-spa"} {
		if !strings.Contains(rc.Text, want) {
			t.Fatalf("MCP App HTML missing %q", want)
		}
	}

	// 6. present_interact records decision + submit into the shared SQLite event log and returns prefill_message.
	decResp := sendRPC(t, inW, reader, 6, "tools/call", map[string]any{
		"name": "present_interact",
		"arguments": map[string]any{
			"subject_id": startPayload.SubjectID,
			"type":       "decision.created",
			"payload":    map[string]any{"nonce": "n-dec", "blockId": "ship", "verdict": "approved", "note": "ship it"},
		},
	})
	if decResp.Error != nil || strings.Contains(string(decResp.Result), `"isError":true`) {
		t.Fatalf("present_interact(decision) error: resp=%s err=%+v", string(decResp.Result), decResp.Error)
	}
	subResp := sendRPC(t, inW, reader, 7, "tools/call", map[string]any{
		"name": "present_interact",
		"arguments": map[string]any{
			"subject_id": startPayload.SubjectID,
			"type":       "submit",
			"payload":    map[string]any{"nonce": "n-sub", "revision": 0},
		},
	})
	if subResp.Error != nil {
		t.Fatalf("present_interact(submit) error: %+v", subResp.Error)
	}
	var subContent struct {
		Content []struct{ Text string } `json:"content"`
		IsError bool                    `json:"isError"`
	}
	if err := json.Unmarshal(subResp.Result, &subContent); err != nil {
		t.Fatalf("unmarshal submit response: %v", err)
	}
	if subContent.IsError || !strings.Contains(subContent.Content[0].Text, "prefill_message") || !strings.Contains(subContent.Content[0].Text, "Submitted cc-present board") {
		t.Fatalf("unexpected submit response: %+v", subContent)
	}

	// 7. present_outcomes and present_board_state both reflect the persisted SQLite decision.
	outResp := sendRPC(t, inW, reader, 8, "tools/call", map[string]any{
		"name":      "present_outcomes",
		"arguments": map[string]any{},
	})
	var outContent struct {
		Content []struct{ Text string } `json:"content"`
		IsError bool                    `json:"isError"`
	}
	if err := json.Unmarshal(outResp.Result, &outContent); err != nil {
		t.Fatalf("unmarshal present_outcomes: %v", err)
	}
	if outResp.Error != nil || outContent.IsError || !strings.Contains(outContent.Content[0].Text, `"approved"`) {
		t.Fatalf("present_outcomes missing persisted decision: %+v (err=%v)", outContent, outResp.Error)
	}

	stateResp := sendRPC(t, inW, reader, 9, "tools/call", map[string]any{
		"name":      "present_board_state",
		"arguments": map[string]any{"subject_id": startPayload.SubjectID},
	})
	var stateContent struct {
		Content []struct{ Text string } `json:"content"`
		IsError bool                    `json:"isError"`
	}
	if err := json.Unmarshal(stateResp.Result, &stateContent); err != nil {
		t.Fatalf("unmarshal present_board_state: %v", err)
	}
	if stateResp.Error != nil || stateContent.IsError || !strings.Contains(stateContent.Content[0].Text, `"Ship Plan"`) {
		t.Fatalf("present_board_state missing board snapshot: %+v (err=%v)", stateContent, stateResp.Error)
	}

	// 8. present_update_block, present_reply, present_push, and present_close work cleanly.
	for id, call := range []struct {
		name string
		args map[string]any
	}{
		{"present_update_block", map[string]any{"block": map[string]any{"id": "note", "type": "markdown", "md": "Updated"}}},
		{"present_reply", map[string]any{"block_id": "ship", "body": "Rolling out now."}},
		{"present_push", map[string]any{"doc": map[string]any{"version": 1, "title": "Round 2", "blocks": []any{map[string]any{"id": "done", "type": "markdown", "md": "All set"}}}}},
		{"present_close", map[string]any{}},
	} {
		resp := sendRPC(t, inW, reader, 10+id, "tools/call", map[string]any{
			"name":      call.name,
			"arguments": call.args,
		})
		if resp.Error != nil || strings.Contains(string(resp.Result), `"isError":true`) {
			t.Fatalf("%s failed: resp=%s err=%+v", call.name, string(resp.Result), resp.Error)
		}
	}

	// Verify daemon directly confirms closed state in SQLite.
	raw, err := ccd.NewClient(spec)
	if err != nil {
		t.Fatalf("open daemon client: %v", err)
	}
	defer func() { _ = raw.Close() }()
	cl := ccdaemon.NewClient(raw)
	finalSnap, err := cl.Snapshot(ctx, "cursor-conv-1", dir, 0, startPayload.SubjectID)
	if err != nil {
		t.Fatalf("final Snapshot: %v", err)
	}
	var finalState state.State
	if err := json.Unmarshal(finalSnap.State, &finalState); err != nil {
		t.Fatalf("unmarshal final snapshot: %v", err)
	}
	if !finalState.Interactions.Closed.Value {
		t.Fatal("expected board to be closed after present_close")
	}
}

func TestCloudSteerSinkDelivery(t *testing.T) {
	ctx := context.Background()
	sock := startFakeCursorAgentSocket(t, "bc-steer-test-42")
	authVal := strings.Join([]string{"cursor", "steer", "unit"}, "-")
	t.Setenv(delivery.CursorAgentSocketEnv, sock)
	t.Setenv(delivery.CursorAPIKeyEnv, authVal)

	var gotPath, gotAuth string
	var gotBody map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer api.Close()

	bcID, err := delivery.ReadCursorAgentID(ctx, sock)
	if err != nil {
		t.Fatalf("ReadCursorAgentID: %v", err)
	}
	if bcID != "bc-steer-test-42" {
		t.Fatalf("bcID = %q, want bc-steer-test-42", bcID)
	}

	sink, err := delivery.NewCursorCloudSteerSink(ctx, delivery.CursorCloudSteerConfig{
		AgentID:      bcID,
		BaseURL:      api.URL,
		HTTPClient:   api.Client(),
		Filter:       isCloudSteerActionable,
		FormatPrompt: formatCloudSteerPrompt,
	})
	if err != nil {
		t.Fatalf("NewCursorCloudSteerSink: %v", err)
	}

	// Non-actionable events are filtered out cleanly without calling the API.
	if err := sink.Deliver(ctx, delivery.Event{
		SubjectID: "board-1",
		Type:      "decision.created",
		Data:      `{"blockId":"ship","verdict":"approved"}`,
	}); err != nil {
		t.Fatalf("Deliver(decision): %v", err)
	}
	if gotPath != "" {
		t.Fatalf("non-actionable event unexpectedly hit %q", gotPath)
	}

	// Actionable submit delivers via POST /v1/agents/{bcId}/runs with delivery="steer".
	if err := sink.Deliver(ctx, delivery.Event{
		SubjectID: "board-1",
		Seq:       7,
		Type:      "submit",
		Data:      `{"revision":0}`,
	}); err != nil {
		t.Fatalf("Deliver(submit): %v", err)
	}
	if gotPath != "/v1/agents/bc-steer-test-42/runs" {
		t.Fatalf("API path = %q, want /v1/agents/bc-steer-test-42/runs", gotPath)
	}
	if gotAuth != "Bearer "+authVal {
		t.Fatalf("Authorization = %q, want Bearer %s", gotAuth, authVal)
	}
	if gotBody["delivery"] != delivery.DeliverySteer {
		t.Fatalf("delivery = %v, want %q", gotBody["delivery"], delivery.DeliverySteer)
	}
	promptObj, _ := gotBody["prompt"].(map[string]any)
	prompt, _ := promptObj["text"].(string)
	if !strings.Contains(prompt, "cc-present outcomes") {
		t.Fatalf("prompt = %#v, want cc-present outcomes guidance", gotBody["prompt"])
	}
}
