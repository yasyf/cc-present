# The cc-present contract

This is the wire contract shared by the Go daemon and the browser SPA. The Go
structs live in `internal/doc` and `internal/state`; the canonical TypeScript
declarations live in `web/src/schema.ts` and `web/src/events.ts`, and the Go structs
mirror them field for field with camelCase JSON tags.

Two rules shape everything below.

Document state and human state never mix. The document carries only agent-owned
display state such as `card.status` and `progress`. Human verdicts live in a second
reduction of the same log, keyed by block id, so an agent re-upserting a block never
clobbers a human's decision.

Document state is a pure reduction of the append-only log. Replaying the log from
seq 0 reconstructs a fresh tab's state; there is no get-document endpoint.

## Document envelope

```ts
Doc = { version: 1, title, intro?, stats?: {label, value}[], submit?: {label, note?}, proof?: boolean, presentation?: 'focus' | 'board', sources?: Record<string, string>, blocks: Block[] }
```

`blocks` is a flat list of blocks. A `section`, a `card`, any of the built-in
leaf blocks, or a pack block (see Block packs) may appear directly in `blocks`; a
card nests leaf blocks only.

`proof: true` marks a board made to prove a change: its interactions are an
agent's, never the owner's word, and a drive's board watcher records none of them.

`presentation` is a per-push hint for the client's default view; the viewer's own
toggle overrides it.

`sources` maps a lowercase alias (`^[a-z][a-z0-9-]*$`) to a file that markdown
cites by line number, as `(plan 52, 208)`. A value is a repo path with an
optional `@<rev>` (default `HEAD`), or an absolute path read from disk. See
Reference links.

## Block schema

| Block | Level | Fields | Notes |
|---|---|---|---|
| `section` | top | `id`, `type`, `title`, `md?` | Header marker with optional prose. |
| `card` | top | `id`, `type`, `title?`, `chips?`, `flagged?`, `status?`, `slack?`, `mirror?`, `design?`, `supersedes?`, `replaces?`, `children` | `chips[].tone` is one of `default`, `flag`, `demo`. `supersedes` lists the Slack permalinks of earlier posts in the DM that asked the same question, such as a plain-text pick; the Slack card carries them, and cc-slack edits each to point to the card and then to its outcome. `replaces` is the Slack permalink of an earlier post in the DM that this card takes the place of: cc-slack edits that message into the card, buttons included, and posts nothing new. `status` is one of `open`, `resolved`, `redrafted` and is agent-owned. `slack` is `{url}`, the permalink of the cc-slack ask card that asks the same question (see Slack ask cards). `mirror` defaults to true; false keeps the card on the board only. `design` is `{changes, live, inPlace, record}` or `{new}`, and a card that nests a `plan.mock` must set it. `changes` names the existing artifact the card changes; `live` and `inPlace` are the ids of two different images on the card, one showing that artifact as it is and one showing the change rendered inside it; `record` cites the artifact's design record. `new` says why no artifact like it exists yet. A card missing one of these is rejected, naming each missing field. `children` nests one level of leaf blocks. |
| `approval` | top or child | `id`, `type`, `prompt?`, `detail?` | `detail` is a `Detail` (see Validation). |
| `choice` | top or child | `id`, `type`, `prompt?`, `multi?`, `options` | `options[]` is `{id, label, hint?, md?, facts?, detail?, recommended?, visual?, build?, approves?}`; option ids are unique within the block. `facts` is `Fact[]`, `detail` a `Detail` (see Validation). `recommended` marks the author's suggested pick (at most one per single-select). `visual` is a restricted leaf (`code`, `diagram`, `image`, `diff`, `chart`, `term`, `filetree`, or `record`) with its own doc-unique id. `build` is `{repo, branch}`, the `OWNER/NAME` repo and branch the option is built on, or `{none}`, the one-line reason it has nothing to build; the board and the Slack card show it under the option. `approves` is `{repo, number, head}`, the pull request a pick of the option approves at the commit the human saw; a pick records it on the `choice.selected` event and in outcomes as `approves`, keyed `owner/name#number` to that head, as `heads` is. |
| `input` | top or child | `id`, `type`, `label`, `placeholder?`, `multiline?` | Free-text field. |
| `draft` | top or child | `id`, `type`, `lang`, `text`, `title?` | Line-annotatable document rendered as numbered source lines; the human attaches anchored notes via `annotation.created` (see Line anchors). `text` is at most **64 KiB**. |
| `triage` | top or child | `id`, `type`, `prompt?`, `allowNotes?`, `items` | Per-item approve/reject list. `items[]` is `{id, label, hint?, md?, facts?, detail?, visual?}` — a choice option minus `recommended`; item ids are unique within the block, at most **50** items. `allowNotes` defaults to true and gates per-item verdict notes. An item's `visual` follows the same restricted-leaf rule as a choice option's. |
| `markdown` | top or child | `id`, `type`, `md`, `struck?` | `struck` applies the "was:" treatment. |
| `code` | top or child | `id`, `type`, `lang`, `code`, `title?`, `src?`, `lines?`, `start?`, `highlight?`, `pins?`, `sha?` | `src` grounds the block in a repository file: `start --doc`, `push`, and `update-block` read the `lines` slice (`40` or `40-72`) and fill `code`, `start`, `sha`, and an unset `lang` from the file extension; see Code grounding. `start` numbers the gutter from that file line. `highlight` is comma-separated line ranges (`4-5,9`). `pins[]` is `{line, title, body?, tone?}`, a numbered callout on one file line. |
| `diff` | top or child | `id`, `type`, `diff`, `title?` | Unified diff text. |
| `diagram` | top or child | `id`, `type`, `kind`, `source`, `title?` | Text-to-diagram block rendered client-side. `kind` is `mermaid`; `source` is at most **8 KiB**. Also usable as an `option.visual`. |
| `chart` | top or child | `id`, `type`, `kind`, `title?`, `unit?`, `categories`, `series` | Structured data rendered client-side as a themed SVG. `kind` is `bar` or `line`. `categories` names the x-axis; `series[]` is `{label, values}` with one finite value per category. Also usable as an `option.visual`. |
| `term` | top or child | `id`, `type`, `command?`, `output`, `title?` | Terminal output panel; `output` keeps its ANSI colors. `command`, when set, renders as a prompt row above it. Also usable as an `option.visual`. |
| `filetree` | top or child | `id`, `type`, `title?`, `entries` | Collapsible file tree. `entries[]` is `{path, badge?, note?}`; directories are implicit from path segments. Also usable as an `option.visual`. |
| `record` | top or child | `id`, `type`, `title?`, `chips?`, `facts`, `links?` | One entity's labeled profile. `facts` is `Fact[]` (see Validation; label required here), `chips` as on `card`, `links[]` is `{label, url}`. Also usable as an `option.visual`. |
| `pr` | top or child | `id`, `type`, `repo`, `number`, `title?`, `summary?`, `files?`, `head?`, `change?`, `plan?`, `eli5?`, `blocker?`, `tap?` | A GitHub pull request the client reads live from `GET /api/pr` (see Pull requests). `repo` is `owner/name`; `number` is a positive integer; `title` overrides the PR's own; `summary` is markdown under the heading; `files[]` holds up to **50** `path.Match` globs or directory prefixes that narrow the changed-file list. `head`, 7 to 40 lowercase hex characters, is the commit a question about the PR was asked at: the block always shows the live head, and says so when that head is no longer `head`. `tap: true` on a card's `pr` child passes the PR to cc-slack as `--tap-pr`, so the card's Slack message carries that PR's own Approve beside the card's question. |
| `pr-groups` | top or child | `id`, `type`, `repo`, `prompt?`, `slack?`, `groups` | Pull requests in one repo grouped by what they change, each with an approve or hold verdict pinned to its head. `groups[]` is `{id, title, summary, prs}`: `summary` is one line on what the group changes for a user, group ids are unique within the block, at most **30** groups. `prs[]` is `{number, head, title, change, plan, risk, review, blocker, md?, carried?, files?, stack?}`: `change` is what it changes for a user, `plan` what differs from the plan or `Matches the plan.`, `risk` the risk, `review` the code review and CI state, and `blocker` what blocks landing, each one non-empty line of inline markdown; `md` is the row's full text. `head` and every `carried[]` entry are 7 to 40 lowercase hex characters; `carried` lists earlier heads whose verdict still stands for this head. `stack[]` is `{number, head}`, the other pull requests of the row's stack it stands for: a verdict on the row, cleared included, is recorded under each member's number at that member's head in the same `triage.decided`, and the board and Slack card name the members under the row's facts. A member is never tapped alone. A number, row or stack member, appears once per block, at most **150** rows. `files[]` narrows the live read like a `pr` block's. A row's verdict key is its number in decimal, and its live state comes from `GET /api/pr` with the block's id (see Pull requests). `slack` is the ts of a Slack DM message, and the binding sticks: a later `push` or `update-block` of the same block id that omits `slack` keeps the thread, and only `"slack": ""` unbinds it. After every `push` or `update-block` carrying a bound block, the CLI posts or edits one cc-slack card per group in that thread, listing each row whose verdict does not stand at its head with Approve and Hold buttons and each row whose verdict stands as one line naming it, head and time; a group the push dropped gets a last edit with no buttons. A board tap edits the card of each group it decided, and a Slack tap appends the same human `triage.decided` a board tap does. A `pr-groups` verdict is pinned to its head, so it is taken whatever round the block sits in. |
| `image` | top or child | `id`, `type`, `src`, `alt`, `caption?` | `src` is `https://…`, `asset:<sha256>`, or `data:…`. |
| `table` | top or child | `id`, `type`, `columns`, `rows` | `columns[]` is `{key, label, align?}` where `align` is `left` or `right`; `rows[]` is a `Record<string,string>` of inline-markdown cells. |
| `progress` | top or child | `id`, `type`, `label`, `value`, `max`, `state?` | `state` is one of `active`, `done`, `error` and is agent-owned. |

