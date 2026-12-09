# Block reference

The document is JSON, validated by `push --dry-run` before anything touches the daemon. This page is the full authoring surface: the envelope, every block type, the composition rules, and a worked document.

## Document envelope

```json
{
  "version": 1,
  "title": "26 openers, redrafted",
  "intro": "Optional markdown shown under the title.",
  "stats": [ { "label": "repos drafted", "value": "26" } ],
  "submit": { "label": "Approve openers", "note": "Approving green-lights the retrofit." },
  "blocks": []
}
```

- `version` is always `1`; `title` is required and seeds the URL slug.
- `stats` renders a headline number row — use it for scale ("26 repos", "3 flagged").
- `submit` labels the submit bar; `note` states exactly what submitting commits the human to. Omit `submit` for a purely informational page.
- `presentation` (optional) is `focus` or `board` — a per-push hint for the default view. The viewer's own toggle overrides it.
- `stats` holds facts about the subject, never progress such as "5 answered". The board counts progress itself, and a stale tally contradicts it.
- `sources` (optional) maps an alias to a file you cite by line: `{ "plan": "docs/replan.md@bb8b40dfc40" }` or an absolute path. `(plan 52, 208)` in any markdown then links to those lines. See "Cite code and records".

## Cite code and records

Markdown cites become short chips that open GitHub and show the code on hover. The CLI resolves them on `start --doc`, `push`, and `update-block`, against the same root as `code` blocks: `--root`, else the git toplevel.

- Code: `` `go/sand/internal/pool.go:63,86-88` @ bb8b40dfc40 ``. The sha is optional (default `HEAD`) and disappears from the rendered text. A follow-up cite to the same file is `` `:1034` ``.
- cc-notes records and commits: a bare id in parentheses, `(7c2ceba)` or `(7c2ceba, e83dc80)`.
- Plan or doc lines: declare the file in `sources`, then write `(plan 52, 193)`.

Every cite must resolve. The CLI lists the ones that don't on stderr; fix the path, sha, or alias instead of leaving opaque ids for the human.

## Composition rules

- **Cards are decision units.** Each card carries one thing to sign off: the content blocks, then the `choice`/`approval` that decides it.
- **Sections are tiers.** A `section` is a header marker grouping the cards after it ("Flagged — fix first", "Tier A").
- **One nesting level.** `blocks` is a flat list of sections, cards, and leaves; a card nests leaf blocks only — never a section or another card.
- **Ids are globally unique kebab-case**, card children included. Choice option ids are unique within their block.
- **Agent-owned display state** rides the document: `card.status`, `progress.state`, `chips`, `struck` markdown. Human verdicts live outside it — re-upserting a block never clobbers a decision.
- **Rounds partition the board over time.** A submit on a board you've touched closes the round: those blocks freeze read-only into the "Earlier rounds" drawer, opened from the header's progress menu, and only blocks you upsert afterward render live. Re-upsert a block (even unchanged) to carry it into the new round.

### Content density

The UI clamps long prose behind "Show more": option bodies at 3 lines, approval replies at 4. Write for the fold. The label carries the pick and `hint` the one-line why; `md` and `detail` are optional depth.

```json
{ "id": "sqlite", "label": "Use SQLite because it gives us a single-file deployment with zero operational overhead, WAL supports our single-writer daemon, and migrating to Postgres later stays easy since all SQL lives in the store package" }
```

```json
{ "id": "sqlite", "label": "SQLite, single writer", "hint": "zero ops; rules out horizontal scaling", "md": "WAL fits the per-repo daemon; all SQL stays in `store`, so a later Postgres move is contained." }
```

The first buries the tradeoff in a label nobody scans; the second reads at a glance.

### Write a card

**A card has four parts.** The human reads the title and the lede, then decides; Background and option details wait behind a click.

1. **Title:** asks the question the card decides in 12 words or fewer, in the form "How do the two trees stay apart on dev?". A card with nothing to decide states what it shows, such as "Nine pull requests are being fixed; none needs you", and never asks a question. Plan boards are the exception: each behavior card's title is a claim, as "Present a plan" below says.
2. **Lede (`summary`):** at most 2 sentences and about 40 words. It says what is being decided and why it matters now. It never recaps earlier rulings, previews later cards, or lists the options in prose; the deck and the choice already show both.
3. **Decidable:** a `choice` or an `approval`. A card with several decidables gives each one a `prompt` stating its question; a push without them is rejected. A question never lives in a `record` fact or a markdown block.
4. **Optional Background:** holds the context before the first decidable and after the last. Context between two decidables stays on the card face, above the question it introduces. Earlier rulings the card builds on go here as one `record` block, one fact per ruling.

A `summary` takes the lede slot and collapses every other content block outside the decidables, lists and tables included, into a closed Background disclosure the human opens on demand; images stay on the card face. When the decision depends on content the human must read, such as a list of rules, drop the `summary` so the card's first markdown block becomes the lede, or move that content into the options.

- Quote the user's words with obvious typos fixed. A lead markdown block runs 120 words or fewer; its evidence goes in Background.
- Never use a bold sentence as a heading. Inside Background or an option body, use a markdown heading of 6 words or fewer; a `section` is top-level only and never goes inside a card.
- Keep a list to 5 bullets or fewer, one line each. Put comparisons in a `table` block, not parallel paragraphs.
- A card whose children run past ~2 screens splits into two cards.

**Bad.** An agent wrote this lede for a card that decides how to build two release channels:

> You ruled for channels from one branch, with the old build still fixable and releasable, and asked how to build it. All three ways below keep both trees on dev, build two sand binaries in CI, publish each to its own pointer, and let the flag pick one per person. They differ in how the two trees are kept apart: build tags in one tree, two folders in one Go module, or two Go modules. The code favors two folders. Who the flag picks and the release-tools approval stay as you answered them. Three more questions follow, each one the plan had settled without you: where the new cloud runs during the internal Mac week, whether a Mac below the minimum version may restart in the middle of a turn, and whether a sand started from a terminal installs updates on its own.

It runs 143 words, recaps four rulings, lists the three options, and previews three later questions. The question the card decides first appears in its third sentence. Below the lede, a bold "The same under all three." line headed a run of long bullets, every fact value carried a `warn` or `bad` tone, and only some options had a visual.

**Good.** The same card, rewritten:

```json
{
  "id": "card-tree-split",
  "type": "card",
  "title": "How do the two trees stay apart on dev?",
  "summary": "Both trees build from dev into two sand binaries, and this pick sets how every file and CI job tells them apart. The code today leans toward two folders.",
  "children": [
    {
      "id": "tree-split-rulings",
      "type": "record",
      "title": "Already decided",
      "facts": [
        { "label": "Branch", "value": "both channels from dev" },
        { "label": "Old build", "value": "stays fixable and releasable" },
        { "label": "Who gets which", "value": "flag picks per person" },
        { "label": "Release tools", "value": "approval as answered" }
      ]
    },
    {
      "id": "tree-split",
      "type": "choice",
      "options": [
        { "id": "build-tags", "label": "Build tags in one tree", "hint": "no moves; every file needs a tag",
          "facts": [ { "label": "files moved", "value": "none" }, { "label": "go.mod files", "value": "1" }, { "label": "mixing caught at", "value": "code review", "tone": "warn" } ] },
        { "id": "two-folders", "label": "Two folders, one module", "hint": "matches today's layout", "recommended": true,
          "facts": [ { "label": "files moved", "value": "new tree" }, { "label": "go.mod files", "value": "1" }, { "label": "mixing caught at", "value": "lint" } ] },
        { "id": "two-modules", "label": "Two Go modules", "hint": "hardest wall; two go.mod files to keep in step",
          "facts": [ { "label": "files moved", "value": "new tree" }, { "label": "go.mod files", "value": "2" }, { "label": "mixing caught at", "value": "compile", "tone": "good" } ] }
      ]
    }
  ]
}
```

