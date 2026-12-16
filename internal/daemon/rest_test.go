package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	ccevent "github.com/yasyf/cc-interact/event"
	"github.com/yasyf/cc-interact/sse"
	ccstore "github.com/yasyf/cc-interact/store"

	"github.com/yasyf/cc-present/internal/assets"
	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/packs"
)

const seedDoc = `{"version":1,"title":"T","blocks":[
  {"id":"a1","type":"approval"},
  {"id":"a2","type":"approval"},
  {"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"code","lang":"go","code":"x"}},{"id":"o2","label":"B"}]},
  {"id":"ch2","type":"choice","multi":true,"options":[{"id":"m1","label":"A"},{"id":"m2","label":"B"}]},
  {"id":"in1","type":"input","label":"Name"},
  {"id":"t1","type":"triage","items":[{"id":"i1","label":"A","visual":{"id":"tv1","type":"code","lang":"go","code":"x"}}]}
]}`

// draftTriageDoc seeds a draft and two triage blocks (one forbidding notes) for
// the annotation and triage interaction tests. The d1 line anchors are real
// anchor.Of hashes: "Intro line."=dy65, "Second line here."=anp5, "Third and
// final."=xr17.
const draftTriageDoc = `{"version":1,"title":"T","blocks":[
  {"id":"d1","type":"draft","lang":"markdown","text":"Intro line.\nSecond line here.\nThird and final."},
  {"id":"tr1","type":"triage","items":[{"id":"i1","label":"First"},{"id":"i2","label":"Second"}]},
  {"id":"trn","type":"triage","allowNotes":false,"items":[{"id":"j1","label":"NoNotes"}]},
  {"id":"a1","type":"approval"}
]}`

const feedbackTargetsDoc = `{"version":1,"title":"T","blocks":[
  {"id":"s1","type":"section","title":"S"},
  {"id":"c1","type":"card","children":[{"id":"cm1","type":"markdown","md":"child"}]},
  {"id":"m1","type":"markdown","md":"top"},
  {"id":"in1","type":"input","label":"Name"},
  {"id":"d1","type":"draft","lang":"markdown","text":"Intro line."},
  {"id":"t1","type":"triage","items":[{"id":"i1","label":"A"}]},
  {"id":"cal1","type":"example.callout","tone":"warn"},
  {"id":"ch1","type":"choice","options":[{"id":"o1","label":"A","visual":{"id":"v1","type":"code","lang":"go","code":"x"}}]}
]}`

type restHarness struct {
	rs *restServer
	cc *ccstore.Store
	id string
}

func newRestHarness(t *testing.T) *restHarness {
	return newRestHarnessWith(t, seedDoc, emptyPackLoader(t))
}

// emptyPackLoader is a loader over no dev dirs with an isolated Claude config dir,
// so a test never scans the developer's real installed plugins.
func emptyPackLoader(t *testing.T) *packs.Loader {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	return packs.NewLoader(t.Context(), nil, nil)
}

func newRestHarnessWith(t *testing.T, docJSON string, loader *packs.Loader) *restHarness {
	t.Helper()
	cc, err := ccstore.Open(context.Background(), t.TempDir()+"/t.db", ccstore.Schema{})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	ast := assets.New(t.TempDir())
	if err := ast.Prepare(); err != nil {
		t.Fatalf("prepare assets: %v", err)
	}
	rs := &restServer{
		db:     cc.DB,
		append: cc.AppendEvent,
		resolve: func(ctx context.Context, ref string) (string, bool, error) {
			var id string
			err := cc.DB().QueryRowContext(ctx, `SELECT id FROM subjects WHERE id=? OR slug=?`, ref, ref).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return "", false, nil
			}
			return id, err == nil, err
		},
		assets: ast,
		packs:  loader,
		// The real scoped static handler over a stub shell, so fallthrough tests
		// distinguish an honest 404 from the SPA index answering everything.
		static: sse.StaticHandler(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html>shell</html>")}}),
	}
	subs := ccstore.NewSubjectStore(cc.DB())
	sub, err := subs.Create(context.Background(), "sub1", "board--abcd0000", "s1", "/repo", 100, "open")
	if err != nil {
		t.Fatalf("create subject: %v", err)
	}
	if _, err := cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: sub.ID, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: injectIdentity(EventDocReplaced, docReplacedPayload(json.RawMessage(docJSON), 1, nil, nil, Writer{})),
	}); err != nil {
		t.Fatalf("seed doc: %v", err)
	}
	return &restHarness{rs: rs, cc: cc, id: sub.ID}
}

func (h *restHarness) post(t *testing.T, bodyJSON string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/interactions", strings.NewReader(bodyJSON))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.rs.handleInteractions(w, req)
	return w
}

