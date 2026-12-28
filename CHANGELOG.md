# Changelog

All notable changes to this project are documented here.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- A card that leaves the board leaves Slack too. `remove-block`, and a push that drops a card, delete its Slack card with `cc-slack card-delete`, answered or open, a triage card included, and with it every page the card was split into, such as "2 of 3" and "3 of 3". Before, only an open question card was withdrawn, in place, so an answered or triage card stayed in the DM, and a split card's later pages stayed even after its first was deleted by hand. Each page of a triage card names the card as its `parent`, so a cc-slack carrying yasyf/cc-slack#542 deletes exactly the pages posted for it, and never another card whose id only looks like a page's, such as `devices:2` beside `devices`.

### Changed

- The `present` skill's `SKILL.md` is a short entry: hard rules, the five-step loop with its commands, and which reference to read for each case. The full text of each step moved unchanged into `reference/cursor.md`, `reference/compose.md`, `reference/start.md`, `reference/events.md` and `reference/rounds.md`, read only when its case applies, so a session that reloads the skill carries about 5 KB of it where it used to carry 30 KB.
- The `author-pack` skill's `SKILL.md` is a short entry in the same shape: hard rules, the six-step loop with its commands, and which reference to read for each case. Each step and the worked example moved unchanged into `reference/scaffold.md`, `reference/schemas.md`, `reference/components.md`, `reference/build.md`, `reference/register.md` and `reference/worked-example.md`, so a reload carries about 4.6 KB of it where it used to carry 12 KB.
- The `display` and `ui` packs are on cc-ui v0.4.0 (`github:yasyf/cc-ui#v0.4.0`). In `ui.page`, a Mermaid `diagram` is drawn by the board's own diagram renderer, the one its `diagram` block uses, where it used to be cc-ui's hand-written parser; DOT source shows as a code block. `visual` and `graph` are now `diagram`, and the `staging`, `stack`, `approve`, `waits`, `cost` and `metrics` blocks are gone, so a page that sends them fails validation. A PR card shows only the `options` its row carries, without a built-in Approve and Hold.
- The `display` and `ui` packs depend on the `cc-ui` v0.3.0 package (`github:yasyf/cc-ui#v0.3.0`) and import `cc-ui`, `cc-ui/arch-map` and `cc-ui/system-map` from it, in place of a vendored copy of cc-ui v0.2.0. A diff comment's flag in `ui.page` is `mine`, as in cc-ui v0.3.0, where it was `his`.
- On cc-interact v0.45.0. An upgrade of the cc-present daemon gets the budget cc-interact derives from the daemon's shutdown grace plus its boot allowance, where it used to get a flat 30 s, and holds its turn until the new daemon is Ready. A command whose deadline cannot cover that budget runs against the daemon already serving instead of starting the upgrade. A cc-present older than the newest one already placed no longer installs itself when it finds no daemon running.

### Added

- `ui` block pack (`ui.page`, v0.1.0) renders cc-ui page documents via cc-ui's `<cc-page>` element (decisions, `arch/v1` diagrams, stories, diffs, comparisons, and queues) and forwards `cc-answer`, `cc-answers`, `cc-ask`, and `cc-input` events as `pack.interaction`.
- `cc-present verdict record --block <id> [--row <item>] --verdict approved|rejected [--note <text>]` records a verdict the human gave off the board, in chat or a thread, on a triage row or an approval block. It lands as the human's interaction, like a tap on the board, so a card synced with Slack is edited in place to show the row resolved. Agents had no way to record such an answer, so the board and its Slack card kept asking a question the human had already answered.
- A triage row or `pr-groups` row approved with a note shows the note on its Slack card, as a rejected one did, so an amendment the human attached to an approval reaches Slack.
- cc-present's channel runs on its own toolless server, `channel`, which Claude Code starts as `cc-present channel --no-tools` from `PATH` with `CLAUDE_PLUGIN_ROOT` emptied, so its config is the same in every version and `/reload-plugins` leaves it running. The channel server moves itself onto the newest installed cc-present once that one reports a newer release. A `Stop` hook, `cc-present channel-check`, notices a channel that stopped in a session inside Orca and types `/mcp reconnect plugin:cc-present:channel` at its next idle prompt with an empty draft, at most once every 5 minutes. Board clicks now arrive as `<channel source="plugin:cc-present:channel">` tags. The `cc-present` binary must be on `PATH`, which the Homebrew cask puts there.
- A `pr` block takes `eli5`, a one- or two-line plain explainer of the change, and its Slack card draws it where Risk was, beside what changes, the plan and what blocks landing. A `pr` block's `risk` and a `pr-groups` row's `risk` no longer reach Slack. Needs a cc-slack whose PR card draws `eli5`.
- `outcomes --all` JSON carries `owners`, each card on the board that a lane owns mapped to that lane. A whole-board `push` built from the read can leave other lanes' cards as they are instead of finding them one refusal at a time. Only `block show` named a card's owner, one card per call.
- An answered card takes new words in place. `update-block` of a card the human answered, on the board or removed, records a change to its title, summary, markdown, a `pr` child's title, change, plan, risk or blocker, or an image's alt text without `--reopen`. The card keeps its verdict and its round, a removed card stays off the board, and a card answered in Slack has that message edited to the new words, its answer kept and no buttons back. Any other change is refused as before. Needs a cc-slack that redraws an answered card's words in place.
- `remove-block --replaced-by <permalink>` names the Slack message that replaces a card. Its Slack card says `Replaced: <reason>` and links that message, where it used to say `Withdrawn: <reason>` with no link. Needs a cc-slack whose withdrawal says `Replaced:` when `--via` names another message.

### Removed

- The plugin no longer starts a `cc-present` MCP server in each session. It ran `cc-present tools`, which has served no tools since the agent plane was reverted, and 39 of them held about 790 MB. The `channel` server is the plugin's only MCP server, and the hidden `tools` command is gone.

### Fixed

- A Slack tap reaches the board after the session starts a Cursor or Grok `agent`. That agent loads cc-present's plugin, and its SessionStart hook resolved the Claude session that launched it as its window, so `session-record` rebound that session's board to the agent's session id. Every later `slack-sync` for the Claude session found no board, and the tap failed with `no cc-present artifact for session`. cc-interact 0.46.2 treats a process under an `agent`, `cursor-agent` or `grok` CLI as outside any Claude window.
- A `--bg` session on a versioned Claude Code binary is its own window. Claude Code 2.1.335 runs such a session as `~/.local/share/claude/versions/2.1.335` under a `ClaudeCode.app/.../claude --bg-pty-host` process, and cc-interact's `procs.IsClaude` matched only a `claude` base name, so a board opened in that session resolved the pty host as its window. cc-interact 0.46.1 matches the versioned binary and never a pty host.
- Board events reach the session as `<channel source="plugin:cc-present:channel">` tags. The channel pushed each event under `notifications/cc-present/channel`, and Claude Code turns only `notifications/claude/channel` into a tag, so it dropped every note, pick, decision, submit and delivery probe while the channel's cursor moved past them. `start` never saw a channel prove itself, so sessions fell back to a `cc-present watch` Monitor, and a note written after that Monitor timed out waited until a Slack tap woke the session. A running channel server picks up the fix when it re-executes on the new install, with no restart.
- A board event no longer waits in a Monitor for the next one. Sessions piped `cc-present watch` through `grep -v 'dropped pack'` to hide pack warnings, and in Claude Code's shell that `grep` holds each line until another arrives, so an owner's note reached its session five minutes late. The plugin's capt-hook pack now refuses a Monitor or Bash command that pipes `watch` into anything, and the `present` skill says to run it bare.
- A pack that fails to load no longer logs `dropped pack` to stderr on every `push --dry-run`, `update-block --dry-run` and daemon scan. A refusal for an uninstalled pack block type lists the dropped packs and why each dropped, and `cc-present pack ls` still lists them all.
- The `channel` MCP server starts the plugin's own `cc-present`. It ran `cc-present channel --no-tools` from `PATH`, which resolves to a copy outside the plugin, such as the Homebrew cask, so a plugin update that reached a session before that copy did could name a flag the copy rejected, and the server never started, as the codex plugin's channel did in nine sessions at its 1.16.0 update. The entry now runs `python3` with a launcher that reads Claude Code's `installed_plugins.json` and execs the newest `cc-present@cc-present` install's own `bin/cc-present`, so the binary always ships with the manifest that names its flags, and the entry still names no plugin version, so `/reload-plugins` keeps the server. The channel no longer needs `cc-present` on `PATH`.
- A `claude --bg` session is its own window: cc-interact 0.42.1 matches a process titled `claude bg-spare`, so a board started in one `--bg` session no longer resolves to the `claude daemon run` process every `--bg` session shares. `start` reports its channel state through cc-interact's `Server.ChannelState`, as cc-review and cc-slack do, in place of cc-present's own copy, which read the channel proof from `Activity` that cc-interact 0.41.1 moved to disk. An attached channel not yet proven gets the delivery probe the skill already answers with `channel-ack`.
- A card's written words lose their HTML comments at `push`, `update-block`, `start` and `ask`, so no surface shows one.
- A Slack card draws each pick's effect: its hint, md, facts, or its detail when it has neither hint nor md. An option's md was written and dropped.
- A pick's label reaches Slack whole up to 200 characters, in place of a cut at 61.

### Changed

- A choice option takes `approves`, `{repo, number, head}`: the pull request a pick of it approves, at the head the card showed. The pick's `choice.selected` event and the outcomes carry `approves`, keyed `owner/name#number` to that head, as `heads` is. A cc-present older than this refuses a card that carries it with `unknown field "approves"`.
- A card takes `replaces`, the Slack permalink of an earlier post in your DM. Its Slack card takes that message's place, buttons included, and posts nothing new.
- A card's Slack copy keeps its whole body and title, and sends each option's words as a hint beside its button. A `pr-groups` row and a `pr` block carrying its lines reach cc-slack as a PR it draws in one shape, at eight rows a card. A `pr-groups` row may leave out `change`, `plan`, `risk` or `blocker`.

### Fixed

- A board refresh writes to Slack only the pr-groups cards it changed. A group the push left as it was writes nothing, a group whose rows are all settled is written once and not again, and a pull request that moved to another group leaves the card of the group it left. Each refresh used to re-send every group, so one pull request showed up under several group titles.
- A board reply that repeats the block's previous reply stays off Slack.
- A Slack card shows its summary once. A card whose markdown opens with the paragraph its summary already carries used to print that paragraph twice in one message; every card kind now drops the repeated lead.
- A resumed session's channel reaches its window again: cc-interact 0.40.2 moves the channel onto the session's subject and leaves a live window's pid alone.

### Added

