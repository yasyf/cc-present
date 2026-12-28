# Cursor IDE, Cloud Agents, and cursor-agent

Part of the `present` skill. `reference/…` paths are relative to the skill directory. Steps: 1 `reference/compose.md`, 2 `reference/start.md`, 3–4 `reference/events.md`, 5 `reference/rounds.md`.

## Cursor IDE & Cloud Agents

When running in **Cursor IDE**, **Cursor Cloud Agents**, or **`cursor-agent`**, route by interactivity:

- **Read-only deliverables → Cursor Canvas (`WriteCanvas`).** Static reports, comparisons, timelines, diagrams, architecture maps, or any artifact that would otherwise use the read-only `display.*` pack (`display.page`, `display.compare`, `display.timeline`, `display.sequence`, `display.artifact`, `display.system`) belong in **Cursor Canvas** via `WriteCanvas`, not `cc-present` and never a raw `.html` file.
- **Interactive multi-round boards → `cc-present`.** Whenever the human needs to approve, reject, pick options, triage rows, or leave inline feedback across rounds:
  - **Cursor IDE:** Use present_start, present_push, present_update_block, present_reply, present_outcomes, and present_close to drive interactive multi-round approval boards. On Cursor IDE, boards render inline in chat via the MCP App UI resource (ui://cc-present/board/<id>) with full custom pack support (window.CcPresent v1). (`present_start` opens the MCP App; workspace packs under `.claude/components/` and `.cursor/components/` work with zero rewrite.) Every human click persists directly into the shared cc-interact SQLite event log via app-initiated present_interact calls, keeping browser, iOS, and Slack mirrors in sync. Clicking Submit prefills the composer via `ui/message`.
  - **Cursor Cloud Agents:** run `cc-present start` / `cc-present mcp` alongside the daemon + Slack DM mirror / forwarded port. `CursorCloudSteerSink` (wired automatically in `cc-present mcp`, or standalone via `cc-present steer`) reads `bcId` from `CURSOR_AGENT_SOCKET` (`/run/cursor/api.sock` `GET /v1/meta-data/agent/id`) and delivers `submit` and actionable feedback via `POST /v1/agents/{bcId}/runs` (`delivery: "steer"`).
- **Session ID resolution (all surfaces):** `--session` → `$CC_PRESENT_SESSION_ID` → host session env (`$PI_SESSION_ID`, `$GROK_SESSION_ID`, or the host's own session var) → `CURSOR_AGENT_SOCKET` `agent/id` → workspace-scoped active board.
