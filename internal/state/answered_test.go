package state_test

import (
	"testing"

	"github.com/yasyf/cc-present/internal/state"
)

func TestAnsweredByTreatsClearedChoiceDecisionAndInputAsUnanswered(t *testing.T) {
	ev := func(seq int64, origin, typ, body string) state.Event {
		return state.Event{Origin: origin, Type: typ, Seq: seq, Payload: eventPayload(t, typ, body)}
	}
	card := func(id, child string) string {
		return `{"id":"` + id + `","type":"card","title":"Ask?","children":[` + child + `]}`
	}
	choice := card("c1", `{"id":"q1","type":"choice","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`)
	approval := card("c2", `{"id":"q2","type":"approval","prompt":"Ship?"}`)
	input := card("c3", `{"id":"q3","type":"input","label":"Why?"}`)

	st, err := state.Reduce([]state.Event{
		ev(1, "agent", "doc.replaced", `{"revision":1,"doc":{"version":1,"title":"T","blocks":[`+choice+`,`+approval+`,`+input+`]}}`),
	})
	if err != nil {
		t.Fatalf("Reduce() error = %v", err)
	}
	for i, want := range []string{"c1", "c2", "c3"} {
		if id, ok := st.AnsweredBy(st.Doc.Blocks[i]); ok {
			t.Fatalf("initial %s: AnsweredBy = (%q, true), want false", want, id)
		}
	}

	apply := func(seq int64, typ, body string) {
		t.Helper()
		if err := st.Apply([]state.Event{ev(seq, "human", typ, body)}); err != nil {
			t.Fatalf("Apply(%s) error = %v", typ, err)
		}
	}

	apply(2, "choice.selected", `{"blockId":"q1","optionIds":["a"]}`)
	if id, ok := st.AnsweredBy(st.Doc.Blocks[0]); !ok || id != "q1" {
		t.Fatalf("choice option: AnsweredBy = (%q, %v), want (q1, true)", id, ok)
	}
	apply(3, "choice.selected", `{"blockId":"q1","optionIds":[]}`)
	if id, ok := st.AnsweredBy(st.Doc.Blocks[0]); ok {
		t.Fatalf("cleared choice: AnsweredBy = (%q, true), want false", id)
	}
	apply(4, "choice.selected", `{"blockId":"q1","optionIds":[],"other":"later"}`)
	if id, ok := st.AnsweredBy(st.Doc.Blocks[0]); !ok || id != "q1" {
		t.Fatalf("choice write-in: AnsweredBy = (%q, %v), want (q1, true)", id, ok)
	}
	apply(5, "choice.selected", `{"blockId":"q1","optionIds":[]}`)
	if id, ok := st.AnsweredBy(st.Doc.Blocks[0]); ok {
		t.Fatalf("cleared write-in choice: AnsweredBy = (%q, true), want false", id)
	}

	apply(6, "decision.created", `{"blockId":"q2","verdict":"approved"}`)
	if id, ok := st.AnsweredBy(st.Doc.Blocks[1]); !ok || id != "q2" {
		t.Fatalf("approval: AnsweredBy = (%q, %v), want (q2, true)", id, ok)
	}
	apply(7, "decision.created", `{"blockId":"q2","verdict":"cleared"}`)
	if id, ok := st.AnsweredBy(st.Doc.Blocks[1]); ok {
		t.Fatalf("cleared approval: AnsweredBy = (%q, true), want false", id)
	}

	apply(8, "input.submitted", `{"blockId":"q3","text":"because"}`)
	if id, ok := st.AnsweredBy(st.Doc.Blocks[2]); !ok || id != "q3" {
		t.Fatalf("input: AnsweredBy = (%q, %v), want (q3, true)", id, ok)
	}
	apply(9, "input.submitted", `{"blockId":"q3","text":""}`)
	if id, ok := st.AnsweredBy(st.Doc.Blocks[2]); ok {
		t.Fatalf("cleared input: AnsweredBy = (%q, true), want false", id)
	}
}