The title asks the question, and the lede says what the pick sets. The three options share their fact labels, so the choice renders as a compare grid, and only the two values that separate the options carry a tone. The earlier rulings sit in the `record`, inside Background. Each of the three later questions gets its own card.

### Options

An option's row shows its `label` (the pick, ~6 words), its `hint` (the one-line why or cost), and its facts. The rest is optional depth.

- `facts` are 2–4 `{value, label?, tone?}` entries with the same labels in the same order on every option. A choice of 2–4 options whose labels match renders as a compare grid, options as columns and facts as rows. One mismatched label drops it back to a list of rows, silently. Options that differ in kind, not degree, skip facts and render as that list.
- A fact `value` is a number or a phrase of about 6 words, such as "~733 lines deleted" or "+6–15 min per landing", so it reads at a glance. Caveats and how it works go in `detail`, never in a fact.
- `tone` (`good`/`warn`/`bad`) marks only the one or two values that decide the pick, so they stand out against untoned neighbors.
- `md` is one short sentence under the label. Most options need none.
- `detail` holds `pros`, `cons`, and a longer `md`, opened on demand. Add it when an option needs more than its hint and facts; leave it out otherwise.
- Recommend at most one option (`recommended: true` on a single-select choice); it renders a stamp badge, replacing the old "Recommended —" `hint` prefix. Keep the word out of the label — a recommended option whose label says "recommended" is rejected.
- Never author an escape hatch: every choice already carries a write-in and a note thread as chrome, so don't add an "Other" option or promise a notes field. Every card and top-level block carries one Add note thread too (a top-level approval, choice, or interactive pack block keeps its own, and inside a card they share the card's). They come back in `outcomes`: a write-in as `other` on the choice, a note as `feedback` keyed to the block id.
- `visual` goes on every option of a choice or on none, and only where the picture beats a sentence (a `diagram` for a flow that differs between options, `code` for the shape an option produces, a `chart` for magnitudes). A picture shared by every option, such as today's flow, belongs once in Background. A decision that a label and a hint settle needs no visual.

A fact value written as a sentence turns the grid into a wall of text. An agent wrote this one as a single fact:

> about 733 lines deleted; one claim row and its compare-and-swap added, size not yet estimated; its epoch also orders run progress, so deleting it needs an epoch from SandSQL (about 0.5 day plus a resume test), or a resumed cloud run…

The rewrite keeps a short phrase in each fact and moves the caveats to `detail`:

```json
{
  "id": "claim-row",
  "label": "Replace the lock with a SandSQL claim row",
  "hint": "needs an epoch from SandSQL first",
  "facts": [
    { "label": "code", "value": "~733 lines deleted" },
    { "label": "added", "value": "1 claim row + CAS" },
    { "label": "prerequisite", "value": "SandSQL epoch, ~0.5 day" }
  ],
  "detail": {
    "md": "The old epoch also orders run progress, so deleting it needs an epoch from SandSQL and a resume test. The claim row's size is not estimated yet."
  }
}
```

## Composing for focus mode

A board with any decision unit opens in focus mode by default: one step at a time, the steps that decide something first and the read-only steps after them. The same document serves both views — these rules make it read well as a deck.

- **Each card is one focus step.** "Cards are decision units" is literal: the card renders as the step body and its controls decide it.
- **Doc order is deck order among decisions.** Order cards by decision priority — the human meets them one at a time. Read-only steps follow every decision, in document order.
- **A card fits one screen.** "Write a card" above sets the budget; an overlong card splits into multiple cards, same as on the board.
- **Context attaches forward.** A top-level run of content blocks (markdown, code, diff, diagram, image, table, progress, chart, term, filetree, record) attaches to the next card or decidable: its first markdown block is the step's lede when no card `summary` gives one, images stay on the card face, and the rest folds into Background. A trailing run is its own read-only step. Put context immediately before the decision it informs — a run cut off by a section header turns into a standalone read-only step at the end of the deck instead of attaching.
- **Sections are never steps.** A section surfaces as the tier label in the deck's progress header.
- **A lone approval swipes.** A step whose only decidable is an approval takes swipe-to-decide — right approves, left rejects. A card with several decidables decides by its controls only.
- **Content-only boards stay boards.** A push with no decision unit opens as the classic board; set `presentation` to override either default.

## Size caps

| Cap | Limit |
|---|---|
| Serialized document | 1 MiB |
| `data:` URI in `image.src` | 32 KiB |
| Local image file (inlined to an `asset:` ref) | 5 MiB |
| `diagram.source` | 8 KiB |
| `chart` | 6 series, 100 categories |
| `term.output` | 32 KiB |
| `filetree.entries` | 200 |
| `record` | 16 facts, 8 chips, 8 links |
| `draft.text` | 64 KiB |
| `triage.items` | 50 |

## Block types

### `section` — tier header (top level only)

```json
{ "id": "sec-flagged", "type": "section", "title": "Flagged — corrected before approval", "md": "Optional prose under the header." }
```

`writers` lists the tailnet device names that may post notes on the section, such as `["yphone", "yasyf-forge"]`. Any other device gets a 403 on a note and still reads and taps the board. `/p/<ref>?thread=<section id>` draws the section's notes, replies and cards as one scrolling thread with a composer; a card's `re` names the note it sits beneath. `href` is the page the artifact belongs to, listed beside it in `GET /api/sessions`.

### `card` — decision unit (top level only)

```json
{
  "id": "card-slop-cop",
  "type": "card",
  "title": "Which opener ships for slop-cop?",
  "summary": "The opener also becomes the Homebrew description, and the install command is corrected.",
  "chips": [ { "label": "plugin" }, { "label": "corrected", "tone": "flag" } ],
  "flagged": true,
  "status": "open",
  "children": []
}
```

`chips[].tone` is `default`, `flag`, or `demo`. `status` is agent-owned: `open`, `resolved` (verdict landed), or `redrafted` (you replaced the content after feedback). `flagged` marks a card needing extra scrutiny. `mirror` defaults to true: a card asking one simple question also goes to Slack with its images and buttons. Set `"mirror": false` on a complex or multi-part card to keep it on the board only. `summary` is the card's lede: one line of inline markdown, at most 2 sentences, saying what is being decided and why now (see "Write a card"). A newline in it fails validation, naming the block id. It must say something the card's children do not: never restate the context markdown that follows it. A `summary` takes the lede slot and collapses every other non-decidable child except images into Background.

A card that proposes a design sets `design`, and a card that nests a `plan.mock` is rejected without it. When it changes an artifact that exists, such as a dashboard, a board, a Slack card format, or a skill's UI, open that artifact and its design record before drawing anything, then set:

