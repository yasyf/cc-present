package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	ccevent "github.com/yasyf/cc-interact/event"
	ccstore "github.com/yasyf/cc-interact/store"
)

// sessionsHarness holds a real ephemeral store and a restServer wired to it, so
// GET /api/sessions can be driven and its JSON asserted.
type sessionsHarness struct {
	cc *ccstore.Store
	rs *restServer
}

func newSessionsHarness(t *testing.T) *sessionsHarness {
	t.Helper()
	cc, err := ccstore.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"), ccstore.Schema{})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	return &sessionsHarness{cc: cc, rs: &restServer{db: cc.DB, append: cc.AppendEvent}}
}

// seed creates a subject with the given status and updated_at, then appends one
// doc.replaced per title so the latest title and the revision count are testable.
func (h *sessionsHarness) seed(t *testing.T, id, slug, status string, updated time.Time, titles ...string) {
	t.Helper()
	docs := make([]json.RawMessage, len(titles))
	for i, title := range titles {
		docs[i] = json.RawMessage(fmt.Sprintf(`{"version":1,"title":%q,"blocks":[]}`, title))
	}
	h.seedDocs(t, id, slug, status, updated, docs...)
}

func (h *sessionsHarness) seedDocs(t *testing.T, id, slug, status string, updated time.Time, docs ...json.RawMessage) {
	t.Helper()
	ctx := context.Background()
	subs := ccstore.NewSubjectStore(h.cc.DB())
	if _, err := subs.Create(ctx, id, slug, "s-"+id, "/repo/"+id, 100, status); err != nil {
		t.Fatalf("create subject %s: %v", id, err)
	}
	for i, raw := range docs {
		if _, err := h.cc.AppendEvent(ctx, &ccevent.Event{
			SubjectID: id, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
			Payload: injectIdentity(EventDocReplaced, docReplacedPayload(raw, i+1, nil, nil, Writer{})),
		}); err != nil {
			t.Fatalf("seed doc %s: %v", id, err)
		}
	}
	if _, err := h.cc.DB().ExecContext(ctx,
		`UPDATE subjects SET updated_at=? WHERE id=?`, updated.Unix(), id); err != nil {
		t.Fatalf("set updated_at %s: %v", id, err)
	}
}

func (h *sessionsHarness) get(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	return h.getURL(t, "/api/sessions")
}

func (h *sessionsHarness) getURL(t *testing.T, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	w := httptest.NewRecorder()
	h.rs.handleSessions(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", w.Code, w.Body.String())
	}
	return w
}

func TestSessionsEmpty(t *testing.T) {
	h := newSessionsHarness(t)
	w := h.get(t)
	if body := w.Body.String(); body != "[]\n" {
		t.Fatalf("empty listing = %q, want %q", body, "[]\n")
	}
}

func TestSessionsExcludesClosed(t *testing.T) {
	h := newSessionsHarness(t)
	base := time.Unix(1_700_000_000, 0)
	h.seed(t, "open1", "a--0001", statusOpen, base.Add(2*time.Minute), "Alpha")
	h.seed(t, "open2", "b--0002", statusOpen, base.Add(1*time.Minute), "Beta")
	h.seed(t, "gone", "c--0003", statusClosed, base.Add(3*time.Minute), "Gamma")

	var got []sessionSummary
	if err := json.Unmarshal(h.get(t).Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d sessions, want 2 (closed excluded): %+v", len(got), got)
	}
	// ORDER BY updated_at DESC: open1 (t+2m) before open2 (t+1m).
	if got[0].Subject != "open1" || got[1].Subject != "open2" {
		t.Fatalf("order = [%s %s], want [open1 open2]", got[0].Subject, got[1].Subject)
	}
	for _, s := range got {
		if s.Status != statusOpen {
			t.Fatalf("session %s status = %q, want open", s.Subject, s.Status)
		}
	}
}

func TestSessionsTitleAndRevisionFromLatestDoc(t *testing.T) {
	h := newSessionsHarness(t)
	h.seed(t, "s1", "board--abcd", statusOpen, time.Unix(1_700_000_000, 0), "First", "Second", "Third")

	var got []sessionSummary
	if err := json.Unmarshal(h.get(t).Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1", len(got))
	}
	if got[0].Title != "Third" {
		t.Fatalf("title = %q, want %q (latest doc.replaced)", got[0].Title, "Third")
	}
	if got[0].Slug != "board--abcd" {
		t.Fatalf("slug = %q, want board--abcd", got[0].Slug)
	}
	if got[0].Revision != 3 {
		t.Fatalf("revision = %d, want 3 (count of doc.replaced)", got[0].Revision)
	}
}

func TestSessionsAllIncludesClosed(t *testing.T) {
	h := newSessionsHarness(t)
	base := time.Unix(1_700_000_000, 0)
	h.seed(t, "open1", "a--0001", statusOpen, base.Add(1*time.Minute), "Alpha")
	h.seed(t, "gone", "c--0003", statusClosed, base.Add(2*time.Minute), "Gamma")

	var got []sessionSummary
	if err := json.Unmarshal(h.getURL(t, "/api/sessions?all=true").Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d sessions, want 2 (closed included): %+v", len(got), got)
	}
	// ORDER BY updated_at DESC: gone (t+2m) before open1 (t+1m).
	if got[0].Subject != "gone" || got[0].Status != statusClosed {
		t.Fatalf("first = %s/%s, want gone/closed", got[0].Subject, got[0].Status)
	}
	if got[1].Subject != "open1" || got[1].Status != statusOpen {
		t.Fatalf("second = %s/%s, want open1/open", got[1].Subject, got[1].Status)
	}
}