### Validation

`Doc.Validate` reports every violation at once, joined one per line, each naming the offending block id (or the envelope field, for document-level checks):

- `version` must be 1; `title` must be non-empty.
- `presentation`, when set, is one of `focus` or `board`.
- Every block id is globally unique, including card children. Choice option ids are
  unique within their block.
- A `section`, `card`, or leaf block may appear at the top level. A card may not
  contain a section or another card, so the tree is at most one nesting level deep.
- Per-type required fields are present and non-empty, such as `input.label`,
  `markdown.md`, `code.lang` and `code.code`, `image.src` and `image.alt`, and
  `progress.label`.
- On `progress`, `max` is greater than 0 and `value` is within `[0, max]`.
- `image.src` is `https://…`, `asset:` followed by 64 lowercase hex characters, or
  `data:…`. A `data:` URI is at most **32 KiB**.
- On `diagram`, `kind` is `mermaid`, `source` is non-empty and at most **8 KiB**, and
  `title`, when set, is single-line.
- On `chart`, `kind` is `bar` or `line`; `categories` (at most **100**) are non-empty,
  single-line, and unique; each of at most **6** series carries a non-empty, single-line,
  unique `label` and exactly one value per category, every value finite (`NaN` and
  `±Inf` are rejected) and either 0 or of magnitude **1e-15** to **1e15** (values
  outside that window overflow or underflow the client scale). Negative values are
  legal — the renderer anchors the value axis at 0. `title` and `unit`, when set,
  are single-line.
- On `code`, a block with `src` and no `code` is rejected as unfilled. `src` follows
  the `filetree` path rules. `lines` and `sha` require `src`; `lines` spans exactly
  as many lines as `code`, and `start`, when set, matches its first line. Every
  `highlight` range and `pins[].line` falls inside the lines the block shows; a pin's
  `title` is non-empty and single-line, and its `tone` is a fact tone. `start` and
  every line in `lines` and `highlight` are at most **1,000,000**. `sha` is a hex
  commit, optionally suffixed `+wt`.
- On `term`, `output` is non-empty and at most **32 KiB**; `command` and `title`, when
  set, are single-line.
- On `filetree`, `entries` holds 1 to **200** entries; every `path` is relative
  (a leading `/`, a `C:`-style drive letter, or any backslash is rejected),
  slash-separated, and unique, with no empty, `.`, or `..` segment, no trailing
  slash, and at most **32** path segments — directories are implicit from path
  segments, never entries of their own.
  `badge`, when set, is one of `added`, `modified`, `removed`; `note`, when set, is
  single-line.
- On `record`, `facts` holds 1 to **16** entries and every fact carries a `label` — a
  standalone profile has no comparison grid to supply context; `chips` and `links`
  each hold at most **8**. Every `links[].label` is non-empty and single-line, and
  every `links[].url` is `https://…` with a host — `http:`, relative, and
  `javascript:` URLs are all rejected by the one rule. `title`, when set, is
  single-line.
- On `draft`, `lang` and `text` are non-empty, `text` is at most **64 KiB**, and
  `title`, when set, is single-line.
- On `triage`, `items` holds 1 to **50** entries, each with a block-unique, non-empty
  `id` and a non-empty `label`; `hint`, when set, is single-line; item `facts`,
  `detail`, and `visual` validate exactly as a choice option's do, and an item's
  `visual` carries its own doc-unique id.
- A chip's `label` — on `card` and `record` alike — is non-empty and single-line.
- A choice option's `visual`, when set, decodes to a `code`, `diagram`, `image`,
  `diff`, `chart`, `term`, `filetree`, or `record` block; any other type is rejected
  at decode time. A visual carries its own doc-unique block id, so it is addressable
  in single-block mode.
- A single-select choice (`multi` unset or false) has at most one `recommended` option.
- A `recommended` option's label does not contain the word "recommended"; the flag renders the badge.
- An option's `build` names `repo` as `OWNER/NAME` and a `branch`, or only `none`, never both.
- An option's `approves` names `repo` as `OWNER/NAME`, a positive `number`, and a `head` of 7 to 40 lowercase hex characters.
- The serialized document is at most **1 MiB**.

### Code grounding

The CLI fills every `code` block that carries `src` before it validates, inlines
images, or sends the document. `src` resolves under the root: `--root`, else the
git toplevel of the CLI's working directory, else that directory, with symlinks
resolved. The fill refuses, naming the block id and the matched class:

- a file that resolves outside the root, symlinks included;
- a file whose name looks like a secret, such as `.env`, `.ssh/`, `id_rsa`,
  `*.pem`, or `credentials*`;
- a file whose text anywhere holds a secret: an AWS access key id, a private key
  block, a GitHub, Slack, Google, or `sk-` key, a JWT, or a password or token
  assignment;
- a file over **1 MiB**, not UTF-8, or shorter than `lines`.

`sha` is the root's short `HEAD`, suffixed `+wt` when the file differs from its
committed blob. Git runs only `rev-parse` and `cat-file`, with fsmonitor and
hooks both off. The document keeps `src` and `lines`, so every push fills the block again.

`Fact` and `Detail` are the option-context shapes — `facts` and `detail` on a choice
option, `detail` on an approval:

```ts
Fact = { label?, value, tone?: 'default' | 'good' | 'warn' | 'bad' }
Detail = { pros?: string[], cons?: string[], md?, mode?: 'inline' | 'modal' }
```

- `fact.value` is required and single-line; `fact.label`, when set, is single-line;
  `fact.tone`, when set, is one of the four tones.
- A non-null `detail` carries at least one of `pros`, `cons`, or `md`; every `pros`
  and `cons` entry is non-empty and single-line.
- `detail.mode`, when set, is `inline` or `modal`; unset renders as `inline`. Inline
  expands in place; modal opens an overlay.

`Validate` takes the installed pack registry and checks each pack block's payload
against its declared schema; an uninstalled dotted type is a violation naming the
block id.

Type dispatch at decode is lenient about packs and strict about everything else:

- An unknown dot-free type is rejected at decode time, before `Validate`, with a
  message naming the offending block id.
- A malformed dotted type — one that does not match `<pack>.<name>` (see Block
  packs) — is also a decode error naming the block id.
- A well-formed dotted type always decodes, into an opaque pack block that
  preserves every field byte for byte, whether or not the pack is installed.
  Whether the type is actually declared by an installed pack is checked only at
  the authoring edges (`start`, `push`, `update-block`, `push --dry-run`), never
  in the reducers — so replay stays total after a pack is uninstalled, and an
  old log renders instead of poisoning every future reduction.

Unknown keys are rejected where the agent writes and ignored where the log is
read. `start --doc`, `push`, `push --dry-run`, and `update-block` refuse a
document or block carrying a key its type does not define, with an error that
names the key and the block id. The reducers ignore such a key in a stored
event payload, a document, a block, or anything nested in one. Each event was
checked when it was appended, so a board written before a field was removed
keeps loading. The daemon and the iOS app drop the key from the reduced state;
the web board leaves it on the block object, where no renderer reads it.

### Reference links

`start --doc`, `push`, `push --dry-run`, and `update-block` rewrite three kinds of
reference in every markdown field. Those fields are section and markdown `md`,
card `summary`, option and item `hint` and `md`, detail `md`, table cells, and PR
`summary`. Fenced code and existing links are left alone.

| Written as | Resolves to |
|---|---|
| `` `path/to/file.go:63,86-88` `` with an optional ` @ <sha>` after it | those lines of the file at that commit, `HEAD` when no sha follows |
| `` `:1034` `` | the same file and commit as the previous cite in the field |
| `` `path/to/file.go`, `` with a slash and an extension | the file's first 30 lines |
| a 7–40 hex id inside parentheses, such as `(7c2ceba)` | the cc-notes record with that id, else the commit |
| `<alias> N, M` inside parentheses, where `alias` is a `sources` key | those lines of the source file |

Each resolved reference becomes a link,
`[label](<permalink> "ref:<sha256>")`, whose title names a snippet stored in the
asset store. The label is short: `file.go:63,86-88`, `:1034`, `7c2ceba`, or
`plan 52`. The permalink is the GitHub blob or commit URL when `origin` is on
GitHub, and empty otherwise. The board renders the link as a chip that opens the
permalink in a new tab. Hovering it shows the snippet. Code shows the cited
lines plus three lines of context, highlighted. A record shows its title, tags,
date, and body, and a commit its subject, author, and date. A touch tap pins the
card open, and so does a click on a chip that has no permalink.

A reference that does not resolve stays as written. The CLI lists it on stderr,
and `--dry-run` lists it after `ok`. The secret checks of Code grounding
apply to every excerpt, record body, and commit message; a match leaves the
reference unresolved.

## Line anchors

A `draft` annotation addresses lines of the block's `text` with a content anchor.
The grammar, hash, and resolution rules below are wire contract. The daemon uses
ccx's own implementation — the `github.com/yasyf/cc-context/anchor` package — as
the reference; the SPA and the iOS client each carry a conformant port, and
`internal/anchor/testdata/anchors.json` is the shared corpus all three surfaces
execute in their test suites.

**Grammar.** An anchor fully matches
`^(?:(\d+)(?:-(\d+))?#)?([a-hjkmnp-tv-z][0-9a-hjkmnp-tv-z]{3})$` — an optional
1-based inclusive line hint (`12#f6zy`) or range (`12-18#f6zy`) before a
4-character content hash; a bare hash is legal and resolves by content alone.
Line 0 and reversed ranges are rejected at parse. The hash alphabet excludes `i`,
`l`, `o`, and `u`, and the first character is always a letter, so a hash can never
be read as a line number.