```json
"design": {
  "changes": "the drive dashboard",
  "live": "dash-live",
  "inPlace": "dash-in-place",
  "record": "ccn doc 4f1e2a7; answers 9b3c2d1, 77ae01c"
}
```

`live` and `inPlace` are the ids of two images on the card, as children or option visuals: a screenshot of the artifact as it is, and a screenshot of the change rendered inside it. `record` cites where the artifact's design history lives and the user's earlier picks on it. Only when nothing like it exists yet set `"design": {"new": "<why>"}` instead. A push or `ask` that leaves out a field fails and names it.

### `approval` — approve/reject verdict

```json
{
  "id": "opener-approval",
  "type": "approval",
  "prompt": "Approve this opener?",
  "detail": {
    "pros": [ "Shortest opener of the round", "Doubles as the About text unchanged" ],
    "cons": [ "Tone risks reading as a gimmick" ],
    "md": "The full rationale the approver opens before deciding."
  }
}
```

Optional `detail` carries the pros, cons, and why for the single approve/reject gate — same shape and drill-down as a choice option's `detail` (below).

### `choice` — pick from options

```json
{
  "id": "opener-alts",
  "type": "choice",
  "prompt": "My pick is selected. Prefer an alternate?",
  "multi": false,
  "options": [
    {
      "id": "pick",
      "label": "Never ship 'delve' again.",
      "hint": "my pick — shortest, boldest",
      "facts": [
        { "label": "words", "value": "4", "tone": "good" },
        { "label": "frame", "value": "command" }
      ],
      "detail": {
        "pros": [ "The one word every reader has caught an LLM using", "Doubles as the About text unchanged" ],
        "cons": [ "Opaque to anyone who hasn't seen LLM prose" ],
        "md": "One concrete tell beats describing the category — 'delve' makes the promise legible on sight."
      }
    },
    {
      "id": "alt-a",
      "label": "AI-written, without the AI accent.",
      "hint": "safer, less memorable",
      "facts": [
        { "label": "words", "value": "5" },
        { "label": "frame", "value": "outcome" }
      ],
      "detail": {
        "pros": [ "Legible with zero context" ],
        "cons": [ "Concedes 'AI-written' in the first two words" ],
        "mode": "modal"
      }
    }
  ]
}
```

An option splits across two tiers. Always visible in the row: `label` (the pick itself, ~6 words), `hint` (a one-line inline-markdown qualifier rendered dim beside the label — the why or the cost), `facts` (a cluster of `{value, label?, tone?}` — comparable numbers aligned so options read column-to-column; `tone` is `default`, `good`, `warn`, or `bad`), and `md` (a short must-read lede, clamped at ~3 lines). Behind the "Details" affordance: `detail` — `pros`, `cons`, and a full `md` body. `detail.mode` picks the drill-down surface: `inline` (the default) expands in place and joins the board's expand-all; `modal` opens an overlay.

The `md`-vs-`detail.md` line: `md` is what the human must read before deciding; `detail.md` is everything they'd want once they drill in. A newline in `hint`, a fact `label` or `value`, or a `pros`/`cons` entry fails validation, naming the block id; a non-null `detail` needs at least one of `pros`, `cons`, or `md`.

`recommended: true` marks your suggested pick: the option carries a stamp badge, and it replaces the free-text "Recommended —" `hint` prefix that used to signal the same thing. At most one option per single-select choice may set it — a second one fails validation, and so does a recommended option whose label repeats the word. A multi-select choice allows any number.

`build` names what an option is already built on, so the human can try it before answering: `{ "repo": "yasyf/cc-present", "branch": "faster-boards" }` shows a link to that branch under the option on the board and the Slack card, and `{ "none": "a process pick; nothing to build" }` shows the reason it has none. Give a branch or `none`, never both.

`approves` names the pull request a pick of the option approves, at the head the card showed: `{ "repo": "o/r", "number": 7, "head": "abc1234" }`. The pick's event and the outcomes carry it as `approves`, keyed `o/r#7` to `abc1234`, so a reader learns what the pick approves from this field, never from the option's label.

`visual` attaches one visual block to an option — a `code`, `diagram`, `image`, `diff`, `chart`, `term`, `filetree`, or `record`, each with its own doc-unique id. It renders beneath its option on the card face before any hover or pick; a compare grid shows one visual full-width beneath the grid, the hovered or picked column's, else the first option's. Attach visuals to every option of the choice or to none, and only when the picture beats a sentence. Pick the type that shows the difference between the options: `code` for the shape of what the option produces, `diagram` for a flow or structure that differs across them, `diff` for a before/after edit, `image` for a rendered mockup or screenshot, `chart` for magnitudes the eye should rank, `term` for what running the option prints, `filetree` for the files it touches, `record` for the entity behind it. Any other block type is rejected at decode, naming the option.

Facts earn the compare grid by lining up. Give 2–4 options the same fact labels in the same order and the choice renders as a grid, options as columns and facts as rows. A single mismatched label, or a fifth option, drops the whole choice back to the list shape, silently.

### `input` — free text

```json
{ "id": "extra-notes", "type": "input", "label": "Anything I missed?", "placeholder": "Optional", "multiline": true }
```

An input carried into a new round renders empty with a dim "last round: …" hint showing the previous entry; the old text stays read-only in that round inside the Earlier rounds drawer. Fields are fresh each round automatically — never ask the human to clear one.

### `draft` — document for line comments

```json
{
  "id": "notes-draft",
  "type": "draft",
  "lang": "markdown",
  "title": "Release notes, first pass",
  "text": "## v0.14.0\n\ncc-present grows two review primitives.\n\nThe draft block renders a document as numbered lines."
}
```

Reach for `draft` when the deliverable is the text itself — a prose draft, a config, a file — and you want margin notes instead of a verdict. It renders as numbered source lines (`lang` picks the syntax highlighting; use `markdown` for prose). The human selects a line or range and attaches a note; each note streams back as an `annotation.created` event carrying a content anchor and a `quote` of the anchored lines. Annotating never gates Submit; pair the draft with an `approval` when you need a sign-off.

Redraft by upserting the **same block id** with new `text`: annotations persist and re-anchor by content, a note whose lines moved shows its shift, and a note whose lines vanished lands in a detached list instead of disappearing. When you read `outcomes`, each annotation is `{id, anchor, text, quote}` — resolve `anchor` against your current text to place it, and fall back to `quote` (the lines as the human saw them) when it no longer resolves.

### `triage` — per-item accept/reject

```json
{
  "id": "changelog-triage",
  "type": "triage",
  "prompt": "Keep or cut each entry?",
  "items": [
    { "id": "entry-anchors", "label": "Line-anchor port", "hint": "new wire contract", "md": "Three parallel implementations with one conformance corpus." },
    { "id": "entry-bun", "label": "bun toolchain note", "facts": [ { "label": "Scope", "value": "web/ only" } ] }
  ]
}
```

Reach for `triage` when one decision decomposes into several independent accept/reject calls — a list of changelog entries, findings, or candidates to keep or cut. Each item carries an independent approve/reject verdict plus an optional note (`allowNotes: false` forbids notes); items take the choice-option body shape — `md`, `facts`, `detail`, `visual` — minus `recommended`. Verdicts stream back as `triage.decided` partial-map merges, and `outcomes` shows `{[itemId]: {verdict, note?}}` per block.