// TestInteractionContentTypeGate proves the CSRF hardening: the preflight-free
// "simple" content types a hostile localhost page can POST are refused with 415
// before any body handling, while application/json (with or without a charset
// parameter) proceeds.
func TestInteractionContentTypeGate(t *testing.T) {
	const body = `{"subject":"board--abcd0000","nonce":"ct1","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved"}}`
	tests := []struct {
		name        string
		contentType string
		wantCode    int
	}{
		{"text/plain rejected", "text/plain", http.StatusUnsupportedMediaType},
		{"form-urlencoded rejected", "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
		{"missing content type rejected", "", http.StatusUnsupportedMediaType},
		{"json accepted", "application/json", http.StatusOK},
		{"json with charset accepted", "application/json; charset=utf-8", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRestHarness(t)
			req := httptest.NewRequest(http.MethodPost, "/api/interactions", strings.NewReader(body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			w := httptest.NewRecorder()
			h.rs.handleInteractions(w, req)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", w.Code, tt.wantCode, w.Body.String())
			}
			if tt.wantCode == http.StatusUnsupportedMediaType && !strings.Contains(w.Body.String(), "application/json") {
				t.Fatalf("body = %q, want Content-Type complaint", w.Body.String())
			}
		})
	}
}

func TestInteractionValidation(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantCode int
		wantErr  string
	}{
		{"valid decision", `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved"}}`, 200, ""},
		{"valid choice", `{"subject":"board--abcd0000","nonce":"n2","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o1"]}}`, 200, ""},
		{"valid input", `{"subject":"board--abcd0000","nonce":"n3","interaction":{"type":"input.submitted","blockId":"in1","text":"Ada"}}`, 200, ""},
		{"valid submit", `{"subject":"board--abcd0000","nonce":"s1","interaction":{"type":"submit","revision":1}}`, 200, ""},
		{"submit before any doc.replaced seen", `{"subject":"board--abcd0000","nonce":"s2","interaction":{"type":"submit","revision":0}}`, 200, ""},
		{"submit future revision", `{"subject":"board--abcd0000","nonce":"s3","interaction":{"type":"submit","revision":999999}}`, 400, "does not exist"},
		{"submit negative revision", `{"subject":"board--abcd0000","nonce":"s4","interaction":{"type":"submit","revision":-1}}`, 400, "does not exist"},
		{"unknown block", `{"subject":"board--abcd0000","nonce":"n4","interaction":{"type":"decision.created","blockId":"zzz","verdict":"approved"}}`, 400, "unknown block"},
		{"decision on visual points to choice", `{"subject":"board--abcd0000","nonce":"visual-decision","interaction":{"type":"decision.created","blockId":"v1","verdict":"approved"}}`, 400, `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`},
		{"selection on visual points to choice", `{"subject":"board--abcd0000","nonce":"visual-choice","interaction":{"type":"choice.selected","blockId":"v1","optionIds":["o1"]}}`, 400, `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`},
		{"input on visual points to choice", `{"subject":"board--abcd0000","nonce":"visual-input","interaction":{"type":"input.submitted","blockId":"v1","text":"x"}}`, 400, `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`},
		{"pack interaction on visual points to choice", `{"subject":"board--abcd0000","nonce":"visual-pack","interaction":{"type":"pack.interaction","blockId":"v1","payload":{}}}`, 400, `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`},
		{"feedback on visual points to choice", `{"subject":"board--abcd0000","nonce":"visual-feedback","interaction":{"type":"feedback.created","blockId":"v1","text":"x"}}`, 400, `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`},
		{"decision on triage visual points to triage", `{"subject":"board--abcd0000","nonce":"triage-visual-decision","interaction":{"type":"decision.created","blockId":"tv1","verdict":"approved"}}`, 400, `block "tv1" is the visual of item "i1" on triage "t1"; address the triage`},
		{"wrong kind", `{"subject":"board--abcd0000","nonce":"n5","interaction":{"type":"decision.created","blockId":"ch1","verdict":"approved"}}`, 400, "not an approval"},
		{"bad verdict", `{"subject":"board--abcd0000","nonce":"n6","interaction":{"type":"decision.created","blockId":"a2","verdict":"maybe"}}`, 400, "invalid verdict"},
		{"unknown choice option", `{"subject":"board--abcd0000","nonce":"n7","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o9"]}}`, 400, "no option"},
		{"single-select overload", `{"subject":"board--abcd0000","nonce":"n8","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o1","o2"]}}`, 400, "single-select"},
		{"decision note accepted", `{"subject":"board--abcd0000","nonce":"n10","interaction":{"type":"decision.created","blockId":"a1","verdict":"approved","note":"x"}}`, 200, ""},
		{"oversized decision note", `{"subject":"board--abcd0000","nonce":"n12","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved","note":"` + strings.Repeat("a", maxHumanTextBytes+1) + `"}}`, 400, "exceeds"},
		{"oversized input text", `{"subject":"board--abcd0000","nonce":"n14","interaction":{"type":"input.submitted","blockId":"in1","text":"` + strings.Repeat("a", maxHumanTextBytes+1) + `"}}`, 400, "exceeds"},
		{"duplicate optionIds", `{"subject":"board--abcd0000","nonce":"n13","interaction":{"type":"choice.selected","blockId":"ch2","optionIds":["m1","m1"]}}`, 400, "more than once"},
		{"missing nonce", `{"subject":"board--abcd0000","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved"}}`, 400, "nonce"},
		{"unknown subject", `{"subject":"nope","nonce":"n11","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved"}}`, 404, "unknown subject"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRestHarness(t)
			w := h.post(t, tt.body)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", w.Code, tt.wantCode, w.Body.String())
			}
			if tt.wantErr != "" && !strings.Contains(w.Body.String(), tt.wantErr) {
				t.Fatalf("body = %q, want %q", w.Body.String(), tt.wantErr)
			}
		})
	}
}

