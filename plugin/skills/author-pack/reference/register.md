# Steps 5–6: register, verify, and document

Part of the `author-pack` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/scaffold.md`, 2 `reference/schemas.md`, 3 `reference/components.md`, 4 `reference/build.md`, 5–6 `reference/register.md`; the end-to-end walkthrough is `reference/worked-example.md`.

## 5. Register and verify

**Dev loop.** Add the pack root's absolute path to `packDirs` in `~/.cc-present/config.json` (`pack init` prints the exact path to add). The daemon re-scans on access after a 2-second TTL; a source pack appears after its background build completes and a re-scan picks it up. No restart is needed. A dev pack shadows an installed plugin pack of the same name, so you can iterate on a pack you've already shipped. Two rebuild caveats: the SPA imports a bundle once per page, so reload the tab; and bundle URLs are cached immutably keyed on the manifest `version`, so bump `version` (or hard-reload) to see a rebuild.

**Ship.** Put the pack source at `.claude/components/` in your Claude plugin. That directory is the pack root (`.claude/components/cc-present.toml`); a plugin with several packs puts each in its own subdirectory, `.claude/components/<pack>/`. Discovery builds missing or stale source bundles inside the plugin's install directory, so `dist/` can stay ignored. Commit the `bun.lock` the first build writes so later builds install the same versions. `bun` must be available where the plugin is installed.

**Verify** either way:

```bash
cc-present pack list
```

Per pack it prints the name and version, the directory, the reference fragment's absolute path, and each block's dotted type with an `(interactive)` marker. A `built:` line shows the first 12 hex characters of the recorded source digest when present. `dropped:` lists every skipped candidate with its reason, indenting multi-line reasons under its directory. Then `push --dry-run` a document that uses the dotted type; an uninstalled type fails with `pack block type "<pack>.<name>" is not installed`; a validating one prints `ok`.

## 6. Document for agents

Fill in the pack's own `reference/blocks.md` — the file the manifest's `reference` field names. `pack list` prints its absolute path next to your pack, and it is what a consuming agent reads before composing your blocks. Keep the scaffold's format: one section per block with a field table (name, type, required, notes) and one JSON example, plus a line saying what the interaction payload means.