**Hash.** FNV-1a 32-bit over the UTF-8 bytes of the whitespace-trimmed start line
(trimming matches Go's `strings.TrimSpace`, so `\r` is trimmed and CRLF text
hashes like LF text), folded to 22·32³ values (`v = h % 720896`) and encoded
letter-first: `letters[v>>15]`, then three characters indexed from the
32-character alphabet. A range anchor hashes only its start line; the end rides as
a plain number. Golden pairs: empty and whitespace-only lines hash to `v7e5`,
`func main() {` to `f6zy` (with or without surrounding whitespace or a trailing
`\r`), `return nil` to `xrkm`, and `}` to `tj58`.

**Resolution.** An anchor whose hinted line still hashes to its value resolves
there. Otherwise every line is scanned for the hash: no match is an error
("content changed"); a hinted anchor with matches resolves to the candidate
nearest its hint — ties go to the earlier line — and reports the move, never an
ambiguity error; a bare anchor requires exactly one match. A range's end
translates rigidly with its start and clamps to the document:
`end = min(end, EOF) + (newStart − start)`, clamp before shift.

**Normalized form.** The daemon rewrites every accepted annotation anchor to the
resolved ranged form `N-N#hash` (a single line is `2-2#f6zy`, never `2#f6zy`), so
stored anchors always carry both bounds.

## Block packs

A block pack is a set of plugin-supplied block types: a TOML manifest, a JSON
Schema per block, and one ES-module bundle the SPA imports at runtime.
The authoring guide is [packs.md](packs.md); this section is the wire and
discovery contract.

### Namespacing

A pack block's wire type is `<pack>.<name>`, both halves matching
`^[a-z][a-z0-9-]*$`. Built-in types never contain a dot, so the dotted namespace
is reserved for packs permanently. A pack block is a leaf: it may appear at the
top level or as a card child, and never nests children of its own. The block
schema a pack declares validates the entire block object — `id`, `type`, and
every pack-defined field.

### Manifest

`cc-present.toml` at the pack root, decoded strictly: an unknown key is an
error. Every path field is manifest-relative and must resolve inside the pack
root.

| Field | Required | Constraint |
|---|---|---|
| `host_api` | yes | The exact host API identity. The daemon requires `1`; every other value drops the pack at discovery with `host_api <n>, want 1`. |
| `name` | yes | Matches `^[a-z][a-z0-9-]*$`, at most 32 characters; the `<pack>` half of every block type. |
| `version` | yes | Non-empty; cache-busts the bundle and styles URLs. |
| `description` | no | Prose shown in `/api/packs` and `pack list`. |
| `entry` | yes | The ES-module bundle; must live under `dist/`. |
| `styles` | no | A stylesheet the SPA injects once per page; must live under `dist/`. |
| `reference` | no | A Markdown fragment describing the blocks for an authoring agent; `pack list` prints its absolute path. |
| `blocks.<name>` | one or more | One table per block type; `<name>` matches the same pattern as `name`. |
| `blocks.<name>.description` | yes | Non-empty prose. |
| `blocks.<name>.schema` | yes | JSON Schema (Draft 2020-12) for the whole block object. |
| `blocks.<name>.interaction` | no | JSON Schema for the human interaction payload; its presence marks the block interactive. |
| `blocks.<name>.optional` | no | `true` keeps an interactive block out of the submit tally on web and iOS, so "All answered" never waits on it. Requires `interaction`. |
| `blocks.<name>.examples` | one or more | Example block objects; `pack lint` validates each against the schema. |

Schemas compile with a loader that rejects every external `$ref`, so a schema
can reach neither the network nor the filesystem.

### Discovery

The daemon scans two tiers of pack roots and re-scans on access after a
2-second TTL, so installing a pack needs no restart:

- **Dev** — each directory in the host config's `packDirs`
  (`~/.cc-present/config.json`), in order.
- **Plugin** — each installed Claude plugin (read from
  `$CLAUDE_CONFIG_DIR/plugins/installed_plugins.json`, default `~/.claude`),
  at its most recently updated install. The plugin's `.claude/components/`
  directory is a pack root when it holds a `cc-present.toml`, and so is each
  immediate subdirectory holding one, so a plugin can ship several packs.

A pack root with `package.json` builds its bundle from source when the
manifest's `entry` is missing, or when a source is newer than the entry and the
SHA-256 digest of the source tree differs from the last build. Sources are files under
`src/` and `schema/`, plus `package.json`, `vite.config.ts`, and `tsconfig.json`;
the digest covers their paths and contents and is recorded in
`dist/.cc-present-build.json`. An unchanged source tree with a matching build
record does not rebuild after a checkout touches modification times. An entry
at least as new as every source is used as-is, with or without a build record.
Without `package.json`, the entry must already exist. `entry` remains required
and must live under `dist/`.

Builds run `bun install --frozen-lockfile` when `bun.lock` or `bun.lockb` exists,
plain `bun install` otherwise, in the pack root, then `bun run build` in a copy
of the pack beside it, without its `dist/` or manifest, whose `node_modules`
links to the pack's. The copy's `dist/` then swaps with the pack's in one
rename, so `dist/` holds the previous bundle until the new one is complete,
including for installed plugin packs. `bun` resolves from PATH, then the mise
shim directories. Builds serialize per pack across processes and time out after
5 minutes; when installation or the build fails or the build omits the entry,
the previous `dist/` stays as it was.

The daemon builds in the background, dropping the pack as `building` until a
re-scan picks up the result. It retries a failed build only after the source
digest changes. `pack list`, `pack lint`, and `push --dry-run` build
synchronously and wait.

Discovery is fail-soft per pack. Any violation drops that pack and records the
directory and reason in a `dropped` list, visible in `/api/packs` and
`cc-present pack list`, while every other pack still loads. A manifest error, a
`host_api` other than `1`, a missing declared file, and a schema that fails to
compile are each such a violation.

Build drop reasons include
`build needs bun: not found on PATH or in mise shims (<the dirs searched>)`,
`build failed: bun run build: exit status 1` (or the failing install command),
and `build did not produce entry "dist/pack.js"`. Command failures include the
last 20 lines of combined output. `pack lint` exits non-zero with the same
failure text. The HTTP response carries only the dropped directory's base
name, never its absolute path.

Same-name conflicts resolve by tier: a dev pack shadows an installed plugin
pack (the plugin copy is dropped with a `shadowed by dev dir` reason), and two
same-name packs in the same tier drop each other — a deliberate mutual drop, so
neither silently wins. A name listed in the config's `disabledPacks` is dropped
unconditionally, beating every other rule.

The manifest and every manifest-declared file are capped at **512 KiB**.

### Serving

`GET /packs/{pack}/{file}` serves only files under the pack's `dist/` subtree,
opened through `os.Root` so no symlink or `..` component can escape the pack
root. An unknown pack, a path outside `dist/`, or a missing file is a 404,
never an SPA fallthrough. Responses are `nosniff`, cached immutably, and
cache-busted by the manifest version (`?v=<version>`); `.js`/`.mjs`, `.css`,
and `.json`/`.map` files get pinned Content-Types so a bundle always loads as
an ES module.

`GET /api/packs` is the SPA's boot manifest:

```ts
PacksResponse = {
  hostApi: 1,
  packs: {
    name, version, description,
    bundle,                 // "/packs/<name>/dist/…?v=<version>"
    styles?,                // same URL shape
    blocks: { type, interactive, optional, schema, interaction? }[]
  }[],
  dropped: { dir, reason }[]
}
```

`schema` and `interaction` are the raw schema documents, inlined. `hostApi`
echoes the daemon's exact host API identity, which every manifest and bundle
must match.

### Single-block mode

`/p/<ref>?block=<id>` renders one block full-bleed: the same snapshot, SSE
stream, and interaction REST as the board, with no board chrome. It is what the iOS client
loads in a webview per pack block. A block whose enclosing top-level block
belongs to a closed round renders read-only, folded into the same `closed` flag
every interactive block honors. When a `ccPresentHeight` WebKit message handler
is present, the page posts `{type: "height", px}` on every content resize so
the native host can size the webview. When a `ccPresentInteraction` handler is
present, the page also posts `{type: "interaction", blockId}` for every
interaction it sends except `submit`, before the REST call, so the iOS app
counts the block as viewed. The REST call itself is unchanged.

`&row=<number>` on a `pr-groups` block narrows it to that pull request's row
and its group, so a page about one PR embeds just its verdict; a number on no
row renders an empty state. The row keeps the block's id, so its Approve and
Hold post the same `triage.decided` a board tap does. Inside an iframe, the
page also posts `{type: "cc-present.height", blockId, row, px}` to its parent
on every content resize so the embedding page can size the frame.

Toasts raised in this mode (`ui.toast`, connection notices) render in-flow
inside `.single-block`; the webview frame is block-height and unscrollable, so
a fixed overlay would clip. A toast's appearance and dismissal each move the
reported height; that resize is the report working.

### Theme tokens

The SPA's palette lives in `web/src/styles/tokens.css` as CSS custom
properties, layered raw-then-alias. The **alias names are the public
contract**: packs consume them through `ui.tokens` on `window.CcPresent` as
`var()` reference strings, never resolved colors, so pack styles re-ink under
theme flips; the iOS client's `BlockPalette` resyncs mechanically from the
tables below. The raw palette is free to churn between releases. The alias
names are frozen.

The raw palette ("Blue Pencil"):

| Name | Light | Dark |
|---|---|---|
| `--paper` | `#FBFBF9` | `#171A21` |
| `--ink` | `#1F2430` | `#E7EAF1` |
| `--graphite` | `#5C6472` | `#98A0AF` |
| `--pencil` | `#3D56C5` | `#91A3F2` |
| `--approve` | `#1E7B4F` | `#5BC489` |
| `--reject` | `#BF3B2F` | `#EE8273` |
| `--hold` | `#8F6400` | `#DCA847` |

The alias contract, with `color-mix()` expressions resolved to sRGB hex:

