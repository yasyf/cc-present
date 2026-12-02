#!/usr/bin/env bash
set -uo pipefail

# Cursor sessionStart hook: export conversation_id as CC_PRESENT_SESSION_ID so
# Shell invocations of cc-present share the same active board as cc-present mcp.
python3 -I -c '
import json, sys

raw = sys.stdin.read().strip()
try:
    payload = json.loads(raw) if raw else {}
except Exception:
    payload = {}

conv = str(payload.get("conversation_id") or payload.get("session_id") or "").strip()
out = {"continue": True}
if conv:
    out["env"] = {"CC_PRESENT_SESSION_ID": conv}
sys.stdout.write(json.dumps(out) + "\n")
'