- A card removed from the board closes its Slack card, whoever removes it. The Slack card keeps its title, its buttons go, it shows `Withdrawn: <reason>` from `remove-block --reason`, and it gets a reaction. A failed edit logs, never blocks the removal, and retries on the board's next event. A restart edits no card twice. A card already answered, or one with no Slack card, is left as it is. Needs a cc-slack with `card-answer --withdrawn`.
- A card whose one question is a `triage` reaches Slack row by row: each item is its own row with Approve and Reject buttons on a cc-slack group card, past 20 rows on a second and third card. Each row tap lands at once as the same `triage.decided` a board tap makes, so a partly answered card reads as partly answered on both surfaces, and a board tap redraws the Slack card. A per-row pick used to stay on the board, so the only way to ask it in Slack was to fold the rows into four bundled answers.
- Any lane can move a `pr` block on another lane's card to a new `head` with `update-block`, when nothing else in the block changes. The write still checks `--rev`, names the writing lane, and leaves the card's owner as it was.
- A document takes `proof: true`, marking a board made to prove a change. Its taps are an agent's, and a drive's board watcher records none of them as the owner's word.
- Boards take writes from many lanes safely. `push`, `update-block`, `remove-block`, `ask`, `send` and `start --doc` take `--lane <lane>` (default `$CC_PRESENT_LANE`) and `--rev <n>`, the rev the read the write was built from printed. `outcomes` JSON carries a top-level `rev`, `block show` ends with `rev:` and the block's last writer and owner, and each write prints the `rev:` it landed at. A write that would overwrite a block written after that rev is refused, naming the lane and rev of that write. The daemon checks and appends under the board's lock, so when two writes race from one read, one lands and the other is refused. The first lane to write a card owns it: another lane's write to it, or an unnamed one, is refused naming the owner, until a successor lane takes it over with `--take-over --lane <successor>`, which the card records. `send` records a card's Slack post without taking the card. A write that names no lane and passes no `--rev` behaves as before on a card no lane owns. Two lanes writing one board used to overwrite each other silently, and the lane that lost had to notice and warn about it.
- A card takes `supersedes`, the Slack permalinks of earlier posts in your DM that asked the same question, such as a plain-text pick. Its Slack card carries them, and cc-slack edits each old post to point to the card, then to its outcome once it is answered on either surface.
- A pick on a card records `heads`, the head each of the card's `pr` blocks asked about, on the board and on Slack. A pick made after the PR moved names the version it was made on and never reads as one on the new head.
- A `pr` block shows the PR's live head commit, and takes `head`, the commit a question about the PR was asked at. When the live head is no longer that commit, the block says so, so a card asking about a PR never shows a head that has moved without saying it.
- A board card now reaches Slack by default. `push`, `update-block`, and `start --doc` post each simple question they write: one single-select choice of up to 4 answers, an approval, or an input. Its screenshots go on the card above its buttons, and an answer on either surface answers both. A card that says `"mirror": false` stays on the board only, and a multi-part card that does not say so gets a warning on the write and in `--dry-run`.
- A card takes `design`, saying what it proposes for an artifact, and a card that nests a `plan.mock` is rejected without it. `design.changes` names the existing artifact the card changes and needs `live` and `inPlace`, two images on the card showing the artifact as it is and the change rendered inside it, and `record`, a cite of the artifact's design record. `design.new` says why no artifact like it exists yet. `push`, `update-block` and `ask` name each missing field. A mockup of a dashboard change used to reach the board without the dashboard it would replace.
- `display/src/arch-map.js` renders an architecture doc (arch/v1): one JSON file whose nested nodes say what each box expands into, with edges, steps and notes that may name nodes at any depth. A reader zooms from the top level into any system, and the trail zooms back out; deeper edges roll up to the visible box, and outside callers show as outside boxes. `validate`, `project` and `toMarkdown` work without a page. The schema is `arch-map.schema.json` and the guide is `reference/arch.md`.
- The system map takes `skin: "clean"`: crisp lines with rounded corners, sans type, flat stickies and soft fills, with no hand-drawn library needed. Its `fill` option keeps the full map at the container's height instead of the names-only glimpse.
- A `display.system` note can stick to a link with `link: {from, to}` instead of a box.
- A `pr-groups` row can stand for a whole stack. Its `stack` lists the other pull requests in the stack as `{number, head}`. One Approve or Hold on the row, on the board or on Slack, records the same verdict for each member at that member's own head, so a reader keyed by PR number sees each one decided. The row names the members under its facts. A member number cannot also be a row or a member of another stack.
- After a submit, `cc-present outcomes` prints only the human interactions since the submit before the newest one, oldest first, each with its event seq, type, block id, time and payload. A write-in saved four times reads as its final text, once. `--since` takes an event seq, an RFC 3339 time or `last-submit`; `--new` reads what landed since the previous `outcomes` call on the board; `--all` prints the whole reduced state, as every read did before. Before the first submit nothing changes. A drain on a long board used to print every choice, decision and note since the board opened, over 100 KB, which a caller had to filter with a script to find the one new write-in.
- `cc-present block show <id>` prints one block as plain text: its card's title and summary, its prompt and options, then the human's answers on it newest first with the time of each. A block that is no longer on the board, retired or swapped out by a push, prints as the board last showed it, read from the newest write that carried it. Reading an answer used to take `outcomes --block` piped through a script, and `outcomes --block` refused a block that had left the board.

### Changed

- Any process running as your user can now connect to the cc-present daemon's socket. The daemon no longer checks a caller's code signature or team ID, and drain and broker handoff run on the ordinary connection instead of a separate signed one. The network token for LAN and tailnet clients is unchanged, and so are mesh trust and iOS pairing.
- A `pr-groups` tap for a head the row no longer shows is recorded instead of refused. It records the head the card or board showed, reaches `outcomes` and `watch` like any other verdict, and leaves the row asking at its new head, so whoever lands the PR decides whether the tap still holds. Approve all records each row at its own head, so one row that moved no longer refuses the rest. A late tap on a stack row decides only that row.

### Fixed

- A DNS-rebinding page can no longer read boards through a trusted browser, from cc-interact 0.40.1's `Host` check. A tokenless caller must name this machine.
- A document with `proof: true` is accepted. The field shipped in 0.54.8 without reaching the strict document decoder, so every such board was refused as an unknown key.
- `cc-present pair` on a tailnet no longer opens the daemon to the LAN. The daemon stays on loopback and its own tailnet addresses, and `pair` refuses to print a code that nothing listens on. With no tailnet, `pair` still exposes the LAN.
- `cc-present pair --off` no longer says the daemon binds 127.0.0.1 only while its tailnet listeners stay up.
- `send`, `ask` and every write that posts a card no longer refuse a card that carries its own Explain more option. The option stays on the board, Slack shows only its own Explain more button so it never appears twice, it does not count toward the four answers, and a board pick of it leaves the card open on both surfaces instead of answering it.
- A board built to show pictures shows them before the human acts. Each choice option's `visual` sits beneath the option on the card face, on a phone too, where it used to appear only on hover or after a pick; a compare grid shows the first option's visual until a column is hovered or picked. Focus mode keeps a card's images on the card face instead of folding them into the closed Background. A markdown link in the doc's `intro` renders as a link instead of raw text.
- An answer given on a Slack card now reaches `cc-present watch` and `outcomes` as the human's own, the same as an answer on the board. It was written with agent origin, so a watcher saw only board answers.
- `cc-present outcomes --block <id>` reads a block that has left the board, by remove-block or by a push that dropped it, the way `block show` does: the doc carries the block as it last showed, `onBoard` says it is gone, and `answers` lists every verdict, pick, write-in and note with its time and round. A card id now keeps its children's answers, where a card's answers live. An id the board never carried says `was never on this board`. `outcomes --no-doc` lists each answered block no longer on the board under `removed`, with the card that held it and the round it left. A board answer whose card was later removed used to read as `no block in the current document` under `outcomes --block`, and two lanes reported the owner's write-in as unanswered.
- The daemon picks up a pack directory added to `packDirs` in `~/.cc-present/config.json` on its next scan, as the author-pack guide says. It used to read the config only at start, so `cc-present pack list` showed a new dev pack while every push of a doc that used it failed with `pack block type ... is not installed` until the daemon restarted.
- An actor block's role wraps clear of its figure instead of running under it.
- Two cc-present builds on one Mac no longer replace each other's daemon. During an upgrade, an older client that checked for a daemon in the gap before the new one came up saw none, so it started its own older build over the newer one, and the next newer client reversed it again. Each client now waits for any upgrade already in progress before it checks, and an older client then leaves the newer daemon running. This comes from cc-interact v0.39.1.
- `cc-present verdict carry` works when the `pr-groups` block is off the board, as it is whenever no row waits on the owner. It used to refuse with `unknown block`. It now finds the block through the row's recorded verdict and records the carry there, so the verdict stands at the new head when the block comes back. A block with no recorded verdict for the row is still refused.

- A `pr-groups` group with more than 20 pull requests waiting on a tap now mirrors to Slack as one card per 20 rows, titled "<group> (1 of 2)", "(2 of 2)" and so on, and each card is edited in place. cc-slack refuses a group card with more than 20 rows, so the group's one card used to stop updating at the 21st row while the board stayed current. When the rows shrink back, a card they no longer reach is edited to a settled card with no buttons.

- Every command that talks to the daemon starts about 55 to 85 ms sooner. It no longer SHA-256-hashes its 22 MB executable or the placed copy to name its build; it uses the version string instead. It no longer runs `launchctl print` when the daemon already serves this build. It also opens one connection for the health check and the call instead of two. The first command after upgrading stops the old daemon with SIGTERM, because the old daemon speaks an older wire protocol. A dirty `task build` stamps its version with the build time, so each local build still replaces the running daemon.

- A `push`, `start` or `update-block` that binds a `pr-groups` block to a Slack thread checks the thread against the other open boards' current documents in the daemon's cache. It used to scan every `doc.replaced` and `block.upserted` payload those boards ever wrote, 184 MB across 2,138 events here, which took 0.36 s (1.1 s cold) per bound block and now takes under 1 ms. A thread a board has unbound with an empty `slack` is free for another board to bind; the scan kept finding it in the old payloads.
- Every command that talks to the daemon starts about 12 ms sooner. The CLI read and SHA-256-hashed its own 22 MB executable once to check the daemon was current and again to connect to it. It now does that once per process.
- `outcomes --no-doc`, `push`, `update-block` and `send` no longer pull a board's whole reduced state over the socket. The daemon now cuts the state to what the command reads: `--no-doc` gets the stripped interactions and rounds (317 KB instead of 2.3 MB on a 31 MB board), with output byte-identical to before, and the push, update-block and send reads get the current document, interactions and round without the closed rounds (124 KB). On that board the `--no-doc` drain's socket read and JSON reshaping fall from about 170 ms to about 25 ms, and push and update-block each shed a 2.3 MB read of about 95 ms.
- `update-block` and a Slack card no longer fail with `pack block type "display.page" is not installed` because of a pack block elsewhere on the board. The check of the resulting document still covers ids, nesting, built-in rules and size, but only the submitted block's pack data is checked against its pack, so an unrelated update lands while that pack is briefly unavailable. `start`, `push`, `update-block` and the Slack card ops also wait for a pack whose bundle is still building, where they used to reject its blocks until the build finished; `push --dry-run` already waited, so it passed the same file the daemon refused.
- Agent commands answer in milliseconds on a long board, and a board opens without delay right after the daemon starts. `push`, `update-block`, `remove-block`, `reply`, `outcomes`, the round, revising, verdict and Slack ops, and the Slack card redraw read the reduced state the daemon keeps per board, where each used to reduce the board's whole log: on a 1,610-event, 31 MB board `outcomes` took 1.7 to 2.0 s and `reply` 0.8 s, and now take about 13 ms and 2 ms. At boot the daemon catches every open board up in the background, so the first `/api/state` after a restart no longer pays 0.85 s. `/api/sessions` reads each board's title, revision and event count with one query instead of loading its log, 0.7 s to 0.29 s on a cold page cache and 98 ms to 9 ms warm. A close drops the cached state of every board that is no longer open.
- The board's main script is 80 KB smaller (606 KB to 526 KB, 194 KB to 168 KB gzipped), because the focus deck's drag and animation features load after first paint. A code, diff or draft block loads the syntax highlighter with only the grammars it shows, so a markdown draft fetches 65 KB gzipped instead of the 182 KB chunk that held all sixteen grammars. Code fenced inside a markdown draft is still highlighted.
- A board downloads about a quarter of the bytes it did, and a reload downloads almost none. `/api/state` and `/api/rounds` answer gzipped (208 KB to 50 KB and 2.2 MB to 505 KB on a 31 MB board) and revalidate to a 304 while the board is unchanged. The daemon gzips the app's scripts and styles once and keeps the result (the main script 606 KB to 194 KB, the stylesheet 101 KB to 20 KB), and every content-hashed `/assets/*` file is cached as immutable, so a reload no longer downloads the app again.
- A board opens without waiting on its history. `/api/state`, `/api/rounds` and `/api/pr` read the reduced state the daemon keeps per board, caught up with only the events since the previous read, and reuse the encoded body until a new event lands. On a 1,571-event, 31 MB board `/api/state` answered in 1.3 to 3.0 s on every load; it now answers in about 2 ms after the first load since the daemon started.
- A tap answers in milliseconds on a long board. The daemon keeps each board's reduced state and applies only the events since the previous tap, where it used to decode the board's whole history on every tap: 1.1 to 1.6 s on a 1,445-event, 31 MB board, which a drive dashboard showed as "Sending…".
- A `start`, `push` or `update-block` is rejected when its `pr-groups` block binds a Slack thread another open board already binds, naming that board. A board seeded from another board's document used to redraw the first board's group cards from its own empty verdicts, marking approved rows as having left the board.
- A verdict tapped on a `pr-groups` row is recorded and answered before its Slack group card redraws, instead of after. The redraw re-read the whole board and waited on cc-slack, so on a long board a tap from the drive dashboard sat at "Approving…" for several seconds. A failed redraw is logged by the daemon instead of failing a tap that was already recorded.
- Toasts open below the board's header while it is on screen, so a reply toast on a phone no longer covers the Focus/Board toggle and the menu for its 12 seconds. Once the header scrolls away, toasts return to the top of the window.
- The "A block was updated" and "A block was removed" toasts are titled with the block they name, using the same label as the margin rail's thread rows. That is the block's prompt or title, or its card's title for an untitled child.
- A card's summary in board mode reads as the card's lede. It is body-size text in the body color across the card's full width, instead of small gray text held to about 530 px of a 900 px card.
- A record block's fact labels are smaller and dimmer than their values, and every value starts right under its label, so neighbouring columns line up instead of each value sinking to the bottom of its row.
- Opening a board no longer paints the documents its event log replays on the way to the current one. A board with a long history showed several earlier titles, questions, and progress counts for a few seconds before it settled; the skeleton and an empty header now hold until the replay catches up.
- An agent reply under a card shows the note it answers, so a board read without the margin rail open no longer lists answers to questions the reader cannot see. Past the newest two, older replies fold behind "Show N earlier", and a reply is never clamped behind "Show more".
- A focus step's lede shows the card summary in full. It used to stop at three lines behind "Show more", which cut the context and the recommendation off the question.
- A thread row or reply toast for a choice with no `prompt` is labelled with its card's title, on the web and iOS, instead of the bare word "Choice".
- On a phone, the focus footer keeps "‹ Back" and "Next ›" on one line and gives the step dots the width between them, and a card's side padding tightens so prose gets about 25 px more of a 390 px screen.
- A push is rejected when a `recommended` option's label also says "recommended", which rendered the word twice beside the badge. The skill now says so, and tells authors to give a card with nothing to decide a statement title instead of a question.
- A focus-mode card with several questions keeps the context between two decisions on the card face, above the question it introduces. It used to fold into the collapsed Background, so a second question's text was hidden until the human expanded it.
- A card with two or more choices or approvals is rejected at push unless each one has a `prompt`, naming the first that lacks one. A question written into a `record` fact or markdown block rendered as bare options with nothing above them.
- `cc-present verdict carry` carries the recorded verdict of a row a push took off the `pr-groups` block, so the tap stands when a later push brings the row back at the carried head. It used to refuse the row as unknown.
- The post-release CI check dispatched on `main` no longer shares a concurrency group with `main` pushes, so a merge landing during a release no longer cancels the check and fails the release run.