| Alias | Source | Light | Dark |
|---|---|---|---|
| `--bg` | paper | `#FBFBF9` | `#171A21` |
| `--bg-soft` | mono surface | `#F1F1EF` | `#12141A` |
| `--surface` | card | `#FFFFFF` | `#1E222B` |
| `--surface-raised` | card | `#FFFFFF` | `#1E222B` |
| `--text` | ink | `#1F2430` | `#E7EAF1` |
| `--dim` | graphite | `#5C6472` | `#98A0AF` |
| `--border` | ink 14% over paper | `#DCDDDD` | `#34373E` |
| `--border-strong` | ink 28% over paper | `#BDBFC1` | `#51545B` |
| `--accent` | pencil | `#3D56C5` | `#91A3F2` |
| `--accent-fg` | fixed | `#FFFFFF` | `#14161C` |
| `--ok` | approve | `#1E7B4F` | `#5BC489` |
| `--warn` | hold | `#8F6400` | `#DCA847` |
| `--danger` | reject | `#BF3B2F` | `#EE8273` |
| `--focus-ring` | pencil at 50% alpha | `#3D56C580` | `#91A3F280` |

The non-color aliases: `--radius-sm`/`--radius-md`/`--radius-lg` are 2px / 4px
/ 6px; `--font-prose` is the system-ui stack, `--font-mono` the ui-monospace
stack; `--track-caps` is 0.1em.

### Assets

The store holds images, videos, and reference snippets. `POST /api/assets`
accepts `application/octet-stream`, `image/*`, `video/*`, or
`application/json`, capping images and snippets at 5 MiB and videos at 50 MiB. A
JSON body must decode exactly into the snippet shape, with a `kind` of `code`,
`record`, or `commit` and a non-empty `label`. `GET /assets/{sha}` serves stored
files with byte-range support (`Accept-Ranges: bytes` / `206 Partial Content`)
and `nosniff`, and serves snippets as `application/json`.

> **Warning:** pack block fields must not carry an `asset:` URI outside
> `ui.page`'s media fields (`video`, `image`, `before_after` image pairs,
> `path`/`progress` step images, `change.media`, `rows.*.prs[].media`). The garbage collector's reference walk
> does not see other pack-defined fields, so an `asset:` reference inside one is
> unreferenced to the sweep and its bytes are deleted on the next close. Use
> `/packs/<name>/dist/…`, `https:`, or `data:` URLs.

## Event taxonomy

The event `type` is the reduction discriminant. Each log entry is
`{ origin, type, seq, payload }`, and the reducer orders by `seq`. Document state is
the reduction of these events. The append chokepoint also injects a top-level
`"type"` into every payload, so a frame delivered bare — a `watch` line, a channel
tag, an SSE `data:` field — is self-describing without the envelope. The payload
columns below elide the mandatory injected `schemaVersion: 1` and matching `type`
fields. Persisted domain payloads without that exact identity are invalid.

A key a stored payload carries beyond its row below is ignored.