func TestInteractionChoiceOtherAndFeedback(t *testing.T) {
	tests := []struct {
		name             string
		body             string
		wantCode         int
		wantErr          string
		checkChoice      bool
		wantOptionIDs    []string
		wantOther        string
		wantOtherPresent bool
	}{
		{
			name:     "single-select pick and other rejected",
			body:     `{"subject":"board--abcd0000","nonce":"other1","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o1"],"other":"custom"}}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "single-select",
		},
		{
			name:             "other-only accepted and trimmed",
			body:             `{"subject":"board--abcd0000","nonce":"other2","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":[],"other":"  custom  "}}`,
			wantCode:         http.StatusOK,
			checkChoice:      true,
			wantOptionIDs:    []string{},
			wantOther:        "custom",
			wantOtherPresent: true,
		},
		{
			name:             "multi-select pick and other accepted",
			body:             `{"subject":"board--abcd0000","nonce":"other-multi","interaction":{"type":"choice.selected","blockId":"ch2","optionIds":["m1"],"other":"custom"}}`,
			wantCode:         http.StatusOK,
			checkChoice:      true,
			wantOptionIDs:    []string{"m1"},
			wantOther:        "custom",
			wantOtherPresent: true,
		},
		{
			name:     "oversized other rejected",
			body:     `{"subject":"board--abcd0000","nonce":"other3","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":[],"other":"` + strings.Repeat("a", maxHumanTextBytes+1) + `"}}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "exceeds",
		},
		{
			name:          "whitespace-only other treated as absent",
			body:          `{"subject":"board--abcd0000","nonce":"other4","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o1"],"other":" \t\n "}}`,
			wantCode:      http.StatusOK,
			checkChoice:   true,
			wantOptionIDs: []string{"o1"},
		},
		{
			name:          "zero-width-only other treated as absent",
			body:          `{"subject":"board--abcd0000","nonce":"other5","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o1"],"other":"\u200b\u200b"}}`,
			wantCode:      http.StatusOK,
			checkChoice:   true,
			wantOptionIDs: []string{"o1"},
		},
		{
			name:     "format-char-only feedback rejected",
			body:     `{"subject":"board--abcd0000","nonce":"feedback-cf","interaction":{"type":"feedback.created","blockId":"ch1","text":"\u200d\ufeff"}}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "feedback requires text",
		},
		{
			name:     "feedback on choice accepted",
			body:     `{"subject":"board--abcd0000","nonce":"feedback1","interaction":{"type":"feedback.created","blockId":"ch1","text":"try another option"}}`,
			wantCode: http.StatusOK,
		},
		{
			name:     "oversized feedback rejected",
			body:     `{"subject":"board--abcd0000","nonce":"feedback-big","interaction":{"type":"feedback.created","blockId":"ch1","text":"` + strings.Repeat("a", maxHumanTextBytes+1) + `"}}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "exceeds",
		},
		{
			name:     "feedback on unknown block rejected",
			body:     `{"subject":"board--abcd0000","nonce":"feedback2","interaction":{"type":"feedback.created","blockId":"zzz","text":"hello"}}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "unknown block",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRestHarness(t)
			w := h.post(t, tt.body)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", w.Code, tt.wantCode, w.Body.String())
			}
			if tt.wantErr != "" && !strings.Contains(w.Body.String(), tt.wantErr) {
				t.Fatalf("body = %q, want %q", w.Body.String(), tt.wantErr)
			}
			if !tt.checkChoice {
				return
			}
			events, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(events) != 2 {
				t.Fatalf("events = %d, want 2", len(events))
			}
			var payload struct {
				OptionIDs []string `json:"optionIds"`
				Other     *string  `json:"other"`
			}
			if err := json.Unmarshal(events[1].Payload, &payload); err != nil {
				t.Fatalf("decode payload: %v", err)
			}
			if len(payload.OptionIDs) != len(tt.wantOptionIDs) {
				t.Fatalf("optionIds = %v, want %v", payload.OptionIDs, tt.wantOptionIDs)
			}
			for i := range payload.OptionIDs {
				if payload.OptionIDs[i] != tt.wantOptionIDs[i] {
					t.Fatalf("optionIds = %v, want %v", payload.OptionIDs, tt.wantOptionIDs)
				}
			}
			if (payload.Other != nil) != tt.wantOtherPresent {
				t.Fatalf("other present = %t, want %t", payload.Other != nil, tt.wantOtherPresent)
			}
			if payload.Other != nil && *payload.Other != tt.wantOther {
				t.Fatalf("other = %q, want %q", *payload.Other, tt.wantOther)
			}
		})
	}
}

func TestInteractionFeedbackAnyBlock(t *testing.T) {
	const submit = `{"subject":"board--abcd0000","nonce":"sub","interaction":{"type":"submit","revision":1}}`
	tests := []struct {
		name     string
		prior    string
		blockID  string
		wantCode int
		wantErr  string
	}{
		{name: "card", blockID: "c1", wantCode: http.StatusOK},
		{name: "card child markdown", blockID: "cm1", wantCode: http.StatusOK},
		{name: "top-level markdown", blockID: "m1", wantCode: http.StatusOK},
		{name: "input", blockID: "in1", wantCode: http.StatusOK},
		{name: "draft", blockID: "d1", wantCode: http.StatusOK},
		{name: "triage", blockID: "t1", wantCode: http.StatusOK},
		{name: "section", blockID: "s1", wantCode: http.StatusOK},
		{name: "non-interactive pack block", blockID: "cal1", wantCode: http.StatusOK},
		{
			name:     "option visual rejected",
			blockID:  "v1",
			wantCode: http.StatusBadRequest,
			wantErr:  `block "v1" is the visual of option "o1" on choice "ch1"; address the choice`,
		},
		{
			name:     "closed-round block rejected",
			prior:    submit,
			blockID:  "m1",
			wantCode: http.StatusBadRequest,
			wantErr:  `block "m1" belongs to closed round 1`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRestHarnessWith(t, feedbackTargetsDoc, packLoader(t, writePackTree(t)))
			if tt.prior != "" {
				if w := h.post(t, tt.prior); w.Code != http.StatusOK {
					t.Fatalf("prior status = %d, want 200 (body %q)", w.Code, w.Body.String())
				}
			}
			w := h.post(t, fmt.Sprintf(`{"subject":"board--abcd0000","nonce":"fb","interaction":{"type":"feedback.created","id":"f1","blockId":%q,"text":"a note"}}`, tt.blockID))
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", w.Code, tt.wantCode, w.Body.String())
			}
			if tt.wantCode != http.StatusOK {
				if got := strings.TrimSpace(w.Body.String()); got != tt.wantErr {
					t.Fatalf("body = %q, want %q", got, tt.wantErr)
				}
				return
			}
			events, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(events) != 2 {
				t.Fatalf("events = %d, want 2", len(events))
			}
			if events[1].Type != EventFeedbackCreated {
				t.Fatalf("event type = %q, want %q", events[1].Type, EventFeedbackCreated)
			}
			var payload struct {
				ID      string `json:"id"`
				BlockID string `json:"blockId"`
				Text    string `json:"text"`
			}
			if err := json.Unmarshal(events[1].Payload, &payload); err != nil {
				t.Fatalf("decode payload: %v", err)
			}
			if payload.ID != "f1" || payload.BlockID != tt.blockID || payload.Text != "a note" {
				t.Fatalf("payload = %+v, want id f1, blockId %s, text %q", payload, tt.blockID, "a note")
			}
		})
	}
}

func TestInteractionTooLarge(t *testing.T) {
	h := newRestHarness(t)
	body := `{"subject":"board--abcd0000","nonce":"big","interaction":{"type":"input.submitted","blockId":"in1","text":"` +
		strings.Repeat("a", maxInteractionBytes) + `"}}`
	w := h.post(t, body)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413 (body %q)", w.Code, w.Body.String())
	}
	// The log is untouched: only the seed doc.replaced remains, no interaction.
	all, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("events = %d, want 1 (oversized interaction not persisted)", len(all))
	}
}

func TestInteractionClosed(t *testing.T) {
	h := newRestHarness(t)
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventPresentClosed,
		Payload: injectIdentity(EventPresentClosed, json.RawMessage("{}")),
	}); err != nil {
		t.Fatalf("close: %v", err)
	}
	w := h.post(t, `{"subject":"board--abcd0000","nonce":"nz","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved"}}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body %q)", w.Code, w.Body.String())
	}
}

func TestInteractionClosedRound(t *testing.T) {
	h := newRestHarness(t)
	// Submit round 1 (its seed blocks carry the current round, so it is dirty):
	// this closes round 1 and advances to round 2.
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"sub","interaction":{"type":"submit","revision":1}}`); w.Code != http.StatusOK {
		t.Fatalf("submit status = %d (%s)", w.Code, w.Body.String())
	}
	// Upsert a fresh block for round 2; the seed blocks keep their round-1 stamp,
	// so the document now holds both a closed-round and a current-round block.
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
		Payload: injectIdentity(EventBlockUpserted, blockUpsertedPayload(json.RawMessage(`{"id":"b2","type":"approval"}`), "", Writer{})),
	}); err != nil {
		t.Fatalf("upsert round-2 block: %v", err)
	}
	// A decision on a round-1 block is rejected as belonging to a closed round.
	w := h.post(t, `{"subject":"board--abcd0000","nonce":"cr1","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved"}}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("closed-round status = %d, want 400 (body %q)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "closed round") {
		t.Fatalf("body = %q, want 'closed round'", w.Body.String())
	}
	// A decision on the current-round block still passes.
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"cr2","interaction":{"type":"decision.created","blockId":"b2","verdict":"approved"}}`); w.Code != http.StatusOK {
		t.Fatalf("current-round status = %d, want 200 (body %q)", w.Code, w.Body.String())
	}
}

