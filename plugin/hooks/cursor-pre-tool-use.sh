#!/usr/bin/env bash
set -uo pipefail

# Cursor preToolUse hook:
# 1. Block piped `cc-present watch` commands in Shell calls (buffers events).
# 2. Guide ad-hoc standalone HTML presentation/board writes to Cursor Canvas
#    (WriteCanvas) for read-only deliverables or cc-present for interactive boards.
python3 -I -c '
import json, os, pathlib, re, shlex, sys

raw = sys.stdin.read().strip()
try:
    payload = json.loads(raw) if raw else {}
except Exception:
    payload = {}

tool = str(payload.get("tool_name") or payload.get("tool") or "")
tool_input = payload.get("tool_input") or {}
if isinstance(tool_input, str):
    try:
        tool_input = json.loads(tool_input)
    except Exception:
        tool_input = {}
if not isinstance(tool_input, dict):
    tool_input = {}

def emit(obj):
    sys.stdout.write(json.dumps(obj) + "\n")

if tool in ("Shell", "Bash"):
    cmd = str(tool_input.get("command") or "")
    if "cc-present" in cmd and "watch" in cmd and "|" in cmd and "ccx:raw" not in cmd and "CAPT_HOOK_CCX_RAW=1" not in cmd:
        segments = [s.strip() for s in cmd.split("|")]
        for seg in segments[:-1]:
            try:
                toks = shlex.split(seg)
            except ValueError:
                toks = seg.split()
            for i, tok in enumerate(toks):
                if pathlib.PurePosixPath(tok).name == "cc-present" and i + 1 < len(toks) and toks[i + 1] == "watch":
                    emit({
                        "permission": "deny",
                        "user_message": "A pipe after `cc-present watch` buffers board events.",
                        "agent_message": (
                            "A pipe after `cc-present watch` holds each board event until the next one arrives. "
                            "Run `cc-present watch` bare, or prefer the `present_outcomes` MCP tool / inline MCP App on Cursor."
                        ),
                    })
                    raise SystemExit(0)

if tool == "Write":
    path = str(tool_input.get("file_path") or tool_input.get("path") or "")
    lower = path.lower()
    if lower.endswith((".html", ".htm")):
        p = pathlib.PurePosixPath(path.replace("\\", "/"))
        parts = {part.lower() for part in p.parts}
        app_dirs = {"src", "web", "public", "dist", "templates", "views", "fixtures", "testdata", "examples", "node_modules", "tests", "__tests__"}
        name = p.name.lower()
        ad_hoc_names = ("board", "report", "review", "approval", "summary", "present", "decision", "proposal", "compare", "dashboard", "demo", "artifact")
        in_scratch = bool(parts & {"tmp", ".scratch", ".cursor", "scratch"}) or lower.startswith("/tmp/")
        looks_ad_hoc = name != "index.html" and not (parts & app_dirs) and (in_scratch or any(k in name for k in ad_hoc_names))
        if looks_ad_hoc:
            emit({
                "permission": "allow",
                "additional_context": (
                    "Avoid writing raw standalone HTML for presentations in Cursor: "
                    "use Cursor Canvas (`WriteCanvas`) for read-only reports, comparisons, diagrams, or static deliverables, "
                    "and use `cc-present` (`present_start` MCP tool / `cc-present start`) for interactive multi-round approval boards."
                ),
            })
            raise SystemExit(0)

emit({"permission": "allow"})
'
