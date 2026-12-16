# ui pack blocks

The `ui` pack renders a [cc-ui](https://github.com/yasyf/cc-ui) page document
via the `<cc-page>` custom element from the `cc-ui` v0.6.1 package.

To show a bare cc-ui page file (`title`, `glance`, `blocks`, omitting `type`)
directly, run `cc-present show <file.json>`. It opens a standalone page when
nothing is open and replaces an open shown page or display page in place. Over
an open decision board, it appends a `ui.page` block without disturbing
verdicts or the round in progress, and repeat runs on the same file update that
block in place. The command prints `url:` and `tailnet:` lines like `start`.

`ui.page` is interactive and optional: clicks on decision and PR card options,
inline ask forms, and named inputs forward back to the session as
`pack.interaction` events, while a read-only page still lets the board read
"All answered".

## ui.page

A cc-ui page document. Top-level fields match `cc-ui`'s `page.schema.json`
directly, plus optional `rows` for scope-backed blocks (`cards`, `tasks`,
`live`, `progress`, `path`, `timeline`, `diff`, `run`, `custom`) and `headless`
to omit `<cc-page>`'s `<h1>`.

| Field | Type | Required | Notes |
|-------|------|----------|-------|
| `title` | string | yes | Page heading (1 to 150 chars). |
| `summary` | string | no | Intro sentence under the heading. |
| `glance` | object | no | Status banner: `{tone, status, next, changed?, why?}` (`tone`: `plain`, `info`, `good`, `warn`, `bad`). |
| `blocks` | array | yes | One or more cc-ui blocks (`text`, `story`, `callout`, `risk`, `compare`, `before_after`, `table`, `options`, `status`, `change`, `diagram`, `chart`, `code`, `diff`, `video`, `image`, `tasks`, `cards`, `live`, `progress`, `path`, `timeline`, `run`, `custom`). |
| `rows` | object | no | Optional scope-to-rows map assigned to `<cc-page>.rows` for queue and live blocks. |
| `headless` | boolean | no | Sets the `headless` attribute on `<cc-page>` so the enclosing card supplies the heading. |

An `options` block renders clickable choice buttons when `card` is set. A PR
card shows only the `options` its row carries, with no built-in Approve or Hold.
A `diagram` block takes either an inline `arch/v1` document, drawn as an
interactive map, or Mermaid or DOT `source` with `format` (`mermaid`, the
default, or `dot`). The board draws Mermaid source with the same renderer as
its own `diagram` block; DOT source shows as a code block.

### Local media

Local file paths in `video` (`src`, `poster`), `image` (`src`), `before_after`
image pairs (`before.src`, `after.src`), `path`/`progress` step images
(`steps[].image.src`), `change.media`, and `rows.*.prs[].media`
are read by `show`, `push`, `update-block`, and `start --doc`, stored
content-addressed on the daemon, and rewritten to `asset:<sha256>`. The pack
resolves `asset:` refs to `/assets/<sha256>` at render time and preserves the
page `?token=` off loopback.

- **Caps:** 5 MiB for images; 50 MiB for video (`video/*`, including MP4, M4V,
  QuickTime, and WebM). The daemon serves stored assets with byte-range
  requests (`Accept-Ranges: bytes` / `206 Partial Content`) so video seeking
  works.
- **Validation:** `show` and `push --dry-run` check missing files, size caps,
  and sniffed media types offline, reporting every schema and media violation
  at once before touching the daemon.
- **Passthrough:** `https://`, `http://`, `asset:`, and `data:` URLs are left
  as written.

```json
{
  "id": "rollout-page",
  "type": "ui.page",
  "title": "Queue worker rollout",
  "blocks": [
    {
      "kind": "options",
      "card": "rollout-strategy",
      "title": "How should we roll out the queue worker?",
      "recommended": "Canary 10%",
      "options": [
        { "label": "Canary 10%", "detail": "Route 10% for 24h, then ramp." },
        { "label": "Full cutover", "detail": "Flip 100% in the maintenance window." }
      ]
    }
  ]
}
```

**Interaction:** `<cc-page>` events `cc-answer`, `cc-answers`, `cc-ask`, and
`cc-input` are forwarded as `pack.interaction`. Because `pack.interaction` is
last-write-wins per block, the payload carries both the event that just fired
(`last`) and the accumulated state across the page (`answers`, `asks`,
`inputs`):

```json
{
  "last": { "type": "cc-answer", "card": "rollout-strategy", "label": "Canary 10%" },
  "answers": {
    "rollout-strategy": { "label": "Canary 10%" }
  }
}
```

- `last`: `{type: "cc-answer", card, label, head?, fromCustom?}`, `{type: "cc-answers", picks: [{card, label}], fromCustom?}`, `{type: "cc-ask", text, about?, fromCustom?}`, or `{type: "cc-input", name, value, blockId?}`.
- `answers`: map of `card` to `{label, head?, fromCustom?}` from `cc-answer` and `cc-answers`.
- `asks`: list of `{text, about?, fromCustom?}` from `cc-ask`.
- `inputs`: map of `name` to `{value, blockId?}` from `cc-input`.