func TestInteractionReUpsertedBlockNewRound(t *testing.T) {
	h := newRestHarness(t)
	// Submit round 1; every seed block freezes into the closed round.
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"sub","interaction":{"type":"submit","revision":1}}`); w.Code != http.StatusOK {
		t.Fatalf("submit status = %d (%s)", w.Code, w.Body.String())
	}
	// The agent re-upserts a1, restamping it into the new current round — the
	// explicit carry mechanism now that round.started no longer carries ids.
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
		Payload: injectIdentity(EventBlockUpserted, blockUpsertedPayload(json.RawMessage(`{"id":"a1","type":"approval"}`), "", Writer{})),
	}); err != nil {
		t.Fatalf("re-upsert a1: %v", err)
	}
	// The re-upserted block rides in the current round, so it still accepts input.
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"cur","interaction":{"type":"decision.created","blockId":"a1","verdict":"approved"}}`); w.Code != http.StatusOK {
		t.Fatalf("re-upserted-block status = %d, want 200 (body %q)", w.Code, w.Body.String())
	}
	// A sibling left untouched stays frozen in the closed round.
	w := h.post(t, `{"subject":"board--abcd0000","nonce":"frz","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved"}}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("closed-round status = %d, want 400 (body %q)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "closed round") {
		t.Fatalf("body = %q, want 'closed round'", w.Body.String())
	}
}

func TestInteractionDedup(t *testing.T) {
	h := newRestHarness(t)
	const b = `{"subject":"board--abcd0000","nonce":"same","interaction":{"type":"decision.created","blockId":"a2","verdict":"approved"}}`
	first := seqOf(t, h.post(t, b))
	second := seqOf(t, h.post(t, b))
	if first != second {
		t.Fatalf("dedup seq mismatch: %d vs %d", first, second)
	}
	all, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range all {
		if e.Type == EventDecisionCreated {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("got %d decision.created, want 1 (deduped)", n)
	}
}

func TestInteractionDuplicateFeedbackID(t *testing.T) {
	h := newRestHarness(t)
	first := `{"subject":"board--abcd0000","nonce":"fb1","interaction":{"type":"feedback.created","blockId":"ch1","text":"first","id":"f1"}}`
	if w := h.post(t, first); w.Code != http.StatusOK {
		t.Fatalf("first feedback status = %d (%s)", w.Code, w.Body.String())
	}
	// A fresh request (new nonce) reusing the id already on the thread collides
	// with the key the browser lists feedback under, and is rejected.
	dup := `{"subject":"board--abcd0000","nonce":"fb2","interaction":{"type":"feedback.created","blockId":"ch1","text":"second","id":"f1"}}`
	w := h.post(t, dup)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("duplicate feedback id status = %d, want 400 (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "already exists") {
		t.Fatalf("body = %q, want 'already exists'", w.Body.String())
	}
	all, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range all {
		if e.Type == EventFeedbackCreated {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("got %d feedback.created, want 1 (duplicate rejected)", n)
	}
}

func TestAssetRoundTrip(t *testing.T) {
	h := newRestHarness(t)
	payload := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 16)...)

	req := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	h.rs.handlePutAsset(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("put status = %d (%s)", w.Code, w.Body.String())
	}
	var put struct{ Asset, Sha string }
	if err := json.Unmarshal(w.Body.Bytes(), &put); err != nil {
		t.Fatalf("decode put: %v", err)
	}
	if put.Asset != "asset:"+assets.SHA(payload) {
		t.Fatalf("asset ref = %q", put.Asset)
	}

	greq := httptest.NewRequest(http.MethodGet, "/assets/"+put.Sha, nil)
	greq.SetPathValue("sha", put.Sha)
	gw := httptest.NewRecorder()
	h.rs.handleGetAsset(gw, greq)
	if gw.Code != http.StatusOK {
		t.Fatalf("get status = %d", gw.Code)
	}
	if !bytes.Equal(gw.Body.Bytes(), payload) {
		t.Fatal("get bytes mismatch")
	}
	if cc := gw.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("cache-control = %q, want immutable", cc)
	}
	if ct := gw.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content-type = %q, want image/png", ct)
	}
}

func TestAssetRejectsNonImage(t *testing.T) {
	h := newRestHarness(t)
	req := httptest.NewRequest(http.MethodPost, "/api/assets",
		strings.NewReader("<!doctype html><script>fetch('/api/interactions')</script>"))
	req.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	h.rs.handlePutAsset(w, req)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415 (body %q)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "not an image, video, or snippet") {
		t.Fatalf("body = %q, want 'not an image, video, or snippet'", w.Body.String())
	}
}

// TestAssetContentTypeGate proves the CSRF hardening on the raw upload: the
// preflight-free "simple" content types are refused with 415 even when the body
// is a real image, while the CLI's application/octet-stream and an explicit
// image type proceed.
func TestAssetContentTypeGate(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 16)...)
	tests := []struct {
		name        string
		contentType string
		wantCode    int
	}{
		{"text/plain rejected", "text/plain", http.StatusUnsupportedMediaType},
		{"form-urlencoded rejected", "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
		{"multipart rejected", "multipart/form-data; boundary=x", http.StatusUnsupportedMediaType},
		{"missing content type rejected", "", http.StatusUnsupportedMediaType},
		{"octet-stream accepted", "application/octet-stream", http.StatusOK},
		{"image type accepted", "image/png", http.StatusOK},
		{"video type accepted", "video/mp4", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRestHarness(t)
			req := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(png))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			w := httptest.NewRecorder()
			h.rs.handlePutAsset(w, req)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", w.Code, tt.wantCode, w.Body.String())
			}
		})
	}
}

func TestAssetCap(t *testing.T) {
	h := newRestHarness(t)
	req := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(bytes.Repeat([]byte{1}, assets.MaxBytes+1)))
	req.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	h.rs.handlePutAsset(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", w.Code)
	}
}

func TestAssetVideoRangeRequests(t *testing.T) {
	h := newRestHarness(t)
	payload := append([]byte{
		0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00, 'm', 'p', '4', '1',
	}, []byte("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")...)

	putReq := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(payload))
	putReq.Header.Set("Content-Type", "video/mp4")
	putW := httptest.NewRecorder()
	h.rs.handlePutAsset(putW, putReq)
	if putW.Code != http.StatusOK {
		t.Fatalf("put status = %d (%s)", putW.Code, putW.Body.String())
	}
	var put struct{ Asset, Sha string }
	if err := json.Unmarshal(putW.Body.Bytes(), &put); err != nil {
		t.Fatalf("decode put: %v", err)
	}

	mux := h.mux()

	fullReq := httptest.NewRequest(http.MethodGet, "/assets/"+put.Sha, nil)
	fullW := httptest.NewRecorder()
	mux.ServeHTTP(fullW, fullReq)
	if fullW.Code != http.StatusOK {
		t.Fatalf("full status = %d, want 200", fullW.Code)
	}
	if ct := fullW.Header().Get("Content-Type"); ct != "video/mp4" {
		t.Fatalf("content-type = %q, want video/mp4", ct)
	}
	if ar := fullW.Header().Get("Accept-Ranges"); ar != "bytes" {
		t.Fatalf("accept-ranges = %q, want bytes", ar)
	}
	if !bytes.Equal(fullW.Body.Bytes(), payload) {
		t.Fatal("full body mismatch")
	}

	partReq := httptest.NewRequest(http.MethodGet, "/assets/"+put.Sha, nil)
	partReq.Header.Set("Range", "bytes=10-29")
	partW := httptest.NewRecorder()
	mux.ServeHTTP(partW, partReq)
	if partW.Code != http.StatusPartialContent {
		t.Fatalf("partial status = %d, want 206", partW.Code)
	}
	wantCR := fmt.Sprintf("bytes 10-29/%d", len(payload))
	if cr := partW.Header().Get("Content-Range"); cr != wantCR {
		t.Fatalf("content-range = %q, want %q", cr, wantCR)
	}
	if !bytes.Equal(partW.Body.Bytes(), payload[10:30]) {
		t.Fatalf("partial body = %q, want %q", partW.Body.Bytes(), payload[10:30])
	}

	tailReq := httptest.NewRequest(http.MethodGet, "/assets/"+put.Sha, nil)
	tailReq.Header.Set("Range", fmt.Sprintf("bytes=%d-", len(payload)-10))
	tailW := httptest.NewRecorder()
	mux.ServeHTTP(tailW, tailReq)
	if tailW.Code != http.StatusPartialContent {
		t.Fatalf("tail status = %d, want 206", tailW.Code)
	}
	if !bytes.Equal(tailW.Body.Bytes(), payload[len(payload)-10:]) {
		t.Fatalf("tail body mismatch")
	}

	badReq := httptest.NewRequest(http.MethodGet, "/assets/"+put.Sha, nil)
	badReq.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", len(payload)+10, len(payload)+20))
	badW := httptest.NewRecorder()
	mux.ServeHTTP(badW, badReq)
	if badW.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("bad range status = %d, want 416", badW.Code)
	}
}

// mux builds the full REST mux so a test can exercise route precedence: an
// unknown /api path and an unknown /assets path both 404 rather than reaching
// the SPA shell.
func (h *restHarness) mux() http.Handler {
	mux := http.NewServeMux()
	h.rs.routes(mux)
	return mux
}

func TestAssetGetUnknownFallsThrough(t *testing.T) {
	h := newRestHarness(t)
	sha := strings.Repeat("a", 64)
	req := httptest.NewRequest(http.MethodGet, "/assets/"+sha, nil)
	w := httptest.NewRecorder()
	h.mux().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (unknown asset 404s through the mux)", w.Code)
	}
}

func TestHealthEndpoint(t *testing.T) {
	h := newRestHarness(t)
	h.rs.version = "9.9.9"
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	w := httptest.NewRecorder()
	h.mux().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var got struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if got.Version != "9.9.9" {
		t.Errorf("version = %q, want 9.9.9", got.Version)
	}
}

func TestAPICatchAll404(t *testing.T) {
	h := newRestHarness(t)
	req := httptest.NewRequest(http.MethodGet, "/api/nope", nil)
	w := httptest.NewRecorder()
	h.mux().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (unknown /api path)", w.Code)
	}
}

func seqOf(t *testing.T, w *httptest.ResponseRecorder) int64 {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", w.Code, w.Body.String())
	}
	var out struct {
		Seq int64 `json:"seq"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode seq: %v", err)
	}
	return out.Seq
}