| Origin | Type | Payload | Reduction |
|---|---|---|---|
| agent | `doc.replaced` | `{doc, revision, retained?, redrawn?, dropped?}` | Replace the whole document. `dropped` lists `{id, slack, reason?}` for each open, unanswered top-level question card with a Slack card that the new document leaves out or moves to `status: "resolved"`; the daemon closes each as withdrawn in place the way a `block.removed` with `slack` does (using `reason` or `"removed from the board"` when left out and `"resolved on the board"` when kept resolved), and the reducer ignores it. Interaction state survives. `revision` is transport metadata and is not part of the reduced state. `retained` lists the top-level ids the daemon found byte-identical (decoded, canonical JSON, children included) to the previous document, or every top-level id when an `update-block` gives an answered card new words alone: the reducer stamps every other top-level block into the current round, while retained ids keep their existing round assignment. `redrawn` names that answered card, and the daemon records the event as that card's write for `--rev` and ownership checks. An absent `retained` stamps every top-level block. One canonicalization edge: a pack block's nested field values compare whitespace-normalized but not key-order-normalized, so reordering keys inside a pack field's nested objects between pushes drops that block from `retained` and re-stamps it — the safe direction (a settled pack block re-enters the round; a changed one is never falsely retained). |
| agent | `block.upserted` | `{block, after?, withdraw?}` | If a block with `block.id` exists — at top level or one level deep as a card child — replace it in place as a whole block, so nothing from the old block survives, and stamp the enclosing top-level block's round. Otherwise insert: after a top-level `after` at top level, after a card-child `after` inside that card, or append at top level when `after` is absent or unknown. The daemon edge rejects unknown and option-visual `after` ids. `withdraw` carries `{id, slack, reason?}` when the upsert moves an open, unanswered top-level question card with a Slack card to `status: "resolved"` while keeping it on the board; the daemon closes that Slack card in place with `cc-slack card-answer --withdrawn` (using `reason` or `"resolved on the board"`), records the withdrawal as a reply naming `reason`, and the reducer ignores it. |
| agent | `block.removed` | `{id, slack?, reason?, replacedBy?, block?}` | Remove the top-level block with that id, or splice a card child from its card and restamp the card's round. An unknown id is a reducer no-op (the daemon edge rejects it). `slack` is the permalink of the removed card's open Slack card, `reason` the `remove-block --reason`, and `replacedBy` the `remove-block --replaced-by` permalink of the Slack message that replaces it; the daemon then closes that Slack card in place with `cc-slack card-answer --withdrawn` (or as replaced linking `replacedBy`), records the withdrawal as a reply naming `reason`, and the reducer ignores all three. `block` comes on an id already off the board, when an `update-block` gave that answered card new words alone. The reduced state does not change, since the card stays off the board in the round it left, and the daemon reads the new words back in `block show`, `outcomes --block` and the `removed` titles of `outcomes --no-doc`. |
| agent | `reply.created` | `{id, blockId, md, re?, withdrew?}` | Append to the block's reply thread. `withdrew` is the seq of the `block.removed`, `block.upserted`, or `doc.replaced` whose Slack card the daemon closed, so a retry or a restart closes it once. `re` names the `feedback.created` id the reply answers, and the board renders the reply indented under that note; a reply posted without `re` gets the newest `feedback.created` on the block, or on a card's children, that no reply names yet, and renders under the block only when there is none. The thread renders under every block type, and the daemon rejects a reply whose `blockId` names no block in the current document — top level or a card child — or whose `re` names no note on the artifact, with an error. `outcomes` nests each anchored reply under its note as `interactions.feedback[blockId][i].replies`. |
| agent | `round.started` | `{title?}` | When the round is dirty (a live top-level block is stamped with the current round), snapshot it into `rounds.history` without a `submittedRevision`, empty `interactions.viewed`, and advance `rounds.current` — every block in the closing round freezes; staying actionable means an explicit re-upsert into the new round. When clean, only the title changes — so a `round.started` right after a submit names the round the submit already opened. Either way the revising working set clears wholesale (see Live revision). Never bumps the revision, which counts `doc.replaced` events only. |
| system | `present.closed` | `{summary?}` | Set closed. Terminal for the reduction: any event ordered after it is a no-op (see below). Recorded with a `system` origin, not `agent`, so it survives the agent-side `watch`/channel `exclude_origin=agent` filter — `watch` terminates on it. |
| human | `decision.created` | `{blockId, verdict, note?, shown?}` | Last-write-wins per block. `verdict` is one of `approved`, `rejected`, `cleared`; `cleared` removes the decision, returning the block to undecided. `shown` is the enclosing card's words on one line, stamped as on `choice.selected`. |
| human | `choice.selected` | `{blockId, optionIds, other?, heads?, shown?, picked?}` | Last-write-wins per block. `other` is a free-text write-in outside the authored option set; it may stand alone (single-select write-in, empty `optionIds`) or coexist with `optionIds` (multi-select). A re-pick replaces the whole selection, so it drops a prior `other`. `heads` maps `owner/name#number` to the `head` of each `pr` block on the choice's card that names one. The daemon stamps it from the document on a board or Slack pick and ignores a client-sent one, so a pick made after the PR moved still names the head it was asked at. `shown` is the enclosing card's words on one line, and `picked` the labels of the picked options, stamped the same way, so an answer keeps what the human read even when an agent rewrites the card later; a choice on no card carries neither. |
| human | `feedback.created` | `{id, blockId, text}` | Append to the block's feedback list. Targets any block in the current round, top-level or a card child. A note on a card is keyed to the card id. The REST edge rejects an option or item visual id. |
| human | `input.submitted` | `{blockId, text}` | Last-write-wins per block. |
| human | `pack.interaction` | `{blockId, payload}` | Last-write-wins per block. `payload` is the pack-defined interaction object, stored opaquely — the reducer never inspects its shape. The REST edge validates it against the block's declared interaction schema before appending. |
| human | `annotation.created` | `{id, blockId, anchor, text, quote}` | Upsert by `id` into the block's ordered annotation list: an existing id is replaced in place, a new id appends — an edit re-sends the id. Targets a `draft` block. The REST edge parses and resolves `anchor` against the block's current `text` (an unresolvable anchor is rejected), rewrites it to the normalized ranged form (see Line anchors), and stamps `quote` from the resolved lines (at most **2 KiB**) — the client-sent `quote` is advisory and always replaced. |
| human | `annotation.removed` | `{id, blockId}` | Splice the annotation out of the block's list. A replayed unknown id is a reducer no-op; the REST edge rejects one with 400. Removing the last annotation leaves an empty list under the block key. |
| human | `triage.decided` | `{blockId, verdicts}` | Partial-map merge, last-write-wins per item: `verdicts` is `{[itemId]: {verdict, note?, head?, at?}}`, folded entry by entry, so one event carries a single flip or an atomic accept-all. `cleared` removes the item's entry, and an emptied block map is removed with it. On a `triage`, a `note` requires a non-cleared verdict and the block's `allowNotes`, and `head` and `at` are refused. On a `pr-groups`, the item id is a row's PR number, `rejected` is the Hold verdict, an approve or hold names the `head` the human's view showed, the REST edge stamps `at` with the daemon's clock in RFC 3339 UTC and refuses a client-sent one, and the appended entry records the row's head as written in the document when that head matches it (a prefix match either way). A tap whose head the row no longer shows is recorded at that head, decides no stack member, and leaves the row asking at its new head; an approve-all records each row at its own head. A `cleared` carries no note or head. The REST edge rejects an `itemId` outside the block's items or rows. |
| human | `submit` | `{revision, viewed?}` | Merge each `viewed` id into `interactions.viewed`, then set submitted with the revision. When the round is dirty, additionally snapshot the current round into `rounds.history` with `submittedRevision` set, empty `interactions.viewed`, advance `rounds.current`, and clear the title; a clean submit records only the revision. Does not close the document, so rounds continue. Either way the revising working set clears wholesale (see Live revision). The REST plane rejects a revision the log never produced (below 0 or past the current revision). It keeps only the `viewed` ids that name a top-level block or card child of the current document, deduplicated in order and capped at 500, and omits the key when none remain. The web board and the iOS app both send `viewed` and record it with the same round-scoped rule. |
| agent | `revising.changed` | `{blockIds, note?}` | Replace the revising working set wholesale (last-write-wins). Each id on the wire names a current top-level block — the daemon edge resolves an announced card-child id to its enclosing card before appending, deduplicating in input order. A `block.upserted` or `block.removed` drops its id (a child write drops the enclosing card's), and draining the last id clears the shared `note` too. `doc.replaced` clears everything, and a `submit` or `round.started` clears the whole set too, note included. An empty set with a `note` is the doc-level drafting state, while an empty set with no `note` abandons the announcement. Announcing never stamps rounds (see Live revision). |

Post-close events are no-ops, not errors, by design. A human click can race an
agent's close, with the browser POSTing an interaction at the same moment
`present.closed` is appended. Turning that into a hard error would permanently
poison every future reduction of the subject, including fresh-tab replay and
recorded outcomes, so the reducer leaves state unchanged. Rejecting new
interactions after close is enforced at the edges: the REST handler answers 409
and the CLI refuses the append.

The framework appends `channel.changed` presence frames and the `agent.*`
lifecycle events (`agent.started`, `agent.stopped`, `agent.result`,
`agent.relay`, …) into the same subject log. Every reducer skips both classes
regardless of origin, so state is unaffected — the `agent.` prefix is the
substrate's namespace and future additions to it must not break replay. Every
other unknown event type is still an error.

One accepted replay divergence: logs written before child ids became
addressable can contain a `block.removed` naming a card child (then a no-op,
now a splice) or a `block.upserted` whose `after` named a child (then appended
at top level, now inserted into the card). Replaying such a log through the
current reducers renders what the write *asked for* rather than what the old
reducer did with it. Boards are short-lived approval artifacts; the divergence
is accepted rather than version-gated.

### Reduced state

`internal/state.State` holds the document, the keyed human interactions, the
round partition, and the agent's revising working set:

```
State = { doc, interactions, rounds, revising }
interactions = {
  decisions: { [blockId]: {verdict, note?} },     // last-write-wins
  choices:   { [blockId]: {optionIds, other?} },  // last-write-wins
  inputs:    { [blockId]: {text, round} },        // last-write-wins; round-stamped
  packs:     { [blockId]: {payload} },            // last-write-wins; opaque payload
  feedback:  { [blockId]: {id, text}[] },         // append-only
  replies:   { [blockId]: {id, md}[] },           // append-only
  annotations: { [blockId]: {id, anchor, text, quote}[] }, // ordered; upsert-by-id
  triage:    { [blockId]: { [itemId]: {verdict, note?} } }, // last-write-wins per item
  viewed:    { [blockId]: true },                 // opened this round; merged on submit, emptied at round close
  submitted: {value, revision},
  closed:    {value, summary?}
}
rounds = {
  current: number,                                // 1-based
  currentTitle?: string,
  blockRounds: { [topLevelBlockId]: number },     // round of the block's last agent touch
  history: RoundRecord[]                          // closed rounds, ascending
}
RoundRecord = { number, title?, blocks, decisions, choices, inputs, packs, feedback, annotations, triage, viewed, submittedRevision? }
revising = { blockIds: string[], note?: string }  // agent's declared working set
```

`Reduce` starts from an empty document with `version 1`, no title, and no blocks, so
a `block.upserted` before any `doc.replaced` appends to it. All nine interaction maps
are always present, empty when unused. A fixture's `expected` may omit an empty map,
and the reducer treats the omission as empty.

The fixtures in `internal/state/testdata/*.json` are this contract in executable
form. The Go reducer (`internal/state`) and the TypeScript reducer
(`web/src/reduce.ts`) read the same files.

## Rounds

A round is reducer-derived: there is no round entity in the store, only the
`round.started` event and the `blockRounds` stamps the reducer maintains.

**Boundaries.** A round closes on a human `submit` or an agent `round.started`,
and only when it is dirty — a live top-level block is stamped with the current
round. A clean submit records only the revision; a clean `round.started` only
retitles the current round.

**Explicit round intent.** `push` and `upsert-block` bodies carry an optional
`round` field (`"current"` or `"new"`). The daemon requires it when the write
introduces a new top-level block into a round that is both dirty and engaged —
some current-round block already carries a human interaction — and rejects the
write with an error naming both options. `"current"` lands the new blocks in
the round in progress. `"new"` first appends a `round.started`, closing the
round into history before the write lands. On a
clean round `"new"` appends nothing extra — a fresh round is already open, and
the skip protects a title set right after a submit. Re-upserts of existing ids
and child inserts never need the field.

**Carry-forward is explicit re-upsert — the only mechanism.** `block.upserted`
stamps the enclosing top-level block into the
current round — re-upserting a block, even byte-identical, is how it stays
actionable across a boundary, and upserting or removing a card child restamps
its card (so the card's interactive children stay actionable in the round the
child write landed in). `doc.replaced` stamps every new or content-changed
top-level block and leaves `retained` ids in their round, so a full push never
revives a settled block. Closing a
round never prunes `doc.blocks`: untouched blocks stay in the document, stamped
with the closed round, and the REST plane rejects interactions on them (below).

**Snapshots.** Each closed round lands in `history` as a `RoundRecord`: deep
copies of the blocks stamped with that round, plus the decisions, choices,
inputs, pack interactions, feedback, annotations, and triage verdicts filtered to
those blocks' ids, including
one level of card children. `submittedRevision` is set only when a submit closed the round.

**Revision is not round.** The revision counts `doc.replaced` events only;
`round.started` never bumps it, and a round can span many revisions or none.

## Writers

Many lanes write one board. Each agent write op (`start` with a doc, `push`,
`upsert-block`, `remove-block`, `slack-card`) body carries an optional writer:
`lane` names the writing lane, `rev` is the board revision the write was built
from, and `takeOver` lets the lane take over the cards it writes. The daemon
records `lane`, `takeOver` and, on a write that leaves a card's owner alone,
`keepOwner` on the `doc.replaced`, `block.upserted` or `block.removed` payload
it appends; reducers ignore these keys.

**Rev.** A board's rev is the seq of its newest event. Every agent write
replies with the rev it landed at, an `outcomes` read replies with the rev it
read at, and `block-show` replies with the read's rev plus the last agent write
to the block's top-level block: its rev, lane and, for a card, `owner` and
`takenFrom`. A write that carries `rev` is refused when any top-level block it
changes was last written after that rev, naming that write's lane and rev. A
push changes every top-level block on either side of it that it does not leave
byte-identical; an upsert changes the top-level block it lands in; a removal,
the top-level block holding the removed id. A push or seeded `start` that changes
the title, header or block order is also refused when another write changed them
after that rev. Votes, notes and replies never move a block's write rev; an answer
on Slack settles its card, a write the record names as lane `slack-answer`. A
closed board refuses every write. A `rev` past the board's rev is refused. The check and the
append run under the board's lock, so of two writes from one read the first
lands and the second is refused.

**Card ownership.** The first write that names a lane on a top-level card makes
that lane the card's owner; a card written before any lane named itself has no
owner until one does. A write by any other lane, or by a writer that names none,
that changes an owned card is refused naming the owner. `takeOver` with `lane`
makes that lane the owner and records the lane it took the card from; it needs
`lane`. A removed card has no owner. `start --replace` counts as a write to every
top-level block of the board it closes, so a refusal leaves that board open. A `slack-card` write whose card equals the
board's card apart from its `slack` binding records a post and checks only
`rev`, and it never makes the sending lane the owner. `slack-card-check` applies
the same checks before anything is posted, so a refused card never reaches
Slack. A `posted` write, which `send` makes once its post is out, binds the post
to the card as it now stands and checks neither `rev` nor owner, so a write that
lands during the post never strands an answer. An `upsert-block` with no `after` that changes nothing on a `pr` block
already on the board but its `head` is admitted from any lane and checks only
`rev`, so a lane can move a card's PR to its live head without owning the card;
the write records the writer's lane and leaves the card's owner as it was, an
unowned card included.

**Answers live outside the document.** Verdicts, choices, inputs, notes and
replies are interaction state keyed by block id. No agent document write,
stale, refused or landed, adds, changes or removes one.

## Live revision

`revising` is the agent's declared working set: the top-level block ids it is
rewriting plus an optional shared `note`, a sibling of `interactions` and `rounds`
in the reduced state. It is warn-only — no lock semantics live in the wire or the
reducers; staleness and decay are client presentation.

`revising.changed` replaces the whole set (last-write-wins). Completion is implicit:
a `block.upserted` or `block.removed` drops its id, and draining the last id clears
the shared `note` too, so the common path is announce-once then upsert-N-times with
no terminal call. `doc.replaced` clears everything; `present.closed` no-ops it like
every post-close event. An empty set with a `note` (`blockIds: []` + `note`) is the
doc-level drafting state — work with no existing block to mark yet — cleared by the
next `block.upserted`. An empty set with no `note` abandons the announcement.

`submit` and `round.started` clear the whole set as well — an announcement describes
work inside the round it was made in, and neither a mark nor the doc-level note
survives the boundary; re-announce after the boundary when a rewrite is still in
flight. A revision that lands under a **new** block id never clears the old id's
mark on its own — remove the superseded block (removal counts as completion) or
send `revising --clear`.

`revising.changed` never stamps `blockRounds`: announcing is not touching. The
reducers stay pure — no wall clock — so a mark persists until an upsert, removal,
replacement, or round boundary (`submit`/`round.started`) clears it; client-side
decay of a stale mark is presentation only.

The daemon edge resolves each announced id against the current document: a
top-level id passes through, a card-child id resolves to its enclosing card
(deduplicated in input order), and unknown or option-visual ids are rejected with
a pointing error; an empty set skips id validation. The agent sends it with
`cc-present revising [blockId...] [--note "…"]` — a bare call, or the equivalent
`revising --clear`, abandons.

| Method | Path | Body | Purpose |
|---|---|---|---|
| `POST` | `/api/interactions` | `{subject, nonce, interaction}` | Submit one human interaction. `interaction` is a discriminated union over the human event payloads. The handler validates `blockId` and type against the reduced document, then appends. A later answer on a resolved card corrects the recorded answer, and an answer on a block that has left the board is still recorded. The body is capped at **256 KiB**. Requires `Content-Type: application/json`; anything else is rejected with 415 (CSRF hardening — a hostile localhost page cannot send it preflight-free). |
| `POST` | `/api/touching` | `{subject, blockId}` | The page reports the human working on a card, every 10 seconds while it lasts. The card is held for 30 seconds from the last report: `remove-block` and a `push` that drops it are refused, even with `--owner-order`, so a board pass retries later. Held in memory; it appends no event. |
| `POST` | `/api/assets` | asset bytes | Store an image (5 MiB cap), video (50 MiB cap), or snippet (5 MiB cap) content-addressed; returns its `asset:<sha256>`. Requires `Content-Type: application/octet-stream`, `image/*`, `video/*`, or `application/json` (none is CORS-simple — same CSRF hardening); an unsupported body is rejected with 415. |
| `GET` | `/assets/{sha}` | none | Fetch a stored asset by its sha256, with byte-range (`Range`) support for seeking. |
| `GET` | `/api/sessions` | none | List the open artifacts, most-recently-updated first (see Session listing). |
| `GET` | `/api/pr?subject=…&block=…&repo=…&number=…` | none | Read a `pr` block's live GitHub state through the daemon's `gh` (see Pull requests). |
| `GET` | `/api/design-doc?slug=…&branch=…` | none | Fetch the branch into the checkout `DESIGN_DOCS_ROOT` names, then return `{src}`, the doc's page at the newer of the local and `origin` heads. `branch` defaults to `main`. A slug or branch that is not a plain name is `400`; a missing checkout, branch, or doc is `404` whose body is one line saying which. |
| `GET` | `/design-docs/{commit}/{file}` | none | Read one file from a full commit sha in the checkout's git objects, never its working tree. Anything else is `404`. |
| `GET` | `/api/packs` | none | List the installed block packs with inlined schemas, plus the dropped candidates (see Block packs). |
| `GET` | `/packs/{pack}/{file}` | none | Fetch a pack's bundle asset from its `dist/` subtree (see Block packs). |

A block-scoped interaction (`decision.created`, `choice.selected`,
`feedback.created`, `input.submitted`, `pack.interaction`, `annotation.created`,
`annotation.removed`, `triage.decided`) whose enclosing
top-level block belongs
to a closed round is rejected with `400 block "<id>" belongs to closed round
<n>`. `submit` is exempt from the round guard — it is what closes a round.

### The event stream

The event stream is `GET /events` over SSE. A new connection replays the log
as unnamed frames, `id:` carrying the seq and `data:` the payload,
self-describing through the injected `"type"` (see Event taxonomy). Replay
starts at seq 0, or after the client's `Last-Event-ID` on a resume. Once the
replay flush completes, the stream emits one named frame, `event: caught-up`
with `data: {"seq": N}`, where `N` is the connection's replay high-water seq.
The marker fires exactly once per connection, after a zero-length replay too
when a resume is already at the head. It is stream-plane only: never appended
to the log, never entering either reducer.

`caught-up` marks the replay/live boundary. A client that reacts to activity
gates live-only behavior on it: the SPA toasts only on frames past the marker,
so a tab remount replays history silently. Only `caught-up` belongs to the
cc-present stream-plane contract; clients discard other named events.

### Board snapshot

A client opens a board from a snapshot rather than a replay from seq 0.
`GET /api/state?session=<ref>` returns `{seq, revision, state}`. `state` is the
reduced state with each closed round in `rounds.history` cut to a stub of the
form `{number, title?, submittedRevision?, outline, feedback}`. `outline` lists
the round's top-level blocks as `{id, type, label, children?}`, where `label`
is the thread label the margin rail shows and `children` holds a card's child
ids. `feedback` is the round's notes. Replies stay in `state.interactions.replies`.
`seq` is the last event folded in, so the client opens `GET /events` with
`last_event_id=<seq>` and reduces only the events after it. `revision` is the
count of `doc.replaced` events, which the client submits against.

`GET /api/rounds?session=<ref>` returns `{history}`, every closed round with
its frozen blocks and values, the same records `outcomes` prints. The web
client fetches it once, when the human opens Earlier rounds or a single-block
view names a block only a closed round holds. The iOS client fetches it when a
closed round is expanded. A client swaps each stub for the record with the same
`number`. An unknown `session` is a 404 on both routes.

Both routes answer gzipped when the request accepts `gzip`, with
`Cache-Control: no-cache` and a weak `ETag` naming the daemon build and the
board's `seq`, so a client holding the current body revalidates to a 304.
The SPA's own content-hashed `/assets/*` files are served `immutable` for a
year, its scripts and styles gzipped when the request accepts gzip.

## Authentication

The HTTP plane binds per `~/.cc-present/config.json`: an absent file uses the
schema-v1 loopback default. A present file must declare `"schemaVersion": 1`
and no unknown keys; an empty `bind` is loopback-only `127.0.0.1`, and
`"bind": "0.0.0.0"` exposes the plane to
the LAN — those are the two valid values. The bearer token lives at
`~/.cc-present/token` — 32 crypto-random bytes as lowercase hex, written 0600.
`cc-present pair` writes both; an absent or empty token disables the token path.
The daemon refuses to start the HTTP plane on a non-loopback bind with no token
and no synckit trust; it never serves an off-host request unauthenticated.

The optional `"port"` key pins the HTTP plane port; `0` or an absent key
reuses the last-published port when free, otherwise an ephemeral port. A
remote workspace can pin it so one static port forward reaches every artifact
URL.

The auth middleware wraps the whole plane: `GET /events`, the REST routes,
`/assets/{sha}`, the pack routes (`/api/packs` and `/packs/{pack}/{file}`), the
design doc routes (`/api/design-doc` and `/design-docs/{commit}/{file}`), and
the SPA. A request is accepted on exactly one of three paths:

- **Loopback peer.** An unzoned loopback TCP peer passes without a token, under
  the `Origin`-header gate below. A v4-in-v6 `::ffff:127.0.0.1` counts as
  loopback; a zoned `[::1%zone]` does not.
- **Trusted peer.** A non-loopback TCP peer whose IP belongs to a machine in the
  user's synckit mesh or an owner device (below) passes without a token, under
  the same `Origin`-header gate.
- **Bearer token.** Any other request must carry the token, in an
  `Authorization: Bearer <token>` header or the `?token=` query fallback that
  browser `EventSource` needs, since it cannot set headers. The header wins when
  both are present. The comparison is constant-time; anything else is 401. A
  `?token=` parameter is stripped from the request before any handler runs, so
  it never reaches a redirect `Location` or access log.

### The Origin-header gate

Both no-token paths check the request's `Origin` header, so a foreign web page
cannot drive the daemon through a browser running on an admitted machine. The
`Origin` must be absent (a native client), name `localhost` or a loopback IP, or
name a host the daemon is itself served under — its own MagicDNS name or one of
its own tailnet IPs, IP literals compared canonically. Ports in `Origin` values
are ignored. An absent `Origin` is additionally rejected when the request
carries `Sec-Fetch-Site: cross-site`, which closes originless cross-site GET
navigations; native clients never send that header and are unaffected. A foreign
page in a browser on any machine, trusted or not, must present the token.

### Synckit mesh trust

Trust is automatic: when synckit's state file (`~/.config/synckit/state.json`)
exists at daemon start, every host registered in the mesh is trusted. Registered
targets (`user@host` strings) resolve to tailnet IPs via `tailscale status
--json`, accepted only while `BackendState` is `Running`; a parse anomaly
anywhere rejects the whole snapshot. The trust set refreshes on a 30-second TTL,
so mid-session mesh changes apply without a daemon restart, and fails closed to
empty on any read, exec, or parse error. Bare-LAN registry entries resolve to no
tailnet IPs and are not network-trusted. Offline peers stay trusted — the set is
identity, not liveness. Trust is machine-level: any process on a trusted machine
can reach the plane.

The trust set also includes owner devices, peers with the same Tailscale user ID
as self, no tags, and `ShareeNode` false. A tagged self recognises no owner devices.
Both groups share the 30-second TTL and fail-closed behavior. Owner device names
never become trusted Origins; the Origin-header gate is unchanged.

With trust on and a loopback primary bind, the daemon additionally binds each of
its own tailnet IPs, best-effort: an unbindable address is skipped with a
warning, and loopback always serves. Binding is dynamic — a reconcile pass runs
every 30 seconds, so a daemon started while tailscale was down grows its tailnet
legs within one pass of `tailscale up`, no restart needed. Legs are never
pruned: a leg whose address vanished is inert (auth is per-request), and the
same socket resumes if the address returns. The bound legs are recorded in the
handshake's `extra_addrs` — rewritten atomically as each leg binds, the source
of truth for where the plane listens. An extra leg can land on a different port
than the primary when the port-reuse hint is taken on one interface only, and
ports are sticky across restarts: each bind retries its previous port first,
falling to ephemeral only on conflict. One restart still required: synckit
state created after daemon start is not detected — trust hooks fix at daemon
construction. With `pair`'s `0.0.0.0` bind the primary already covers the
tailnet and no extra legs are bound.

`start` and `push` results carry the composed display URLs for the live legs
(`tailnetUrls`): `https://` on the daemon's MagicDNS name when tailscale
publishes one and the daemon holds a certificate for it, else `http://` on the
bare machine label (the MagicDNS name's first label, e.g. `workstation`) — each
collapsed to a single URL on the canonical leg port: a leg on a live self
address wins, then the leg matching the primary HTTP port, then the lowest
port. Scattered legs (a bind hint taken on one interface only) therefore never
print as duplicate URLs for one name. Raw tailnet IPs over `http` appear only
when no usable name exists — tailscale down, or the name quarantined by a DNS
collision — and stay one URL per leg, since each `ip:port` names exactly one
socket. An `http` URL on the full MagicDNS name
is never composed: `ts.net` is on the browser HSTS-preload list, so a browser
rewrites such a URL to `https://` before connecting and the navigation can
only fail. The bare label sits outside the preload list, resolves through
MagicDNS search domains on every tailnet device, and is a trusted origin like
the full name; WireGuard encrypts the path either way.

Each tailnet leg serves both protocols on its one port by sniffing the first
byte of every connection: a TLS ClientHello is terminated with the daemon's
certificate, anything else is served as plain HTTP. Mesh clients keep dialing
the `extra_addrs` IPs over `http` unchanged; browsers land on the `https` name
URL. The certificate comes from `tailscale cert`, which needs the tailnet's
HTTPS-certificates feature enabled, and is minted for the MagicDNS name
asynchronously at daemon start, refreshed by the reconcile pass as expiry
nears, and swapped in without rebinding. While no certificate is held — feature disabled, tailscale
down, first mint still in flight — TLS handshakes on the legs fail and the
composed URLs fall back to the label form (or IPs when no name is usable).

`cc-present trust` is a read-only inspector: it reports whether synckit state
was detected, each registered host with its resolved tailnet IPs (or that it is
not network-trusted), owner devices with their tailnet IPs, and the live listener
addresses when the daemon is reachable. The second section,
`trusted owner devices (same tailnet user):`, lists owner devices or `(none online)`.

Dial the plane directly, never through a reverse proxy. `tailscale serve` and
Funnel deliver every proxied request from a loopback TCP peer, which rides the
loopback path and defeats both the token and the trust check.

## Health

`GET /api/health` returns `{"version":"<daemon version>"}`. This is the one
non-vacuous liveness probe: the SPA fallback answers unmatched paths with a 200
HTML shell, so a bare status-code check proves nothing — expect the JSON body.
Unknown `/api/*` paths return 404, never the shell.

## Pull requests

`GET /api/pr?subject=<subject>&block=<id>&repo=<owner/name>&number=<n>` finds
the `pr` block `id` carrying that repo and number in the subject's reduced
document, the live one first and then each closed round, newest first. It
fetches that PR with the `gh` CLI on the daemon's host under the user's existing
`gh auth`, applying the block's own `files` filter. A `pr-groups` block `id`
matches when its `repo` is the requested one and one of its rows carries the
number; that row's `files` filter applies. A request must match a block
the agent wrote, so a client cannot aim the user's credentials at a PR of its
choosing, and no token reaches the document or the client. A redrafted block
whose id carries a new PR still serves its frozen version in a closed round. An
unknown subject, or no matching `pr` block, returns 404; a `gh` failure returns
502 with its stderr.
The daemon serves a read younger than five minutes without calling GitHub, shares
one fetch among concurrent requests for the same PR, and fetches the changed
files again only when the PR's head commit or base moves. The client caches a response
for a minute and refetches on its refresh control.

```ts
PRLive = { repo, number, title, url, author,
  state: 'open' | 'draft' | 'merged' | 'landed' | 'closed',
  base, head, mergedSha?, additions, deletions, changedFiles,
  checks: { state, total, passed, failed, pending, skipped, failing? },
  reviewDecision, reviews: { author, state }[], labels: string[],
  files: { path, previousPath?, status, additions, deletions, patch? }[],
  fetchedAt }
```

`landed` is a closed, unmerged PR whose `(#N)` squash commit is on the default
branch, the shape a merge queue leaves; `mergedSha` then names that commit.
`files` holds only the paths the block's `files` globs select, and `patch` is
absent when GitHub omits it for a binary or oversized file.

## Pull request verdicts

A `pr-groups` row's verdict lives in `interactions.triage[blockId][number]` as
`{verdict, note?, head, at}`. It stands for the row when `head` matches the
row's `head` or one of its `carried` heads; any other head means the pull
request moved since the human decided, and the board shows
`Approved at <old> on <time>; new head <new> needs your tap.` until the human
taps again or the agent adds the old head to `carried`. The submit tally counts
the block decided once every row's verdict stands.

`cc-present verdict import --file <json|->` carries verdicts the human gave
on an earlier board onto a live `pr-groups` block, as the agent-side
`import-verdicts` op. The file is an array of
`{block, row, verdict, at, note?, head?}`: `block` is the `pr-groups` id, `row`
the PR number in decimal, `verdict` `approved` or `rejected`, `at` the RFC 3339
time it was given. `head` defaults to the row's current head; an older head is
recorded as given and reads as stale. An entry may add `carriedFrom`, the head
the human tapped, with `carryNote`, why the tap stands at `head`; the two come
together. The op appends one agent-origin `triage.decided` per block, refuses
the whole file on any invalid entry, and leaves a row that already carries a
verdict untouched, reporting it as kept, unless `--replace` (body `replace`)
overwrites it, reporting it as replaced.

`cc-present verdict carry --block <id> --row <n> --head <sha> --note <why>`
runs the agent-side `carry-verdict` op over `{block, row, head, note}`. It reads
the row's verdict from the live interactions, then from closed rounds newest
first, and appends one agent-origin `triage.decided` recording it at `head`
with the same verdict, note and `at`, plus `carriedFrom`, the head the human
tapped (kept across repeated carries), and `carryNote`. The row then stands at
`head`: it leaves the Slack card and the board reads
`Your tap at <carriedFrom> on <at> carries to <head>: <carryNote>`. The row need not
be on the live block: a push that took it off keeps its verdict, and the carry
stands once a later push brings the row back at `head`. A verdict
that already stands at `head` writes nothing and reports `already`. A row with
no verdict, an empty note, or a bad head is refused. A human tap on the row
records a fresh verdict without the carry fields.

`cc-present verdict move` and `verdict copy` run the agent-side
`move-verdicts` op over `[{from: {block, row}, to: {block, row}, keep?}]`. Each
source is read from the live interactions, then from closed rounds newest
first, so a block a later push removed still yields its verdict. Each target
must be a `triage` item or `pr-groups` row in the live document's current round
with no verdict yet. A target `pr-groups` row takes the source's `head` and
`at`, or the row's head and the daemon's time when the source has none; a
target `triage` item drops both and refuses a note when its block forbids
notes. The op appends one agent-origin `triage.decided` per target, then one
`cleared` per source unless `keep` is set, and writes nothing when any pair is
invalid.

`cc-present block show <id>` runs the read-only `block-show` op over `{id}` and
prints the reply as plain text. The reply is `{top, onBoard, events}`: `top` is
the block's enclosing top-level block, its card for a card child, taken from the
current document when `onBoard` is true and otherwise from the newest
`doc.replaced` or `block.upserted` that carried the id; an `update-block` of a
lone leaf is set into the newest document or card that held it. `top` is null
when no write carried the id. `events` lists every `decision.created`,
`choice.selected`, `feedback.created`, `input.submitted`, `pack.interaction`,
`annotation.created` and `triage.decided` on the block, or on any child when the
id names a card, newest first, each as `{type, origin, at, round, payload}`,
where `round` is the round the interaction landed in. An id with neither a write
nor an interaction is refused as `block "<id>" was never on this board`.

`cc-present outcomes --block <id>` reads the same op and filters the reduced
state through its `top`, so a block removed by `remove-block` or dropped by a
push reads like a live one. It adds `onBoard` and `answers`, the op's `events`.
A card id keeps the entries of the card and every child. `outcomes --no-doc`
adds `removed`, a map from each block id that carries an interaction and is no
longer on the board to `{top, title, round}`: the top-level block that held it,
that block's card title, and the round it left the board in.

## Slack ask cards

A card whose `slack.url` is set is synced with a cc-slack ask card: one
question asked on both surfaces, answered on either. The card's `id` is the
Slack card's `waits` id, and its one `choice`, `approval`, `input`, or `triage`
child is the question. Both
surfaces follow the same rules, which `cc-present ask` and the `slack-card`
op enforce:

- The id is 1 to 64 letters, digits, dots, colons, underscores, or hyphens.
- The title is the question, or the child's `prompt` or `label` when the card
  has none. Slack shows at most 140 characters of it, so a longer title reaches
  Slack cut to 139 characters and an ellipsis; the board keeps it whole.
- A choice is single-select, with 1 to 4 answers. Slack shows at most 61
  characters of an answer on its button, so a longer one is cut to 60 and an
  ellipsis, and the card's body carries it whole.
- At most one answer is `recommended`. No answer is named Other or Explain
  more, and no label carries "(Recommended)", because each surface draws those
  itself.
- An approval asks with Approve and Reject buttons. Words written in instead
  reject, with those words as the note. An input has no preset answers: its one
  button, Answer, opens a box for the text.
- A triage asks each item as its own row with Approve and Reject buttons, on a
  cc-slack group card named by the card's `id` instead of a waiting card. Its
  `id` and every item `id` are letters, digits, dots, underscores, or hyphens,
  `<triage>:<item>` at most 64 characters, the card's `id` at most 62. cc-slack
  draws at most 20 rows on a card, so items 21 to 40 go on a second card named
  `<id>:2` and 41 to 50 on `<id>:3`, each titled `(N of M)`. A row tap lands at
  once as the same human `triage.decided` a board tap makes, so the others stay
  open on both surfaces; the Slack card marks the tapped row answered, and a
  board tap redraws it with each decided item as a line naming its verdict.
  Images stay on the board: cc-slack carries them on a waiting card alone.

A card breaking these rules stays on the board only, and the write that put it
there warns its author to set `"mirror": false`. `mirror` defaults to true. A
complex or multi-part card sets it false, and no write or `send` posts it.

A card's `markdown` children join its summary in the Slack card's body, along
with the question's `prompt` and each answer's `hint`, cut to 2,800 characters
in all, their
links as Slack links, and a card's `pr` children become the Slack card's
`refs`, each also linked in its body as `<url|repo PR N>`. A Slack card's PR refs become `pr` children on the
board.

A card's `image` children, and the `image` an answer carries as its `visual`,
go on the Slack card above its buttons, each named by its caption, its alt text,
or the answer it belongs to. Slack shows PNG, JPEG, and GIF; any other image
stays on the board with a warning.

Every `push`, `update-block`, and `start --doc` posts the simple question cards
it wrote when cc-slack is installed, each as its own message at the DM root. It prints
`sent:` or `failed:` for each and sets each card's `slack.url`. It edits a card
already posted only when what Slack shows changed, and a rewrite that states no
`slack` keeps the card's link. The block lands on the board whatever Slack does;
the command exits non-zero when a post failed.

`cc-present send` sends the board's open question cards to Slack in one call,
for cards written before they could be posted or to name another thread.
It takes every top-level card of the current round with one question that
neither surface has answered, or only the cards `--blocks` names, posts each as its own message at the
Slack DM root through `cc-slack dm-status --mirrored`, or in the DM thread
`--slack` names by ts or permalink, and sets each card's `slack.url` to its
post's permalink. Nothing but `--slack` puts a card in a thread: a card goes
there only when the call names that thread for its own question. It prints `sent: <id> ts=<ts> <permalink>` or
`failed: <id>: <error>` for each card, and exits non-zero when any failed. A
card already posted in that thread is edited in place, never posted twice. An unnamed card that breaks the rules above is skipped with a
warning; a named one is an error. A closed board sends nothing. `cc-present ask <file|->` puts one card on
the window's board, starting one titled "Questions for you" when the window
has none open, and sends it the same way. cc-slack runs the hidden
`cc-present slack-sync posted` when it posts an ask card the board does not
hold yet, `cc-present slack-sync answered` when the card is answered in
Slack, and `cc-present slack-sync undone` when an answer is undone in Slack.

The first answer wins. cc-slack judges the race, and each human action reaches
the session once — a Slack tap through `cc-slack`'s `slack.action`, a board
answer through `cc-present`'s human interaction event:

- **Answered on the board.** For an open synced card, the daemon calls
  `cc-slack card-answer` with the label, `--other` for a written-in answer,
  `--via` the board URL, and `--board-session` with the board subject's session
  id before appending. Passing `--board-session` lets `cc-slack` skip delivering
  `slack.action` to the board's own session while still notifying any other
  watching sessions (withdrawals through `cc-slack card-answer --withdrawn`
  omit `--board-session`). If the board answer won, the selection lands as a
  human event (pushed once to the session) and the card resolves (`agent`
  origin). If Slack had already been answered, the losing board pick is not
  appended: when the card is still open on the same Slack post, Slack's winning
  answer lands as a human-origin Slack-mirrored event (`"source": "slack"`),
  the card resolves (`agent` origin), and an `agent`-origin reply says the pick
  did not count. If cc-slack fails, the board selection lands as a human event,
  the card stays open, and an `agent`-origin reply carries the error. If the
  card changed while `cc-slack card-answer` was in flight (unsynced, rebound to
  another Slack URL, or resolved by something other than a lost Slack race), a
  non-losing board pick still lands as a human event without overwriting the
  card's new state or appending a stale Slack error reply.
- **Answered in Slack.** The `slack-answer` op records Slack's answer as the
  question's selection (`human` origin with `"source": "slack"`), resolves the
  card (`agent` origin), and appends an `agent`-origin reply with a link to the
  Slack card and the time. A card already resolved keeps its answer.
- **Undone in Slack.** The `slack-undone` op clears the question's selection
  (`human` origin with `"source": "slack"`), upserts the card `open` (`agent`
  origin) with its Slack binding restored (or omitted when that URL was already
  deleted from Slack), and appends an `agent`-origin undo reply.

`cc-present reply` on a synced card, or on any block inside it, also posts the
reply in the Slack card's own thread through `cc-slack dm-status --about`. Use
it to answer Explain more.

A board answer names the Slack card by its permalink as well as its `waits`
id, so another session's card with the same id is never answered.

The daemon writes Slack-mirrored answers and undos (`choice.selected`,
`decision.created`, `input.submitted`) with `human` origin and
`"source": "slack"`. Because the origin stays `human`, the reducer, `outcomes`,
`block show`, and the write guard treat a Slack answer the same as a board
answer — a button as its `optionIds` or `verdict`, and words written in as
`other`, `note`, or `text` — while the SSE plane withholds those frames from
named consumers (`channel`, `watch`, `mcp`, `steer`) so `cc-slack`'s own
`slack.action` is the only event the session receives. A Slack row tap on a
`triage` or `pr-groups` card (`slack-sync decided`) writes a normal
`human`-origin `triage.decided` without `"source": "slack"`, because `cc-slack`
does not deliver a separate `slack.action` for row taps.

## Session listing

`GET /api/sessions` returns the open artifacts, most-recently-updated first, so a
paired client can pick one to open:

```ts
SessionSummary = { subject, slug, title, status, updatedAt, revision }
```

`title` is the reduced document's title; `status` is always `open`, since closed
artifacts are not listed. `updatedAt` is an RFC 3339 string. `revision` counts
the artifact's `doc.replaced` events — 0 for a document never replaced.

## Discovery

A daemon bound non-loopback advertises the HTTP plane over mDNS; a loopback bind
advertises nothing. The TXT records carry the protocol version and the host
name, never the token.

| Field | Value |
|---|---|
| Service type | `_cc-present._tcp` |
| Domain | `local.` |
| Instance name | the host name |
| Port | the HTTP plane's bound port |
| TXT records | `v=1`, `name=<hostname>` |

`cc-present pair` carries the secret the advertisement omits. With no tailnet it
writes `"bind": "0.0.0.0"` to the host config; when the synckit mesh and
tailscale are up it writes `"bind": "127.0.0.1"`, since the daemon then serves
its own tailnet addresses and advertises nothing. It ensures the token, restarts
the daemon when its effective bind differs or the token changed (open browser
tabs reconnect on their own), and prints a terminal QR code plus the same payload
as copyable text:

```ts
PairPayload = { v: 1, url: "http://<host>:<port>", token: string }
```

`host` is the machine's bare MagicDNS label when the synckit mesh and tailscale
are up, and `pair` restarts a daemon with no tailnet listener on the HTTP plane's
port, or refuses if it still has none, so a saved URL stays good; otherwise,
`host` is the first LAN IPv4 address.

`v` is the pairing-payload schema version. `--reset-token` regenerates the token
before pairing; `--off` rebinds the daemon to loopback, taking the plane off the
LAN.

## Asset garbage collection

The content-addressed asset store is swept on every `close`. After the
`present.closed` append and the status flip succeed, the daemon reduces each
**open** subject's log, collects every `asset:<sha256>` image and every
`ref:<sha256>` snippet its live document references — walking top-level blocks
and card children — and deletes every
stored file that is both unreferenced and older than a **15-minute mtime grace
window**.

- Assets referenced only by closed subjects are collectable, so an open browser
  tab of a closed artifact loses its images on reload by design. The log and its
  reduction are untouched; only the bytes behind `GET /assets/{sha}` go away.
- The grace window guards the race where a fresh upload lands between the sweep's
  subject enumeration and its deletion pass: a file written within the last 15
  minutes survives even while still unreferenced.
- A sweep failure surfaces in the `close` reply as an error, but the close has
  already taken effect — the append and status flip happen first.

## DedupKey

The dedup key exists for retry idempotency only:

```
DedupKey = <type>:<blockId>:<browser-nonce>
```

A retried request reuses its nonce, so the append is idempotent. A mind-change is a
new nonce and a new event, and the reducer resolves the winner by last-write-wins on
`seq`, not by dedup. Keying on `<type>:<blockId>:<verdict>` would collapse an
approve, reject, then approve-again sequence into a single event, so the nonce, not
the verdict, is the dedup key.

## Origin filtering

Browser tabs stream `GET /events` unfiltered, so a tab sees its own echoed events and
reconciles its optimistic state against them. The agent-side consumers (`channel`,
`watch`, `mcp`, `steer`) stream with `exclude_origin=agent`, so the agent is notified
of human events and the `system`-origin `present.closed` close — but never of its own
`agent` writes. `watch` terminates when the `present.closed` frame arrives.

For named consumers (`consumer` non-empty), the daemon's `WithholdFrame` hook also
withholds `human`-origin Slack-mirrored frames (`choice.selected`, `decision.created`,
and `input.submitted` carrying `"source": "slack"`) and advances the consumer cursor
past them. Anonymous browser streams omit `consumer`, so tabs still receive those
frames live while the session receives only `cc-slack`'s `slack.action`.
