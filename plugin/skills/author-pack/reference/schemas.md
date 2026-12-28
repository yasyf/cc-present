# Step 2: manifest and schemas

Part of the `author-pack` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/scaffold.md`, 2 `reference/schemas.md`, 3 `reference/components.md`, 4 `reference/build.md`, 5–6 `reference/register.md`; the end-to-end walkthrough is `reference/worked-example.md`.

## 2. Manifest and schemas

In `cc-present.toml`: `name`, `version`, `entry` (the bundle path, under `dist/`), and one `[blocks.<name>]` table per block, each pointing at its schema, an optional `interaction` schema, and at least one `examples` entry. The `interaction` schema's presence is what marks a block interactive; add `optional = true` when answering it is never required, and the submit tally on web and iOS skips the block. Field-by-field rules, every exact validation error, and the discovery and conflict rules: `reference/manifest.md`.

Each block schema validates the whole block object — `id` and `type` included — as Draft 2020-12, with every external `$ref` rejected. Pin `type` to a `const` and set `additionalProperties: false` so `pack lint` catches a typoed field instead of passing it through:

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["id", "type", "label"],
  "additionalProperties": false,
  "properties": {
    "id": { "type": "string", "minLength": 1 },
    "type": { "const": "my-pack.rating" },
    "label": { "type": "string", "minLength": 1 }
  }
}
```

An interactive block's `interaction` schema describes the payload a human submits. It is enforced at the REST edge on every click, so keep it just as strict.