func TestInteractionDraftTriageValidation(t *testing.T) {
	bigText := strings.Repeat("a", maxHumanTextBytes+1)
	tests := []struct {
		name     string
		body     string
		wantCode int
		wantErr  string
	}{
		{"valid annotation", `{"subject":"board--abcd0000","nonce":"an1","interaction":{"type":"annotation.created","blockId":"d1","anchor":"2#anp5","text":"needs a source"}}`, 200, ""},
		{"annotation on non-draft", `{"subject":"board--abcd0000","nonce":"an2","interaction":{"type":"annotation.created","blockId":"tr1","anchor":"2#anp5","text":"x"}}`, 400, "not a draft"},
		{"annotation unknown block", `{"subject":"board--abcd0000","nonce":"an3","interaction":{"type":"annotation.created","blockId":"zzz","anchor":"2#anp5","text":"x"}}`, 400, "unknown block"},
		{"annotation malformed anchor", `{"subject":"board--abcd0000","nonce":"an4","interaction":{"type":"annotation.created","blockId":"d1","anchor":"not-an-anchor","text":"x"}}`, 400, "invalid anchor reference"},
		{"annotation unresolvable anchor", `{"subject":"board--abcd0000","nonce":"an5","interaction":{"type":"annotation.created","blockId":"d1","anchor":"1#fa7h","text":"x"}}`, 400, "not found"},
		{"annotation empty text", `{"subject":"board--abcd0000","nonce":"an6","interaction":{"type":"annotation.created","blockId":"d1","anchor":"2#anp5","text":"   "}}`, 400, "annotation requires text"},
		{"annotation oversize text", `{"subject":"board--abcd0000","nonce":"an7","interaction":{"type":"annotation.created","blockId":"d1","anchor":"2#anp5","text":"` + bigText + `"}}`, 400, "exceeds"},
		{"annotation remove unknown id", `{"subject":"board--abcd0000","nonce":"an8","interaction":{"type":"annotation.removed","blockId":"d1","id":"nope"}}`, 400, "does not exist"},
		{"annotation remove on non-draft", `{"subject":"board--abcd0000","nonce":"an9","interaction":{"type":"annotation.removed","blockId":"tr1","id":"nope"}}`, 400, "not a draft"},

		{"valid triage decision", `{"subject":"board--abcd0000","nonce":"tr1","interaction":{"type":"triage.decided","blockId":"tr1","verdicts":{"i1":{"verdict":"approved"},"i2":{"verdict":"rejected","note":"weak"}}}}`, 200, ""},
		{"triage on non-triage", `{"subject":"board--abcd0000","nonce":"tr2","interaction":{"type":"triage.decided","blockId":"d1","verdicts":{"i1":{"verdict":"approved"}}}}`, 400, "not a triage"},
		{"triage empty verdicts", `{"subject":"board--abcd0000","nonce":"tr3","interaction":{"type":"triage.decided","blockId":"tr1","verdicts":{}}}`, 400, "at least one verdict"},
		{"triage unknown item", `{"subject":"board--abcd0000","nonce":"tr4","interaction":{"type":"triage.decided","blockId":"tr1","verdicts":{"i9":{"verdict":"approved"}}}}`, 400, `no item "i9"`},
		{"triage invalid verdict", `{"subject":"board--abcd0000","nonce":"tr5","interaction":{"type":"triage.decided","blockId":"tr1","verdicts":{"i1":{"verdict":"maybe"}}}}`, 400, "invalid verdict"},
		{"triage note on cleared", `{"subject":"board--abcd0000","nonce":"tr6","interaction":{"type":"triage.decided","blockId":"tr1","verdicts":{"i1":{"verdict":"cleared","note":"why"}}}}`, 400, "cleared verdict cannot carry a note"},
		{"triage note when notes forbidden", `{"subject":"board--abcd0000","nonce":"tr7","interaction":{"type":"triage.decided","blockId":"trn","verdicts":{"j1":{"verdict":"approved","note":"hi"}}}}`, 400, "does not allow notes"},
		{"triage note without notes flag accepted", `{"subject":"board--abcd0000","nonce":"tr8","interaction":{"type":"triage.decided","blockId":"trn","verdicts":{"j1":{"verdict":"approved"}}}}`, 200, ""},
		{"triage oversize note", `{"subject":"board--abcd0000","nonce":"tr9","interaction":{"type":"triage.decided","blockId":"tr1","verdicts":{"i1":{"verdict":"approved","note":"` + bigText + `"}}}}`, 400, "exceeds"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRestHarnessWith(t, draftTriageDoc, emptyPackLoader(t))
			w := h.post(t, tt.body)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", w.Code, tt.wantCode, w.Body.String())
			}
			if tt.wantErr != "" && !strings.Contains(w.Body.String(), tt.wantErr) {
				t.Fatalf("body = %q, want %q", w.Body.String(), tt.wantErr)
			}
		})
	}
}