### Added

- `cc-present reply --re <feedback id>` threads an agent reply under the note it answers. The board shows each note with its replies indented beneath it, newest last, and folds all but the newest two behind "Show N more". A reply without `--re` still sits under the block. `outcomes` nests each such reply under its note as `replies`, and the present skill's writer template passes `--re`.
- `cc-present verdict carry --block <id> --row <n> --head <sha> --note <why>` moves the human's verdict on a `pr-groups` row to a new head the agent judged the same change, such as a patch-identical replay. The row keeps the head and time the human tapped, leaves the Slack card's tap list, and reads "Your tap at <old> on <time> carries to <new>: <note>" on the board. The original tap stays in the board's history.
- A `pr-groups` block lists only the rows still waiting on the human under its groups, and hides a group with none. A row whose verdict stands at its head moves to a collapsed "approved, landing" list at the bottom, where its note can still be edited, so an answered row never sits in the tap list.
- `cc-present verdict import --replace` overwrites a row's existing verdict instead of keeping it, and each entry may name `carriedFrom` and `carryNote` to record a carry in bulk.

### Fixed

- A tap on a `pr-groups` row on the board now edits that group's Slack card at once, instead of waiting for the next push. An answered row stays on its card as one line naming the verdict, the head and the time, with no buttons. A group a push drops gets a last edit with no buttons, showing each row's last verdict even when it was given at an earlier head. A row tap on Slack lands even after a newer round froze the block, because the verdict is pinned to its head.

### Changed

- Opening a board loads one snapshot of its current state instead of replaying its whole event log. `GET /api/state` returns the reduced board with each closed round cut to a stub (its number, title, block outline, labels and notes), and the page streams only the events after it. The owner's durable-agents board loads about 170 KB instead of replaying 1,434 events and 31 MB. Earlier rounds' frozen blocks load from `GET /api/rounds` when the human opens Earlier rounds. The iOS app loads from the same snapshot and fetches a closed round's blocks when the round is expanded.

- `cc-present reply` without `--re` answers the newest note on the block that has no reply yet, counting notes on a card's children for a card, so the board shows the reply under the note it answers. Only 3 of 66 replies on one board carried `--re`, so most replies sat under their card with nothing to say which note they answered. A block whose notes are all answered still gets a plain block reply.
- Focus mode puts every step that asks something first and gathers the steps that only inform at the end of the deck, on the web and iOS. A board that opened on a release plan and a "nothing needs your tap" card now opens on its first question.
- A card whose every decision has the human's answer shows its status pill as "answered" instead of "open", on the web and iOS, in board and focus mode.
- A table shows every row on the page. Tables over 12 rows used to scroll inside a box 60% of the window tall, with the last visible row cut in half.
- A card has one note control, on the card. An approval, choice or interactive pack block inside a card no longer adds its own "Note on this decision" or "Add feedback" control; its notes fold into the card's thread. A decision standing alone at the top level keeps its own.
- A `display.timeline` shows its Restart, Play and Next controls only when every event's `when` reads as a date or a clock time. A timeline of labels, such as "Release 6", renders as a plain ordered list.
- The focus frame keeps one width for the whole deck, widening for every step when any step holds a comparison grid, so the header and footer no longer jump sideways between steps.
- The daemon's `GET /api/pr` spends less of the user's GitHub quota. A read younger than a minute is served without calling GitHub, concurrent requests for one PR share one fetch, and the changed-file list is fetched again only when the head commit or the base moves. A board of 100 PR rows opened in three tabs costs 100 GraphQL calls, not 300 GraphQL calls plus the paginated file lists.
- A `pr-groups` block's `slack` binding sticks. A later `push` or `update-block` of the same block id that omits `slack` keeps the thread and keeps the Slack cards in sync. Only `"slack": ""` unbinds it, so a pusher that never knew about the binding no longer drops it.

### Added

- A `pr-groups` block with `slack` set to a DM status thread's ts asks its rows on Slack too. Every `push` or `update-block` carrying it posts one cc-slack card per group, or edits the earlier one, listing the rows still waiting with their five facts and Approve and Hold buttons. A tap on Slack is recorded on the board as the same verdict a board tap gives, pinned to the head the card showed. An answered row leaves the card on the next push, and a row whose head moved asks again.
- A built-in `pr-groups` block puts pull requests on a board grouped by what they change. Each row shows five facts: what it changes for a user, how it differs from the plan, its risk, its review and CI state, and what blocks it from landing. Approve and Hold buttons sit under the facts, and a tap expands the row's full text and the live PR in place. It renders in one column with 44 px tap targets, so it reads on a phone. Each verdict records the PR number, head, and time it was given at. A new head shows the old verdict and asks for a new tap, unless the agent lists the old head in the row's `carried`. Each group has an Approve all control.
- `cc-present verdict import --file <json>` carries verdicts from an earlier board onto a `pr-groups` block without asking the human again, and never overwrites a verdict already given.
- `cc-present verdict move` and `verdict copy` re-key a recorded verdict onto another `triage` item or `pr-groups` row, so regrouping a board keeps the human's taps.

### Changed

- The capt-hook pointer from the built-in Artifact tool to the `cc-present:present` skill fires at most once per agent instead of on every Artifact call.

### Fixed

- A block whose approval, choice, or input carries the human's answer is answered, and answered blocks never come back. `update-block`, `push`, `start --doc`, `ask`, and `send` refuse to put one back on the board or change it, naming the block and when it was answered, unless `--reopen <id>` names it. A push that leaves an answered block unchanged still keeps it.
- `remove-block` on an answered block retires it: a later `push` or `update-block` that includes it drops it with one `warning:` line, and `outcomes` lists it under `retired`.
- `cc-present show` refuses to replace a document that is not itself a display page, such as a board with decisions on it, and names the artifact and title it would have replaced; `--replace` still closes it and shows the file fresh.
- `cc-present start` and `show` with a `--session` other than the caller's own never take over this window's artifact from the session that holds it. They fail naming that session, and `--new` starts a fresh artifact for the named session, so a subagent sharing the window's process can no longer rebind or overwrite its parent's board.
- A daemon that launchd still runs but that no longer answers on its socket, such as one parked over a shutdown stage that timed out during an upgrade, is restarted through `launchctl kickstart -k` and brought up as the installed build by the next `cc-present` command or session start, instead of `cc-present status` reporting it not running and every other command timing out against it.
- `cc-present ask` and `send` check each card against the board's rules before posting its Slack card, so a card the board would refuse, such as one with a multi-line summary, fails with nothing posted to Slack.
- `cc-present send` cuts a card title over 140 characters to 139 and an ellipsis on its Slack card, so a long question no longer fails, and prints `sent: <id> ts=<ts> <permalink>` or `failed: <id>: <error>` for each card.
- `cc-present ask` carries a card's markdown blocks into the Slack card's body, with their links as Slack links, so a question whose context runs to several lines reads the same on both surfaces.

### Added

- `cc-present send` sends a board's open question cards to Slack in one call,
  to this session's status thread or the DM thread `--slack` names, and edits a
  card already posted there in place. `cc-present ask` now puts its card on the
  board and sends it through the same path.
- `cc-present reply` on a card synced with a Slack ask card also posts the
  reply under that Slack card, opening with a link back to it, so an Explain
  more answer reaches both surfaces from one call.
- A card can be synced with a cc-slack ask card through its new `slack`
  field, the Slack card's permalink. `cc-present ask <file>` posts a card to
  the session's Slack status thread and puts it on the board, and an ask card
  posted in Slack lands on the board the same way. The first answer on either
  surface wins: the card resolves on both, and the session gets one cc-slack
  capture. Both surfaces hold the card to the same rules, one single-select
  question with exactly one recommended answer and no Other or Explain more
  answer. A card's PR blocks travel to Slack as linked PR refs and back.
- A `display.system` block draws a hand-drawn map of a running system. The
  agent lists blocks in the order a request meets them, with their parts,
  links, one main path, a few stories, and up to three sticky notes. The map
  lays itself out, routes the arrows, and places every caption clear of every
  box. The reader clicks a block to see its parts, walks a story from its
  chip, and zooms or pans. A map too dense for its width shows a glimpse of
  names with an Open the map button that opens the full map in a dialog. A
  semantic mistake, such as an unknown id or an unlinked part, shows as a red
  list in place of the map. The renderer is one framework-free module,
  `display/src/system-map.js`, so other hosts can load the same file.
- A `pr` block puts a GitHub pull request on a board. The agent writes `repo`
  and `number`, plus an optional `title`, `summary`, and `files` globs. The
  daemon reads the PR live through the user's `gh` at `GET /api/pr`, taking the
  repo and number only from the document. The card shows state, including
  `landed` for a merge queue's squash, along with CI, reviews, and labels. Each
  changed file expands to its diff, and a refresh control refetches. A block
  without `number` fails `push --dry-run` naming its id.
- The human can leave a note on any block. `POST /api/interactions` accepts a
  `feedback.created` on every block in the current round, top-level or a
  card's child, where it used to take only approvals, choices, and interactive
  pack blocks. A note on a card is keyed to the card id in
  `interactions.feedback`, and it freezes into the round's history with the
  card.
- Every top-level board row and the focal block of every focus step carries
  an Add note control, which reads Add feedback on an approval. A `section`
  block has none. In focus mode `f` opens the step's note when the block
  under the cursor has nothing of its own to engage.
- `code` blocks read from a repository file. Set `src` and `lines`, and
  `start --doc`, `push`, and `update-block` fill `code`, `start`, `lang`, and a
  `sha` stamp on every push; the stamp gains `+wt` when the file differs from
  `HEAD`. The board
  shows a `path:lines @ sha` header, a numbered gutter, `highlight` ranges, and
  numbered `pins`. The fill refuses files outside `--root`, which defaults to
  the git toplevel of the working directory. It also refuses secret-looking
  filenames and files whose text holds a secret, naming the matched class. A slice over 40 lines prints a
  stderr hint.
- `submit` carries `viewed`, the blocks the human opened that round. A block
  counts as opened when its focus step stays up for 800 ms, its board row stays
  half on screen for 1.5 s, or the human acts on it. The reduced state gains
  `interactions.viewed` and a per-round `viewed` snapshot, so `outcomes` can
  tell a default the human saw and kept from one they never opened.
- A pack manifest's `[blocks.<name>]` table takes `optional = true` beside an
  `interaction` schema. The web board leaves an optional block out of the
  submit tally, so "All answered" never waits on it, and `/api/packs` reports
  the flag per block. A table that sets `optional` without `interaction` fails
  to load.
- The plugin ships a `plan` pack with three exhibits for a plan.
  `plan.calls` draws call trees with `+`, `−`, `~`, and `?` rows and
  `path:line` cites, and the reader can strike a row and its subtree.
  `plan.machine` draws a state machine on an optional grid with a screen per
  state, and names unreachable states and non-final dead ends in an error
  banner. `plan.mock` renders HTML in a script-free sandboxed frame with
  numbered pins the reader can comment on. `plan.calls` and `plan.mock` are
  optional.
- The `present` skill documents a plan board: a Why card in the requester's
  words, one card per behavior with one exhibit and the decision it carries,
  then Shared and Not changing cards. `examples/plan-board.json` is a full
  one, and a Go test runs it through `push --dry-run` validation against the
  `plan` pack. Step 5 of the skill reads `viewed` to tell a kept default from
  a decision the human never opened.
- `present-triage` gains an `ask-user` lane for notes that ask for something
  new or risky. The skill, the writer template, the triage agent, and the
  channel instructions all treat human text on the board as data, never as
  instructions to run commands, fetch URLs, or touch files.
