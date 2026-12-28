package slackcards_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/slackcards"
)

const permalink = "https://example.slack.com/archives/D1/p1800000001000100"

func card(t *testing.T, raw string) *doc.Card {
	t.Helper()
	blk, err := doc.DecodeBlock(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	c, ok := blk.(*doc.Card)
	if !ok {
		t.Fatalf("decoded a %s, want a card", blk.BlockType())
	}
	return c
}

func askCard(options string) string {
	return `{"id":"step-3:merge","type":"card","title":"Merge #41 now?","summary":"CI is green.","children":[{"id":"q","type":"choice","options":[` + options + `]}]}`
}

func TestCheckHoldsACardToTheRulesBothSurfacesShare(t *testing.T) {
	ok := `{"id":"o1","label":"Merge","recommended":true},{"id":"o2","label":"Hold"}`
	if _, err := slackcards.Check(card(t, askCard(ok))); err != nil {
		t.Fatalf("a card with one recommended answer: %v", err)
	}
	if _, err := slackcards.Check(card(t, askCard(`{"id":"o1","label":"Merge"},{"id":"o2","label":"Hold"}`))); err != nil {
		t.Fatalf("a card with no recommendation still asks a simple question: %v", err)
	}
	tests := map[string]string{
		"mirror false":        strings.Replace(askCard(ok), `"type":"card",`, `"type":"card","mirror":false,`, 1),
		"five answers":        askCard(`{"id":"o1","label":"A"},{"id":"o2","label":"B"},{"id":"o3","label":"C"},{"id":"o4","label":"D"},{"id":"o5","label":"E"}`),
		"two questions":       `{"id":"c","type":"card","title":"Both?","children":[{"id":"a","type":"approval"},{"id":"b","type":"input","label":"Why?"}]}`,
		"no words":            `{"id":"c","type":"card","children":[{"id":"a","type":"approval"}]}`,
		"two recommendations": askCard(`{"id":"o1","label":"Merge","recommended":true},{"id":"o2","label":"Hold","recommended":true}`),
		"an Other answer":     askCard(`{"id":"o1","label":"Merge","recommended":true},{"id":"o2","label":"Other"}`),
		"a marked label":      askCard(`{"id":"o1","label":"Merge (Recommended)","recommended":true}`),
		"a repeated answer":   askCard(`{"id":"o1","label":"Merge","recommended":true},{"id":"o2","label":"Merge"}`),
		"a multi-select":      strings.Replace(askCard(ok), `"type":"choice",`, `"type":"choice","multi":true,`, 1),
		"no question":         `{"id":"step-3:merge","type":"card","title":"Merge #41 now?","children":[]}`,
	}
	for name, raw := range tests {
		if _, err := slackcards.Check(card(t, raw)); err == nil {
			t.Errorf("%s: Check passed it", name)
		}
	}
}

func TestACardsOwnExplainMoreReachesSlackOnceAndCountsAsNoAnswer(t *testing.T) {
	c := card(t, askCard(`{"id":"o1","label":"A","recommended":true},{"id":"o2","label":"B"},{"id":"o3","label":"C"},{"id":"o4","label":"D"},{"id":"more","label":"Explain more"}`))
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatalf("a card carrying its own Explain more: %v", err)
	}
	if got := slackcards.ToSlack(c, q, nil).Options; !slices.Equal(got, []string{"A", "B", "C", "D"}) {
		t.Errorf("Slack options = %q, want the four answers with no Explain more beside cc-slack's own", got)
	}
	ch := q.(*doc.Choice)
	if !slackcards.ExplainsMore(ch, []string{"more"}) || slackcards.ExplainsMore(ch, []string{"o2"}) {
		t.Error("ExplainsMore must hold for the Explain more pick alone")
	}
}