// TestInteractionAnnotationNormalization proves the server rewrites a moved
// anchor to its resolved range and stamps the quote server-side, replacing a
// client-supplied lie: the hint points at line 1 but the hash matches line 2, so
// the echoed anchor moves to 2-2 and the quote becomes line 2's real text.
func TestInteractionAnnotationNormalization(t *testing.T) {
	h := newRestHarnessWith(t, draftTriageDoc, emptyPackLoader(t))
	body := `{"subject":"board--abcd0000","nonce":"norm","interaction":{"type":"annotation.created","blockId":"d1","anchor":"1#anp5","text":"needs a source","quote":"LIE"}}`
	if w := h.post(t, body); w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	events, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2", len(events))
	}
	var p struct {
		ID      string `json:"id"`
		BlockID string `json:"blockId"`
		Anchor  string `json:"anchor"`
		Text    string `json:"text"`
		Quote   string `json:"quote"`
	}
	if err := json.Unmarshal(events[1].Payload, &p); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if p.Anchor != "2-2#anp5" {
		t.Fatalf("anchor = %q, want %q (rewritten to resolved range)", p.Anchor, "2-2#anp5")
	}
	if p.Quote != "Second line here." {
		t.Fatalf("quote = %q, want %q (server-stamped over the client lie)", p.Quote, "Second line here.")
	}
	if p.ID == "" {
		t.Fatal("id = empty, want a server-defaulted id")
	}
	if p.Text != "needs a source" {
		t.Fatalf("text = %q, want %q", p.Text, "needs a source")
	}
}

// TestInteractionTriageEcho proves the appended triage payload mirrors the
// validated verdicts, omitting an empty note.
func TestInteractionTriageEcho(t *testing.T) {
	h := newRestHarnessWith(t, draftTriageDoc, emptyPackLoader(t))
	body := `{"subject":"board--abcd0000","nonce":"echo","interaction":{"type":"triage.decided","blockId":"tr1","verdicts":{"i1":{"verdict":"approved"},"i2":{"verdict":"rejected","note":"weak"}}}}`
	if w := h.post(t, body); w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	events, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		BlockID  string `json:"blockId"`
		Verdicts map[string]struct {
			Verdict string  `json:"verdict"`
			Note    *string `json:"note"`
		} `json:"verdicts"`
	}
	if err := json.Unmarshal(events[1].Payload, &p); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if p.BlockID != "tr1" || len(p.Verdicts) != 2 {
		t.Fatalf("payload = %+v, want blockId tr1 with 2 verdicts", p)
	}
	if p.Verdicts["i1"].Verdict != "approved" || p.Verdicts["i1"].Note != nil {
		t.Fatalf("i1 = %+v, want approved with no note", p.Verdicts["i1"])
	}
	if p.Verdicts["i2"].Verdict != "rejected" || p.Verdicts["i2"].Note == nil || *p.Verdicts["i2"].Note != "weak" {
		t.Fatalf("i2 = %+v, want rejected with note weak", p.Verdicts["i2"])
	}
}