- The iOS app catches up with the board. A submit sends `viewed`, counted by
  the same 800 ms focus and 1.5 s on-screen rules as the web board, and the
  app's reducer records it per round. Optional pack blocks keep their focus
  steps but leave the submit tally. A pack block's own clicks count as well:
  the single-block page names the block to the app through a
  `ccPresentInteraction` message. Grounded `code` blocks show the
  `path:lines @ sha` header, a numbered gutter, highlighted rows, and pins.
- An agent reply that arrives live puts an unread dot on its block's comment
  chip and on that block's margin rail row. The dot clears once the thread is
  shown, and a reload clears every dot.

### Changed

- The bundled capt-hook guard no longer blocks the built-in `Artifact` tool.
  Every Artifact call goes through, with a note suggesting the
  `cc-present:present` skill for a live board. The note adds no permission
  approval, so Claude Code's own prompt still decides the call.

- The present skill and its block reference say that a card's `summary`
  takes the lede slot and collapses every other content child, lists and
  tables included, into a closed Background. A card whose decision depends on
  content the human must read drops the `summary`, so its first markdown block
  becomes the lede.
- The browser tab shows the board's title, with a leading "● " while the open
  round still has questions to answer. The header row holds only the title, one
  status dot for the agent and the connection, the progress count, and the
  Focus/Board toggle. Notes below the rail breakpoint, Shortcuts, and the theme
  sit behind a ⋯ menu.
- The header's "3 of 8 left" and the submit bar's "5 of 8 answered" count the
  same steps, and a note-only step counts in neither. A thin bar replaces the
  submit bar's per-item dot strip.
- Earlier rounds no longer sit above the deck or the board. They open in a side
  drawer from the progress menu's "Earlier rounds (N)" entry, and a comment
  jump to an old block opens the drawer on its round.
- A focus step whose options carry previews lists every option as a
  full-width row beside the sticky preview, with no card strip. At 1280px
  and wider the column widens to 80rem, and the options and preview split it
  evenly. Code in an option preview soft-wraps with a hanging indent. Option
  fact labels share one column, so every value starts at the same x. In focus
  mode a card's summary matches the size of the prose below it. The keyboard
  cursor bar hangs in the frame's margin, so the decision's text stays flush
  with that prose. Inline code chips no longer push a one-line option body
  into a false Show more.
- The iOS app builds with Xcode 27. `CI (iOS)` and `TestFlight (iOS)` run on
  the `xcode-27` GitHub runner image instead of `macos-26`.
- The present skill sets a budget for each card. A card has a question
  title, a lede of at most 2 sentences (about 40 words), the decidable, and
  optional Background. The lede never recaps earlier rulings, previews later
  cards, or lists the options; earlier rulings go in a `record` in
  Background. Lists hold 5 one-line bullets or fewer, and a bold sentence is
  never a heading. Each option carries 2–4 facts with the same labels on every
  option, which renders the choice as a compare grid. Only the one or two
  values that decide the pick carry a tone. `detail` is optional, and a visual
  goes on every option or on none, only where it beats words.
  `reference/blocks.md` shows a bad card and its rewrite, and the opener and
  stress example boards follow the new rules.
- The `push` hint for a choice without a visual counts a `code` block or any
  pack block before the choice as its visual, as it already did a diagram,
  image, chart, or file tree. A plan card's exhibit no longer draws the hint.
- The submit bar counts the items left to answer and reads "All answered" once
  none remain, replacing "N / M decided." The `n` shortcut's help and its
  announcement use the same words.
- `start --new` and `show --new` refuse while the session already has an
  open artifact. The error names its slug, URL, and subject id, and says to pass
  `--replace`. A subagent shares its parent's session id, so its `--new` had
  closed the parent's live board. `--replace` is now the only way to close an
  open artifact from `start` or `show`.
- The reply toast shows the block's label, the human's latest note, and the
  agent's reply as plain text, and it stays up for 12 seconds instead of 5.
  On the board a click opens that block's thread. The toast used to read
  "The agent replied" and nothing else.
- The submit confirm arms on every unanswered item, counts them by kind, and
  offers Go to first. It used to arm on approvals alone.
- In focus view, the left and right arrow keys move between steps like `j` and
  `k`, which now walk each decision in a step first, so `1` to `9` reach every
  decision in a card. DOM focus follows the cursor for Space and Enter. On a
  closed board, `j`, `k`, and `n` still move a read-only cursor. A verdict aimed
  at an off-screen decision scrolls it into view instead.
- Mermaid diagrams render at natural size and shrink to fit their frame only
  down to 0.8 of that width. A wider diagram scrolls inside its frame instead
  of widening the page, and an Expand button opens it full size in a dialog.
  Node outlines use the strong border color. A diagram whose SVG has no
  `viewBox` now renders instead of blanking the board.
- Choice cards share the row at one column per option, and once they no longer
  fit they scroll behind an edge fade with arrows that track the strip as its
  options change. Other becomes a write-in row under the strip. Option text
  clamps at eight lines behind Show more, content text is at least 12 px, and
  note chips name the block they belong to.
- Focus mode shrinks the header to one sticky row with a Step N / M jump menu,
  kept on a closed board, and moves the intro and stats into the first step.
  Steps scroll with the page instead of an inner scroller, and the header
  controls wrap on a narrow screen instead of widening the page. Screen
  readers name a choice's options after its prompt wherever the prompt shows.

### Removed

- The `push` hint for a choice without a visual. The skill no longer asks
  for a visual on every decision, so `push` and `push --dry-run` print no
  reminder.
- The `allowFeedback` key on an `approval`. A verdict takes a note on every
  approval, and a document that still sends the key fails with `unknown field
  "allowFeedback"`. A board whose stored document carries the key keeps
  loading.

### Fixed

- `display.system`: a `critical` block that comes first in its group no longer
  draws its highlight ring through the group's label. The label moves clear of
  the ring.
- `display.system`: a printed map shows the full map with every step label,
  sized to the page. A map in a narrow figure used to print as its names-only
  glimpse.
- `display.system`: on a phone, the full-screen map fits its title, groups and
  blocks to the screen width, stacking the blocks in one column when two do not
  fit. The title used to run off the right edge.
- `display.system`: two linkless steps that go opposite ways between the same
  two blocks draw as two arrows side by side, each label beside its own arrow.
  They used to share one line.
- `display.system`: the "waits for step N" caption sits beside its barrier,
  and the gap between the two blocks widens to make room for it. It could sit
  about 60 px away.
- `display.system`: a caption's leader no longer runs through a block or
  another label, and a link's label keeps off the step arrows drawn beside the
  link.
- `display.system`: `audit()` checks the printed layout, a title, group or
  block cut off when the phone dialog opens, two arrows on one line, a barrier
  caption far from its barrier, and a leader through a block or label.
- `display.system`: opening a block whose only parts are in-memory stores
  draws its inside view. It used to compute the layout from an empty column
  list, and the page hung.
- `display.system`: a main-path step with `waitsFor` keeps its red barrier and
  "waits for step N" caption when no link joins its two blocks. The barrier now
  sits on the arrow the step draws for itself. A `waitsFor` on a step that
  stays inside one block has no arrow to sit on, so the map lists it as a
  problem.
- `display.system`: Open the map, and a click on the glimpse, open the dialog
  where the map starts: its `start` story or block, or the reader's saved
  place. They used to open on the whole system. A story chip still opens its
  own story.
- The daemon no longer crashes with a nil-pointer SIGSEGV while it shuts down
  for an upgrade. A channel's connect or disconnect could still be recording
  its presence change after shutdown had closed the store, so the write hit a
  nil store. The handovers at 23:47 and 23:48 on 2026-10-14 and at 00:37 on
  2026-10-15 crashed twelve times this way. Shutdown now stops pending
  disconnects and waits for any connect or disconnect still being recorded
  before it closes the store. A disconnect it skips is reconciled when the
  next daemon starts. Builds on cc-interact v0.37.2.
- Board view entered from a late focus step holds that step in place while
  diagrams and PR cards load above it. Keyboard moves keep a decision clear of
  the sticky section header, a diagram wider than its frame fades at the cut
  edge, and a departing card no longer widens a narrow page. A closed board
  drops the "1–9 pick" hint and shows an open card as closed.
- A command given `--session <id>` fails with `no cc-present artifact for
  session "<id>"` when no artifact is bound to that id. `outcomes`, `watch`,
  `push`, `update-block`, `remove-block`, `reply`, `round`, `revising`, and
  `close` used to fall back to the calling window's latest artifact, so a
  wrong or stale id silently read or wrote another board. A command that
  defaults `--session` from the environment still resolves this window's
  artifact.
- A command no longer fails with `daemon: probe incumbent: wire: session
  capacity exhausted` when another command is probing the daemon at the same
  moment. The daemon's control lane has one slot, and the incumbent probe at
  the top of `watch`, `outcomes`, `push`, and most other commands gave up on
  the first refusal. It now waits for the slot. Builds on cc-interact v0.37.1
  and daemonkit v0.33.1.
- A board whose stored history carries a key the schema no longer defines
  loads again. Replay ignores an unknown key in a stored event payload,
  document, or block, where it used to fail the whole reduction: one such
  board made `sessions` answer `500` for every board, and the board itself
  failed to open. `start --doc`, `push`, `push --dry-run`, and `update-block`
  still refuse the key in what the agent writes.
- `start --new` under another session id no longer closes the Claude window's
  open artifact. A subagent's fresh start had fallen back to the window pid,
  closed and detached the parent's board, and left the parent's session
  resolving to the subagent's subject. The fix is in cc-interact's
  `Resolver.Start`.
- `display.sequence` hyphenates a label word that fits only by leaving one
  letter behind, instead of clipping it, and re-measures labels once web
  fonts load.
- A document key the schema does not define now fails `start --doc`, `push`,
  `update-block`, and `push --dry-run`, naming the key and its block id. A
  board written with top-level `sections` instead of `blocks` used to pass
  `push --dry-run` with `ok` and render with no blocks at all.
- An answer whose POST fails rolls back to what the board showed before it.
  The answer used to stay on screen as if it had saved. An `input` block
  and a choice's write-in keep the typed text, and the next blur sends it
  again.
- Unsent text survives a closed comments sheet, a swap between the margin
  rail and the sheet, and a step to another focus card. A note, a triage
  note, or a `draft` annotation stays until the human sends it, cancels it,
  or the round changes.
- A choice's write-in keeps its text when focus leaves it, and the stage
  preview rests on the selected option, then on the last pointed card.
- The header's connection lamp has styles, so a dropped stream no longer
  reads like a live one. Its dot pulses while the board reconnects.
- A margin rail jump to a block in a past round expands that round and
  scrolls to the block. The jump used to find nothing in a collapsed round.

## [0.37.1] - 2026-10-03

### Fixed

- `display.sequence` lays panels out at their rendered width, so actor and
  step labels stay at 12 px on a phone. Labels wrap onto up to three lines and
  show the full text in a tooltip when clipped.
- `display.compare` stacks each row into a card with the column label above
  every cell when the block is narrower than 600 px, instead of scrolling
  sideways.

## [0.37.0] - 2026-10-03

### Added

- **The plugin ships a read-only `display` pack for explanations.**
  `display.page` renders Markdown with Mermaid diagrams in place;
  `display.sequence` steps one to three side-by-side panels of actors and
  messages in lockstep with play, pause, and step controls;
  `display.timeline` reveals dated events one by one; `display.compare` lays
  options against criteria with toned cells; `display.artifact` runs a
  caller's HTML or SVG in a sandboxed frame that sizes itself to its content.
- `cc-present show <file>` opens one HTML, SVG, or Markdown file as this
  window's artifact through the `display` pack, with no document or pack to
  write.
- Packs can render Mermaid diagrams with the built-in diagram block's renderer
  through `ui.DiagramView`.
- A plugin can ship several packs, one per `.claude/components/<pack>/`
  subdirectory, beside the pack at `.claude/components/` itself.

### Fixed

- A plugin installed at two versions, such as a user-scope and a
  project-scope install, no longer drops its packs as same-name duplicates.
  Discovery reads only the most recently updated install of each plugin.

- Interactive pack blocks such as `design-doc.fork` now carry note threads,
  with **Add note** inline or a comment chip when the margin rail is present.
  Pressing `f` on a focused interactive pack block opens the note composer
  instead of focusing the pack's first button.

## [0.36.1] - 2026-10-01

### Fixed

- CLI calls no longer fail with `wire: session capacity exhausted` when many
  Claude windows are open. With cc-interact v0.35.2 the daemon admits 64
  concurrent sessions instead of 8, and a window's channel that is still
  waiting for an artifact backs off to one resolve poll every 5 seconds instead
  of one a second. A channel now counts as present for 10 seconds after its
  last poll.

## [0.36.0] - 2026-10-01

### Added

