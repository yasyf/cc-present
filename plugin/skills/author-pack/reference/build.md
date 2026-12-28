# Step 4: build and check

Part of the `author-pack` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/scaffold.md`, 2 `reference/schemas.md`, 3 `reference/components.md`, 4 `reference/build.md`, 5–6 `reference/register.md`; the end-to-end walkthrough is `reference/worked-example.md`.

## 4. Build and check

```bash
cc-present pack lint .
bun run typecheck
bun run smoke
```

`pack lint` builds a missing or stale source bundle with `bun`, then runs discovery's own fail-loud checks (strict manifest, `host_api`, declared files present, schemas compiling) plus one discovery skips: every declared example must validate against its block schema. A clean lint prints exactly one line, `ok: <pack> <version> (N blocks)`. A fresh scaffold lints without a manual build. `bun run build` also produces the bundle; `smoke` needs that bundle, so run it after lint or a manual build. `smoke` asserts the scaffolded block names; update `scripts/smoke.ts` when you rename or add blocks. Anything else red: `reference/troubleshooting.md`.
