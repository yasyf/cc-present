package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ccevent "github.com/yasyf/cc-interact/event"

	"github.com/yasyf/cc-present/internal/doc"
)

const (
	largeBoardCards      = 304
	largeBoardRoundSize  = 8
	largeBoardPasses     = 7
	largeBoardLiveCards  = 72
	largeBoardRetired    = 213
	largeBoardMergeRows  = 25
	coldLoadLimit        = time.Second
	firstRenderGzipLimit = 512 << 10
)

type fixtureEvent struct {
	origin  ccevent.Origin
	typ     string
	payload string
}

func largeBoardCard(id string, pass int) string {
	rows := make([]doc.PRRow, largeBoardMergeRows)
	for i := range rows {
		rows[i] = doc.PRRow{
			Number:  40000 + i,
			Head:    fmt.Sprintf("%040d", pass*100+i),
			Title:   fmt.Sprintf("component: change %d of %s", i, id),
			Change:  strings.Repeat("what this changes for a user. ", 3),
			Plan:    "matches the plan",
			Risk:    "low",
			Review:  "approved, CI green",
			Blocker: "none",
			Md:      strings.Repeat("row detail line with enough words to read like a real one. ", 6),
		}
	}
	type leaf struct {
		ID      string              `json:"id"`
		Type    string              `json:"type"`
		Prompt  string              `json:"prompt,omitempty"`
		Repo    string              `json:"repo,omitempty"`
		Md      string              `json:"md,omitempty"`
		Groups  []doc.PRGroup       `json:"groups,omitempty"`
		Options []map[string]string `json:"options,omitempty"`
		Items   []map[string]string `json:"items,omitempty"`
	}
	abc := []map[string]string{{"id": "a", "label": "A"}, {"id": "b", "label": "B"}, {"id": "c", "label": "C"}}
	card := struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Title    string `json:"title"`
		Summary  string `json:"summary"`
		Children []leaf `json:"children"`
	}{
		ID: id, Type: "card", Title: "Decision " + id, Summary: strings.Repeat("summary ", 20),
		Children: []leaf{
			{ID: id + "-groups", Type: "pr-groups", Repo: "example/repo", Groups: []doc.PRGroup{{ID: id + "-g", Title: "Group", Summary: "what the group changes", PRs: rows}}},
			{ID: id + "-md", Type: "markdown", Md: strings.Repeat("Context paragraph for the decision on this card. ", 160)},
			{ID: id + "-page", Type: "display.page", Md: strings.Repeat("page body ", 600)},
			{ID: id + "-choice", Type: "choice", Prompt: "Pick one", Options: abc},
			{ID: id + "-triage", Type: "triage", Items: abc},
		},
	}
	return string(mustJSON(map[string]any{"block": card}))
}

func largeBoardEvents() []fixtureEvent {
	var out []fixtureEvent
	agent := func(typ, payload string) { out = append(out, fixtureEvent{ccevent.OriginAgent, typ, payload}) }
	human := func(typ, payload string) { out = append(out, fixtureEvent{ccevent.OriginHuman, typ, payload}) }
	cardID := func(n int) string { return fmt.Sprintf("card-%03d", n) }
	retired := 0
	for first := 0; first < largeBoardCards; first += largeBoardRoundSize {
		for pass := range largeBoardPasses {
			for n := first; n < first+largeBoardRoundSize; n++ {
				id := cardID(n)
				agent(EventBlockUpserted, largeBoardCard(id, pass))
				if (n+pass)%9 != 0 {
					human("triage.decided", fmt.Sprintf(`{"blockId":"%s-triage","verdicts":{"i%d":{"verdict":"approved"}}}`, id, 1+(n+pass)%3))
				}
				if pass == 1 || (pass == 4 && n == first) {
					human("choice.selected", fmt.Sprintf(`{"blockId":"%s-choice","optionIds":["a"]}`, id))
				}
				if (n+pass)%21 == 0 {
					agent("reply.created", fmt.Sprintf(`{"id":"r-%s-%d","blockId":"%s","md":"noted"}`, id, pass, id))
				}
			}
		}
		human("submit", `{"revision":1,"viewed":[]}`)
		for n := first - largeBoardLiveCards; n < first-largeBoardLiveCards+largeBoardRoundSize; n++ {
			if n >= 0 && retired < largeBoardRetired {
				agent("block.removed", fmt.Sprintf(`{"id":%q}`, cardID(n)))
				retired++
			}
		}
	}
	return out
}

func seedLargeBoard(t *testing.T, h *restHarness) (events, payloadBytes int) {
	t.Helper()
	ctx := context.Background()
	tx, err := h.cc.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(seq) FROM events WHERE subject_id=?`, h.id).Scan(&seq); err != nil {
		t.Fatalf("max seq: %v", err)
	}
	for _, ev := range largeBoardEvents() {
		seq++
		payload := injectIdentity(ev.typ, json.RawMessage(ev.payload))
		payloadBytes += len(payload)
		if _, err := tx.ExecContext(ctx, `INSERT INTO events(subject_id, seq, origin, type, payload, created_at) VALUES (?,?,?,?,?,?)`,
			h.id, seq, string(ev.origin), ev.typ, string(payload), seq); err != nil {
			t.Fatalf("insert event %d: %v", seq, err)
		}
		events++
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return events, payloadBytes
}

func TestColdLoadAtLargeBoardSize(t *testing.T) {
	h := newRestHarnessWith(t, `{"version":1,"title":"T","blocks":[]}`, emptyPackLoader(t))
	events, payloadBytes := seedLargeBoard(t, h)

	req := httptest.NewRequest(http.MethodGet, "/api/state?session=board--abcd0000", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	start := time.Now()
	h.mux().ServeHTTP(w, req)
	took := time.Since(start)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", w.Code, w.Body.String())
	}
	t.Logf("cold /api/state over %d events (%d MB) took %v, first render %d KB gzipped", events, payloadBytes>>20, took, w.Body.Len()>>10)
	if limit := coldLoadLimit * raceSlowdown; took > limit {
		t.Errorf("cold /api/state took %v, want under %v", took, limit)
	}
	if w.Body.Len() > firstRenderGzipLimit {
		t.Errorf("first render is %d KB gzipped, want under %d KB", w.Body.Len()>>10, firstRenderGzipLimit>>10)
	}
}