The block counts **once** in the submit tally, and only when every item has a verdict — a 20-item triage is one undecided step until the last call lands. Closed-round headers count item verdicts individually. Accept all / Reject all covers **every** item, including ones already carrying the opposite verdict; individual flips afterward override.

### `markdown` — prose

```json
{ "id": "opener-was", "type": "markdown", "md": "The old opener.", "struck": true }
```

`struck` renders the "was:" treatment — the before in a before/after pair.

### `code`

```json
{ "id": "get-started", "type": "code", "lang": "bash", "code": "brew install yasyf/tap/slop-cop", "title": "Get started" }
```

To show real code, point `src` at a repository file instead of pasting it. The CLI reads the `lines` slice and fills `code`, `start`, `lang`, and `sha` on every `start --doc`, `push`, and `update-block`:

```json
{ "id": "walk", "type": "code", "src": "internal/doc/registry.go", "lines": "167-176", "highlight": "170-171", "pins": [{ "line": 170, "title": "Visuals before children", "tone": "warn" }] }
```

The block renders a `path:lines @ sha` header and a numbered gutter, tints the `highlight` ranges, and numbers each pin on its line with a callout below. `sha` gains `+wt` when the file differs from `HEAD`. `src` resolves under the git toplevel of the CLI's working directory; from a scratch directory, pass `--root <checkout>`. A file outside the root, a secret-looking name (`.env`, `*.pem`), or a secret anywhere in the file text fails the push, naming the match. Keep slices to 40 lines or fewer; a longer one prints a stderr hint.

### `diff` — unified diff text

```json
{ "id": "readme-diff", "type": "diff", "title": "README.md", "diff": "--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-old opener\n+new opener" }
```

### `pr` — a GitHub pull request

```json
{ "id": "pr-46", "type": "pr", "repo": "yasyf/cc-present", "number": 46, "summary": "Bumps the interaction library this release depends on." }
```

Write only `repo` and `number`; the board reads everything else live from GitHub through the daemon's `gh`, under your existing `gh auth`. The card shows the state, title, author, base and head, line counts, the CI rollup with failing check names, review verdicts, and labels. The state is `open`, `draft`, `merged`, `closed`, or `landed`, which marks a merge queue's squash on the base branch. Each changed file expands to its syntax-highlighted diff. A refresh control refetches, and the title links to the PR.

| Field | Required | Notes |
|-------|----------|-------|
| `repo` | yes | `owner/name`. |
| `number` | yes | The PR number. A block without one fails `push --dry-run` with `pr "<id>": number must be a positive integer`. |
| `title` | no | Heading text, single line; defaults to the PR's own title. |
| `summary` | no | Markdown under the heading that says why this PR is on the board. |
| `files` | no | Up to 50 globs or directory prefixes, such as `["internal/doc", "*.md"]`, that narrow the file list to the part worth reading. |

`change`, `plan`, `eli5` and `blocker` are its plain lines: what it changes for a user, what differed from the plan, a one- or two-line plain explainer of the change and what blocks it. A card whose `pr` carries any of them draws it in Slack with its link, live CI, the lines it has as fields and its description from GitHub. The board shows `summary`, so repeat them there.

`tap: true` on a card's `pr` makes its Slack message carry that PR's own Approve, which cc-slack draws from the PR's tap card, beside whatever the card asks. Set it when the card's question is not the PR's approval itself.

A PR mentioned on a board is a `pr` block, never a bare number or link. It works at the top level or inside a card, so a card that decides a merge leads with its PR.

### `pr-groups` — pull requests grouped for a merge sign-off

```json
{
  "id": "merge-prs",
  "type": "pr-groups",
  "repo": "yasyf/cc-present",
  "prompt": "Approve each pull request to merge at the commit shown?",
  "groups": [
    {
      "id": "open-old-chats",
      "title": "Old chats open again",
      "summary": "A chat saved by an older version opens read-only instead of failing.",
      "prs": [
        {
          "number": 112,
          "head": "3f9a0c1",
          "title": "Open old chats read-only",
          "change": "Clicking a chat from an older version shows it read-only with a Fork button.",
          "plan": "Matches the plan.",
          "risk": "Only old chats take the new path; new chats are untouched.",
          "review": "Finder pass clean; CI green on 3f9a0c1.",
          "blocker": "Nothing; lands on your approval.",
          "md": "Full description: what the read-only view shows, how Fork seeds the new chat, and the tests that cover it.",
          "files": ["web/src"]
        }
      ]
    }
  ]
}
```

Reach for `pr-groups` whenever you ask the human to approve merges for more than one pull request. Group rows by what they change for a user, never by repo area or lane, and give each group one sentence saying what changes for a user. Every row carries the five facts a merge sign-off needs, each one plain sentence: `change` (what it changes for a user), `plan` (what differs from the plan, or `Matches the plan.`), `risk`, `review` (code review and CI state), and `blocker` (what blocks landing, or `Nothing; lands on your approval.`). Two rows in one group must read differently: say what this PR alone adds. `md` holds the row's full text for the expanded view.

The board renders one column at any width with 44px tap targets. Each row shows its five facts and Approve and Hold buttons; a tap on the row expands its full text and the live PR in place, read through the same `gh` reader as the `pr` block. Each group has an Approve all control that fans out to every row not already approved at its head.

Verdicts are keyed by PR number, not by block layout, so regrouping rows or moving a PR between groups keeps its verdict. A verdict records the `head` it was given at and the daemon's time. When you push a new `head` for a row, its old verdict stays visible as `Approved at <old> on <time>; new head <new> needs your tap.` If the new head changes nothing the human approved, such as a rebase or a test-only fix, add the old head to the row's `carried` list and the verdict stands without a new tap. To ask once for a stack, push one row for its tip and list the other pull requests as `stack: [{number, head}]`. One tap on that row records the verdict for every member at its own head.

`outcomes` shows `interactions.triage[<block id>][<number>]` as `{verdict, note?, head, at}`, where `rejected` means Hold. A verdict stands when its `head` matches the row's `head` or a `carried` entry. The block counts once in the submit tally, decided when every row's verdict stands.

To move verdicts from an earlier board, write a JSON array of `{block, row, verdict, at, note?, head?}` and run `cc-present verdict import --file <path>`, after the new block is live. `block` is the `pr-groups` id, `row` the PR number, `verdict` `approved` or `rejected`, `at` when the human gave it. Give the `head` the human saw when it differs from the row's, so the board asks again; omit it to record the verdict at the row's head. A row that already has a verdict keeps it unless you pass `--replace`.

When a row's PR gets a new head that is the same change as the one the human tapped, such as a patch-identical replay or a restack, carry the tap instead of asking again: `cc-present verdict carry --block <id> --row <n> --head <new sha> --note "<why it carries>"`. The board shows the tapped head, the time, and your note, and the original tap stays in the history.