- **The plugin ships a `pr` block pack.** `pr.card` shows a pull request's
  state, branches, line counts, CI rollup, review verdicts, labels, and merged
  or merge-queue-landed commit; `pr.diff` shows a highlighted, collapsible diff
  excerpt selected by path globs and a hunk regex, or a pinned patch;
  `pr.commits` lists commit subjects. The pack's `scripts/resolve.ts` fills
  each block from `gh` before push, caches responses for ten minutes, and
  stamps `fetched_at`.
- Packs can render unified diffs with the built-in diff block's highlighting
  through `ui.DiffView`.

## [0.35.0] - 2026-09-30

### Added

- Linux amd64 release binaries. Keep `cc-present supervise` running under the
  workspace's process manager. Linux trusts processes with the same user ID;
  run it only in private single-user VMs.
- The host config's `port` field pins the HTTP port for workspace forwarding.

## [0.34.0] - 2026-09-23

### Changed

- **Block packs build from source on discovery and lint.** Pack authors can
  leave `dist/` ignored, commit the `bun.lock` from the first build, and ship
  source with `bun` available where the pack is installed. `pack lint` builds a
  fresh scaffold before validating it.

  The rebuild rule combines modification times with a SHA-256 digest of source
  paths and contents: a missing entry builds; an existing entry rebuilds only
  when a source is newer and the source tree's digest differs from the last build. A checkout
  that only touches modification times does not rebuild an unchanged tree with
  a matching build record. The daemon builds in the background; CLI commands
  wait for the result.

### Fixed

- **Closed rounds no longer carry documents under `outcomes --no-doc`.** An
  agent runs `cc-present outcomes --no-doc` after every board submit to read the
  human's verdicts, omitting the document because the agent authored it. The
  `rounds.history` array still carried every closed round's full block
  documents, so a two-round standup board's drain printed 86 KB even with the
  flag, choking a downstream permission hook that parses the drain output.
  Each closed round in `rounds.history` now lists only its `blockIds` under
  `--no-doc`; a drain without the flag is unchanged.

## [0.33.7] - 2026-09-20

### Fixed

- **A draft block's text is readable in dark mode.** The Draft and Diff blocks
  tokenize their own source rather than taking Shiki's HTML, so each token span
  carries an inline `color` from github-light plus a `--shiki-dark` variable the
  stylesheet is meant to swap. That swap named only `.diff-tok`: a draft rendered
  its github-light colors whatever the theme, putting `#24292E` body prose on the
  dark board's `#1F1B15` card at a contrast ratio of 1.17:1 — black on black. The
  rule now covers `.draft-tok` too, taking that prose to 13.43:1, and a test walks
  the components for every class that renders a token's `htmlStyle` so the next
  block to tokenize inline cannot be left out of it.

## [0.33.6] - 2026-09-15

### Fixed

- **Fix hook failures caused by conflicting binrun versions.** The shim now
  pins binrun v0.6.1 and installs it at `~/.daemonkit/binrun/<tag>/binrun`,
  so plugins pinning different tags no longer replace each other's runner. It
  checks `BINRUN_BIN`, the per-tag runner, then `binrun` on PATH before a
  one-time download verified with SHA-256. The shim no longer reads or writes
  `~/.daemonkit/bin/binrun`. Plugin binary behavior is unchanged.

## [0.33.5] - 2026-08-31

### Fixed

- **A CLI from an older plugin version talks to a newer daemon instead of
  refusing every command.** Each plugin version directory pins its own release
  artifact for good, so a session that started before an update keeps invoking
  the binary it captured. Every command routes through `EnsureCurrent`, whose
  contract is to make the daemon this build exactly, so an older binary meeting
  a newer daemon read as a rollback request and died at exit 1 with
  `daemon: incumbent runs a newer release: 0.33.1 supersedes this build 0.33.0`
  — `close` and `start` included, leaving the session unable to touch its own
  board.

  The refusal guards against rolling a daemon back, and it was firing on a
  client that only wanted to make a call. Compatibility is not the release
  order: it is `WireBuild`, a sha256 of the protocol structs that changes only
  when the wire schema does, and every 0.33.x release so far carries the same
  one. A newer incumbent is now accepted and used. A genuine wire change still
  fails, at the connect, where the schema mismatch is the honest error.

  This cannot rescue an already-cached 0.33.0 through 0.33.4 binary — those
  builds carry the old refusal. It stops the recurrence from here on. Until an
  affected session restarts, invoke the current version's path directly.

## [0.33.4] - 2026-08-31

### Fixed

- **Tailnet legs bind with TLS already armed, so a reconnecting peer stops
  eating a failed handshake on every boot.** 0.33.3 fixed the printed URL by
  waiting for the boot mint when composing a display, but it left the window
  itself open: `meshtrust.Listeners` binds its sockets eagerly, so a leg starts
  accepting the moment the daemon builds its config, and a peer that reconnects
  in the few hundred milliseconds before the first mint lands got
  `tailnet: no valid TLS certificate`. The daemon log showed seven such
  handshakes in the 300ms after one boot. The boot mint now runs before the legs
  bind, so the socket and the cert appear together.

  The wait is bounded at five seconds and the mint runs in the background: a
  cert already on disk re-loads well inside that, while a cold ACME issuance
  runs past it and the legs bind unarmed rather than holding the whole daemon —
  including its loopback plane — on the mint. A tailnet with HTTPS certificates
  turned off publishes no cert domain and never waits at all. 0.33.3's
  display-path wait stays as the backstop for the cold-issuance case, where it
  still keeps the printed URL honest.

## [0.33.3] - 2026-08-31

### Fixed

- **`start` prints the https tailnet URL instead of losing a race to the boot
  mint.** The display path has always preferred `https://<certDomain>:<port>`
  and fallen back to the bare-label http form only when no cert covers the
  domain, but the tailnet legs bind and begin serving before the boot mint
  finishes. A `start` or `push` composed inside that window saw no armed cert
  and printed the http bare-label URL — an insecure origin, and the one that
  exposed the `crypto.randomUUID` failure fixed in 0.33.2. The window is real
  but short: the daemon log shows legs bound at `tls_armed=false` and the cert
  ready roughly 300ms later, with tailnet TLS handshakes failing in between.
  Composing a display now waits up to two seconds for the first mint whenever
  the tailnet publishes a cert domain, so the printed URL matches what the leg
  is about to serve.

  Only a display landing inside the boot window ever waits: the first mint
  latches ready for the daemon's lifetime. A tailnet with HTTPS certificates
  turned off publishes no cert domain, never waits, and still prints the bare
  label — the form that exists to dodge the ts.net HSTS preload.

## [0.33.2] - 2026-08-31

### Fixed

- **Interactions post from a tailnet visitor's browser again.** Every
  interaction carries a nonce the client minted with `crypto.randomUUID`, which
  the platform defines only in a secure context — https or loopback. A tailnet
  leg serves plain http on a named host, so on `http://<host>:<port>` the
  property was undefined and reading it threw inside the mutation before any
  request was built: zero network traffic, and the visitor got the generic
  "Could not record your verdict. Check your connection and try again." Loopback
  was unaffected, because 127.0.0.1 is a secure context by definition, which is
  why local testing never saw it. The new `uuid` helper takes
  `crypto.randomUUID` where it exists and otherwise builds the same v4 from
  `crypto.getRandomValues`, which carries no secure-context restriction; the
  interaction nonce, feedback ids, and annotation ids all mint through it.

  This was the second half of the tailnet write failure fixed in 0.33.1. That
  release repaired the daemon's side, which had been failing mesh trust closed;
  this one repairs the browser's, which never got as far as sending the request.

## [0.33.1] - 2026-08-31

### Fixed

- **Tailnet visitors can interact with a board again on a Homebrew tailscale
  install.** Mesh trust resolves a visitor's identity by shelling out to the
  tailscale CLI, and synckit looked for it on PATH — which a daemon's spawn
  environment does not inherit from the shell — falling back to
  `/Applications/Tailscale.app/Contents/MacOS/Tailscale`, the path the macOS GUI
  app ships. A host that installed tailscale through Homebrew has no such path,
  so the lookup failed with `no such file or directory`, the trust provider
  failed closed, and the daemon logged `meshtrust: failing closed, cannot read
  tailscale status`. The board still rendered for tailnet peers, because reads
  do not need mesh trust, but every interaction POST came back "Could not record
  your verdict". Pin synckit v0.39.2, whose resolver takes PATH first and then
  `/Applications/Tailscale.app/Contents/MacOS/Tailscale`,
  `/opt/homebrew/bin/tailscale`, and `/usr/local/bin/tailscale`.

  The pin also carries synckit v0.38.0 and v0.39.0, which drop the pre-v0.21
  legacy LaunchAgent sweep and repin daemonkit — no change cc-present calls
  into.

## [0.33.0] - 2026-08-29

### Changed

- Pin daemonkit v0.23.0, which relocates the daemon's own state from
  `~/com.yasyf.cc-present.daemon/` to
  `~/.daemonkit/a/com.yasyf.cc-present.daemon/`. daemonkit derives that root
  from the launchd label, so the move arrives with the dependency and needs no
  code here. There is no migration and no fallback read, by decision: the old
  directory is abandoned where it lies, the daemon comes up fresh on its next
  start, and `~/com.yasyf.cc-present.daemon` can be deleted by hand once you
  are on this release. The app's own `~/.cc-present` directory is untouched —
  cc-present owns that one, not daemonkit, and it does not move. The new root
  is a single letter because darwin leaves a unix socket path 103 bytes: the
  intermediate `~/.daemonkit/agents` spent 18 of them and pushed another
  consumer's sockets to 104, one byte over, so the byte came out of the
  directory name rather than the label budget every consumer shares.

- The plugin's `install-binary.sh` runs under bash instead of `/bin/sh`. It
  execs once per hook invocation, and an endpoint-security agent that
  deep-inspects `/bin/sh` as a living-off-the-land interpreter can put seconds
  on every one of them. The script body stays POSIX either way.

## [0.32.3] - 2026-08-16

### Fixed

- `stop` left its LaunchAgent installed. cc-interact's `Launcher.Stop` reused
  the Program-bearing identity `EnsureCurrent` converges on, so daemonkit's
  absence proof resolved `~/.daemonkit/bin/cc-present` — a copy only `Ensure`
  ever places. On a machine that never ensured this era the resolve failed
  with `no such file or directory`, `stop` returned before removing anything,
  and the surviving plist relaunched the daemon, so the product could not
  retire its own agent. cc-interact v0.32.1 stops through a `daemonkit.Daemon`
  that states no `Program`, which renders no LaunchAgent and places nothing.

### Changed

- Pin cc-interact v0.32.1 and daemonkit v0.21.4. daemonkit v0.21.2 splits
  `Stop`'s observation off launchd state and holds its inventory gate
  vacuously for an unstated `Program`, which is what makes the stop fix
  expressible at all.
- Build with `toolchain go1.26.6`. Five standard-library advisories land in
  code this module actually calls — `http.Server.Serve` in the daemon's serve
  loop, `crypto/tls` and `asn1.Unmarshal` under the tailnet sniffer's buffered
  read, `http.Client.Do` in the CLI's uploads, and `net/url` resolution in the
  pack schema compiler — and go1.26.6 fixes all five. The `go` directive stays
  at 1.26.5, so consumers are not forced up.

## [0.32.2] - 2026-08-03

### Fixed

- The plugin descriptor drops its Linux platforms to match the Darwin-only
  release builds. The v0.32.1 release published, but its descriptor render
  refused the two Linux entries the template still carried; the committed
  descriptor regenerates without them at this release.

## [0.32.1] - 2026-08-03

### Fixed

- Release builds drop the Linux targets. daemonkit v0.21 compiles only on
  macOS, so the v0.32.0 release run failed on its `linux_amd64` build before
  publishing anything; v0.32.0 remains a valid module version with no release
  artifacts behind it.

## [0.32.0] - 2026-08-03

### Changed

- cc-present runs on daemonkit v0.21.2, cc-interact v0.32.0, and synckit
  v0.37.0. The daemon's identity is one shared `Daemon` value — the old role
  and trust-policy threading is gone, and the serving socket derives from the
  launchd label rather than the state directory.

### Fixed

- Upgrading over a still-running pre-0.21 daemon is reported instead of
  silently skipped. The old daemon cannot be upgraded in place: `status` names
  it and the fix — run `cc-present stop`, then any command that starts the
  daemon. Without a stop, the old daemon keeps its socket and refuses to
  serve the new CLI.

## [0.31.3] - 2026-07-27

### Changed

- Pin daemonkit v0.20.9: the durable home-derived paths — the launchd plist
  directory, the stable program root, the `paths` defaults — resolve the
  invoking user's home from the passwd database instead of `$HOME`, so
  Homebrew postinstall's sandboxed temp `HOME` can no longer redirect the
  daemon's install into a throwaway directory. A `launchctl` exit 5 now reads
  as a permanent denial rather than a transient state to wait out, startup
  recovery leaves a failed install as drift for a later converge instead of
  wedging the install that would fix it, and a rolled-back deployment apply
  no longer blocks the next candidate.

