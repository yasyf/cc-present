---
name: author-pack
description: Author a block pack, custom block types for cc-present boards, shipped as React components declared by JSON Schemas and one bundle built from source. Use when the user wants a new block type for cc-present, a custom component or custom block on a board, asks to author, build, or write a block pack, or wants to extend cc-present's blocks beyond the built-ins.
---

# /author-pack

You are authoring a block pack: custom block types the cc-present SPA loads at runtime. A pack is one directory: a TOML manifest (`cc-present.toml`), a JSON Schema per block, and one ES-module bundle of React components built from source. Each block gets a dotted wire type, `<pack>.<name>`, that composes on a board like any built-in. Author a pack when the built-in blocks can't render what a board needs. *Using* installed packs on a board is the `present` skill's job (its `reference/blocks.md` § Pack blocks); don't re-teach composition here.

Invoke it as bare `cc-present`; Claude Code (≥ 2.1.91) puts the plugin's `bin/` on the Bash tool PATH. If the command isn't found or resolves to a stale version, use the absolute path `"${CLAUDE_PLUGIN_ROOT}/bin/cc-present"` (see the present skill's `reference/troubleshooting.md`), which resolves and caches the version-exact binary via binrun on its first call. Building from source needs `bun` wherever the pack is discovered, on PATH or in the mise shims (`reference/manifest.md` § Building from source).

## Hard rules

- **Never bundle React.** Import `react` normally; the scaffold's vite aliases point it at the `src/host/` shims.
- Pin each block schema's `type` to a `const` and set `additionalProperties: false`; keep the `interaction` schema just as strict.
- Render read-only when `disabled`.
- Theme only through `ui.tokens` via `src/host/present.ts`; never hand-write a raw palette variable.
- Never put an `asset:` URI in a pack field; use `/packs/<pack>/dist/…`, `https:`, or `data:` URLs.
- Manifest `host_api` and the bundle export's `hostApi` are both exactly `1`.

## The loop

| Step | Command | Read before you do it |
|---|---|---|
| 1. Scaffold | `cc-present pack init --name <pack> <dir>` | `reference/scaffold.md` |
| 2. Manifest and schemas | edit `cc-present.toml` and `schema/` | `reference/schemas.md`; fields in `reference/manifest.md` |
| 3. Components | edit `src/`, default export `{ hostApi: 1, blocks }` | `reference/components.md`; props in `reference/host-api.md` |
| 4. Build and check | `cc-present pack lint .`, `bun run typecheck`, `bun run smoke` | `reference/build.md` |
| 5. Register and verify | add the pack root to `packDirs` in `~/.cc-present/config.json`, then `cc-present pack list` and `cc-present push --dry-run "$DOC"` | `reference/register.md` |
| 6. Document for agents | fill in the pack's own `reference/blocks.md` | `reference/register.md` |

## When to read what

Read a file only when its condition applies.

- Creating a pack, the pack name rules, or the scaffold's file layout → `reference/scaffold.md`.
- Writing `cc-present.toml`, a block schema, an `interaction` schema, or `optional = true` → `reference/schemas.md`.
- Writing components, the entry's default export, `disabled` and `context`, theming, asset URLs, single-block or focus mode, `toast`, `usePackState`, or a multi-control block → `reference/components.md`.
- Running `pack lint`, `typecheck`, or `smoke`, or reading a clean lint line → `reference/build.md`.
- `packDirs` and the dev loop, a rebuild not showing, shipping in a plugin's `.claude/components/`, `pack list` output, or the pack's own `reference/blocks.md` → `reference/register.md`.
- A whole pack from request to dry-run, renaming a scaffolded block → `reference/worked-example.md`.
- Anything red → `reference/troubleshooting.md`.

## Reference

- `reference/manifest.md` — every manifest field, exact validation errors and drop reasons, discovery tiers, conflict rules, size caps, path containment.
- `reference/host-api.md` — the `window.CcPresent` surface, the react shims, component props, the `pack.interaction` wire, serving, single-block mode.
- `reference/troubleshooting.md` — symptom-first fixes: lint failures, dropped packs, stale bundles, rejected interactions.
- https://github.com/yasyf/cc-present — the full wire contract and the reference pack's source.
- `reference/scaffold.md`, `reference/schemas.md`, `reference/components.md`, `reference/build.md`, `reference/register.md`, `reference/worked-example.md` — the full text of each step and the worked example, read per "When to read what".
