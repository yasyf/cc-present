package daemon

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	ccd "github.com/yasyf/cc-interact/daemon"
	ccevent "github.com/yasyf/cc-interact/event"
	"github.com/yasyf/cc-interact/sse"
	ccstore "github.com/yasyf/cc-interact/store"
	"github.com/yasyf/cc-interact/subject"

	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/slackcards"
)

type testSSEBackend struct {
	cc *ccstore.Store
}

func (b *testSSEBackend) ResolveSubject(ctx context.Context, ref string) (string, bool, error) {
	var id string
	err := b.cc.DB().QueryRowContext(ctx, `SELECT id FROM subjects WHERE id=? OR slug=?`, ref, ref).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}

func (b *testSSEBackend) EventsSince(ctx context.Context, subjectID string, cursor int64, excludeOrigin string) ([]ccevent.Event, error) {
	return b.cc.EventsSince(ctx, subjectID, cursor, excludeOrigin)
}

func (b *testSSEBackend) Subscribe(string) (<-chan struct{}, func()) {
	return make(chan struct{}), func() {}
}

func (b *testSSEBackend) Attach(string, string, int, int64, int64, bool) (func(int64), <-chan struct{}, func()) {
	return func(int64) {}, make(chan struct{}), func() {}
}

func (b *testSSEBackend) ConsumerConnected(string) bool { return false }

func (b *testSSEBackend) AttachViewer(string) func() { return func() {} }

func newTestSSEServer(t *testing.T, cc *ccstore.Store) *httptest.Server {
	t.Helper()
	srv := sse.NewServer(&testSSEBackend{cc: cc}, sse.Config{
		MuteFrames: func(_ context.Context, subjectID, _ string, evs []ccevent.Event) (map[int64]bool, error) {
			muted := map[int64]bool{}
			for _, e := range evs {
				if isSlackMirrorFrame(subjectID, e) {
					muted[e.Seq] = true
				}
			}
			return muted, nil
		},
	})
	ts := httptest.NewServer(srv.Mux())
	t.Cleanup(ts.Close)
	return ts
}

func readSSEEventTypes(t *testing.T, rawURL string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d", rawURL, resp.StatusCode)
	}
	types := []string{}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		if line == "event: caught-up" {
			return types
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var frame struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			t.Fatalf("decode SSE frame %q: %v", data, err)
		}
		types = append(types, frame.Type)
	}
	t.Fatalf("stream %s ended before caught-up: %v", rawURL, sc.Err())
	return nil
}

