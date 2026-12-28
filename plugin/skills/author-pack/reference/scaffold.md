# Step 1: scaffold the pack

Part of the `author-pack` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/scaffold.md`, 2 `reference/schemas.md`, 3 `reference/components.md`, 4 `reference/build.md`, 5–6 `reference/register.md`; the end-to-end walkthrough is `reference/worked-example.md`.

## 1. Scaffold

```bash
cc-present pack init --name <pack> <dir>
```

Offline, no daemon. `--name` defaults to the target directory's basename, and the command refuses a non-empty directory. It writes 23 files: a working pack with one content block (`<pack>.callout`) and two interactive blocks (`<pack>.rating`, plus the two-step `<pack>.survey` wizard that exercises the hostApi 1 helpers), renamed to your pack throughout, plus a `.gitignore` that ignores `node_modules/` and `dist/`.

The name must match `^[a-z][a-z0-9-]*$` and run at most 32 characters. It becomes the `<pack>.` half of every block type; built-in types never contain a dot, so the dotted namespace belongs to packs permanently.

```
my-pack/
├── cc-present.toml      # the manifest
├── schema/              # one JSON Schema per block, plus interaction schemas
├── examples/            # one example block object per block
├── src/
│   ├── pack.tsx         # bundle entry: default export { hostApi: 1, blocks }
│   ├── host/            # react shims + window.CcPresent typings — keep verbatim
│   └── *.tsx            # your components
├── reference/blocks.md  # what a consuming agent reads to compose your blocks
├── scripts/smoke.ts     # bundle self-test
├── vite.config.ts       # lib-mode build with the react aliases
├── package.json / tsconfig.json / .gitignore
```