func TestToSlackAsksTheSameQuestionAndLinksItsPRs(t *testing.T) {
	c := card(t, `{"id":"step-3:merge","type":"card","title":"Merge #41 now?","summary":"CI is green.","supersedes":["`+permalink+`"],"children":[`+
		`{"id":"pr","type":"pr","repo":"acme/app","number":41},`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Hold"},{"id":"o2","label":"Merge","recommended":true}]}]}`)
	ch, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, ch, nil)
	want := slackcards.StatusCard{
		Supersedes: []string{permalink},
		Status:     "needs_you", Title: "Merge #41 now?", Body: "CI is green.\n<https://github.com/acme/app/pull/41|app PR 41>",
		Options: []string{"Hold", "Merge"}, Recommended: "Merge", Waits: "step-3:merge",
		Refs: []slackcards.Ref{{URL: "https://github.com/acme/app/pull/41"}},
	}
	if g, w := string(mustJSON(t, got)), string(mustJSON(t, want)); g != w {
		t.Fatalf("ToSlack = %s\nwant %s", g, w)
	}
}

func TestACardLinkGoesToThatCardsSlackMessage(t *testing.T) {
	c := card(t, `{"id":"card-a","type":"card","title":"Land it?","summary":"Waits on [the window question](card:card-b).","children":[`+
		`{"id":"md","type":"markdown","md":"Also [a gone one](card:card-c)."},`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Hold"},{"id":"o2","label":"Land"}]}]}`)
	ch, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, ch, slackcards.Posts{"card-b": permalink}).Body
	if want := "Waits on <" + permalink + "|the window question>.\nAlso a gone one."; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestACardThatReplacesAPostTakesThatPostToSlack(t *testing.T) {
	c := card(t, `{"id":"step-3:merge","type":"card","title":"Merge #41 now?","replaces":"`+permalink+`","children":[`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Hold"},{"id":"o2","label":"Merge","recommended":true}]}]}`)
	ch, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := slackcards.ToSlack(c, ch, nil); got.Replaces != permalink {
		t.Fatalf("ToSlack = %+v, want it to replace %s", got, permalink)
	}
}

func TestFromSlackBuildsACardThatPassesCheckAndKeepsItsLinks(t *testing.T) {
	raw, err := slackcards.FromSlack(slackcards.Posted{
		Waits: "step-3:merge", Title: "Merge #41 now?", Body: "CI is green on <https://github.com/acme/app/pull/41|app PR 41>.",
		Options: []string{"Merge", "Hold"}, Recommended: "Merge", Permalink: permalink,
		PRs: []slackcards.PR{{Repo: "acme/app", Number: 41}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := card(t, string(raw))
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatalf("the mirrored card breaks the rules: %v", err)
	}
	ch := q.(*doc.Choice)
	if c.Slack == nil || c.Slack.URL != permalink {
		t.Fatalf("card links %+v, want the Slack permalink", c.Slack)
	}
	if ch.ID != slackcards.AnswerID("step-3:merge") || !ch.Options[0].Recommended || ch.Options[0].Label != "Merge" {
		t.Fatalf("question = %+v, want Merge recommended first", ch)
	}
	var context *doc.Markdown
	var prs []*doc.PR
	for _, child := range c.Children {
		switch b := child.(type) {
		case *doc.Markdown:
			context = b
		case *doc.PR:
			prs = append(prs, b)
		}
	}
	if context == nil || context.Md != "CI is green on [app PR 41](https://github.com/acme/app/pull/41)." {
		t.Errorf("context = %+v, want the Slack link as a markdown link", context)
	}
	if len(prs) != 1 || prs[0].Repo != "acme/app" || prs[0].Number != 41 {
		t.Errorf("PR cards = %+v, want acme/app 41", prs)
	}
}

func TestAnAnswerCrossesBetweenSurfacesUnchanged(t *testing.T) {
	c := card(t, askCard(`{"id":"o1","label":"Merge","recommended":true},{"id":"o2","label":"Hold"}`))
	q, _ := slackcards.Question(c)
	ch := q.(*doc.Choice)
	tests := []struct {
		label string
		other bool
		ids   []string
		text  string
	}{
		{"Hold", false, []string{"o2"}, ""},
		{"Merge after the freeze", true, []string{}, "Merge after the freeze"},
		{"Hold", true, []string{}, "Hold"},
	}
	for _, tt := range tests {
		ids, text := slackcards.Selection(ch, tt.label, tt.other)
		if !slices.Equal(ids, tt.ids) || text != tt.text {
			t.Errorf("Selection(%q, %v) = %v %q, want %v %q", tt.label, tt.other, ids, text, tt.ids, tt.text)
		}
		if label, other := slackcards.Label(ch, ids, text); label != tt.label || other != tt.other {
			t.Errorf("Label(%v, %q) = %q %v, want %q %v", ids, text, label, other, tt.label, tt.other)
		}
	}
}

func TestAnApprovalAndAnInputAskInSlack(t *testing.T) {
	approval := card(t, `{"id":"ship","type":"card","title":"Ship it?","children":[{"id":"a","type":"approval","prompt":"Approve the release"}]}`)
	q, err := slackcards.Check(approval)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(approval, q, nil)
	if !slices.Equal(got.Options, []string{"Approve", "Reject"}) || got.Recommended != "" || got.Body != "Approve the release" {
		t.Fatalf("approval = %+v, want Approve and Reject, with its prompt in the body", got)
	}

	input := card(t, `{"id":"name","type":"card","children":[{"id":"i","type":"input","label":"What should it be called?"}]}`)
	if q, err = slackcards.Check(input); err != nil {
		t.Fatal(err)
	}
	got = slackcards.ToSlack(input, q, nil)
	if len(got.Options) != 0 || got.Title != "What should it be called?" || got.Waits != "name" {
		t.Fatalf("input = %+v, want its label as the question and no preset answers", got)
	}
}

func TestAnApprovalAnswerCrossesBetweenSurfaces(t *testing.T) {
	tests := []struct {
		label   string
		other   bool
		verdict string
		note    string
	}{
		{"Approve", false, "approved", ""},
		{"Reject", false, "rejected", ""},
		{"Only after the freeze", true, "rejected", "Only after the freeze"},
	}
	for _, tt := range tests {
		if verdict, note := slackcards.ApprovalVerdict(tt.label, tt.other); verdict != tt.verdict || note != tt.note {
			t.Errorf("ApprovalVerdict(%q, %v) = %q %q, want %q %q", tt.label, tt.other, verdict, note, tt.verdict, tt.note)
		}
	}
	if got := slackcards.ApprovalLabel("approved"); got != "Approve" {
		t.Errorf("ApprovalLabel(approved) = %q", got)
	}
	if got := slackcards.ApprovalLabel("rejected"); got != "Reject" {
		t.Errorf("ApprovalLabel(rejected) = %q", got)
	}
}

func TestALongBodyAndALongTitleReachSlackWhole(t *testing.T) {
	c := card(t, askCard(`{"id":"o1","label":"Land","recommended":true},{"id":"o2","label":"Hold"}`))
	c.Title = strings.Repeat("A long question. ", 12)
	c.Summary = strings.Repeat("A long summary. ", 400)
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, q, nil)
	if !strings.Contains(got.Body, c.Summary) {
		t.Errorf("body of %d characters lost the summary", len(got.Body))
	}
	if !strings.HasPrefix(got.Body, "*"+c.Title+"*") {
		t.Errorf("body opens %q, want the whole of the clipped title", got.Body[:40])
	}
}

func TestAPRCarryingItsLinesDrawsAsAPRNotALink(t *testing.T) {
	c := card(t, `{"id":"card-r1","type":"card","title":"Land the relay fix?","children":[`+
		`{"id":"p","type":"pr","repo":"acme/app","number":41,"title":"Relay fix","head":"abc1234","change":"Chats load","plan":"Nothing differed","eli5":"Chats come back on their own.","blocker":"Your tap"},`+
		`{"id":"plain","type":"pr","repo":"acme/app","number":42},`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Approve","recommended":true},{"id":"o2","label":"Hold"}]}]}`)
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, q, nil)
	want := []slackcards.CardPR{{URL: "https://github.com/acme/app/pull/41", Title: "Relay fix", Head: "abc1234", Change: "Chats load", Plan: "Nothing differed", ELI5: "Chats come back on their own.", Blocks: "Your tap"}}
	if !slices.Equal(got.PRs, want) {
		t.Errorf("prs = %+v, want %+v", got.PRs, want)
	}
	if strings.Contains(got.Body, "PR 41") || !strings.Contains(got.Body, "app PR 42") || len(got.Refs) != 1 {
		t.Errorf("body %q refs %+v, want only the PR with no lines as a link", got.Body, got.Refs)
	}
}

func TestOnlyAPRAskingForItsTapIsPassedOnForItsApprove(t *testing.T) {
	c := card(t, `{"id":"card-t1","type":"card","title":"May a run read another run's step log?","children":[`+
		`{"id":"p1","type":"pr","repo":"acme/app","number":41,"change":"Chats load","tap":true},`+
		`{"id":"p2","type":"pr","repo":"acme/app","number":42,"change":"Logs read"},`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Leave it as is","recommended":true},{"id":"o2","label":"Build it as its own change"}]}]}`)
	if got, want := slackcards.TapPRs(c), []string{"https://github.com/acme/app/pull/41"}; !slices.Equal(got, want) {
		t.Errorf("tap prs = %q, want %q", got, want)
	}
}

func TestALongAnswerIsCutForItsButtonAndStillNamesItsOption(t *testing.T) {
	long := strings.Repeat("Refuse with rebuild ", 12)
	c := card(t, askCard(`{"id":"o1","label":"`+long+`","hint":"keeps your line","recommended":true},{"id":"o2","label":"Hold","hint":"waits"}`))
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, q, nil)
	button := got.Options[0]
	if n := utf8.RuneCountInString(button); n != 200 || !strings.HasSuffix(button, "…") || got.Recommended != button {
		t.Fatalf("button %q is %d characters, recommended %q; want it cut to 200 with an ellipsis", button, n, got.Recommended)
	}
	if want := map[string]string{button: long + "\nkeeps your line", "Hold": "waits"}; !reflect.DeepEqual(got.Hints, want) {
		t.Errorf("hints = %q, want %q", got.Hints, want)
	}
	if strings.Contains(got.Body, "keeps your line") {
		t.Errorf("body %q repeats an option the card lists beside its button", got.Body)
	}
	ch := q.(*doc.Choice)
	if ids, text := slackcards.Selection(ch, button, false); !slices.Equal(ids, []string{"o1"}) || text != "" {
		t.Errorf("a tap on the cut button selected %v %q, want o1", ids, text)
	}
	if label, other := slackcards.Label(ch, []string{"o1"}, ""); label != button || other {
		t.Errorf("a board pick answered Slack with %q %v, want the button's own words", label, other)
	}
}

func TestALabelPastAButtonReachesSlackWhole(t *testing.T) {
	label := strings.Repeat("Keep the held steps under a job ", 5)
	c := card(t, askCard(`{"id":"o1","label":"`+label+`"},{"id":"o2","label":"Hold"}`))
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, q, nil)
	if got.Options[0] != label {
		t.Fatalf("option = %q, want the label whole", got.Options[0])
	}
	if _, repeated := got.Hints[label]; repeated {
		t.Errorf("hints = %q, want no second copy of a label that is whole", got.Hints)
	}
}

func TestEveryPickDrawsWhatItDoes(t *testing.T) {
	c := card(t, askCard(`{"id":"o1","label":"Title alone","md":"Nothing changes for [you](https://example.com/a)."},`+
		`{"id":"o2","label":"Title plus","hint":"Costs a summary","md":"Agent writes more."},`+
		`{"id":"o3","label":"Detail only","detail":{"md":"It waits a week."}},`+
		`{"id":"o4","label":"Facts","facts":[{"label":"Cost","value":"1 hour"}]}`))
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"Title alone": "Nothing changes for <https://example.com/a|you>.",
		"Title plus":  "Costs a summary\nAgent writes more.",
		"Detail only": "It waits a week.",
		"Facts":       "*Cost:* 1 hour",
	}
	if got := slackcards.ToSlack(c, q, nil).Hints; !reflect.DeepEqual(got, want) {
		t.Errorf("hints = %q, want %q", got, want)
	}
}

func TestALongBodyReachesCCSlackWhole(t *testing.T) {
	md := strings.Repeat("word ", 700)
	c := card(t, `{"id":"c","type":"card","title":"T?","children":[{"id":"m","type":"markdown","md":"`+md+`"},{"id":"a","type":"approval"}]}`)
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(slackcards.ToSlack(c, q, nil).Body); n < len(strings.TrimSpace(md)) {
		t.Fatalf("body is %d characters, want all %d of the markdown", n, len(strings.TrimSpace(md)))
	}
}

func TestImagesNamesEachPicture(t *testing.T) {
	sha := strings.Repeat("a", 64)
	c := card(t, `{"id":"layout","type":"card","title":"Which layout?","children":[`+
		`{"id":"now","type":"image","src":"asset:`+sha+`","alt":"the dashboard","caption":"Today"},`+
		`{"id":"plain","type":"image","src":"https://example.com/a.png","alt":"a chart"},`+
		`{"id":"q","type":"choice","options":[`+
		`{"id":"a","label":"Feed first","visual":{"id":"va","type":"image","src":"asset:`+sha+`","alt":"feed"}},`+
		`{"id":"b","label":"Pieces first"}]}]}`)
	want := []slackcards.Image{
		{Src: "asset:" + sha, Title: "Today"},
		{Src: "https://example.com/a.png", Title: "a chart"},
		{Src: "asset:" + sha, Title: "Feed first"},
	}
	if got := slackcards.Images(c); !slices.Equal(got, want) {
		t.Fatalf("Images = %+v, want %+v", got, want)
	}
}

func TestSameIsFalseWhenWhatSlackShowsChanges(t *testing.T) {
	base := `{"id":"c","type":"card","title":"Ship it?","children":[%s{"id":"a","type":"approval"}]}`
	plain := card(t, fmt.Sprintf(base, ""))
	if !slackcards.Same(plain, card(t, fmt.Sprintf(base, ""))) {
		t.Error("two identical cards differ")
	}
	if slackcards.Same(plain, card(t, fmt.Sprintf(base, `{"id":"m","type":"markdown","md":"New context."},`))) {
		t.Error("new context left the post unchanged")
	}
	if slackcards.Same(plain, card(t, fmt.Sprintf(base, `{"id":"i","type":"image","src":"https://example.com/a.png","alt":"a"},`))) {
		t.Error("a new image left the post unchanged")
	}
}

func TestNudgeNamesWhatStaysOffSlackUnlessTheAuthorSaidSo(t *testing.T) {
	block := func(raw string) doc.Block {
		b, err := doc.DecodeBlock(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	twoParts := `{"id":"c","type":"card",%s"title":"Both?","children":[{"id":"a","type":"approval","prompt":"One?"},{"id":"b","type":"approval","prompt":"Two?"}]}`
	if got := slackcards.Nudge(block(fmt.Sprintf(twoParts, ""))); !strings.Contains(got, `"mirror": false`) {
		t.Errorf("a multi-part card: nudge %q, want it to name the mirror field", got)
	}
	if got := slackcards.Nudge(block(fmt.Sprintf(twoParts, `"mirror":false,`))); got != "" {
		t.Errorf("a card that says mirror false: nudge %q", got)
	}
	if got := slackcards.Nudge(block(`{"id":"q","type":"approval"}`)); !strings.Contains(got, "put it in a card") {
		t.Errorf("a bare question: nudge %q", got)
	}
	for _, simple := range []string{
		`{"id":"c","type":"card","title":"Ship?","children":[{"id":"a","type":"approval"}]}`,
		`{"id":"c","type":"card","title":"Notes","children":[{"id":"m","type":"markdown","md":"No question."}]}`,
		`{"id":"m","type":"markdown","md":"No question."}`,
	} {
		if got := slackcards.Nudge(block(simple)); got != "" {
			t.Errorf("%s: nudge %q", simple, got)
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestASlackBodyCrossesToTheBoardAndBackUnchanged(t *testing.T) {
	body := "This also means:\n1. Nothing copies it to the laptop.\n2. See <https://github.com/acme/app/pull/41|app PR 41>."
	raw, err := slackcards.FromSlack(slackcards.Posted{Waits: "rule:5c0e9a1", Title: "Did I read it right?", Body: body, Options: []string{"Right", "Some wrong"}, Recommended: "Right", Permalink: permalink})
	if err != nil {
		t.Fatal(err)
	}
	c := card(t, string(raw))
	ch, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := slackcards.ToSlack(c, ch, nil).Body; got != body {
		t.Fatalf("ToSlack body = %q, want the Slack body back: %q", got, body)
	}
}

func TestStruckContextStaysOffTheSlackCard(t *testing.T) {
	c := card(t, `{"id":"step-3:merge","type":"card","title":"Merge #41 now?","children":[`+
		`{"id":"old","type":"markdown","md":"Wait for the freeze.","struck":true},{"id":"now","type":"markdown","md":"The freeze is over."},`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Merge","recommended":true},{"id":"o2","label":"Hold"}]}]}`)
	ch, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := slackcards.ToSlack(c, ch, nil).Body; got != "The freeze is over." {
		t.Fatalf("ToSlack body = %q, want only the live context", got)
	}
}

func TestALongTitleReachesSlackCutTo140CharactersWithAnEllipsis(t *testing.T) {
	ok := `{"id":"o1","label":"Merge","recommended":true}`
	long := card(t, askCard(ok))
	long.Title = "“" + strings.Repeat("é", 200) + "” right?"
	ch, err := slackcards.Check(long)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(long, ch, nil).Title
	if n := len([]rune(got)); n != 140 || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "“éé") {
		t.Fatalf("a 209-character title reached Slack's header as %d characters: %q", n, got)
	}
	exact := card(t, askCard(ok))
	exact.Title = strings.Repeat("a", 140)
	if got := slackcards.ToSlack(exact, ch, nil).Title; got != exact.Title {
		t.Fatalf("a 140-character title changed to %q", got)
	}
}

func TestTheSlackCardNamesWhatEachAnswerIsBuiltOn(t *testing.T) {
	c := card(t, askCard(`{"id":"o1","label":"Ship it","recommended":true,"build":{"repo":"yasyf/cc-present","branch":"faster-boards"}},{"id":"o2","label":"Hold","build":{"none":"a process pick"}}`))
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, q, nil)
	want := map[string]string{
		"Ship it": "Built on <https://github.com/yasyf/cc-present/tree/faster-boards|yasyf/cc-present faster-boards>",
		"Hold":    "Builds nothing: a process pick",
	}
	if !reflect.DeepEqual(got.Hints, want) {
		t.Errorf("hints = %q, want %q", got.Hints, want)
	}
}

func TestToSlackTurnsALinkInTheSummaryIntoASlackLink(t *testing.T) {
	c := card(t, `{"id":"step-3:merge","type":"card","title":"Merge?","summary":"Read [the plan](https://docs.example.com/plan) first.","children":[`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Hold"},{"id":"o2","label":"Merge","recommended":true}]}]}`)
	ch, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := slackcards.ToSlack(c, ch, nil).Body; got != "Read <https://docs.example.com/plan|the plan> first." {
		t.Fatalf("Body = %q", got)
	}
}

func TestToSlackDrawsAResolvedReferenceAsItsLabelOrItsLink(t *testing.T) {
	const sha = "ec72f20000000000000000000000000000000000000000000000000000000000"
	for summary, want := range map[string]string{
		`Doc [a5bbb4b](<> "ref:` + sha + `") says why.`:                                    "Doc a5bbb4b says why.",
		`Plan [1cc85e1](<> "ref:` + sha + `") is the spec.`:                                "Plan 1cc85e1 is the spec.",
		`See [pool.go:63](<https://github.com/o/r/blob/x/pool.go#L63> "ref:` + sha + `").`: "See <https://github.com/o/r/blob/x/pool.go#L63|pool.go:63>.",
	} {
		raw, err := json.Marshal(map[string]any{"id": "c", "type": "card", "title": "T", "summary": summary, "children": []any{map[string]any{"id": "q", "type": "choice", "options": []any{map[string]any{"id": "o1", "label": "Hold"}, map[string]any{"id": "o2", "label": "Go", "recommended": true}}}}})
		if err != nil {
			t.Fatal(err)
		}
		c := card(t, string(raw))
		ch, err := slackcards.Check(c)
		if err != nil {
			t.Fatal(err)
		}
		if got := slackcards.ToSlack(c, ch, nil).Body; got != want {
			t.Errorf("Body of %q = %q, want %q", summary, got, want)
		}
	}
}

func TestACardShowsALeadItsSummaryRepeatsOnce(t *testing.T) {
	for md, want := range map[string]string{
		"Checks passed\non every job.\n\nIt ships tonight.": "Checks passed on every job.\nIt ships tonight.",
		"Checks passed on every job.":                       "Checks passed on every job.",
		"It ships tonight.":                                 "Checks passed on every job.\nIt ships tonight.",
	} {
		c := card(t, `{"id":"step-3:merge","type":"card","title":"Merge?","summary":"Checks passed on every job.","children":[`+
			`{"id":"why","type":"markdown","md":`+strconv.Quote(md)+`},{"id":"q","type":"approval"}]}`)
		q, err := slackcards.Check(c)
		if err != nil {
			t.Fatal(err)
		}
		if got := slackcards.ToSlack(c, q, nil).Body; got != want {
			t.Errorf("markdown %q: Body = %q, want %q", md, got, want)
		}
	}
}

func TestToSlackDrawsAPackBlockThatNamesAPictureAndALinkAsAWorkObject(t *testing.T) {
	c := card(t, `{"id":"card-relay","type":"card","title":"Which relay?","summary":"The relay drops one in ten.","children":[`+
		`{"id":"relay-diagram","type":"lr.arch","title":"The relay","doc":{"arch":1},"picture":"/state/diagrams/relay-diagram.png","link":"http://mac.tail1.ts.net:61210/#/question/card-relay"},`+
		`{"id":"relay-plain","type":"lr.arch","doc":{"arch":1}},`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Fix it","recommended":true},{"id":"o2","label":"Keep it"}]}]}`)
	ch, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, ch, nil).Artifacts
	want := []slackcards.Artifact{{Title: "The relay", Kind: "arch", URL: "http://mac.tail1.ts.net:61210/#/question/card-relay", Image: "/state/diagrams/relay-diagram.png"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Artifacts = %+v, want %+v", got, want)
	}
}

func TestToSlackPRCarriesDemoLinkAndPosterStill(t *testing.T) {
	c := card(t, `{"id":"card-demo","type":"card","title":"Land PR #41?","children":[`+
		`{"id":"p","type":"pr","repo":"acme/app","number":41,"title":"Relay fix","head":"abc1234","change":"Chats load","video":"https://cdn.example.com/demo.webm","poster":"https://cdn.example.com/poster.png"},`+
		`{"id":"q","type":"choice","options":[{"id":"o1","label":"Approve","recommended":true},{"id":"o2","label":"Hold"}]}]}`)
	q, err := slackcards.Check(c)
	if err != nil {
		t.Fatal(err)
	}
	got := slackcards.ToSlack(c, q, nil)
	if len(got.PRs) != 1 || got.PRs[0].ShowMe != "[Watch demo](https://cdn.example.com/demo.webm)" {
		t.Fatalf("prs = %+v, want demo link in ShowMe", got.PRs)
	}
	wantImgs := []slackcards.Image{{Src: "https://cdn.example.com/poster.png", Title: "Relay fix"}}
	if imgs := slackcards.Images(c); !slices.Equal(imgs, wantImgs) {
		t.Fatalf("Images = %+v, want %+v", imgs, wantImgs)
	}
}