func TestSessionsListsBoardWithUnknownStoredKeys(t *testing.T) {
	h := newSessionsHarness(t)
	base := time.Unix(1_700_000_000, 0)
	h.seedDocs(t, "old", "old--0001", statusClosed, base.Add(time.Minute), json.RawMessage(storedLegacyDoc))
	h.seed(t, "new", "new--0002", statusOpen, base, "Current")

	var got []sessionSummary
	if err := json.Unmarshal(h.getURL(t, "/api/sessions?all=true").Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d sessions, want 2: %+v", len(got), got)
	}
	if got[0].Subject != "old" || got[0].Title != "Legacy" || got[0].Revision != 1 {
		t.Fatalf("first = %+v, want subject old titled Legacy at revision 1", got[0])
	}
	if got[1].Subject != "new" || got[1].Title != "Current" {
		t.Fatalf("second = %+v, want subject new titled Current", got[1])
	}
}

func TestSessionsSessionIDAndEventCount(t *testing.T) {
	h := newSessionsHarness(t)
	h.seed(t, "s1", "board--abcd", statusOpen, time.Unix(1_700_000_000, 0), "First", "Second")

	var got []sessionSummary
	if err := json.Unmarshal(h.get(t).Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1", len(got))
	}
	// seed binds session "s-"+id and appends one doc.replaced per title.
	if got[0].SessionID != "s-s1" {
		t.Fatalf("sessionId = %q, want s-s1", got[0].SessionID)
	}
	if got[0].EventCount != 2 {
		t.Fatalf("eventCount = %d, want 2 (one per seeded doc)", got[0].EventCount)
	}
}

// TestSessionsUpdatedAtIsRFC3339String is the hard contract: the already-built
// Swift client decodes updatedAt as a string, so it must serialize as a quoted
// RFC3339 timestamp — Go time.Time's default JSON encoding.
func TestSessionsUpdatedAtIsRFC3339String(t *testing.T) {
	h := newSessionsHarness(t)
	updated := time.Unix(1_700_000_000, 0)
	h.seed(t, "s1", "board--abcd", statusOpen, updated, "Only")

	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(h.get(t).Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw: %v", err)
	}
	if len(raw) != 1 {
		t.Fatalf("got %d rows, want 1", len(raw))
	}
	field, ok := raw[0]["updatedAt"]
	if !ok {
		t.Fatal("response has no updatedAt field")
	}
	// A JSON string is quoted; unmarshal into a Go string and parse as RFC3339.
	var s string
	if err := json.Unmarshal(field, &s); err != nil {
		t.Fatalf("updatedAt is not a JSON string: %v (raw %s)", err, field)
	}
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("updatedAt %q is not RFC3339: %v", s, err)
	}
	if !parsed.Equal(updated) {
		t.Fatalf("updatedAt = %s, want %s", parsed, updated)
	}
}

func TestSessionsListsDocWhoseBlocksNoLongerDecode(t *testing.T) {
	h := newSessionsHarness(t)
	h.seed(t, "ok", "a--0001", statusOpen, time.Unix(1_700_000_100, 0), "Fine")
	ctx := context.Background()
	if _, err := ccstore.NewSubjectStore(h.cc.DB()).Create(ctx, "stale", "b--0002", "s-stale", "/repo/stale", 100, statusClosed); err != nil {
		t.Fatalf("create subject: %v", err)
	}
	raw := json.RawMessage(`{"version":1,"title":"Legacy","blocks":[{"id":"a1","type":"approval","allowFeedback":true}]}`)
	if _, err := h.cc.AppendEvent(ctx, &ccevent.Event{
		SubjectID: "stale", Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: injectIdentity(EventDocReplaced, docReplacedPayload(raw, 1, nil, nil, Writer{})),
	}); err != nil {
		t.Fatalf("seed doc: %v", err)
	}

	var got []sessionSummary
	if err := json.Unmarshal(h.getURL(t, "/api/sessions?all=true").Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d sessions, want 2: %+v", len(got), got)
	}
	titles := map[string]string{got[0].Subject: got[0].Title, got[1].Subject: got[1].Title}
	if titles["stale"] != "Legacy" || titles["ok"] != "Fine" {
		t.Fatalf("titles = %v, want stale=Legacy ok=Fine", titles)
	}
}

func TestSessionsListTheHrefASectionNames(t *testing.T) {
	h := newSessionsHarness(t)
	h.seed(t, "talk", "talk--1", statusOpen, time.Unix(200, 0), "Talk")
	h.seed(t, "plain", "plain--1", statusOpen, time.Unix(100, 0), "Plain")
	for _, href := range []string{"http://old:1/", "http://mac:61210/"} {
		section := json.RawMessage(fmt.Sprintf(`{"id":"talk","type":"section","title":"Talk","href":%q}`, href))
		if _, err := h.cc.AppendEvent(context.Background(), &ccevent.Event{
			SubjectID: "talk", Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
			Payload: blockUpsertedPayload(section, "", Writer{}),
		}); err != nil {
			t.Fatal(err)
		}
	}
	var got []sessionSummary
	if err := json.Unmarshal(h.get(t).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Href != "http://mac:61210/" || got[1].Href != "" {
		t.Fatalf("sessions = %+v, want the newest href on talk and none on plain", got)
	}
}