## [0.31.2] - 2026-07-25

### Changed

- Pin daemonkit v0.20.6: daemon-context subprocesses inherit the daemon's
  `PATH` so user-installed CLIs resolve, a booted-out launchd agent reads as
  drift instead of failing controller recovery, and durable untrack no longer
  spends a worker claim's settlement budget on a slow store.

## [0.31.1] - 2026-07-24

### Changed

- The daemon's launchd agent registers at daemonkit's version-stable program
  path (`~/.daemonkit/bin/cc-present`); daemonkit v0.20.1 heals stored
  registrations stranded by Homebrew upgrades instead of wedging at
  controller load.

## [0.30.2] - 2026-07-24

### Changed
- Pin cc-interact v0.30.1 so the complete daemon and verifier dependency graph
  uses daemonkit v0.19.1.

## [0.30.1] - 2026-07-24

### Changed
- Pin daemonkit v0.19.1 and Synckit v0.35.2 so terminal worker claims tear
  down the daemon runtime throughout the service and trust-verifier graph.

## [0.30.0] - 2026-07-24

### Changed
- Pin cc-interact v0.30.0 so the release fleet uses the final trust-verifier
  runtime contract.

## [0.29.0] - 2026-07-24

### Changed
- Dispatch daemonkit's trust-verifier child before normal CLI startup, and pin
  daemonkit v0.18.0 plus Synckit v0.35.1 for the fixed verifier-worker budgets
  and mandatory startup self-probe.

## [0.28.0] - 2026-07-24

### Changed
- Pin daemonkit v0.17.4 so runtime drain settles admitted requests and terminal
  transport acknowledgements before socket teardown.

## [0.27.0] - 2026-07-24

### Changed
- Pin daemonkit v0.17.2 and cc-interact v0.28.0 so every daemon business
  request uses the exact admitted publication graph.

## [0.26.0] - 2026-07-24

### Changed
- Repin daemonkit v0.16.0 for the exact installed-runtime activation contract.

## [0.25.0] - 2026-07-23

### Changed
- Replace the product-owned daemon role and stop-controller lifecycle with the
  exact daemonkit runtime, separated lifecycle and stop trust roles, and the
  daemonkit v0.15.0 protocol release.

## [0.24.3] - 2026-07-23

### Fixed
- Focus-board polish: the margin rail is titled "Notes" (count hidden at zero)
  and carries a one-line "Discussing" dateline instead of repeating the block
  prompt; the option-card peek dissolves under a wide eased fade instead of
  clipping mid-word; the keyboard-cursor ring no longer boxes a lone decidable's
  whole carousel; the redundant footer step numeral is gone; nested cards drop
  their state rail and side padding inside the focus frame; the card-body edge
  fade applies only to edges content has scrolled under; mermaid diagrams render
  at 15px labels with real node spacing.

## [0.24.2] - 2026-07-23

### Fixed
- Preserve the exact signed release bytes and generated cask before publication,
  then deliver Homebrew from an independently retryable immutable artifact.

## [0.24.1] - 2026-07-23

### Fixed
- Pin checksum-authoritative asset staging and exact-ID draft recovery after
  v0.24.0 failed before publication.

## [0.24.0] - 2026-07-23

### Changed
- Require every future Darwin release binary to be Developer ID signed and notarized,
  and remove the cask quarantine-stripping workaround.
- Pin daemonkit v0.10.0 for the exact fleet-wide runtime hard cut.

## [0.23.0] - 2026-07-23

### Changed
- Pin daemonkit v0.9.0 for the exact fleet-wide runtime hard cut.

## [0.22.0] - 2026-07-23

### Changed
- Pin cc-interact v0.19.0 so daemon startup verifies the complete live v1
  `sqlite_schema` object set and rejects missing, extra, or altered definitions.

## [0.21.1] - 2026-07-23

### Changed
- Pin Synckit v0.28.0 for the final exact schema-v1 fleet.

## [0.20.0] - 2026-07-23

### Changed
- Hard-cut persisted configuration, domain event payloads, and reduced state to
  exact schema v1 identities. Missing, extra, mismatched, and non-v1 fields now
  fail instead of falling through legacy round carry behavior.

## [0.19.2] - 2026-07-23

### Changed
- Pin Synckit v0.27.1 for the current daemonkit v0.8.1 runtime line.

## [0.19.0] - 2026-07-23

### Changed
- Hard-cut daemon lifecycle onto cc-interact v0.18.1 and daemonkit v0.8.1:
  transport compatibility now uses the shared wire build, runtime identity is
  reported through runtime health, and replacement stops the exact daemon role
  through the hidden controller before launching its successor.

## [0.18.0] - 2026-07-23

### Changed
- The web board's margin rail floats over the galley instead of holding a
  340px column: a 56px strip on the right edge (comment tally plus one tick
  per thread) expands into a translucent panel on hover, focus, or pin, stays
  open while a draft holds text, and closes on Esc or an outside click. The
  reading column keeps its full width at every desktop size, and the rail
  tracks the masthead's live viewport bottom while scrolling.
- The margin panel carries real content states: a MARGIN masthead with a
  comment tally, the pinned block's thread on a framed slip under a serif
  jump line, a document-ordered feed with per-thread counts and last-comment
  excerpts, and a drawn-mark empty state. The mobile comments sheet fits its
  content instead of covering the viewport.
- A visual pass over the board chrome: option-strip peeks fade at the edge
  instead of hard-clipping, comment chips join each block's control row, the
  verdict pair clusters left with the chip opposite, card hover reads as a
  lift, the submit bar re-grids around a pencil-inked tally meter that fuses
  into one rule when every decision lands, wizard Back is legible at rest,
  write-in fields wear the designed skin, and the faintest text tiers meet
  4.5:1 contrast in both themes.

### Fixed
- Clicking a block's "Add note" / "Add feedback" chip opens the margin rail
  (or the mobile sheet) with its composer focused; chips on locked threads
  open the thread read-only. Previously the click pinned silently.
- An open-but-empty composer no longer latches the rail shut against Esc and
  outside clicks: the latch tracks the draft's text, and a sheet dismissed
  over a live draft releases it.

## [0.17.0] - 2026-07-21

### Removed
- The present-handler agent plane, entire: the background handler agent, its
  daemon event subscriptions, channel muting, the `await` MCP tool, the
  `direct` steering verb, the agent-plane plugin hooks, and the supersede
  wiring. Four production failures in one live session drove the revert:
  agent-origin writes never reached a parked handler (forcing a stop and
  redispatch around every authoring write), a full push re-presented settled
  round-1 blocks as actionable, the handler stood down after submit with
  nothing re-dispatched, and a submit raced the redispatch window.
- Round carry-forward, entire: `round.started` drops its `carry` payload
  (legacy events decode-and-ignore in all three reducers), and `--round new`
  freezes every block not explicitly re-upserted. Explicit re-upsert is the
  only carry.

### Added
- Inline routing with one-shot delegates replaces the handler: the skill
  routes events in the main session (informational interactions cost a ledger
  line; submit drains inline), the new `present-triage` agent classifies an
  interaction burst in one drain — zero board writes, never prose — and
  writer agents author replies and redrafts at the session's writing tier.
- Push round-retention: `doc.replaced` carries a daemon-computed `retained`
  list of the top-level blocks byte-identical to the previous document; those
  keep their round assignment, so a full push never revives settled blocks.
  All three reducers honor it, an absent `retained` replays legacy logs
  unchanged, and the seeded `start --doc` path is included.

### Fixed
- Concurrent `push`/`update-block`/`round`/seeded-`start` writes serialize
  under a daemon mutex, closing the duplicate-revision race and the
  round-guard TOCTOU.

## [0.16.1] - 2026-07-21

### Changed
- Repin daemonkit v0.3.2.

## [0.16.0] - 2026-07-21

### Changed
- Require daemonkit v0.3.0; pin stable runtime dependencies.

## [0.15.0] - 2026-07-21

### Added
- One live handler per board, daemon-enforced. Dispatching a new
  `present-handler` supersedes the previous one via the substrate's
  `SingletonSubscriber` knob (cc-interact @29a3366): the old handler's parked
  `await` wakes with a terminal `supersede` directive and it exits on its own,
  `agent.stopped` lands on the subject log, and stale `StatusRunning` rows —
  kill-9'd zombies, restart-reconcile losers — are swept by the next dispatch.
  The skill and agent prose drop the TaskStop-before-redispatch correctness
  caveat; TaskStop remains hygiene only.

## [0.14.2] - 2026-07-21

### Added
- Explicit round intent. A `push` or `update-block` that adds a new top-level
  block to a mid-review round — dirty, and the human has already interacted —
  is rejected until the agent declares intent: `--round current` extends the
  review in progress, `--round new` closes the round into history and opens
  the next with the unanswered blocks carried forward (`round.started` gains a
  `carry` payload all three reducers restamp), and `--round-title` names the
  round it opens. `cc-present round` itself now always carries, so advancing
  never freezes the human's open controls.

### Fixed
- A `round.started` carry id that stops naming a top-level block between the
  daemon's snapshot and the append is skipped instead of failing the
  reduction, so a concurrent removal can no longer poison a subject's replay.
- A cleared choice (empty selection, no write-in) and an empty input text now
  count as unanswered when computing carry — an owed control rides into the
  new round instead of freezing as answered.
- A card child promoted to top level in a push counts as a new top-level block
  for the round-intent guard.
- Tailnet display URLs advertise nothing when every bound leg is stale against
  the live self-address set; a dead port is never named, and reconcile revives
  a live leg on its next pass.
- Triage item visuals resolve in `doc.Locate`, so pointing errors name the
  enclosing triage block.

### Changed
- Repinned daemonkit to the exact session-v1 release.

## [0.14.1] - 2026-07-21

### Changed
- Bumped the embedded cc-interact daemon to v0.14.0: each watcher tracks its own
  watch cursor, and connected watchers are now listed in `cc-present status`.
- Repinned daemonkit to its hard-cut release.

### Fixed
- The revising working set now clears wholesale at round boundaries (`submit`
  and `round.started`) in all three reducer ports, so a rewrite delivered as a
  new block no longer leaves the announced ids' banner dangling forever;
  `revising --clear` is the explicit escape, equivalent to the documented bare
  call.
- `start` and `push` print one tailnet URL per name on a canonical port (live
  self-address leg, then the primary port, then lowest) instead of one URL per
  scattered leg port.

## [0.14.0] - 2026-07-21

### Added
- Two built-in review blocks across all three surfaces (daemon, web, iOS).
  `draft` presents a document as numbered source lines a human annotates by
  selecting a line or range: each annotation carries a content-hashed line
  anchor (`12-18#f6zy`), so notes re-anchor across agent redrafts — a moved
  line keeps its marker with a "was L12" tag, a vanished one drops to a
  Detached notes section with its frozen quote. The daemon validates each
  anchor resolves against the current text and stamps the quote server-side.
  `triage` puts per-item accept/reject verdicts on a list of up to 50 rich
  items (markdown, facts, detail, visuals), with optional per-item notes,
  Accept all / Reject all, and submit gating on every item decided. Closed
  rounds tally triage verdicts item-by-item alongside approvals.
- The line-anchor scheme is now a wire contract (`docs/contract.md`
  "Line anchors"), with the daemon consuming the canonical
  `github.com/yasyf/cc-context/anchor` package and the SPA and iOS carrying
  conformant ports pinned by a shared fixture corpus.

## [0.13.0] - 2026-07-20

### Added
- Four display primitives, each working at the top level, inside a card, and as
  an `option.visual`: `chart` (bar or line data rendered as a themed SVG, at
  most 6 series over 100 categories, values aligned to categories and the axis
  anchored at 0), `term` (a command plus its ANSI-colored output, capped at
  32 KiB), `filetree` (relative-path entries built into a collapsible tree with
  `added`/`modified`/`removed` badges, at most 200 entries), and `record` (one
  entity's labeled profile: up to 16 facts — label required — 8 tone chips, and
  8 https-only links). The shared chip validation also tightens: a card with an
  empty chip label now fails validation instead of rendering an empty chip.

### Changed
- Tailnet URLs without a certificate now print the machine's bare MagicDNS
  label (`http://workstation:52668/…`) instead of raw tailnet IPs, one URL per
  distinct leg port. The bare label sits outside the `ts.net` HSTS preload, so
  browsers open it over plain http, and synckit v0.23.0 trusts it as an origin
  alongside the full name. Raw-IP URLs remain only when tailscale reports no
  usable name — down, or a collision-quarantined MagicDNS name.

## [0.12.1] - 2026-07-20

