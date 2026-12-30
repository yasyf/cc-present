# Step 1: compose and validate the document

Part of the `present` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/compose.md`, 2 `reference/start.md`, 3–4 `reference/events.md`, 5 `reference/rounds.md`.

## 1. Compose the document

Write the document JSON to a file in your **session scratchpad** and pass the path — never inline the JSON in a shell argument or heredoc. Full block reference: `reference/blocks.md`. The rules that matter most:

- One **card** per decision unit; **sections** group cards into tiers.
- Every block id is globally unique, kebab-case; a card nests leaf blocks only (one level deep).
- Put an `approval` inside each card that needs a verdict; add a `choice` when you're offering alternates.
- A top-level `submit` bar states what submitting commits the human to.
- Order consequential picks first — a step with a lone single-select choice (or a lone approval) auto-advances the deck the moment it's decided, so the picks that reshape later steps come early, and you announce their revisions promptly (see step 4).
- A PR mentioned on a board is a `pr` block, never a bare number or link. Write `repo` and `number`; the card reads state, CI, reviews, and each file's diff live from GitHub.
- A merge sign-off over more than one PR is one `pr-groups` block, never a `triage` of PR rows or a run of `pr` cards. Group rows by what they change for a user, and fill every row's five facts: what it changes, how it differs from the plan, the risk, review and CI state, and what blocks landing. Verdicts are keyed by PR number and pinned to a head; see `reference/blocks.md`.
- Local image paths in `image` blocks are fine — `push`, `update-block`, and `start --doc` inline them automatically.
- Cite evidence so it resolves: `` `path/file.go:63` @ <sha> ``, `` `:90` `` for the same file, `(7c2ceba)` for a cc-notes record or commit, and `(plan 52)` for a line of a file declared in `sources`. Each renders as a short chip with the code or record on hover, so prose stays readable. Never leave an id the CLI reports as unresolved. `reference/blocks.md` "Cite code and records" has the forms.
- `stats` carries facts about the subject, never progress tallies. The board counts progress itself.

**Card, option, and visual authoring.** Keep each card to one decision: a question title, a short `summary` lede, a `choice` or `approval` (with a `prompt` on each when there are several), and optional Background. Never add an "Other" option; every choice and card already carries a write-in thread. The word caps, option rules, visuals, and worked examples live once in `reference/blocks.md` ("Write a card", "Options", and "Worked example, end to end").

**Choosing a presentation.** Omit `presentation` and the client decides: a board with any decision unit opens in focus mode — one card at a time — and a content-only board opens as the classic board. Set `"presentation": "board"` for a reference or dashboard push the human should scan freely; set `"focus"` to force the deck for a decision-heavy review. Either way it is a hint — the viewer's own toggle wins.

**Pack blocks.** When no built-in fits, installed block packs may supply extra types. Run `cc-present pack list` to see them: each block prints as a dotted type (`example.rating`), and each pack prints the absolute path of its reference fragment — read that fragment before first use; it documents the pack's fields the way `reference/blocks.md` documents the built-ins. Compose a dotted type like any other block. `push --dry-run` validates pack blocks against their schemas too; an uninstalled dotted type fails the dry run with `pack block type "example.rating" is not installed`.

**Explanations and one-off artifacts.** When you need a localhost or tailnet URL (and on hosts without a native canvas), the `display` pack renders read-only explanations rather than decisions; its fields are in the reference path `cc-present pack list` prints for `display`. On Cursor IDE and Cloud Agents, see `reference/cursor.md` for routing static deliverables.

- `display.page`: long-form Markdown whose ```` ```mermaid ```` fences render as diagrams.
- `display.sequence`: one to three side-by-side panels of actors and messages, stepped in lockstep with play and pause, for an old flow next to a new one.
- `display.timeline`: dated events revealed one by one, for a history of PRs or deploys. Events whose `when` is a label, such as `Release 6`, render as a plain ordered list with no player.
- `display.compare`: options as columns, criteria as rows, toned cells.
- `display.artifact`: your own HTML or SVG in a sandboxed frame.
- `display.designdoc`: a design doc from the local design-docs checkout, on any branch, with no publish step. Use it instead of linking a doc.
- `display.system`: a hand-drawn system map with a main path, stories, and click-to-look-inside; read its section in the display fragment first.

**Plan exhibits.** The plugin also ships a `plan` pack: one exhibit per card proves one claim of a plan. Its fields are in the reference path `cc-present pack list` prints for `plan`.

- `plan.calls`: call trees of what a change adds, removes, changes, or proposes, with `path:line` cites. The reader can strike a marked row and its subtree.
- `plan.machine`: a state machine on an optional grid, with a screen per state. Unreachable states and non-final dead ends render as an error banner on the board, not in `push --dry-run`.
- `plan.mock`: real HTML at a design width in a script-free sandbox, with numbered pins the reader can comment on.

Strikes and pin comments are optional: they never hold back "All answered", so read them from `outcomes` without waiting for them.

**cc-ui pages.** The plugin ships a `ui` pack with one interactive block, `ui.page`. It renders a cc-ui page document through `<cc-page>` (decisions, `arch/v1` diagrams, stories, diffs, comparisons, and queues) and forwards `cc-answer`, `cc-answers`, `cc-ask`, and `cc-input` events as `pack.interaction`. Interactions are optional like `plan.calls` and `plan.mock`; its fields and payload shape live in the reference path `cc-present pack list` prints for `ui`.

To publish a bare cc-ui page file (`title`, `glance`, `blocks`, no `type`) as a living, tailnet-served artifact in one step, run `cc-present show <file>.page.json --session <page-name>` with a fixed name per page — never the session's own id — adding `--new` only if it refuses. Give the printed `tailnet:` link verbatim; give `url:` only when no `tailnet:` line prints, and say it opens only on this machine. Refresh by rewriting the same file and rerunning the same `show` (`update-block` is only for boards whose block ids you wrote). Every update carries the link; when nothing changed, send none. Questions stay on cc-present's own question cards. `cc-present show` also opens a single HTML, SVG, or Markdown file; with no open artifact it creates one whose whole document is that file, and over an open decision board `.json` appends the page as a `ui.page` block without disturbing verdicts or the round in progress, while `.html`, `.svg`, and `.md` refuse so they never overwrite the board.

`--new` opens a fresh artifact, `--replace` closes the open one and starts a fresh URL, `--title` overrides the page title, and `--height` pins an HTML or SVG frame. Local media inside a `.json` page (`video.src`, `video.poster`, `image.src`, `before_after`) uploads and rewrites to `asset:` automatically, and an invalid page fails before touching the daemon with every violation listed at once.

**Presenting a plan.** When the user asks for a plan, RFC, or design before you build, present it as a plan board. It opens on a Why card in their words, gives each behavior one card with one exhibit and the decision it carries, and ends on Shared and Not changing. "Present a plan" in `reference/blocks.md` has the shape, the word rules, and a skeleton.

Validate offline before starting (no daemon needed):

```bash
cc-present push --dry-run "$DOC"
```

`ok` on stdout means valid; otherwise **every** violation prints at once, one per line, each naming its offending block id — compose, validate once, fix all in a single pass. A malformed JSON file fails with the line and column of the offending byte.
