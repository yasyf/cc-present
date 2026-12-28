# Worked example: a pack end to end

Part of the `author-pack` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/scaffold.md`, 2 `reference/schemas.md`, 3 `reference/components.md`, 4 `reference/build.md`, 5–6 `reference/register.md`; the end-to-end walkthrough is `reference/worked-example.md`.

## Worked example, end to end

The user asks: "add a severity picker for our triage boards."

```bash
cc-present pack init --name triage triage
```

```
scaffolded pack "triage" into triage (23 files)

next steps:
  cd triage
  cc-present pack lint .   # builds dist/pack.js from source with bun, then validates
  bun run smoke

register it for local dev by adding this absolute path to packDirs in ~/.cc-present/config.json:
  /work/triage
```

Rework the scaffolded `rating` block into `severity`:

- `mv schema/rating.json schema/severity.json`, same for `schema/rating.interaction.json` and `examples/rating.json`.
- `cc-present.toml` — retitle `[blocks.rating]` to `[blocks.severity]`, point `schema`, `interaction`, and `examples` at the moved files, reword `description`.
- `schema/severity.json` — `"const": "triage.severity"` (and the `title`); the same `type` in `examples/severity.json`.
- `src/pack.tsx`: `blocks: { callout: Callout, severity: Rating, survey: Survey }`; the bare key is what the host qualifies to `triage.severity`.
- `scripts/smoke.ts` — the asserted block names become `['callout', 'severity', 'survey']`.
- `reference/blocks.md` — retitle the `triage.rating` section to `triage.severity` and describe the payload.

Build, check, register:

```bash
cd triage
cc-present pack lint .
bun run typecheck
bun run smoke
```

Add `"/work/triage"` to `packDirs` in `~/.cc-present/config.json`; within 2 seconds:

```bash
cc-present pack list
```

```
triage 0.2.0
  dir: /work/triage
  built: <source-digest>
  reference: /work/triage/reference/blocks.md
  blocks:
    triage.callout
    triage.severity (interactive)
    triage.survey (interactive)
```

Prove it composes — write a document using the new type and dry-run it:

```json
{
  "version": 1,
  "title": "Pack check",
  "blocks": [
    { "id": "sev", "type": "triage.severity", "label": "How bad is the outage?", "scale": 4 }
  ]
}
```

```bash
cc-present push --dry-run "$DOC"   # → ok
```

When the human later clicks a point, the agent receives `{"blockId":"sev","payload":{"value":3},"type":"pack.interaction"}`. To ship, commit the pack source and `bun.lock` at the plugin's `.claude/components/`; discovery builds `dist/`.