To ask the rows on Slack as well, set `"slack": "<ts>"` to a message in the human's DM once; each card still posts at the DM root, and that message stays watched for replies. The board keeps that binding for the block id: a later push that omits `slack` stays bound, and only `"slack": ""` unbinds it. Every `push` or `update-block` carrying the bound block then posts one card per group in that thread, or edits the group's earlier card in place. A card gives each row still waiting on the human its five facts and Approve and Hold buttons, and each answered row one line naming its verdict, head and time. A tap on the board edits its group's card just after the tap is recorded, and a group a push drops gets a last edit with no buttons. A thread belongs to one open board: a `start`, `push` or `update-block` that binds a thread another open board already binds is rejected, so strip `slack` before seeding a board from another board's document. A row whose head moved asks again with the verdict it replaces. A tap on Slack lands on the board as the same `triage.decided` a tap on the board makes, so outcomes and the channel read it the same way, in whatever round the block sits. A group with nothing open is never posted.

When you regroup a board or re-key a row, move the human's verdict with it: `cc-present verdict move --from <block>/<row> --to <block>/<row>`, repeating the pair for each row. `verdict copy` does the same and keeps the source. Either works between `triage` items and `pr-groups` rows, refuses a target that already has a verdict, and writes nothing unless every pair is valid. A verdict moved onto a `pr-groups` row keeps its recorded head and time, or takes the row's head and the current time when it had none.

| Field | Required | Notes |
|-------|----------|-------|
| `repo` | yes | `owner/name` for every row. |
| `groups[].summary` | yes | One line: what the group changes for a user. |
| `prs[].head` | yes | The commit the verdict is given at, 7 to 40 lowercase hex characters. |
| `prs[].review` | yes | One non-empty line of inline markdown. |
| `prs[].change`, `plan`, `risk`, `blocker` | no | One line of inline markdown each. A row leaves out a line it does not have yet. |
| `prs[].md` | no | Full text, multi-line markdown, shown when the row is expanded. |
| `prs[].carried` | no | Earlier heads whose verdict still stands for `head`. |
| `prs[].files` | no | Globs that narrow the live file list, as on `pr`. |

### `diagram` — text-to-diagram

```json
{ "id": "flow-streaming", "type": "diagram", "kind": "mermaid", "title": "Streaming path", "source": "graph LR\n  agent[Agent] --> daemon[Daemon]\n  daemon --> browser[Browser]" }
```

`kind` is `mermaid`; `source` is the diagram text (8 KiB cap); `title`, when set, is single-line. The client renders it — mermaid loads lazily, and the diagram is inked in the board's theme and re-inked on a light/dark flip. A diagram works at the top level, inside a card, or as an `option.visual`.

Keep the source scannable — a diagram earns its place by reading at a glance, not by encoding the whole design:

- **At most ~12 nodes.** Past that it stops being legible; cut to the decision-relevant path or split it across diagrams.
- **Plain `graph LR` or `graph TD`.** Left-to-right for a pipeline, top-down for a hierarchy. Skip the specialized mermaid diagram kinds.
- **No inline styling.** Leave out `style`, `classDef`, and `class` directives and any HTML in labels. The client owns ink and theming and re-inks on a theme flip, so author colors fight it and read inconsistently.
- **A visual replaces a prose tier; it never repeats one.** When the diagram carries what a neighboring markdown block already says, cut the prose — don't caption the picture with its own transcript.

### `chart` — data to picture

```json
{
  "id": "latency-chart",
  "type": "chart",
  "kind": "bar",
  "title": "p99 latency by backend",
  "unit": "ms",
  "categories": [ "SQLite", "Postgres", "DynamoDB" ],
  "series": [
    { "label": "read", "values": [ 4, 11, 38 ] },
    { "label": "write", "values": [ 9, 14, 41 ] }
  ]
}
```

`kind` is `bar` or `line`. `categories` names the x-axis; each series carries exactly one finite value per category — each value is 0 or of magnitude 1e-15 to 1e15 (6 series and 100 categories max). The client renders a themed SVG — series colors derive from the board accent and re-ink on a light/dark flip — and `unit` rides the formatted values. A chart works at the top level, inside a card, or as an `option.visual` — it is the default picture of a quantitative tradeoff.

- **Chart over table when magnitudes are comparable.** Numbers the eye should rank at a glance go in a chart; exact values to look up, or mixed units, stay a `table`.
- **At most ~12 categories.** Validation allows 100; legibility doesn't. Past that, aggregate or split.
- **No styling knobs.** The client owns ink and theming, same as `diagram` — there is nothing to set, so don't encode color in labels.
- Negative values are fine; the value axis always anchors at 0.

### `term` — command output

```json
{
  "id": "test-run",
  "type": "term",
  "command": "go test ./internal/doc/",
  "title": "The failing case",
  "output": "--- FAIL: TestValidate (0.00s)\n    doc_test.go:88: want 3 violations, got 2\nFAIL\nFAIL\tcc-present/internal/doc\t0.41s"
}
```

`output` is what the command printed, ANSI colors preserved (32 KiB cap); `command`, when set, renders as a prompt row above it. Both `command` and `title` are single-line.

- **`code` is source, `term` is output.** A snippet to read or copy is a `code` block; what running it printed is a `term`.
- **Trim to the decision-relevant tail.** The failing test and its message, the error and its cause — not the full scrollback.

> **Never board secrets.** Command output loves to embed tokens, signed URLs, and env dumps — scrub before pasting into `output`.

### `filetree` — paths to a tree

```json
{
  "id": "migration-tree",
  "type": "filetree",
  "title": "Files this migration touches",
  "entries": [
    { "path": "internal/doc/doc.go", "badge": "modified", "note": "4 new validators" },
    { "path": "internal/doc/registry.go", "badge": "modified" },
    { "path": "web/src/components/ChartView.tsx", "badge": "added" },
    { "path": "web/src/components/LegacyChart.tsx", "badge": "removed" }
  ]
}
```

List files as relative slash paths (200-entry cap, at most 32 segments deep; a leading `/`, a drive letter, or a backslash is rejected) and the client builds the collapsible tree — directories are implicit from path segments, never entries of their own. `badge` is `added`, `modified`, or `removed`, rendered as a tone chip; `note` is a dim single-line annotation. Keep the tree at most ~4 levels deep — scope to the subtree that matters instead of rooting at the repo.

### `record` — one entity's profile

```json
{
  "id": "flight-nh7",
  "type": "record",
  "title": "NH 7 — SFO → HND",
  "chips": [ { "label": "Nonstop" }, { "label": "Overnight", "tone": "flag" } ],
  "facts": [
    { "label": "Cabin", "value": "Business", "tone": "good" },
    { "label": "Miles", "value": "75k Aeroplan" },
    { "label": "Taxes", "value": "$112", "tone": "warn" },
    { "label": "Departs", "value": "17:05" }
  ],
  "links": [ { "label": "Book on Aeroplan", "url": "https://www.aircanada.com/aeroplan" } ]
}
```

A record is one entity's labeled profile: 1–16 `facts` (every fact carries a `label` here — a standalone profile has no comparison grid to supply context), up to 8 `chips` (same shape and tones as on `card`), and up to 8 `links` (`{label, url}`, https URLs only).

Three shapes carry labeled values; pick by what's being compared:

- **Option `facts`** — values aligned *across* options; the compare grid reads them row by row.
- **`table`** — many entities sharing columns.
- **`record`** — one entity in full; the thing itself, not a comparison.

### `image`

```json
{ "id": "banner-preview", "type": "image", "src": "docs/assets/banner.png", "alt": "Repo banner, dark variant", "caption": "Generated banner" }
```