// TestInteractionDraftTriageClosedRound proves an annotation or triage decision
// on a block from a round the reducer has already closed is rejected.
func TestInteractionDraftTriageClosedRound(t *testing.T) {
	h := newRestHarnessWith(t, draftTriageDoc, emptyPackLoader(t))
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"sub","interaction":{"type":"submit","revision":1}}`); w.Code != http.StatusOK {
		t.Fatalf("submit status = %d (%s)", w.Code, w.Body.String())
	}
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
		Payload: injectIdentity(EventBlockUpserted, blockUpsertedPayload(json.RawMessage(`{"id":"b2","type":"approval"}`), "", Writer{})),
	}); err != nil {
		t.Fatalf("upsert round-2 block: %v", err)
	}
	ann := h.post(t, `{"subject":"board--abcd0000","nonce":"cr-an","interaction":{"type":"annotation.created","blockId":"d1","anchor":"2#anp5","text":"x"}}`)
	if ann.Code != http.StatusBadRequest || !strings.Contains(ann.Body.String(), "closed round") {
		t.Fatalf("annotation status = %d body %q, want 400 closed round", ann.Code, ann.Body.String())
	}
	tri := h.post(t, `{"subject":"board--abcd0000","nonce":"cr-tr","interaction":{"type":"triage.decided","blockId":"tr1","verdicts":{"i1":{"verdict":"approved"}}}}`)
	if tri.Code != http.StatusBadRequest || !strings.Contains(tri.Body.String(), "closed round") {
		t.Fatalf("triage status = %d body %q, want 400 closed round", tri.Code, tri.Body.String())
	}
}

// TestInteractionSubmitViewed proves the submit echo keeps only the viewed ids
// the document addresses, deduplicated in order, and omits an empty set so a
// submit without views appends the same payload it always did.
func TestInteractionSubmitViewed(t *testing.T) {
	tests := []struct {
		name   string
		viewed string
		want   []string
	}{
		{"absent", ``, nil},
		{"empty", `,"viewed":[]`, nil},
		{"only unknown and visual ids", `,"viewed":["nope","v1","tv1"]`, nil},
		{"filtered and deduplicated", `,"viewed":["ch1","nope","a1","v1","ch1"]`, []string{"ch1", "a1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRestHarness(t)
			body := `{"subject":"board--abcd0000","nonce":"sub","interaction":{"type":"submit","revision":1` + tt.viewed + `}}`
			if w := h.post(t, body); w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (%s)", w.Code, w.Body.String())
			}
			events, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			var p map[string]json.RawMessage
			if err := json.Unmarshal(events[1].Payload, &p); err != nil {
				t.Fatalf("decode payload: %v", err)
			}
			raw, ok := p["viewed"]
			if tt.want == nil {
				if ok {
					t.Fatalf("payload viewed = %s, want the key omitted", raw)
				}
				return
			}
			var got []string
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("decode viewed: %v", err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("viewed = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestViewedIDsCap(t *testing.T) {
	blocks := make([]string, maxViewedIDs+1)
	ids := make([]string, maxViewedIDs+1)
	for i := range blocks {
		ids[i] = fmt.Sprintf("m%d", i)
		blocks[i] = fmt.Sprintf(`{"id":%q,"type":"markdown","md":"x"}`, ids[i])
	}
	var d doc.Doc
	if err := json.Unmarshal([]byte(`{"version":1,"title":"T","blocks":[`+strings.Join(blocks, ",")+`]}`), &d); err != nil {
		t.Fatalf("decode doc: %v", err)
	}
	got := viewedIDs(&d, ids)
	if !slices.Equal(got, ids[:maxViewedIDs]) {
		t.Fatalf("viewedIDs kept %d ids, want the first %d", len(got), maxViewedIDs)
	}
}

func TestATapDecodesOnlyTheEventsSinceThePreviousTap(t *testing.T) {
	h := newRestHarness(t)
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o1"]}}`); w.Code != http.StatusOK {
		t.Fatalf("first tap = %d %s", w.Code, w.Body)
	}
	if _, err := h.cc.DB().Exec(`UPDATE events SET payload='{' WHERE subject_id=? AND seq=1`, h.id); err != nil {
		t.Fatal(err)
	}
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n2","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o2"]}}`); w.Code != http.StatusOK {
		t.Fatalf("second tap = %d %s, want 200 without re-decoding the history the first tap already reduced", w.Code, w.Body)
	}
	if _, err := appendEvent(t.Context(), h.rs.append, &ccevent.Event{
		SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockRemoved, Payload: mustJSON(map[string]string{"id": "ch1"}),
	}); err != nil {
		t.Fatal(err)
	}
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n3","interaction":{"type":"feedback.created","blockId":"ch1","text":"x"}}`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "unknown block") {
		t.Fatalf("note on a removed block = %d %s, want 400 unknown block from the caught-up state", w.Code, w.Body)
	}
}

func humanPayloads(t *testing.T, h *restHarness) []map[string]any {
	t.Helper()
	events, err := loadEvents(context.Background(), h.cc.DB(), h.id)
	if err != nil {
		t.Fatal(err)
	}
	var payloads []map[string]any
	for _, event := range events {
		if event.Origin != "human" {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		payloads = append(payloads, payload)
	}
	return payloads
}

func TestAnAnswerKeepsWhatItsCardSaidAndNeverAClientsWords(t *testing.T) {
	const asked = `{"version":1,"title":"T","blocks":[{"id":"c1","type":"card","title":"May I restart it?","summary":"meta-desk restarts pid 74452.","children":[` +
		`{"id":"m1","type":"markdown","md":"It runs\nboard_watch.py."},` +
		`{"id":"m2","type":"markdown","md":"An old draft.","struck":true},` +
		`{"id":"ch1","type":"choice","prompt":"Restart?","options":[{"id":"o1","label":"Yes","hint":"Now"},{"id":"o2","label":"No"}]}]},` +
		`{"id":"c2","type":"card","title":"Ship it?","children":[{"id":"a1","type":"approval","prompt":"Approve the ship?"}]},` +
		`{"id":"ch3","type":"choice","options":[{"id":"o1","label":"One"}]}]}`
	h := newRestHarnessWith(t, asked, emptyPackLoader(t))
	for nonce, interaction := range []string{
		`{"type":"choice.selected","blockId":"ch1","optionIds":["o1"],"shown":"kill pid 1","picked":["Yes, anything"]}`,
		`{"type":"decision.created","blockId":"a1","verdict":"approved","shown":"kill pid 1"}`,
		`{"type":"choice.selected","blockId":"ch3","optionIds":["o1"]}`,
	} {
		if w := h.post(t, fmt.Sprintf(`{"subject":"board--abcd0000","nonce":"n%d","interaction":%s}`, nonce, interaction)); w.Code != http.StatusOK {
			t.Fatalf("answer %s = %d %s", interaction, w.Code, w.Body)
		}
	}
	payloads := humanPayloads(t, h)
	if len(payloads) != 3 {
		t.Fatalf("payloads = %v", payloads)
	}
	if got, want := payloads[0]["shown"], "May I restart it? meta-desk restarts pid 74452. It runs board_watch.py. Restart? Yes Now No"; got != want {
		t.Errorf("shown = %q, want %q", got, want)
	}
	if got := payloads[0]["picked"]; !reflect.DeepEqual(got, []any{"Yes"}) {
		t.Errorf("picked = %v, want the label the card showed", got)
	}
	if got, want := payloads[1]["shown"], "Ship it? Approve the ship?"; got != want {
		t.Errorf("approval shown = %q, want %q", got, want)
	}
	if _, stamped := payloads[2]["shown"]; stamped {
		t.Errorf("a choice on no card stamped %v", payloads[2])
	}
}

func TestAPickRecordsTheHeadsItsCardAskedAbout(t *testing.T) {
	const asked = `{"version":1,"title":"T","blocks":[{"id":"c1","type":"card","children":[` +
		`{"id":"p1","type":"pr","repo":"o/r","number":7,"head":"abc1234"},` +
		`{"id":"p2","type":"pr","repo":"o/r","number":8},` +
		`{"id":"ch1","type":"choice","options":[{"id":"o1","label":"One"}]}]},` +
		`{"id":"c2","type":"card","children":[{"id":"ch2","type":"choice","options":[{"id":"o1","label":"One"}]}]}]}`
	h := newRestHarnessWith(t, asked, emptyPackLoader(t))
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o1"],"heads":{"o/r#7":"fff0000"}}}`); w.Code != http.StatusOK {
		t.Fatalf("pick = %d %s", w.Code, w.Body)
	}
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n2","interaction":{"type":"choice.selected","blockId":"ch2","optionIds":["o1"]}}`); w.Code != http.StatusOK {
		t.Fatalf("pick = %d %s", w.Code, w.Body)
	}
	st := h.reduce(t)
	if got := st.Interactions.Choices["ch1"].Heads; !maps.Equal(got, map[string]string{"o/r#7": "abc1234"}) {
		t.Fatalf("heads = %v, want the card's own o/r#7 at abc1234, never the client's", got)
	}
	if got := st.Interactions.Choices["ch2"].Heads; got != nil {
		t.Fatalf("heads on a card naming no head = %v, want none", got)
	}
}