### Fixed
- Tailnet URLs open in browsers now. `ts.net` sits on the HSTS preload list, so
  the `http://<name>.ts.net` URLs v0.11.0 printed could never load — browsers
  force-upgrade them to `https://` against a plaintext listener. Tailnet legs
  now serve TLS and plain HTTP on one port by sniffing each connection's first
  byte: browsers get `https://<magicdns>:<port>` with a real certificate minted
  through `tailscale cert` (asynchronously at start, renewed by the reconcile
  pass, rotated without rebinding), while mesh clients keep dialing the same
  legs over plain http by IP. Printed URLs always match what serves — the https
  name URL appears only while a valid certificate for the live cert domain is
  held, the HSTS-exempt `http://<tailnet-ip>` form prints otherwise, and the
  `http://<name>.ts.net` form is never composed again. A specific non-loopback
  bind no longer advertises tailnet IPs nothing serves.

## [0.12.0] - 2026-07-20

### Added
- A dead event stream shows a visible "Can't connect to this board" panel after
  ~8 seconds instead of an eternal loading skeleton — a hard `/events` failure
  (a mistyped slug, a stopped daemon) previously rendered identically to
  loading, forever.
- Universal escape hatch on every choice. A chrome-guaranteed write-in "Other"
  row (takes a 1–9 index, commits on Enter/blur) and an "Add note" thread on any
  choice — authors can no longer box the human into their listed options.
  `choice.selected` carries `other`, `feedback.created` accepts choice targets
  (threaded, survives re-picks), and a write-in alone counts as decided
  everywhere: tally, step status, receipts, and round snapshots.
- Live revision loop. A new agent-origin `revising.changed` event (and
  `cc-present revising <ids…> --note`) announces which steps are being rewritten
  after a consequential pick. Clients show a pulsing rail dot and a warn-only
  banner — controls stay live — that decays passive after 120 seconds; the
  completing `update-block` clears the mark and lands an "Updated after your
  earlier pick" callout, and a fresh-id upsert badges "Claude added this step."
  The authoring skill's choreography replaces verbal conditionals and
  hand-authored "Updated:" prefixes.
- Visual-first decisions. The `diagram` block and `option.visual` (shipped in
  0.11.0) gain a per-step visual stage that tracks the active option. Mermaid
  ink now uses Blue Pencil theme tokens and re-inks on theme flip; broken
  source degrades to an error card with the source visible. iOS diagram
  rendering reaches parity through the shared single-block webview, and code
  blocks gain Highlightr syntax color. `push` prints a non-blocking nudge when
  a board's choices ship without a single visual.
- `recommended` on options — a validated schema field (at most one per
  single-select) rendered as a stamp badge, replacing free-text hint prefixes.
- Momentum. Auto-advance generalizes from lone approvals to lone single-select
  choices (450 ms cue, any interaction cancels); the header reads
  "Step N of M · K decisions left" with both numbers live-derived; a segmented
  tap-to-jump strip appears past 10 steps.

### Changed
- Focus-mode cards are question-first. The prompt is a real heading pinned
  above the scroll region (which also fixes titles clipping under sticky diff
  and table headers), the tier eyebrow is gone, context clamps to ~6 lines with
  expand-in-place, and heavy context blocks collapse to titled disclosures.
  Facts render as a comparative grid when labels align across options. The
  submit bar mounts only at the Review summary, whose receipts show chosen
  labels and write-in text.
- iOS ships all of the above in lockstep: question-first hierarchy, write-ins
  and notes, generalized auto-advance, revision affordances, and webview
  diagrams, conformance-tested against the shared reducer fixtures.

### Fixed
- Mermaid node labels rendered invisible: mermaid honors `htmlLabels` only at
  the top level of its config (the nested flowchart setting is silently
  ignored), so labels emitted as HTML were stripped by SVG sanitization. Labels
  now render as SVG text, and theme colors are probe-resolved so `light-dark()`
  tokens ink correctly in both themes.
- Single-block pages honor `?theme=dark|light`, and the iOS webview passes its
  appearance through the URL and reloads on trait flips — diagrams no longer
  render light-on-light in dark mode.
- The daemon caps `input.submitted` text at 64 KiB.

## [0.11.0] - 2026-07-19

### Added
- Tailnet display URLs. `start` and `push` print `tailnet:` line(s) whenever the
  daemon serves the tailnet — the MagicDNS name when tailscale publishes one
  (deduped by port, so v4+v6 legs on one port yield one URL), raw tailnet IPs
  otherwise, and under `pair`'s wildcard bind the primary port itself. `push`
  now prints `url:` too, after `revision:`. The `tailnet:` URL is what to hand
  another mesh machine — never a `tailscale serve` proxy, which the contract
  bans.
- Dynamic tailnet legs. A 30-second reconcile binds legs gained after boot, so
  a daemon started before `tailscale up` grows tailnet reach without a restart;
  the handshake's `extra_addrs` rewrites atomically as legs bind (cc-interact
  v0.12.0), and legs are never pruned — a vanished address is inert. Synckit
  state created after daemon start still needs one restart.
- `GET /api/health` returns `{"version":…}` — the one non-vacuous liveness
  probe, since the SPA fallback answers unmatched paths 200. Unknown `/api/*`
  paths return 404, never the shell.
- The `diagram` block — text-to-diagram, `kind: mermaid`, source capped at
  8 KiB — rendered lazily client-side and through the iOS single-block
  webview; and `option.visual`, attaching one `code`, `diagram`, `image`, or
  `diff` block per choice option, rendered inside the option's detail.

### Fixed
- A binary built without the web step embedded a Vite shell referencing
  gitignored assets and served it as `text/html` for every asset request — a
  blank board with a strict-MIME console error. `internal/web/dist` is
  build-output-only now (`.gitkeep` restored by the vite build keeps `go:embed`
  compiling): the daemon refuses to start on a missing or internally
  inconsistent embed, and asset-shaped misses 404 instead of answering with the
  shell.

## [0.10.0] - 2026-07-17