`src` takes four forms: `https://…`, `asset:<64-hex sha256>`, `data:…` (32 KiB cap), or a **local file path** — `push`, `update-block`, and `start --doc` read the file (5 MiB cap), store it content-addressed on the daemon, and rewrite the src to its `asset:` ref automatically.

### `table`

```json
{
  "id": "rollout",
  "type": "table",
  "columns": [ { "key": "repo", "label": "Repo" }, { "key": "n", "label": "Stars", "align": "right" } ],
  "rows": [ { "repo": "`slop-cop`", "n": "412" }, { "repo": "`cc-review`", "n": "388" } ]
}
```

Cells are inline markdown, keyed by column `key`. `align` is `left` or `right`.

A table can be worked with in place. A column with `"filter": true` gets a chip per value beside a search box, and one with `"sort": true` sorts when its header is pressed. `rowKey` names the column whose values identify rows; each value must be unique. With it, `details` maps a row's key to markdown shown when the row opens, and `actions` adds buttons to an open row. A press posts a note reading `<label>: <row key>` on `target`, or on the table with no `target`.

### `progress` — live progress bar

```json
{ "id": "retrofit-progress", "type": "progress", "label": "READMEs rewritten", "value": 3, "max": 26, "state": "active" }
```

`state` is agent-owned: `active`, `done`, or `error`. Upsert the block as work advances — a natural fit for showing background progress while the human reviews.

Every leaf type (`approval` through `progress`) works both at the top level and inside a card.

## Validation

`push --dry-run FILE` runs the full check offline and prints every violation at once, one per line, each naming its offending block id — an unknown type, a duplicate id, a missing required field (`input.label`, `markdown.md`, `code.lang`/`code.code`, `image.src`/`image.alt`, `progress.label`), a `progress` with `max <= 0` or `value` outside `[0, max]`, a fact without a `value`, a newline in a fact or a `pros`/`cons` entry, a `diagram` whose `kind` isn't `mermaid` or whose `source` is empty or past 8 KiB, a `chart` with a ragged or non-finite series, a `term` output past 32 KiB, a `filetree` path that is absolute, dotted, or duplicated, a `record` fact without a label or a link that isn't https, an empty chip label, an option `visual` outside the `code`/`diagram`/`image`/`diff`/`chart`/`term`/`filetree`/`record` set, a single-select choice with more than one `recommended` option, a `recommended` option whose label says "recommended", an empty `detail`, an over-cap image, or a document past 1 MiB. Compose the whole document, validate once, fix everything in a single pass. A file that isn't valid JSON fails earlier, with the line and column of the offending byte. An unknown key fails that same decode step and names the key and its block id: `sections` in place of `blocks` at the top level, `children` on a `section` (cards follow their section as siblings in `blocks`), or a field a block type does not define. The check covers what you write with `start --doc`, `push`, and `update-block`. A board already on the log keeps loading after a release removes a field, because replay ignores a key the schema no longer defines.

## Worked document: an opener approval board

A condensed version of `examples/opener-board.json` — sections as tiers, one card per repo, the before struck out, alternates as a choice, an approval per card:

```json
{
  "version": 1,
  "title": "Repo openers, redrafted",
  "intro": "Each card shows my pick, the alternates, and the old line struck out. Approve, or pick an alternate.",
  "stats": [
    { "label": "repos drafted", "value": "2" },
    { "label": "flagged", "value": "1" }
  ],
  "submit": {
    "label": "Approve openers",
    "note": "Approving green-lights the README rewrites, pushed direct to main."
  },
  "blocks": [
    {
      "id": "sec-flagged",
      "type": "section",
      "title": "Flagged — corrected before approval",
      "md": "Pre-release repo; the drafted install command does not work today."
    },
    {
      "id": "card-cc-factory",
      "type": "card",
      "title": "Which opener ships for cc-factory?",
      "summary": "cc-factory is pre-release, so its opener has to land without an install command to back it.",
      "flagged": true,
      "status": "redrafted",
      "chips": [ { "label": "plugin" }, { "label": "corrected", "tone": "flag" } ],
      "children": [
        {
          "id": "cc-factory-was",
          "type": "markdown",
          "struck": true,
          "md": "A software factory for Claude Code."
        },
        {
          "id": "cc-factory-opener",
          "type": "markdown",
          "md": "**Your spec clocks in. A reviewed diff clocks out.**"
        },
        {
          "id": "cc-factory-alts",
          "type": "choice",
          "prompt": "My pick is selected. Prefer an alternate?",
          "options": [
            {
              "id": "pick",
              "label": "Your spec clocks in. A reviewed diff clocks out.",
              "hint": "my pick — names both ends of the loop",
              "facts": [
                { "label": "frame", "value": "command" },
                { "label": "words", "value": "9" }
              ],
              "detail": {
                "pros": [ "Names the input and the output in one line", "Factory metaphor matches the repo name" ],
                "cons": [ "Two sentences where the alternate uses one" ],
                "md": "The clock-in/clock-out pair carries the whole pipeline without listing a stage."
              }
            },
            {
              "id": "alt-a",
              "label": "Stop reviewing your agent's first draft.",
              "hint": "punchier, but leads with a negative",
              "facts": [
                { "label": "frame", "value": "loss" },
                { "label": "words", "value": "6", "tone": "good" }
              ],
              "detail": {
                "pros": [ "Names the pain directly" ],
                "cons": [ "Says what it stops, not what it ships" ]
              }
            }
          ]
        },
        {
          "id": "cc-factory-approval",
          "type": "approval",
          "prompt": "Approve this opener and the deferred-install correction?"
        }
      ]
    },
    {
      "id": "sec-shipped",
      "type": "section",
      "title": "Tier A — shipped repos"
    },
    {
      "id": "card-slop-cop",
      "type": "card",
      "title": "Which opener ships for slop-cop?",
      "summary": "This line also becomes the Homebrew formula description, so it has to read on its own.",
      "chips": [ { "label": "both" } ],
      "children": [
        {
          "id": "slop-cop-opener",
          "type": "markdown",
          "md": "**Never ship 'delve' again.**"
        },
        {
          "id": "slop-cop-get-started",
          "type": "code",
          "title": "Get started",
          "lang": "bash",
          "code": "brew install yasyf/tap/slop-cop\nslop-cop check draft.md --pretty"
        },
        {
          "id": "slop-cop-approval",
          "type": "approval",
          "prompt": "Approve this opener?"
        }
      ]
    },
    {
      "id": "board-notes",
      "type": "input",
      "label": "Anything the board missed?",
      "multiline": true
    }
  ]
}
```

The full 26-repo original lives at `examples/opener-board.json` in the repo; both validate with `push --dry-run`.

## Worked example, end to end

The user asks: "present the two release-note drafts for approval." Write this to `$DOC` in the scratchpad:

