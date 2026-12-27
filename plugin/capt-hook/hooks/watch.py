from __future__ import annotations

from itertools import pairwise
from pathlib import PurePosixPath

from captain_hook import (
    Allow,
    Annotated,
    BaseHookEvent,
    Block,
    Cmd,
    CustomCondition,
    Event,
    Harness,
    HookResult,
    Input,
    Tool,
    on,
)

_PI = Harness("pi")
_CURSOR = Harness("cursor")


class PipesWatch(CustomCondition):
    def check(self, evt: BaseHookEvent) -> bool:
        if (cmd := Cmd.parse(evt.input.raw.get("command", ""))) is None:
            return False
        stages = [call for call in cmd.calls() if call.occurrence.nesting == 0]
        return any(
            PurePosixPath(stage.name).name == "cc-present"
            and stage.args[:1] == ("watch",)
            and after.occurrence.prev_op == "|"
            for stage, after in pairwise(stages)
        )


def _session_env(evt: BaseHookEvent) -> str:
    if _PI.check(evt):
        return "PI_SESSION_ID"
    if _CURSOR.check(evt):
        return "CC_PRESENT_SESSION_ID"
    return "CLAUDE_CODE_SESSION_ID"


@on(
    Event.PreToolUse,
    only_if=[Tool("Monitor", "Bash", "Shell"), PipesWatch()],
    skip_if=[Annotated("raw")],
    skip_planning_agents=False,
    tests={
        Input(
            tool="Monitor",
            command="cc-present watch --session \"$CLAUDE_CODE_SESSION_ID\" 2>&1 | grep --line-buffered -v 'dropped pack'",
        ): Block(pattern=r"CLAUDE_CODE_SESSION_ID.*bare"),
        Input(
            tool="Bash",
            command='"${CLAUDE_PLUGIN_ROOT}/bin/cc-present" watch --session s --once | jq .type',
        ): Block(pattern="bare"),
        Input(
            tool="Shell",
            command="cc-present watch --session s | jq .type",
        ): Block(pattern="bare"),
        Input(
            tool="Bash",
            command='cc-present watch --session "$PI_SESSION_ID" | jq .type',
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-1"},
        ): Block(pattern=r"PI_SESSION_ID.*bare"),
        Input(
            tool="Monitor",
            command='cc-present watch --session "$PI_SESSION_ID" 2>&1 | grep -v noise',
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-1"},
        ): Block(pattern=r"PI_SESSION_ID.*bare"),
        Input(
            tool="Shell",
            command='cc-present watch --session "$CC_PRESENT_SESSION_ID" | jq .type',
            env={"CAPT_HOOK_PROVIDER": "cursor"},
        ): Block(pattern=r"CC_PRESENT_SESSION_ID.*bare"),
        Input(tool="Monitor", command='cc-present watch --session "$CLAUDE_CODE_SESSION_ID"'): Allow(),
        Input(tool="Monitor", command='cc-present watch --session "$CLAUDE_CODE_SESSION_ID" 2>/dev/null'): Allow(),
        Input(
            tool="Bash",
            command='cc-present watch --session "$PI_SESSION_ID"',
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-1"},
        ): Allow(),
        Input(
            tool="Monitor",
            command='cc-present watch --session "$PI_SESSION_ID"',
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-1"},
        ): Allow(),
        Input(
            tool="Bash",
            command='cc-present watch --session "$PI_SESSION_ID" | jq .type  # ccx:raw',
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-1"},
        ): Allow(),
        Input(tool="Shell", command="cc-present watch --session s"): Allow(),
        Input(tool="Bash", command="cc-present outcomes --new | jq ."): Allow(),
        Input(tool="Bash", command="cc-present watch --session s --once | grep -v x  # ccx:raw"): Allow(),
    },
)
def block_piped_watch(evt: BaseHookEvent) -> HookResult:
    env_var = _session_env(evt)
    return evt.block(
        "A pipe after `cc-present watch` holds each board event until the next one arrives. "
        f'Run `cc-present watch --session "${env_var}"` bare; `CAPT_HOOK_CCX_RAW=1` skips this check.'
    )