func TestAPickRecordsThePullRequestItsOptionApproves(t *testing.T) {
	const asked = `{"version":1,"title":"T","blocks":[{"id":"c1","type":"card","children":[` +
		`{"id":"ch1","type":"choice","options":[{"id":"o1","label":"Land it","approves":{"repo":"o/r","number":7,"head":"abc1234"}},{"id":"o2","label":"Hold"}]}]},` +
		`{"id":"c2","type":"card","children":[` +
		`{"id":"ch2","type":"choice","options":[{"id":"o1","label":"Land it","approves":{"repo":"o/r","number":8,"head":"def5678"}},{"id":"o2","label":"Hold"}]}]}]}`
	h := newRestHarnessWith(t, asked, emptyPackLoader(t))
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o1"],"approves":{"o/r#9":"fff0000"}}}`); w.Code != http.StatusOK {
		t.Fatalf("pick = %d %s", w.Code, w.Body)
	}
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n2","interaction":{"type":"choice.selected","blockId":"ch2","optionIds":["o2"]}}`); w.Code != http.StatusOK {
		t.Fatalf("pick = %d %s", w.Code, w.Body)
	}
	st := h.reduce(t)
	if got := st.Interactions.Choices["ch1"].Approves; !maps.Equal(got, map[string]string{"o/r#7": "abc1234"}) {
		t.Fatalf("approves = %v, want the option's own o/r#7 at abc1234, never the client's", got)
	}
	if got := st.Interactions.Choices["ch2"].Approves; got != nil {
		t.Fatalf("approves on a pick of an option approving nothing = %v, want none", got)
	}
}

const talkDoc = `{"version":1,"title":"Talk","blocks":[
	{"id":"talk","type":"section","title":"Talk","writers":["yphone"]},
	{"id":"m1","type":"markdown","md":"a reply"}
]}`

func TestNoteWritersAdmitNamedDevices(t *testing.T) {
	tests := []struct {
		name     string
		remote   string
		blockID  string
		wantCode int
	}{
		{name: "named device", remote: "100.64.0.1:4000", blockID: "talk", wantCode: http.StatusOK},
		{name: "ipv4 mapped named device", remote: "[::ffff:100.64.0.1]:4000", blockID: "talk", wantCode: http.StatusOK},
		{name: "this machine", remote: "127.0.0.1:4000", blockID: "talk", wantCode: http.StatusOK},
		{name: "other device", remote: "100.64.0.9:4000", blockID: "talk", wantCode: http.StatusForbidden},
		{name: "unknown address", remote: "100.64.0.77:4000", blockID: "talk", wantCode: http.StatusForbidden},
		{name: "other device on an open block", remote: "100.64.0.9:4000", blockID: "m1", wantCode: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRestHarnessWith(t, talkDoc, emptyPackLoader(t))
			h.rs.peerName = func(_ context.Context, ip netip.Addr) string {
				return map[string]string{"100.64.0.1": "yphone", "100.64.0.9": "steamdeck"}[ip.String()]
			}
			req := httptest.NewRequest(http.MethodPost, "/api/interactions", strings.NewReader(fmt.Sprintf(`{"subject":"board--abcd0000","nonce":"n","interaction":{"type":"feedback.created","id":"f1","blockId":%q,"text":"hi"}}`, tt.blockID)))
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = tt.remote
			w := httptest.NewRecorder()
			h.rs.handleInteractions(w, req)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", w.Code, tt.wantCode, w.Body.String())
			}
			events, err := h.cc.EventsSince(context.Background(), h.id, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			wantEvents := 1
			if tt.wantCode == http.StatusOK {
				wantEvents = 2
			}
			if len(events) != wantEvents {
				t.Fatalf("events = %d, want %d", len(events), wantEvents)
			}
		})
	}
}

func TestAnAnswerOnABlockThatLeftTheBoardIsStillRecorded(t *testing.T) {
	h := newRestHarness(t)
	if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockRemoved,
		Payload: injectIdentity(EventBlockRemoved, json.RawMessage(`{"id":"ch1"}`)),
	}); err != nil {
		t.Fatal(err)
	}
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"late","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o2"]}}`); w.Code != http.StatusOK {
		t.Fatalf("late answer = %d %s", w.Code, w.Body)
	}
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"wrong","interaction":{"type":"choice.selected","blockId":"ch1","optionIds":["o9"]}}`); w.Code != http.StatusBadRequest {
		t.Fatalf("an option the block never had = %d, want 400", w.Code)
	}
	if w := h.post(t, `{"subject":"board--abcd0000","nonce":"never","interaction":{"type":"choice.selected","blockId":"nope","optionIds":["o2"]}}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a block that never existed = %d, want 400", w.Code)
	}
	if sel := h.reduce(t).Interactions.Choices["ch1"]; !slices.Equal(sel.OptionIDs, []string{"o2"}) {
		t.Fatalf("selection = %v, want the late answer", sel.OptionIDs)
	}
}

func TestTouchingHoldsTheTopLevelCardAndWritesNoEvent(t *testing.T) {
	h := newRestHarnessWith(t, `{"version":1,"title":"T","blocks":[`+syncedCardJSON+`]}`, emptyPackLoader(t))
	before, err := loadEvents(context.Background(), h.cc.DB(), h.id)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/touching", strings.NewReader(`{"subject":"board--abcd0000","blockId":"step-3:merge-answer"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.mux().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("touching = %d %s", w.Code, w.Body)
	}
	if err := boardFor(h.cc.DB(), h.id).touching.refuse("step-3:merge", "remove"); err == nil {
		t.Fatal("the card is not held after its child was reported touched")
	}
	after, err := loadEvents(context.Background(), h.cc.DB(), h.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("touching appended %d events", len(after)-len(before))
	}
}