```json
{
  "version": 1,
  "title": "Release-note drafts",
  "intro": "One card per draft. Approve, or leave feedback and I'll redraft live.",
  "submit": { "label": "Send verdicts", "note": "Approved wording goes into CHANGELOG.md as-is." },
  "blocks": [
    {
      "id": "card-cli",
      "type": "card",
      "title": "Ship the CLI section as written?",
      "children": [
        { "id": "cli-draft", "type": "markdown", "md": "**New:** `--dry-run` validates a document offline, no daemon required." },
        { "id": "cli-approval", "type": "approval", "prompt": "Ship this wording?" }
      ]
    },
    {
      "id": "card-opener",
      "type": "card",
      "title": "Which opening line leads the notes?",
      "mirror": false,
      "children": [
        { "id": "opener-choice", "type": "choice", "prompt": "Which opener?", "options": [
          { "id": "punchy", "label": "Validate first. Ship faster.", "hint": "my pick — command form",
            "facts": [ { "label": "frame", "value": "command" }, { "label": "words", "value": "4" } ],
            "detail": { "pros": [ "Names the benefit, not the feature" ], "cons": [ "Says nothing about what shipped" ] } },
          { "id": "plain", "label": "v2.1 adds offline validation.", "hint": "literal, safer",
            "facts": [ { "label": "frame", "value": "changelog", "tone": "warn" }, { "label": "words", "value": "4" } ],
            "detail": { "pros": [ "States the actual change" ], "cons": [ "Reads like any other release note" ] } }
        ]},
        { "id": "opener-approval", "type": "approval", "prompt": "Approve the selected opener?" }
      ]
    }
  ]
}
```

```bash
cc-present push --dry-run "$DOC"     # → ok
cc-present start --session "$CLAUDE_CODE_SESSION_ID" --doc "$DOC"
# session: 4f3a…  /  url: http://127.0.0.1:54713/p/release-note-drafts--b6cc453c
# tailnet: http://<machine>.<tailnet>.ts.net:<leg-port>/p/release-note-drafts--b6cc453c  /  channel: pending
```

Channel is `pending`, so arm the Monitor on `watch` and keep working. Events arrive:

- `{"blockId":"opener-choice","optionIds":["punchy"],"type":"choice.selected"}` — informational. Ledger: `choice:opener-choice`. Keep working.
- `{"blockId":"cli-approval","id":"9f2c11ab","text":"mention the exit code","type":"feedback.created"}` — reply inline (`cc-present reply --block cli-approval --re 9f2c11ab --body "Adding the exit code now."`) and upsert `card-cli` with the exit-code mention, or if a burst lands at once (say `opener-approval` rejects seconds later), optionally dispatch `cc-present:present-triage` to classify unhandled items and handle or fan out the redrafts. Ledger: `feedback:9f2c11ab`, `decision:opener-approval:rejected`.
- `{"blockId":"opener-approval","type":"decision.created","verdict":"approved"}` — the redraft landed; no note. Informational. Ledger: `decision:opener-approval:approved`.
- `{"revision":1,"type":"submit"}` — both cards were upserted this round, so the submit also closes round 1: they freeze read-only into the Earlier rounds drawer. Drain `outcomes`, summarize in chat ("CLI wording approved with the exit-code mention; opener: 'Validate first. Ship faster.'"), write the approved text into `CHANGELOG.md`.
- Round 2: the exit-code mention deserves its own sign-off. `round --title "Exit-code wording"` prints `round: 2`, then upsert a fresh `card-exit-code` — the live board shows only that card, and round 1 opens from the header's "Earlier rounds (1)" entry. On `{"blockId":"exit-approval","type":"decision.created","verdict":"approved"}` and the next submit, `close --summary "Both drafts approved."` — the Monitor's `watch` prints `{"summary":"Both drafts approved.","type":"present.closed"}` and exits on its own.

## Board templates

The dominant board shape: a section groups cards, and each card carries the before struck out, the after, alternates as a choice, an optional code sample, and the approval that decides it. Focus mode turns exactly this into one step per card. Start from one of these skeletons and swap in your content — each validates with `push --dry-run` as-is.

**Single-decision redraft** — the minimal shape, one card:

```json
{
  "version": 1,
  "title": "Opener redraft",
  "submit": { "label": "Send verdicts", "note": "Approved wording ships as-is." },
  "blocks": [
    { "id": "sec-redrafts", "type": "section", "title": "Redrafts" },
    {
      "id": "card-opener",
      "type": "card",
      "title": "Which README opener ships?",
      "status": "redrafted",
      "children": [
        { "id": "opener-was", "type": "markdown", "struck": true, "md": "A tool for checking prose." },
        { "id": "opener-new", "type": "markdown", "md": "**Never ship 'delve' again.**" },
        { "id": "opener-alts", "type": "choice", "prompt": "My pick is selected. Prefer an alternate?", "options": [
          { "id": "pick", "label": "Never ship 'delve' again.", "hint": "my pick — shortest, boldest",
            "facts": [ { "label": "words", "value": "4", "tone": "good" }, { "label": "frame", "value": "command" } ],
            "detail": { "pros": [ "A concrete tell every reader recognizes" ], "cons": [ "Opaque without LLM context" ] } },
          { "id": "alt-a", "label": "Catch the AI accent before it lands.", "hint": "softer, names the mechanism",
            "facts": [ { "label": "words", "value": "7" }, { "label": "frame", "value": "mechanism" } ],
            "detail": { "pros": [ "Legible with zero context" ], "cons": [ "Less memorable than the pick" ] } }
        ]},
        { "id": "opener-approval", "type": "approval", "prompt": "Approve this opener?" }
      ]
    }
  ]
}
```

**Change with a code sample** — the same card, the code block carrying the exact edit:

```json
{
  "version": 1,
  "title": "Config change",
  "submit": { "label": "Approve change", "note": "Approving lands the edit on main." },
  "blocks": [
    { "id": "sec-changes", "type": "section", "title": "Proposed changes" },
    {
      "id": "card-timeout",
      "type": "card",
      "title": "Raise the request timeout to 60s?",
      "summary": "30s trips on cold starts; 60s clears every observed case.",
      "children": [
        { "id": "timeout-was", "type": "markdown", "struck": true, "md": "`timeout: 30s` — trips on cold starts." },
        { "id": "timeout-new", "type": "markdown", "md": "Raise to **60s**; the p99 cold start is 41s." },
        { "id": "timeout-code", "type": "code", "lang": "yaml", "title": "config/server.yaml", "code": "server:\n  timeout: 60s" },
        { "id": "timeout-approval", "type": "approval", "prompt": "Ship this change?" }
      ]
    }
  ]
}
```

**Tiered multi-card review** — the shape scaled up: the urgent tier first (deck order is doc order), a routine tier after, a trailing input as the catch-all:

```json
{
  "version": 1,
  "title": "Release review",
  "stats": [ { "label": "changes", "value": "2" }, { "label": "flagged", "value": "1" } ],
  "submit": { "label": "Approve release", "note": "Approving tags v2.1 and publishes the notes." },
  "blocks": [
    { "id": "sec-flagged", "type": "section", "title": "Flagged — decide first" },
    {
      "id": "card-breaking",
      "type": "card",
      "title": "Accept the breaking config key rename?",
      "flagged": true,
      "chips": [ { "label": "breaking", "tone": "flag" } ],
      "children": [
        { "id": "breaking-was", "type": "markdown", "struck": true, "md": "`packDirs` (camelCase) in `config.json`." },
        { "id": "breaking-new", "type": "markdown", "md": "Rename to `pack_dirs`; the old key errors with a migration hint." },
        { "id": "breaking-approval", "type": "approval", "prompt": "Accept the breaking rename?" }
      ]
    },
    { "id": "sec-routine", "type": "section", "title": "Routine" },
    {
      "id": "card-notes",
      "type": "card",
      "title": "Ship these release notes?",
      "children": [
        { "id": "notes-new", "type": "markdown", "md": "**v2.1** — offline validation, `--no-doc` drains, line/col JSON errors." },
        { "id": "notes-approval", "type": "approval", "prompt": "Ship these notes?" }
      ]
    },
    { "id": "board-notes", "type": "input", "label": "Anything the release missed?", "multiline": true }
  ]
}
```

