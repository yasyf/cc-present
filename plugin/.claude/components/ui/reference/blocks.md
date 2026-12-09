# ui pack blocks

The `ui` pack renders a [cc-ui](https://github.com/yasyf/cc-ui) page document
inside a board via the `<cc-page>` custom element from the `cc-ui` v0.3.0 package.

`ui.page` is interactive and optional: clicks on decision options, batch
approvals, inline ask forms, and named inputs forward back to the session as
`pack.interaction` events, while a read-only page still lets the board read
"All answered".

## ui.page

A cc-ui page document. Top-level fields match `cc-ui`'s `page.schema.json`
directly, plus optional `rows` for scope-backed blocks (`waits`, `cards`,
`approve`, `tasks`, `live`, `progress`, `stack`, `staging`, `path`, `timeline`,
`metrics`, `cost`, `diff`, `run`) and `headless` to omit `<cc-page>`'s `<h1>`.

| Field | Type | Required | Notes |
|-------|------|----------|-------|
| `title` | string | yes | Page heading (1 to 150 chars). |
| `summary` | string | no | Intro sentence under the heading. |
| `glance` | object | no | Status banner: `{tone, status, next, changed?, why?}` (`tone`: `plain`, `good`, `warn`, `bad`). |
| `blocks` | array | yes | One or more cc-ui blocks (`text`, `story`, `callout`, `risk`, `compare`, `before_after`, `table`, `options`, `status`, `change`, `visual`, `diagram`, `graph`, `chart`, `code`, `diff`, `tasks`, `waits`, `approve`, `cards`, `live`, `progress`, `stack`, `staging`, `path`, `timeline`, `metrics`, `cost`, `run`, `custom`). |
| `rows` | object | no | Optional scope-to-rows map assigned to `<cc-page>.rows` for queue and live blocks. |
| `headless` | boolean | no | Sets the `headless` attribute on `<cc-page>` so the enclosing card supplies the heading. |

An `options` block renders clickable choice buttons when `card` is set. A
`diagram` block renders an interactive `arch/v1` map directly when `arch` is
supplied inline.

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