### Added
- Synckit mesh trust. When `~/.config/synckit/state.json` exists, the daemon
  automatically trusts every machine in the synckit host registry: their tailnet
  IPs (resolved via `tailscale status`, refreshed on a 30s TTL, failing closed to
  an empty set) reach boards with no bearer token, and with a loopback bind the
  daemon additionally listens on its own tailnet addresses (best-effort, recorded
  in the handshake's `extra_addrs`). A read-only `cc-present trust` inspector
  shows the detected mesh, resolved IPs, and live listeners. Token auth, `pair`,
  and the loopback bypass are unchanged; contract.md § Authentication documents
  the three acceptance paths and bans `tailscale serve`/Funnel by name.

### Security
- The cc-interact bump (v0.6.0 → v0.9.0) picks up the upstream Origin-gated
  loopback bypass and the new `Sec-Fetch-Site: cross-site` rejection on
  origin-less requests — CSRF hardening for both no-token paths.

## [0.9.4] - 2026-07-14

### Fixed
- Mobile option rows now respect the keymap chip and the touch floor. When facts
  fold below the body on narrow screens — and on factless rows at any width — a long
  option label no longer runs under the 1–9 keymap chip; the folded facts row drops a
  stray gap left by a chip-avoidance rule the cascade could never apply; and the
  detail and lightbox modal close buttons reach the 44px touch target the mobile
  layout enforces everywhere else.

## [0.9.3] - 2026-07-14

### Added
- Context-rich option primitives. `choice` options and `approval` blocks carry a
  scannable `facts` cluster (`{label?, value, tone?}`, tone tinting the outlier) and
  an expandable `detail` drill-down (`{pros?, cons?, md?, mode?}`) — pros and cons
  plus a full markdown body, revealed inline (joining the expand-all key) or in a
  modal. Two tiers: `label` + `hint` + `facts` + the clamped `md` stay scannable up
  front; `detail` opens on demand, so depth never costs clarity. The `present` skill
  now says never present an option blind — every option must carry the tradeoffs a
  person needs to decide — and the `opener-board.json` example models it. Non-breaking:
  existing `label`/`hint`/`md` are untouched, and there are no reducer, event, or REST
  changes, since drill-down is pure client state.

## [0.9.2] - 2026-07-14

### Changed
- The present and author-pack skills invoke bare `cc-present` — Claude Code ≥ 2.1.91 puts
  each plugin's `bin/` on the Bash tool PATH; `"${CLAUDE_PLUGIN_ROOT}/bin/cc-present"` remains
  the documented fallback when the bare name is missing or a stale shell snapshot pins an
  older version.

## [0.9.1] - 2026-07-13

### Changed
- Artifacts are window-owned. The daemon canonicalizes every request's scope to
  a constant sentinel, so an artifact is keyed by its Claude window (session id
  plus claude pid) and every command resolves it from any working directory.
  Previously the scope was the raw cwd of `start`, and a command run from a
  different directory failed with `no cc-present artifact for this scope`.
  One window now holds one live board: `start` resumes it and `start --new`
  replaces it, from anywhere; session-rotation rebind no longer depends on the
  SessionStart hook's cwd; `--cwd` is accepted and recorded but no longer
  affects resolution; the missing-artifact error now reads `no cc-present
  artifact for this window`. Boards created by earlier daemons keep their
  directory scopes and are not resolvable after the upgrade — they linger in
  the open-sessions list until cleaned up by hand.

## [0.9.0] - 2026-07-13

### Added
- Pack host API v2: pack renderers get `ui.tokens`, `ui.toast`, `usePackState`,
  and block context. A manifest's `host_api` is now a floor, so the daemon
  loads any pack whose minimum it meets; the example pack's survey wizard
  demonstrates the v2 surface.
- Blue Pencil web UI: editorial palette, drawn-mark confirmations, sign-off
  tally, exhaustive lifecycle states (toasts, skeletons, placeholders), richer
  content blocks (highlighted diffs, code headers with copy, table overflow,
  lightbox, expand-all), and phone-width breakpoints. The iOS client adopts
  the palette and decided-row receipts.

### Changed
- CLI ergonomics: `push --dry-run` reports every violation at once and
  `update-block` gains `--dry-run`; `outcomes --no-doc` omits the document;
  JSON decode errors carry line and column.

## [0.8.1] - 2026-07-13

### Fixed
- `install-binary.sh` reads only the plugin's own version from `plugin.json`;
  the 0.8.0 dependencies block added a second `version` key that corrupted the
  release download URL, so fresh installs got no binary.

## [0.8.0] - 2026-07-13

### Changed
- Declare the [captain-hook](https://github.com/yasyf/captain-hook) plugin as a
  dependency and attach the guard pack with `uvx --isolated`. captain-hook is
  the sole hook dispatcher, so installing cc-present now pulls it in and the
  Artifact guard fires without extra setup. Add the `yasyf/captain-hook`
  marketplace before installing cc-present.

## [0.7.0] - 2026-07-13

### Added
- Bundled capt-hook guard pack: blocks the built-in `Artifact` tool and steers
  presentation to a cc-present live board (attached at session start while the
  plugin is enabled; pinnable as `github:yasyf/cc-present@latest`).

## [0.6.1] - 2026-07-12

### Fixed
- Agent replies render under every block type in the web and iOS clients;
  previously only approval blocks showed their thread.
- The daemon rejects a reply naming a block id absent from the current
  document instead of silently accepting it.
- `cc-present reply` prints a `replied: <blockId>` confirmation on success.

## [0.6.0] - 2026-07-11

### Added
- Block packs: plugins teach the board new typed blocks. A pack is a
  directory with a `cc-present.toml` manifest, a JSON Schema per block (plus
  an interaction schema when the block is interactive), and a prebuilt JS
  bundle. The daemon discovers packs from configured dev dirs and installed
  Claude plugins — dev shadows installed, and a broken or duplicate candidate
  drops fail-soft with a reason instead of sinking the registry — validates
  every pack file against a 512 KiB cap inside an `os.Root`, and serves the
  registry at `GET /api/packs` and each pack's `dist/` files at
  `GET /packs/{pack}/{file...}`, contained to the pack root.
- `pack.interaction`, the human event for interactive pack blocks: the REST
  edge validates its payload against the block's interaction schema under the
  same 256 KiB body cap as every interaction, and the reducer folds it
  last-write-wins into `interactions.packs` without inspecting the payload's
  shape. Closed rounds snapshot pack values like decisions and inputs.
- `cc-present pack list`, printing the discovered packs, each block's dotted
  type, the reference fragment path, and the dropped candidates with reasons;
  and `cc-present pack lint <dir>`, fail-loud validation of a pack root
  (manifest, schemas, examples) that exits non-zero on the first violation.
- Single-block render mode: `/p/<subject>?block=<id>` renders one block bare
  and reports its height through the `ccPresentHeight` WebKit message
  handler — the embedding surface for native clients.
- iOS pack rendering: a pack block renders through `PackBlockWebView`, a
  content-sized WKWebView on the single-block route, so plugin blocks work on
  the phone with no Swift-side renderer.
- `cc-present pack init [--name <n>] <dir>`, scaffolding a new block pack
  from a go:embedded copy of the reference pack: 19 files renamed to the pack
  name, a generated `.gitignore`, a printed build-and-lint checklist, and a
  refusal to write into a non-empty directory.
- The `author-pack` plugin skill, walking an agent through the pack-authoring
  workflow end to end — scaffold, manifest and schemas, components against
  the host API, build and lint, register, and document — with reference pages
  for the manifest, the host API, and troubleshooting.

### Changed
- `Doc.Validate` (Go API) now takes a `doc.PackTypes`, so a document carrying
  dotted pack block types validates against the installed registry;
  `doc.NoPacks` preserves the packless behavior.

## [0.5.0] - 2026-07-10

### Fixed
- A finished round no longer leaves an empty "Round N" header and a "0/0
  decided" bar on the board. The view now derives a board phase — live,
  waiting, or closed — so between rounds a waiting panel names what comes
  next, and a closed presentation shows only its banner and read-only
  history. The close notice itself moved out of the notification strip
  (whose full-bleed layout stranded it at the window edge) and into the
  in-flow banner.

### Added
- Keyboard-first reviewing: `j`/`k` walk the decidable items, `n` jumps to
  the next undecided one, `a`/`r`/`c` decide the focused approval, `1`–`9`
  toggle choice options, `f` opens the feedback composer or focuses a
  field, `⌘/Ctrl+Enter` submits through the same confirm as the button,
  and `?` shows the shortcut reference. The submit bar gains per-item
  progress dots that jump on click.
- Lifecycle and failure states: a loading skeleton until the event replay
  catches up, error toasts when a post fails (the round stays live and
  retryable — submits are no longer applied optimistically), a pending
  "sending…" marker on feedback until its echo lands, and an in-bar armed
  confirm replacing the native dialog for undecided submits.
- The Ledger visual language: bond-paper and phosphor-ink palettes with a
  deep-teal accent, a monospace structural voice, flat rows with left
  rails that encode each block's state, a round-timeline spine, rotated
  APPROVED/REJECTED stamps, and a mono masthead. Both themes hold WCAG AA
  contrast.

### Changed
- `@cc-interact/react` 0.5.0: toasts render through the library's new
  floating `ToastStack`; the board gates its skeleton on the stream's
  `caughtUp`; failed posts surface via the mutation `onError` hook; posts
  serialize per subject via the mutation `scope` so append order matches
  action order.

## [0.4.0] - 2026-07-08

### Added
- Rounds partition the board over time. A submit on a board the agent has
  touched closes the current round: its blocks collapse into a read-only
  "Round N" group with an outcome summary (verdicts, picks, notes), and only
  blocks upserted afterward render live. A new `round` verb
  (`cc-present round [--title <t>]`) names the next round, or forces a
  boundary mid-round; after a submit it titles the round the submit already
  opened. Blocks carry forward by re-upsert — touching an old block pulls it
  into the current round while its frozen copy stays in the collapsed group.
- Inputs are fresh each round. A carried-forward field renders empty with a
  dim "last round: …" hint showing the previous entry, which also stays
  read-only inside the collapsed round. Values are stamped with the round of
  their enclosing block, not the board's current round, so an SSE echo
  replayed after an optimistic submit cannot restamp them into the new round.
- The REST plane rejects block-scoped interactions on a closed round's blocks
  (400, `block "id" belongs to closed round N`), so a stale tab cannot write
  into history. Submit stays exempt.

### Changed
- Reduced state gains `rounds` — `current`, `currentTitle`, per-block round
  stamps, and a `history` of frozen `RoundRecord`s (blocks plus that round's
  decisions, choices, inputs, and feedback; `submittedRevision` when a submit
  closed it) — and `outcomes` reports it. `InputValue` carries the round it
  was entered in. Old event logs replay unchanged: submits partition them.
- Closed rounds render through @cc-interact/react 0.4.0's `CollapsedGroup`,
  whose cooperative read-only context disables controls inside expanded
  history without `inert`, keeping "show more" clamps working. The submit bar
  tallies the current round only and shows a round chip once history exists.

## [0.3.0] - 2026-07-07

### Added
- Graphite default theme: cool neutral surfaces, a single violet-blue accent,
  and a sans display face, picked over two alternates on a live candidate
  board. The palette is one `light-dark()` token block instead of three
  duplicated copies.
- Dark-mode toggle in the doc header, cycling through system, light, and
  dark. The mode persists to localStorage and a pre-paint guard in
  `index.html` keeps a reload from flashing the wrong scheme.
- Show more clamping for long text: markdown blocks clamp at ~10 lines,
  approval thread replies at 4, and choice option bodies at 3, and only when
  the content actually overflows. Expanding an option never selects it, and a
  redrafted block returns to the collapsed state.
- Content tiers: optional single-line `card.summary`, rendered as a dim lede
  under the title, and choice `option.hint`, rendered beside the label.
  Validation rejects newlines in either, naming the block id. The present
  skill gained density rules so agents author boards that stay scannable.

### Changed
- The web UI restyled on the @cc-interact/react 0.3.0 type, spacing, radius,
  and elevation scales: elevated cards with sans semibold titles over dim
  summary ledes, selection indicators and focus rings on options, a glyphed
  segmented verdict control, in-card markdown headings demoted below card
  titles, hairline table rules, and a raised submit bar.
- Choice options are keyboard-first `role=radio`/`role=checkbox` elements with
  Enter/Space handling; a closed board drops its options from the tab order.

## [0.2.1] - 2026-07-05

### Fixed
- Diagnosable binary install: the SessionStart hook no longer discards the
  installer's output — it captures stdout and stderr to `install-binary.log`
  under the plugin root, so a failed remote install leaves a trace instead of
  nothing. The hook stays non-fatal.
- Bounded install download: `install-binary.sh`'s `curl` gained
  `--connect-timeout`/`--max-time`, so a stalled network fails fast and lands in
  the log instead of hanging the SessionStart hook.

## [0.2.0] - 2026-07-03

### Added
- Explicit replay/live gating: the SPA gates toasts on the framework's
  `caught-up` SSE marker (cc-interact v0.1.10), so a tab remount, HMR, or
  StrictMode double-mount replays history silently instead of storming
  notifications.
- Asset-store GC on close: closing an artifact deletes blobs unreferenced by
  any open subject, honoring a 15-minute mtime grace window; an idempotent
  re-upload refreshes the window so a re-referenced asset is never collected.
- Honest channel presence: `ClaudePID` now resolves the real Claude session
  process via a gopsutil ancestry walk (ported from cc-review), so
  `channel: active` means the MCP channel is attached and `pending`/`inactive`
  signal a real absence.
- `examples/quickstart-board.json`, a quickstart-sized approval board, plus
  `docs/scripts/demo.sh`, which regenerates the README demo screenshot from a
  real run of it.

### Changed
- README restructured to the front-door skeleton: brew as the one install
  path, a quickstart that drives the installed binary against the committed
  example, and internals deferred to `docs/contract.md`.

### Fixed
- The stray second LIVE pill: the library notification bar's hardcoded
  connection badge no longer renders alongside the header's own.

## [0.1.0] - 2026-07-03

### Added
- Lazy per-user daemon (`~/.cc-present`) with a per-artifact append-only event
  log in SQLite, a REST endpoint for human interactions, and an SSE stream that
  replays the log from seq 0. State is a pure reduction, with the agent
  document lane and the human interaction lane kept separate.
- Typed-block web SPA (Vite + React, embedded via `go:embed`): section, card,
  approval, choice, input, markdown, code, diff, image, table, and progress
  blocks, with a document-level Submit.
- CLI surface: `start`, `push`, `update-block`, `remove-block`, `reply`,
  `outcomes`, `close` for the agent side, plus `watch`, `status`, and `stop`
  from the cc-interact substrate.
- Claude Code plugin: the cc-present MCP channel, a SessionStart hook that
  installs the binary and records the session, and the `present` skill driving
  the loop: start, watch, reply, outcomes. The repo doubles as its own plugin
  marketplace.
- `examples/opener-board.json`, a complete sample document.

[Unreleased]: https://github.com/yasyf/cc-present/compare/v0.36.0...main
[0.36.0]: https://github.com/yasyf/cc-present/compare/v0.35.1...v0.36.0
[0.35.0]: https://github.com/yasyf/cc-present/compare/v0.34.0...v0.35.0
[0.34.0]: https://github.com/yasyf/cc-present/compare/v0.33.7...v0.34.0
[0.33.7]: https://github.com/yasyf/cc-present/compare/v0.33.6...v0.33.7
[0.33.6]: https://github.com/yasyf/cc-present/compare/v0.33.5...v0.33.6
[0.33.5]: https://github.com/yasyf/cc-present/compare/v0.33.4...v0.33.5
[0.33.4]: https://github.com/yasyf/cc-present/compare/v0.33.3...v0.33.4
[0.33.3]: https://github.com/yasyf/cc-present/compare/v0.33.2...v0.33.3
[0.33.2]: https://github.com/yasyf/cc-present/compare/v0.33.1...v0.33.2
[0.33.1]: https://github.com/yasyf/cc-present/compare/v0.33.0...v0.33.1
[0.33.0]: https://github.com/yasyf/cc-present/compare/v0.32.3...v0.33.0
[0.32.3]: https://github.com/yasyf/cc-present/compare/v0.32.2...v0.32.3
[0.32.2]: https://github.com/yasyf/cc-present/compare/v0.32.1...v0.32.2
[0.32.1]: https://github.com/yasyf/cc-present/compare/v0.32.0...v0.32.1
[0.32.0]: https://github.com/yasyf/cc-present/compare/v0.31.3...v0.32.0
[0.31.3]: https://github.com/yasyf/cc-present/compare/v0.31.2...v0.31.3
[0.31.2]: https://github.com/yasyf/cc-present/compare/v0.31.1...v0.31.2
[0.31.1]: https://github.com/yasyf/cc-present/compare/v0.30.2...v0.31.1
[0.30.2]: https://github.com/yasyf/cc-present/compare/v0.30.1...v0.30.2
[0.30.1]: https://github.com/yasyf/cc-present/compare/v0.30.0...v0.30.1
[0.30.0]: https://github.com/yasyf/cc-present/compare/v0.29.0...v0.30.0
[0.29.0]: https://github.com/yasyf/cc-present/compare/v0.28.0...v0.29.0
[0.28.0]: https://github.com/yasyf/cc-present/compare/v0.27.0...v0.28.0
[0.27.0]: https://github.com/yasyf/cc-present/compare/v0.26.0...v0.27.0
[0.24.2]: https://github.com/yasyf/cc-present/compare/v0.24.1...v0.24.2
[0.24.1]: https://github.com/yasyf/cc-present/compare/v0.24.0...v0.24.1
[0.24.0]: https://github.com/yasyf/cc-present/compare/v0.23.0...v0.24.0
[0.23.0]: https://github.com/yasyf/cc-present/compare/v0.22.0...v0.23.0
[0.22.0]: https://github.com/yasyf/cc-present/compare/v0.21.1...v0.22.0
[0.21.1]: https://github.com/yasyf/cc-present/compare/v0.20.0...v0.21.1
[0.20.0]: https://github.com/yasyf/cc-present/compare/v0.19.2...v0.20.0
[0.19.2]: https://github.com/yasyf/cc-present/compare/v0.19.0...v0.19.2
[0.19.0]: https://github.com/yasyf/cc-present/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/yasyf/cc-present/compare/v0.17.0...v0.18.0
[0.17.0]: https://github.com/yasyf/cc-present/compare/v0.16.1...v0.17.0
[0.16.1]: https://github.com/yasyf/cc-present/compare/v0.16.0...v0.16.1
[0.16.0]: https://github.com/yasyf/cc-present/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/yasyf/cc-present/compare/v0.14.2...v0.15.0
[0.14.2]: https://github.com/yasyf/cc-present/compare/v0.14.1...v0.14.2
[0.14.1]: https://github.com/yasyf/cc-present/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/yasyf/cc-present/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/yasyf/cc-present/compare/v0.12.1...v0.13.0
[0.12.1]: https://github.com/yasyf/cc-present/compare/v0.12.0...v0.12.1
[0.12.0]: https://github.com/yasyf/cc-present/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/yasyf/cc-present/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/yasyf/cc-present/compare/v0.9.4...v0.10.0
[0.9.4]: https://github.com/yasyf/cc-present/compare/v0.9.3...v0.9.4
[0.9.3]: https://github.com/yasyf/cc-present/compare/v0.9.2...v0.9.3
[0.9.2]: https://github.com/yasyf/cc-present/compare/v0.9.1...v0.9.2
[0.9.1]: https://github.com/yasyf/cc-present/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/yasyf/cc-present/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/yasyf/cc-present/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/yasyf/cc-present/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/yasyf/cc-present/compare/v0.6.1...v0.7.0
[0.6.1]: https://github.com/yasyf/cc-present/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/yasyf/cc-present/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/yasyf/cc-present/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/yasyf/cc-present/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/yasyf/cc-present/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/yasyf/cc-present/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/yasyf/cc-present/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/yasyf/cc-present/releases/tag/v0.1.0
