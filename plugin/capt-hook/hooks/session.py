from __future__ import annotations

import json
from pathlib import Path

from captain_hook import Allow, BaseHookEvent, Event, Harness, Input, on

BIN = Path(__file__).resolve().parents[2] / "bin" / "cc-present"


@on(
    Event.SessionStart,
    only_if=[Harness("pi")],
    async_=True,
    tests={
        Input(
            source="startup",
            session_id="pi-sess-1",
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-1"},
            commands={f"{BIN} session-record": ""},
        ): Allow(),
        Input(
            source="resume",
            session_id="pi-sess-2",
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-2"},
            commands={f"{BIN} session-record": ""},
        ): Allow(),
        Input(
            source="clear",
            session_id="pi-sess-3",
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-3"},
            commands={f"{BIN} session-record": ""},
        ): Allow(),
        Input(
            source="compact",
            session_id="pi-sess-4",
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-4"},
            commands={f"{BIN} session-record": ""},
        ): Allow(),
        Input(
            source="startup",
            session_id="pi-sess-5",
            env={"CAPT_HOOK_PROVIDER": "pi", "PI_SESSION_ID": "pi-sess-5"},
            commands={f"{BIN} session-record": (1, "daemon not running")},
        ): Allow(),
        Input(source="startup", session_id="claude-sess-1"): Allow(),
    },
)
def session_record(evt: BaseHookEvent) -> None:
    evt.ctx.call_cli([str(BIN), "session-record"], input=json.dumps(evt._raw), timeout=10, throw=False)
