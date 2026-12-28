# Step 3: components

Part of the `author-pack` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/scaffold.md`, 2 `reference/schemas.md`, 3 `reference/components.md`, 4 `reference/build.md`, 5–6 `reference/register.md`; the end-to-end walkthrough is `reference/worked-example.md`.

## 3. Components

Components import `react` normally; the vite config aliases `react` and `react/jsx-runtime` to the `src/host/` shims, which re-export the host page's single React instance from `window.CcPresent`. **Never bundle React.** The aliases are the mechanism, and `external`/`output.globals` don't work for browser ESM. The entry's default export registers the blocks:

```tsx
export default {
  hostApi: 1,
  blocks: { callout: Callout, rating: Rating, survey: Survey },
};
```

The host qualifies those bare names with your manifest's pack name and calls each component with `{block, value, submit, disabled, context}`. The full host surface, the prop semantics, and the interaction wire: `reference/host-api.md`. The rules that matter most:

- Render read-only when `disabled` — the artifact is closed or the block's round is over; `context` (`{closed, roundOver, round}`) says which.
- Theme with `ui.tokens`, the host's frozen map of theme-variable references, via the scaffold's `src/host/present.ts` wrappers (`tokens().text`, `tokens().surface`, `tokens().accent`, …), so the block matches light and dark boards. The token names are the contract; never hand-write a raw palette variable.
- Never put an `asset:` URI in a pack field: the garbage collector's reference walk can't see pack-defined fields, so the bytes get deleted. Use `/packs/<pack>/dist/…`, `https:`, or `data:` URLs.
- Blocks also render full-bleed in single-block mode (the iOS webview) — don't assume board chrome around you.
- In focus mode an interactive block is its own step, your component the card's body — the host reserves no gestures over it: `reference/host-api.md` § Focus mode.

Host API 1 includes three interactivity helpers, all wrapped by `src/host/present.ts`: `toast({kind, text})` raises a shell toast at commit moments; `usePackState(key, initial)` holds per-tab draft state that survives focus-deck navigation and agent re-upserts (it dies on reload and never enters the event log); and the `context` prop above decomposes `disabled`. A multi-control block declares one object interaction schema and each control submits the merged payload — `submit({...(value ?? {}), field})`. The scaffolded survey block exercises all of it. Both the manifest's `host_api` and the bundle export's `hostApi` must be exactly `1`: `reference/host-api.md` § Versioning.
