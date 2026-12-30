# Step 2: start the artifact, share the URL, ask in Slack

Part of the `present` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/compose.md`, 2 `reference/start.md`, 3–4 `reference/events.md`, 5 `reference/rounds.md`.

## 2. Start the artifact and give the user the URL

```bash
cc-present start --session <id> --doc "$DOC"
```

It prints:

```
session: <subject-id>
url: http://127.0.0.1:<port>/p/<slug>--<hash>
tailnet: http://<magicdns-name>:<port>/p/<slug>--<hash>
channel: active|pending|inactive
```

The `tailnet:` line appears zero or more times — once per live tailnet leg, only when synckit mesh trust is active — and typically carries a different port than `url:`.

**Give the `tailnet:` URL to the user verbatim** and tell them to open it, click through the board, and press Submit when done; give `url:` only when no `tailnet:` line prints, and say it opens only on this machine. Every update carries the link; when nothing changed, send none. The `tailnet:` URL works token-free from any machine in their synckit mesh or their own untagged devices logged in as the same Tailscale user as this Mac, including phones and tablets but excluding share recipients' nodes; no `tailscale serve`, no proxying (the contract bans it). No `tailnet:` line printed → see `reference/troubleshooting.md`. By default `start` resumes this window's open artifact (across `/clear` and resume); for a living page, pass a fixed `--session <page-name>` (never the session's own id; add `--new` only if it refuses) and refresh by rewriting the file and rerunning `show`. `--new` starts a fresh artifact but refuses while this session's artifact is open, `--replace` closes that artifact and starts fresh, and a previously closed artifact forces fresh automatically. The artifact belongs to this window, not a directory — every `cc-present` command resolves it from any cwd. For an unrelated presentation pass `--replace`, or `close` the open board and pass `--new`: a resumed board keeps prior interaction state, and a reused block id inherits stale verdicts. A subagent shares this session, so its `--new` is refused rather than closing your board. To seed later instead, run `start --title "..."` now and `push "$DOC"` when the document is ready.

To preview a visually heavy board yourself — many images, diffs, or pack blocks — screenshot the live URL with the agent-browser skill and read the result. There is no CLI preview verb; the running artifact is the preview.

### Ask a question on the board and in Slack at once

When cc-slack is installed, every simple question waits on both surfaces, by
default. Write each as a card whose `id` is the question id, such as
`step-3:merge`, with the question as its `title` and one child that asks it: a
single-select `choice` of 1 to 4 answers, at most one `recommended`, an
`approval`, an `input`, or a `triage` when the pick is one verdict per row, such
as tag or remove for each device. Slack asks a triage row by row, so never fold
its rows into a few bundled answers. Add no Other answer; both surfaces draw it. An
Explain more option may stay: Slack shows its own button in its place, and a
board pick of it answers nothing and leaves the card open. Put each PR the question is about in a `pr` child, with `head` set to the
commit you ask about so the board flags a head that moves, and each
screenshot in an `image` child or an answer's `visual`.

`push`, `update-block`, and `start --doc` post the cards they write to the
Slack DM root, each as its own message, images and buttons included, link each card to
its post, and print `sent: <id> ts=<ts> <permalink>` or
`failed: <id>: <error>` for each. A card already posted is edited in place when
what Slack shows changes.

A complex or multi-part card, such as one with several questions or a
multi-select, stays on the board: set `"mirror": false` on it. Without that,
the write warns you.

`cc-present send` posts open questions a write has not, each at the DM root.
`--slack <ts|permalink>` posts in that thread instead; name it only when that
thread is the card's own question, since a card in a thread about something
else goes unseen. `--blocks a,b` sends only those cards.
`cc-present ask "$CARD"` puts one card on the board and sends it in one step,
and `--slack` takes it to another thread the same way.
The user answers wherever they are. The first answer wins, the card resolves
on both surfaces, and the session gets one cc-slack `slack.action` capture
with the answer; act on that capture, not on the board's `choice.selected`.
Never post a question card with `slack_dm_status` or `cc-slack dm-status`; cc-slack warns that the card belongs on the board.
When the user taps Explain more, answer with
`cc-present reply --block <card id> --body "<answer>"`: the reply lands on the
board and under the Slack card, opening with a link back to it.