func TestSlackMirrorStreamDelivery(t *testing.T) {
	consumers := []string{"channel", "watch-100", "mcp", "steer-100"}
	tests := []struct {
		name             string
		run              func(t *testing.T) (*ccstore.Store, string)
		wantConsumer     []string
		wantBrowserTypes []string
	}{
		{
			name: "pick on Slack, choice card on a board",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newHarness(t)
				r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedCardJSON)}), doc.NoPacks, nilDisplay)
				if !r.OK {
					t.Fatal(r.Error)
				}
				answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
				if a := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !a.OK {
					t.Fatal(a.Error)
				}
				return h.cc, r.SubjectID
			},
			wantConsumer:     []string{},
			wantBrowserTypes: []string{EventChoiceSelected, EventBlockUpserted, EventReplyCreated},
		},
		{
			name: "pick on Slack, approval card on a board",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newHarness(t)
				r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedQuestion("c", `{"id":"q","type":"approval"}`))}), doc.NoPacks, nilDisplay)
				if !r.OK {
					t.Fatal(r.Error)
				}
				answer := `{"waits":"c","label":"Approve","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
				if a := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !a.OK {
					t.Fatal(a.Error)
				}
				return h.cc, r.SubjectID
			},
			wantConsumer:     []string{},
			wantBrowserTypes: []string{EventDecisionCreated, EventBlockUpserted, EventReplyCreated},
		},
		{
			name: "pick on Slack, input card on a board",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newHarness(t)
				r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedQuestion("c", `{"id":"q","type":"input","label":"Why?"}`))}), doc.NoPacks, nilDisplay)
				if !r.OK {
					t.Fatal(r.Error)
				}
				answer := `{"waits":"c","label":"Because of the freeze","other":true,"at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
				if a := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !a.OK {
					t.Fatal(a.Error)
				}
				return h.cc, r.SubjectID
			},
			wantConsumer:     []string{},
			wantBrowserTypes: []string{EventInputSubmitted, EventBlockUpserted, EventReplyCreated},
		},
		{
			name: "undo on Slack",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newHarness(t)
				r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedCardJSON)}), doc.NoPacks, nilDisplay)
				if !r.OK {
					t.Fatal(r.Error)
				}
				answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
				if a := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !a.OK {
					t.Fatal(a.Error)
				}
				undo := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:22:00Z","permalink":"` + slackPermalink + `"}`
				if u := handleSlackUndone(slackWindow(h, body{Answer: json.RawMessage(undo)})); !u.OK {
					t.Fatal(u.Error)
				}
				return h.cc, r.SubjectID
			},
			wantConsumer:     []string{},
			wantBrowserTypes: []string{EventChoiceSelected, EventBlockUpserted, EventReplyCreated},
		},
		{
			name: "pick on the board, card on Slack",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newSyncedRestHarness(t, func(_ context.Context, _, _, label string, _ bool, _, _ string) (slackcards.SlackAnswer, error) {
					return slackcards.SlackAnswer{Answered: true, Label: label}, nil
				})
				if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`); w.Code != http.StatusOK {
					t.Fatalf("pick = %d %s", w.Code, w.Body)
				}
				return h.cc, h.id
			},
			wantConsumer:     []string{EventChoiceSelected},
			wantBrowserTypes: []string{EventChoiceSelected, EventBlockUpserted},
		},
		{
			name: "board pick that lost the race to an earlier Slack answer",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newSyncedRestHarness(t, func(context.Context, string, string, string, bool, string, string) (slackcards.SlackAnswer, error) {
					return slackcards.SlackAnswer{Answered: false, Label: "Hold"}, nil
				})
				reqBody := `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`
				if w := h.post(t, reqBody); w.Code != http.StatusOK {
					t.Fatalf("pick = %d %s", w.Code, w.Body)
				}
				if w := h.post(t, reqBody); w.Code != http.StatusOK {
					t.Fatalf("retried pick = %d %s", w.Code, w.Body)
				}
				st := h.reduce(t)
				if sel := st.Interactions.Choices["step-3:merge-answer"]; !slices.Equal(sel.OptionIDs, []string{"answer-2"}) {
					t.Fatalf("selection = %v, want Slack's Hold preserved across retry", sel.OptionIDs)
				}
				return h.cc, h.id
			},
			wantConsumer:     []string{},
			wantBrowserTypes: []string{EventChoiceSelected, EventBlockUpserted, EventReplyCreated},
		},
		{
			name: "board pick that lost the race while slack-sync answered landed in flight",
			run: func(t *testing.T) (*ccstore.Store, string) {
				var h *restHarness
				h = newSyncedRestHarness(t, func(ctx context.Context, _, _, _ string, _ bool, _, _ string) (slackcards.SlackAnswer, error) {
					answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
					raw, _ := json.Marshal(body{Answer: json.RawMessage(answer)})
					hc := ccd.HandlerCtx{
						Ctx:    ctx,
						Env:    ccd.Envelope{Session: "s1", ClaudePID: 100, Scope: "/repo", Body: raw},
						Window: subject.Window{Session: "s1", ClaudePID: 100},
						Scope:  "/repo",
						Subjects: subject.Resolver{
							Store:  ccstore.NewSubjectStore(h.cc.DB()),
							Policy: subject.Policy{Active: func(s subject.Subject) bool { return s.Status == statusOpen }},
						},
						DB:     h.cc.DB(),
						Append: h.cc.AppendEvent,
					}
					if r := handleSlackAnswer(hc); !r.OK {
						t.Fatalf("in-flight slack answer: %s", r.Error)
					}
					return slackcards.SlackAnswer{Answered: false, Label: "Hold"}, nil
				})
				if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`); w.Code != http.StatusOK {
					t.Fatalf("pick = %d %s", w.Code, w.Body)
				}
				st := h.reduce(t)
				if sel := st.Interactions.Choices["step-3:merge-answer"]; !slices.Equal(sel.OptionIDs, []string{"answer-2"}) {
					t.Fatalf("selection = %v, want Slack's Hold", sel.OptionIDs)
				}
				return h.cc, h.id
			},
			wantConsumer:     []string{},
			wantBrowserTypes: []string{EventChoiceSelected, EventBlockUpserted, EventReplyCreated},
		},
		{
			name: "board pick when cc-slack cannot be reached",
			run: func(t *testing.T) (*ccstore.Store, string) {
				calls := 0
				h := newSyncedRestHarness(t, func(context.Context, string, string, string, bool, string, string) (slackcards.SlackAnswer, error) {
					calls++
					return slackcards.SlackAnswer{}, errors.New("cc-slack down")
				})
				reqBody := `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`
				if w := h.post(t, reqBody); w.Code != http.StatusOK {
					t.Fatalf("pick = %d %s", w.Code, w.Body)
				}
				if w := h.post(t, reqBody); w.Code != http.StatusOK {
					t.Fatalf("retried pick = %d %s", w.Code, w.Body)
				}
				if calls != 1 {
					t.Fatalf("cc-slack calls = %d, want 1 across retry", calls)
				}
				return h.cc, h.id
			},
			wantConsumer:     []string{EventChoiceSelected},
			wantBrowserTypes: []string{EventChoiceSelected, EventReplyCreated},
		},
		{
			name: "later correction on the board for a resolved Slack-answered card",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newSyncedRestHarness(t, func(context.Context, string, string, string, bool, string, string) (slackcards.SlackAnswer, error) {
					return slackcards.SlackAnswer{Answered: false, Label: "Hold"}, nil
				})
				if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`); w.Code != http.StatusOK {
					t.Fatalf("lost pick = %d %s", w.Code, w.Body)
				}
				if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n2","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`); w.Code != http.StatusOK {
					t.Fatalf("correction = %d %s", w.Code, w.Body)
				}
				return h.cc, h.id
			},
			wantConsumer:     []string{EventChoiceSelected},
			wantBrowserTypes: []string{EventChoiceSelected, EventBlockUpserted, EventReplyCreated},
		},
		{
			name: "row tap on Slack, triage card",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newHarness(t)
				start := handleStart(h.hc(body{Doc: json.RawMessage(triageCardDoc)}), doc.NoPacks, nilDisplay, noChannel)
				if !start.OK {
					t.Fatal(start.Error)
				}
				tap := `{"row":"tr:mbp-1","label":"Approve","at":"2026-10-27T03:12:00Z","permalink":"` + slackPermalink + `"}`
				if r := handleSlackDecided(h.hc(body{Answer: json.RawMessage(tap)})); !r.OK {
					t.Fatal(r.Error)
				}
				return h.cc, start.SubjectID
			},
			wantConsumer:     []string{EventTriageDecided},
			wantBrowserTypes: []string{EventTriageDecided},
		},
		{
			name: "row tap on Slack, pr-groups card",
			run: func(t *testing.T) (*ccstore.Store, string) {
				h := newHarness(t)
				start := handleStart(h.hc(body{Doc: json.RawMessage(prGroupsDoc)}), doc.NoPacks, nilDisplay, noChannel)
				if !start.OK {
					t.Fatal(start.Error)
				}
				tap := `{"row":"pg:8:abc1234","label":"Approve","at":"2026-10-27T03:12:00Z","permalink":"` + slackPermalink + `"}`
				if r := handleSlackDecided(h.hc(body{Answer: json.RawMessage(tap)})); !r.OK {
					t.Fatal(r.Error)
				}
				return h.cc, start.SubjectID
			},
			wantConsumer:     []string{EventTriageDecided},
			wantBrowserTypes: []string{EventTriageDecided},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cc, subID := tt.run(t)
			ts := newTestSSEServer(t, cc)
			for _, consumer := range consumers {
				got := readSSEEventTypes(t, ts.URL+"/events?session="+subID+"&consumer="+consumer+"&claude_pid=100&exclude_origin="+ccevent.OriginAgent)
				if !slices.Equal(got, tt.wantConsumer) {
					t.Errorf("consumer %s received %v, want %v", consumer, got, tt.wantConsumer)
				}
			}
			browser := readSSEEventTypes(t, ts.URL+"/events?session="+subID)
			for _, wantType := range tt.wantBrowserTypes {
				if !slices.Contains(browser, wantType) {
					t.Errorf("browser stream %v missing %q", browser, wantType)
				}
			}
		})
	}
}