## Present a plan

A plan board gets sign-off on a change before you build it. Each card makes one claim about behavior and proves it with one exhibit; the human answers the decisions, strikes calls, comments on pins, and submits. `examples/plan-board.json` in the repo is a full plan board.

Build the deck in this order:

1. **Why.** A card titled "Why" holds the requester's own words as blockquotes. Quote them; never reword them.
2. **One card per behavior.** Split by what someone can now do or see, never by file, layer, or order of work. The title is a sentence that can be true or false, 12 words at most: "Tapping a cited row opens the lines it cites.", not "Excerpts". The card holds one exhibit from the table below, and a second exhibit means a second card. For a change with no visible behavior, such as a refactor, the cards state guarantees: "Nothing a caller sees changes."
3. **Decisions in the card they change.** A `choice` follows the exhibit in the card whose claim it changes, and one option sets `recommended: true`. Ask 2 to 5 decisions per plan, only about forks that change what you build. When an option removes a card, its `hint` says so.
4. **Shared, then Not changing.** A card titled "Shared: …" holds the record or part several behaviors use; skip it when there is none. The last card, "Not changing", lists what stays as it is.

Write no TL;DR, `intro`, or steps list. Read the card titles aloud: they must tell the whole change.

| The claim is about | Exhibit |
|---|---|
| UI that doesn't exist yet | `plan.mock`, with the card's `design` set (see `card`) |
| A lifecycle, with the screen in each state | `plan.machine` |
| The calls a change adds, removes, or changes | `plan.calls` |
| Code that exists today | `code` with `src` and `lines` |
| A record or wire shape | `code` holding the schema in the project's own language: TypeScript, SQL, JSON Schema |

Cite real paths and lines for code that exists. Code that doesn't exist yet goes inline in a `code` block whose `title` says "sketch". A schema is never a table or a made-up notation. The `plan.*` fields live in the reference fragment `cc-present pack list` prints for `plan`.

`src` resolves under the git toplevel of the CLI's working directory. When you present from outside the repo, such as a scratch directory, pass `--root <checkout>` to `push`, `update-block`, and `start --doc`.

The exhibits carry the plan; the words only name them. Every title, caption, pin, prompt, hint, and note on a plan board follows these rules:

- Short sentences in the active voice: "The worker claims the row.", not "The row is claimed."
- `must` for a rule and `can` for what is possible. Never `should`, `may`, or `might`.
- No idioms, metaphors, or jokes.
- One name for each thing, and the name the code uses.
- No paragraph between a card's title and its exhibit. If the exhibit needs explaining, pick a better exhibit.

Quotes, code, and the text inside a mock keep their own words.

Set the `submit` note to say what an unopened decision means, so the human knows that silence isn't a yes. The `present` skill's step 5 covers how to read `viewed` on submit.

**Plan skeleton**: Why, one behavior card, Shared, and Not changing:

```json
{
  "version": 1,
  "title": "Retries for failed sends",
  "submit": { "label": "Send answers", "note": "I build the plan as answered. I ask in chat about any decision you never opened." },
  "blocks": [
    { "id": "card-why", "type": "card", "title": "Why", "children": [
      { "id": "why-quotes", "type": "markdown", "md": "> \"A failed send just sits there. Retry it for me.\"" }
    ]},
    { "id": "card-retry", "type": "card", "title": "A failed send retries 3 times, 5 minutes apart.", "children": [
      { "id": "retry-calls", "type": "plan.calls", "calls": [
        { "call": "runScheduledSends()", "mark": "~", "at": "server/src/scheduled/worker.ts:40", "calls": [
          { "call": "scheduleRetry(msg)", "mark": "+", "new": true, "at": "server/src/scheduled/worker.ts:72" }
        ]}
      ]},
      { "id": "retry-count", "type": "choice", "prompt": "How many retries?", "options": [
        { "id": "three", "label": "3 retries", "recommended": true, "hint": "covers a 15-minute outage",
          "facts": [ { "label": "worst delay", "value": "15 min" }, { "label": "lost in a 15-min outage", "value": "none" } ] },
        { "id": "none", "label": "No retries", "hint": "this card goes",
          "facts": [ { "label": "worst delay", "value": "none" }, { "label": "lost in a 15-min outage", "value": "every send" } ] }
      ]}
    ]},
    { "id": "card-shared", "type": "card", "title": "Shared: each message row gains an attempts count.", "children": [
      { "id": "shared-schema", "type": "code", "lang": "sql", "title": "sketch: migration", "code": "ALTER TABLE scheduled_messages ADD COLUMN attempts int NOT NULL DEFAULT 0;" }
    ]},
    { "id": "card-scope", "type": "card", "title": "Not changing", "children": [
      { "id": "scope-list", "type": "markdown", "md": "- Normal send.\n- Drafts." }
    ]}
  ]
}
```

## Pack blocks

Installed block packs extend the block set beyond the built-ins above. A pack block's `type` is dotted — `<pack>.<block>`, both segments lowercase kebab-case — and the dot is the namespace boundary: built-in types never contain one. Discover what is installed:

```bash
cc-present pack list
```

Per pack it prints the name and version, the pack directory, the absolute path of the pack's reference fragment, and each block's dotted type with an `(interactive)` marker. A `built:` line shows the first 12 hex characters of the recorded source digest when present. `dropped:` lists every skipped candidate with its reason. Read the reference fragment before first use; it documents the pack's fields the way this page documents the built-ins.

A pack block composes like any other leaf, at the top level or inside a card:

```json
{ "id": "ex-rating", "type": "example.rating", "label": "How useful is this reference pack?", "scale": 5 }
```

The cc-present plugin ships four packs:

- `pr` (`pr.card`, `pr.diff`, `pr.commits`): put a GitHub pull request, an excerpt of its diff, and its commit subjects on a board, resolved from `gh` by the pack's `scripts/resolve.ts` before push.
- `display` (`display.page`, `display.sequence`, `display.timeline`, `display.compare`, `display.artifact`, `display.designdoc`, `display.system`): read-only explanation blocks, including hand-drawn system maps backed by the `cc-ui` v0.4.0 package.
- `plan` (`plan.calls`, `plan.machine`, `plan.mock`): exhibits for plan boards with optional row strikes and pin comments.
- `ui` (`ui.page`): interactive cc-ui page documents rendered with `<cc-page>` from the `cc-ui` v0.4.0 package, forwarding `cc-answer`, `cc-answers`, `cc-ask`, and `cc-input` as `pack.interaction`.

Each pack's reference fragment documents its fields and interaction payload.

`push --dry-run` builds missing or stale source bundles, then validates each pack block against the pack's declared JSON Schema without a daemon. An uninstalled dotted type fails with `pack block type "example.rating" is not installed`; a schema violation names the type and the failing property. Every cap and rule above applies to pack blocks unchanged. Authoring a new pack is the `cc-present:author-pack` skill's job.
