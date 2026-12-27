from __future__ import annotations

from pathlib import PurePosixPath

from captain_hook import (
    Allow,
    BaseHookEvent,
    CustomCondition,
    Event,
    Harness,
    HookResult,
    Input,
    Tool,
    Warn,
    on,
)

_PI = Harness("pi")

_APP_DIRS = frozenset(
    {
        "src",
        "web",
        "public",
        "dist",
        "templates",
        "views",
        "fixtures",
        "testdata",
        "examples",
        "node_modules",
        "tests",
        "__tests__",
    }
)
_SCRATCH_DIRS = frozenset({"tmp", ".scratch", ".cursor", "scratch"})
_PRESENTATION_TOKENS = (
    "board",
    "report",
    "review",
    "approval",
    "summary",
    "present",
    "decision",
    "proposal",
    "compare",
    "dashboard",
    "demo",
    "artifact",
)


class AdHocPresentationHTML(CustomCondition):
    def check(self, evt: BaseHookEvent) -> bool:
        raw_path = str(evt.input.raw.get("file_path") or evt.input.raw.get("path") or "")
        lower = raw_path.lower()
        if not lower.endswith((".html", ".htm")):
            return False
        path = PurePosixPath(raw_path.replace("\\", "/"))
        name = path.name.lower()
        if name == "index.html":
            return False
        parts = {part.lower() for part in path.parts}
        if parts & _APP_DIRS:
            return False
        if (parts & _SCRATCH_DIRS) or lower.startswith("/tmp/"):
            return True
        return any(tok in name for tok in _PRESENTATION_TOKENS)


@on(
    Event.PreToolUse,
    only_if=[Tool("Write"), AdHocPresentationHTML()],
    max_fires=1,
    tests={
        Input(tool="Write", tool_input={"file_path": "/tmp/approval-board.html"}): Warn(pattern="WriteCanvas"),
        Input(tool="Write", tool_input={"file_path": "architecture-report.html"}): Warn(pattern="cc-present"),
        Input(
            tool="Write",
            tool_input={"file_path": "/tmp/approval-board.html"},
            env={"CAPT_HOOK_PROVIDER": "cursor"},
        ): Warn(pattern="WriteCanvas"),
        Input(
            tool="Write",
            tool_input={"file_path": "/tmp/approval-board.html"},
            env={"CAPT_HOOK_PROVIDER": "pi"},
        ): Warn(pattern=r"present_start.*cc-present show"),
        Input(
            tool="Write",
            tool_input={"path": "architecture-report.html"},
            env={"CAPT_HOOK_PROVIDER": "pi"},
        ): Warn(pattern="present_start"),
        Input(
            tool="Write",
            tool_input={"file_path": "web/src/index.html"},
            env={"CAPT_HOOK_PROVIDER": "pi"},
        ): Allow(),
        Input(
            tool="Read",
            file="architecture-report.html",
            env={"CAPT_HOOK_PROVIDER": "pi"},
        ): Allow(),
        Input(tool="Write", tool_input={"file_path": "web/src/index.html"}): Allow(),
        Input(tool="Write", tool_input={"file_path": "public/report.html"}): Allow(),
        Input(tool="Write", tool_input={"file_path": "index.html"}): Allow(),
        Input(tool="Read", file="architecture-report.html"): Allow(),
    },
)
def guide_canvas_or_present(evt: BaseHookEvent) -> HookResult:
    if _PI.check(evt):
        return evt.context(
            "Avoid writing ad-hoc standalone HTML for presentations. "
            "Use `cc-present` (`present_start` or `cc-present start` for interactive boards, `cc-present show` for static pages)."
        )
    return evt.context(
        "Avoid writing ad-hoc standalone HTML for presentations: "
        "route read-only reports, summaries, comparisons, and static visual deliverables to Cursor Canvas (`WriteCanvas`), "
        "and route interactive multi-round approval boards or choices to `cc-present` (`present_start` MCP tool or `cc-present start`)."
    )