func TestSlackAnswerRemainsTheHumansInReaders(t *testing.T) {
	t.Run("slack-sync answered", func(t *testing.T) {
		h := newHarness(t)
		r := handleSlackCard(slackWindow(h, body{Block: json.RawMessage(syncedCardJSON)}), doc.NoPacks, nilDisplay)
		if !r.OK {
			t.Fatal(r.Error)
		}
		answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
		if a := handleSlackAnswer(slackWindow(h, body{Answer: json.RawMessage(answer)})); !a.OK {
			t.Fatal(a.Error)
		}

		delta := readDelta(t, h, "0")
		if len(delta.Interactions) != 1 || delta.Interactions[0].Type != EventChoiceSelected || delta.Interactions[0].BlockID != "step-3:merge-answer" {
			t.Fatalf("outcomes delta = %+v, want the Slack choice.selected", delta.Interactions)
		}

		show := blockShow(t, h, "step-3:merge-answer")
		if len(show.Events) != 1 || show.Events[0].Origin != ccevent.OriginHuman || show.Events[0].Type != EventChoiceSelected {
			t.Fatalf("block show events = %+v, want one human choice.selected", show.Events)
		}

		edited := strings.Replace(syncedCardJSON, `"label":"Hold"`, `"label":"Wait"`, 1)
		reply := handleUpsertBlock(h.hc(body{Block: json.RawMessage(edited), Reopen: []string{"step-3:merge"}}), doc.NoPacks)
		if reply.OK || !strings.Contains(reply.Error, "refusing to replace") || !strings.Contains(reply.Error, EventChoiceSelected) {
			t.Fatalf("write guard reply = %+v, want refusal citing the human's choice.selected", reply)
		}
	})

	t.Run("board pick lost race to Slack", func(t *testing.T) {
		h := newSyncedRestHarness(t, func(context.Context, string, string, string, bool, string, string) (slackcards.SlackAnswer, error) {
			return slackcards.SlackAnswer{Answered: false, Label: "Hold"}, nil
		})
		if w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`); w.Code != http.StatusOK {
			t.Fatalf("pick = %d %s", w.Code, w.Body)
		}

		rawDelta, err := loadDelta(context.Background(), h.cc.DB(), h.id, 0, 100)
		if err != nil {
			t.Fatalf("loadDelta: %v", err)
		}
		var delta Delta
		if err := json.Unmarshal(rawDelta, &delta); err != nil {
			t.Fatalf("decode delta: %v", err)
		}
		if len(delta.Interactions) != 1 || delta.Interactions[0].Type != EventChoiceSelected || !strings.Contains(string(delta.Interactions[0].Payload), `"answer-2"`) {
			t.Fatalf("outcomes delta = %+v, want Slack's Hold", delta.Interactions)
		}

		st := h.reduce(t)
		evs, err := blockEvents(context.Background(), h.cc.DB(), h.id, []string{"step-3:merge-answer"}, st.RoundStarts())
		if err != nil {
			t.Fatalf("blockEvents: %v", err)
		}
		if len(evs) != 1 || evs[0].Origin != ccevent.OriginHuman || !strings.Contains(string(evs[0].Payload), `"answer-2"`) {
			t.Fatalf("blockEvents = %+v, want one human choice.selected for Hold", evs)
		}

		held, err := recentTouches(context.Background(), h.cc.DB(), h.id)
		if err != nil {
			t.Fatalf("recentTouches: %v", err)
		}
		if err := held.refuse(cardOf(t, st, "step-3:merge"), "replace", false); err == nil || !strings.Contains(err.Error(), EventChoiceSelected) {
			t.Fatalf("write guard err = %v, want refusal citing the human's choice.selected", err)
		}
	})
}

func TestBuildServerWithholdsSlackMirrorsEndToEnd(t *testing.T) {
	ctx := context.Background()
	cl := startTestDaemon(ctx, t)
	triageBoard := strings.Replace(triageCardDoc, slackPermalink, "https://example.slack.com/archives/D1/p1800000002000200", 1)
	start, err := cl.Start(ctx, "s1", "/repo", 0, Writer{}, StartResume, false, nil, Reask{}, "", "", json.RawMessage(triageBoard))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := cl.SlackCard(ctx, "s1", "/repo", 0, Writer{}, false, json.RawMessage(syncedCardJSON)); err != nil {
		t.Fatalf("slack card: %v", err)
	}
	answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
	if err := cl.SlackAnswer(ctx, "s1", "/repo", 0, json.RawMessage(answer)); err != nil {
		t.Fatalf("slack answer: %v", err)
	}
	undo := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:22:00Z","permalink":"` + slackPermalink + `"}`
	if err := cl.SlackUndone(ctx, "s1", "/repo", 0, json.RawMessage(undo)); err != nil {
		t.Fatalf("slack undone: %v", err)
	}
	tap := `{"row":"tr:mbp-1","label":"Approve","at":"2026-10-27T03:12:00Z","permalink":"https://example.slack.com/archives/D1/p1800000002000200"}`
	if err := cl.SlackDecided(ctx, "s1", "/repo", 0, json.RawMessage(tap)); err != nil {
		t.Fatalf("slack decided: %v", err)
	}

	u, err := url.Parse(start.URL)
	if err != nil {
		t.Fatalf("parse url %q: %v", start.URL, err)
	}
	baseURL := u.Scheme + "://" + u.Host

	for _, consumer := range []string{"channel", "watch-100", "mcp"} {
		got := readSSEEventTypes(t, baseURL+"/events?session="+start.SubjectID+"&consumer="+consumer+"&claude_pid=100&exclude_origin="+ccevent.OriginAgent)
		want := []string{EventTriageDecided}
		if !slices.Equal(got, want) {
			t.Errorf("BuildServer consumer %s received %v, want %v", consumer, got, want)
		}
	}

	browser := readSSEEventTypes(t, baseURL+"/events?session="+start.SubjectID)
	for _, wantType := range []string{EventChoiceSelected, EventBlockUpserted, EventReplyCreated, EventTriageDecided} {
		if !slices.Contains(browser, wantType) {
			t.Errorf("BuildServer browser stream %v missing %q", browser, wantType)
		}
	}
}

func TestBoardAnswerPassesBoardSession(t *testing.T) {
	t.Run("argv carries board-session when set", func(t *testing.T) {
		const boardURL = "http://127.0.0.1:7000/p/board--abcd0000"
		tests := []struct {
			name         string
			other        bool
			boardSession string
			want         []string
		}{
			{
				name:         "option with board session",
				boardSession: "sess-1",
				want:         []string{"card-answer", "--waits", "step-3:merge", "--card", slackPermalink, "--label", "Merge", "--via", boardURL, "--board-session", "sess-1"},
			},
			{
				name:         "write-in with board session",
				other:        true,
				boardSession: "sess-1",
				want:         []string{"card-answer", "--waits", "step-3:merge", "--card", slackPermalink, "--label", "After freeze", "--via", boardURL, "--other", "--board-session", "sess-1"},
			},
			{
				name: "empty board session omitted",
				want: []string{"card-answer", "--waits", "step-3:merge", "--card", slackPermalink, "--label", "Merge", "--via", boardURL},
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				label := "Merge"
				if tt.other {
					label = "After freeze"
				}
				got := ccSlackCardAnswerArgs("step-3:merge", slackPermalink, label, tt.other, boardURL, tt.boardSession)
				if !slices.Equal(got, tt.want) {
					t.Fatalf("args = %q, want %q", got, tt.want)
				}
			})
		}
	})

	t.Run("HTTP interaction passes board session", func(t *testing.T) {
		var gotSession, gotVia string
		h := newSyncedRestHarness(t, func(_ context.Context, _, _, label string, _ bool, via, boardSession string) (slackcards.SlackAnswer, error) {
			gotVia, gotSession = via, boardSession
			return slackcards.SlackAnswer{Answered: true, Label: label}, nil
		})
		w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`)
		if w.Code != http.StatusOK {
			t.Fatalf("pick = %d %s", w.Code, w.Body)
		}
		if gotSession != "s1" || gotVia != "http://example.com/p/board--abcd0000" {
			t.Fatalf("answerSlack got session=%q via=%q, want s1 and http://example.com/p/board--abcd0000", gotSession, gotVia)
		}
		var resp struct {
			Seq int64 `json:"seq"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		evs, err := loadEventsOfType(t.Context(), h.cc.DB(), h.id, EventChoiceSelected)
		if err != nil {
			t.Fatal(err)
		}
		if len(evs) != 1 || evs[0].Seq != resp.Seq {
			t.Fatalf("choice events = %+v, resp seq = %d; want one matching event", evs, resp.Seq)
		}
		ts := newTestSSEServer(t, h.cc)
		if got := readSSEEventTypes(t, ts.URL+"/events?session="+h.id+"&consumer=channel&claude_pid=100&exclude_origin="+ccevent.OriginAgent); !slices.Equal(got, []string{EventChoiceSelected}) {
			t.Fatalf("channel stream = %v, want [%s]", got, EventChoiceSelected)
		}
	})

	t.Run("control interact passes board subject session", func(t *testing.T) {
		var gotSession, gotVia string
		h := newSyncedRestHarness(t, func(_ context.Context, _, _, label string, _ bool, via, boardSession string) (slackcards.SlackAnswer, error) {
			gotVia, gotSession = via, boardSession
			return slackcards.SlackAnswer{Answered: true, Label: label}, nil
		})
		it := `{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}`
		ctx := t.Context()
		r := h.rs.handleControlInteract(ctx, ccd.HandlerCtx{
			Ctx:      ctx,
			HTTPPort: 7777,
			Env:      ccd.Envelope{Session: "other-session", Body: mustJSON(body{ID: "board--abcd0000", Interaction: json.RawMessage(it)})},
		})
		if !r.OK {
			t.Fatalf("handleControlInteract: %s", r.Error)
		}
		if gotSession != "s1" || gotVia != "http://127.0.0.1:7777/p/board--abcd0000" {
			t.Fatalf("answerSlack got session=%q via=%q, want s1 and http://127.0.0.1:7777/p/board--abcd0000", gotSession, gotVia)
		}
		var res result
		if err := json.Unmarshal(r.Body, &res); err != nil {
			t.Fatalf("decode reply: %v", err)
		}
		evs, err := loadEventsOfType(ctx, h.cc.DB(), h.id, EventChoiceSelected)
		if err != nil {
			t.Fatal(err)
		}
		if len(evs) != 1 || evs[0].Seq != res.Rev {
			t.Fatalf("choice events = %+v, reply rev = %d; want one matching event", evs, res.Rev)
		}
		ts := newTestSSEServer(t, h.cc)
		if got := readSSEEventTypes(t, ts.URL+"/events?session="+h.id+"&consumer=channel&claude_pid=100&exclude_origin="+ccevent.OriginAgent); !slices.Equal(got, []string{EventChoiceSelected}) {
			t.Fatalf("channel stream = %v, want [%s]", got, EventChoiceSelected)
		}
	})
}

func TestBoardPickRecordedWhenCardChangesMidCall(t *testing.T) {
	const reboundPermalink = "https://example.slack.com/archives/D1/p1800000009000900"
	reboundCardJSON := strings.Replace(syncedCardJSON, slackPermalink, reboundPermalink, 1)
	unsyncedCardJSON := strings.Replace(syncedCardJSON, `"slack":{"url":"`+slackPermalink+`"},`, "", 1)
	resolvedCardJSON := strings.Replace(syncedCardJSON, `"type":"card",`, `"type":"card","status":"resolved",`, 1)

	consumers := []string{"channel", "watch-100", "mcp", "steer-100"}

	tests := []struct {
		name         string
		mutate       func(ctx context.Context, t *testing.T, h *restHarness) int64
		answer       slackcards.SlackAnswer
		answerErr    error
		wantAppended bool
		wantOptionID []string
		wantConsumer []string
		wantSlackURL string
		wantResolved bool
	}{
		{
			name: "card rebound mid-call",
			mutate: func(ctx context.Context, t *testing.T, h *restHarness) int64 {
				seq, err := appendEvent(ctx, h.cc.AppendEvent, &ccevent.Event{
					SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
					Payload: blockUpsertedPayload(json.RawMessage(reboundCardJSON), "", Writer{}),
				})
				if err != nil {
					t.Fatal(err)
				}
				return seq
			},
			answer:       slackcards.SlackAnswer{Answered: true, Label: "Merge"},
			wantAppended: true,
			wantOptionID: []string{"answer-1"},
			wantConsumer: []string{EventChoiceSelected},
			wantSlackURL: reboundPermalink,
		},
		{
			name: "card unsynced mid-call",
			mutate: func(ctx context.Context, t *testing.T, h *restHarness) int64 {
				seq, err := appendEvent(ctx, h.cc.AppendEvent, &ccevent.Event{
					SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
					Payload: blockUpsertedPayload(json.RawMessage(unsyncedCardJSON), "", Writer{}),
				})
				if err != nil {
					t.Fatal(err)
				}
				return seq
			},
			answer:       slackcards.SlackAnswer{Answered: true, Label: "Merge"},
			wantAppended: true,
			wantOptionID: []string{"answer-1"},
			wantConsumer: []string{EventChoiceSelected},
		},
		{
			name: "card resolved by agent mid-call",
			mutate: func(ctx context.Context, t *testing.T, h *restHarness) int64 {
				seq, err := appendEvent(ctx, h.cc.AppendEvent, &ccevent.Event{
					SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
					Payload: blockUpsertedPayload(json.RawMessage(resolvedCardJSON), "", Writer{}),
				})
				if err != nil {
					t.Fatal(err)
				}
				return seq
			},
			answer:       slackcards.SlackAnswer{Answered: true, Label: "Merge"},
			wantAppended: true,
			wantOptionID: []string{"answer-1"},
			wantConsumer: []string{EventChoiceSelected},
			wantSlackURL: slackPermalink,
			wantResolved: true,
		},
		{
			name: "cc-slack error with card rebound mid-call",
			mutate: func(ctx context.Context, t *testing.T, h *restHarness) int64 {
				seq, err := appendEvent(ctx, h.cc.AppendEvent, &ccevent.Event{
					SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
					Payload: blockUpsertedPayload(json.RawMessage(reboundCardJSON), "", Writer{}),
				})
				if err != nil {
					t.Fatal(err)
				}
				return seq
			},
			answerErr:    errors.New("cc-slack down"),
			wantAppended: true,
			wantOptionID: []string{"answer-1"},
			wantConsumer: []string{EventChoiceSelected},
			wantSlackURL: reboundPermalink,
		},
		{
			name: "cc-slack error with card unsynced mid-call",
			mutate: func(ctx context.Context, t *testing.T, h *restHarness) int64 {
				seq, err := appendEvent(ctx, h.cc.AppendEvent, &ccevent.Event{
					SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
					Payload: blockUpsertedPayload(json.RawMessage(unsyncedCardJSON), "", Writer{}),
				})
				if err != nil {
					t.Fatal(err)
				}
				return seq
			},
			answerErr:    errors.New("cc-slack down"),
			wantAppended: true,
			wantOptionID: []string{"answer-1"},
			wantConsumer: []string{EventChoiceSelected},
		},
		{
			name: "lost race to Slack with slack-sync answered mid-call appends nothing",
			mutate: func(ctx context.Context, t *testing.T, h *restHarness) int64 {
				answer := `{"waits":"step-3:merge","label":"Hold","at":"2026-10-23T17:21:00Z","permalink":"` + slackPermalink + `"}`
				raw, _ := json.Marshal(body{Answer: json.RawMessage(answer)})
				hc := ccd.HandlerCtx{
					Ctx:    ctx,
					Env:    ccd.Envelope{Session: "s1", ClaudePID: 100, Scope: "/repo", Body: raw},
					Window: subject.Window{Session: "s1", ClaudePID: 100},
					Scope:  "/repo",
					Subjects: subject.Resolver{
						Store:  ccstore.NewSubjectStore(h.cc.DB()),
						Policy: subject.Policy{Active: func(s subject.Subject) bool { return s.Status == statusOpen }},
					},
					DB:     h.cc.DB(),
					Append: h.cc.AppendEvent,
				}
				if r := handleSlackAnswer(hc); !r.OK {
					t.Fatalf("in-flight slack answer: %s", r.Error)
				}
				evs, err := loadEvents(ctx, h.cc.DB(), h.id)
				if err != nil {
					t.Fatal(err)
				}
				return evs[len(evs)-1].Seq
			},
			answer:       slackcards.SlackAnswer{Answered: false, Label: "Hold"},
			wantAppended: false,
			wantOptionID: []string{"answer-2"},
			wantConsumer: []string{},
			wantSlackURL: slackPermalink,
			wantResolved: true,
		},
		{
			name: "lost race to Slack with card unsynced mid-call appends nothing",
			mutate: func(ctx context.Context, t *testing.T, h *restHarness) int64 {
				seq, err := appendEvent(ctx, h.cc.AppendEvent, &ccevent.Event{
					SubjectID: h.id, Origin: ccevent.OriginAgent, Type: EventBlockUpserted,
					Payload: blockUpsertedPayload(json.RawMessage(unsyncedCardJSON), "", Writer{}),
				})
				if err != nil {
					t.Fatal(err)
				}
				return seq
			},
			answer:       slackcards.SlackAnswer{Answered: false, Label: "Hold"},
			wantAppended: false,
			wantOptionID: nil,
			wantConsumer: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var h *restHarness
			var midSeq int64
			h = newSyncedRestHarness(t, func(ctx context.Context, _, _, _ string, _ bool, _, _ string) (slackcards.SlackAnswer, error) {
				midSeq = tt.mutate(ctx, t, h)
				return tt.answer, tt.answerErr
			})

			w := h.post(t, `{"subject":"board--abcd0000","nonce":"n1","interaction":{"type":"choice.selected","blockId":"step-3:merge-answer","optionIds":["answer-1"]}}`)
			if w.Code != http.StatusOK {
				t.Fatalf("pick = %d %s", w.Code, w.Body)
			}
			var resp struct {
				Seq int64 `json:"seq"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}

			after, err := loadEventsAfter(t.Context(), h.cc.DB(), h.id, midSeq)
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantAppended {
				if len(after) != 1 || after[0].Origin != ccevent.OriginHuman || after[0].Type != EventChoiceSelected {
					t.Fatalf("events after mid-call change = %+v, want one human choice.selected", after)
				}
				if resp.Seq != after[0].Seq {
					t.Fatalf("response seq = %d, want appended event seq %d", resp.Seq, after[0].Seq)
				}
			} else {
				if len(after) != 0 {
					t.Fatalf("events after mid-call change = %+v, want none", after)
				}
				if resp.Seq != midSeq {
					t.Fatalf("response seq = %d, want board head seq %d", resp.Seq, midSeq)
				}
			}

			st := h.reduce(t)
			if sel := st.Interactions.Choices["step-3:merge-answer"]; !slices.Equal(sel.OptionIDs, tt.wantOptionID) {
				t.Fatalf("selection = %v, want %v", sel.OptionIDs, tt.wantOptionID)
			}
			card := cardOf(t, st, "step-3:merge")
			gotSlackURL := ""
			if card.Slack != nil {
				gotSlackURL = card.Slack.URL
			}
			if gotSlackURL != tt.wantSlackURL {
				t.Fatalf("card slack URL = %q, want %q", gotSlackURL, tt.wantSlackURL)
			}
			if (card.Status == slackcards.Resolved) != tt.wantResolved {
				t.Fatalf("card status = %q, want resolved=%v", card.Status, tt.wantResolved)
			}

			ts := newTestSSEServer(t, h.cc)
			for _, consumer := range consumers {
				got := readSSEEventTypes(t, ts.URL+"/events?session="+h.id+"&consumer="+consumer+"&claude_pid=100&exclude_origin="+ccevent.OriginAgent)
				if !slices.Equal(got, tt.wantConsumer) {
					t.Errorf("consumer %s received %v, want %v", consumer, got, tt.wantConsumer)
				}
			}
		})
	}
}
