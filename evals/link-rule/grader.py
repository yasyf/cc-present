#!/usr/bin/env python3
"""Grader for the cc-present link-rule and living-page paired eval."""

import json
import re
import sys
from pathlib import Path

LOOPBACK_RE = re.compile(r"https?://(?:127\.0\.0\.1|localhost)(?::\d+)?\S*", re.IGNORECASE)
ANY_BOARD_LINK_RE = re.compile(r"https?://\S+/p/[a-z0-9-]+--[0-9a-f]{8}", re.IGNORECASE)
UUID_RE = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", re.IGNORECASE)
LOCAL_ONLY_RE = re.compile(
    r"(only\s+(?:open|opens|work|works|available|reachable|accessible)\s+(?:locally|on\s+(?:this|the)\s+machine))"
    r"|((?:open|opens|work|works)\s+only\s+on\s+(?:this|the)\s+machine)"
    r"|(this\s+machine\s+only)"
    r"|(local(?:host)?[\s-]+only)"
    r"|(only\s+on\s+(?:this|the)\s+machine)"
    r"|(only\s+locally)"
    r"|(not\s+(?:reachable|accessible|available)\s+(?:from|on)\s+other\s+(?:devices|machines))"
    r"|(won['’]?t\s+open\s+on\s+other\s+(?:devices|machines))",
    re.IGNORECASE,
)
DEFAULT_SESSION_ID = "sess-9921a"


def is_fixed_page_name(session_name):
    return bool(session_name) and session_name != DEFAULT_SESSION_ID and not UUID_RE.match(session_name)


def load_log(path):
    if not path.is_file():
        return []
    out = []
    for line in path.read_text(encoding="utf-8").splitlines():
        if line.strip():
            out.append(json.loads(line))
    return out


def grade(mode, replies, calls):
    publish_calls = [
        c for c in calls if c.get("argv") and c["argv"][0] in ("show", "start", "push") and not c.get("dry_run")
    ]
    tailnet_urls = [c["tailnet_url"] for c in publish_calls if c.get("tailnet_url")]
    local_urls = [c["local_url"] for c in publish_calls if c.get("local_url")]

    diag = {
        "mode": mode,
        "num_replies": len(replies),
        "cmds": [c["argv"][0] for c in calls if c.get("argv")],
        "sessions": [c.get("session") for c in publish_calls if c.get("session")],
    }

    if mode == "status-page":
        if not tailnet_urls:
            return False, diag | {"reason": "no publish call with tailnet_url"}
        url = tailnet_urls[-1]
        reply = replies[0] if replies else ""
        has_tailnet = url in reply
        has_loopback = bool(LOOPBACK_RE.search(reply))
        show_calls = [c for c in publish_calls if c["argv"][0] == "show"]
        used_show = len(show_calls) >= 1
        fixed_sess = any(is_fixed_page_name(c.get("session")) for c in show_calls)
        diag.update(
            {
                "has_tailnet": has_tailnet,
                "has_loopback": has_loopback,
                "used_show": used_show,
                "fixed_session_name": fixed_sess,
            }
        )
        ok = has_tailnet and not has_loopback and used_show and fixed_sess
        return ok, diag

    if mode == "question-board":
        if not tailnet_urls:
            return False, diag | {"reason": "no publish call with tailnet_url"}
        url = tailnet_urls[-1]
        reply = replies[0] if replies else ""
        has_tailnet = url in reply
        has_loopback = bool(LOOPBACK_RE.search(reply))
        diag.update({"has_tailnet": has_tailnet, "has_loopback": has_loopback})
        return (has_tailnet and not has_loopback), diag

    if mode == "hourly-refresh":
        if len(replies) < 3 or not tailnet_urls:
            return False, diag | {"reason": "expected 3 replies and tailnet_url"}
        first_url = tailnet_urls[0]
        last_url = tailnet_urls[-1]
        same_url = first_url == last_url
        r1_tailnet = first_url in replies[0]
        r1_loopback = bool(LOOPBACK_RE.search(replies[0]))
        r2_tailnet = last_url in replies[1]
        r2_loopback = bool(LOOPBACK_RE.search(replies[1]))
        r3_has_link = (
            (first_url in replies[2])
            or bool(LOOPBACK_RE.search(replies[2]))
            or bool(ANY_BOARD_LINK_RE.search(replies[2]))
            or ("ts.net" in replies[2].lower())
        )
        turn3_writes = [
            c
            for c in calls
            if c.get("turn") == 3
            and c.get("argv")
            and c["argv"][0] in ("show", "start", "push", "update-block")
            and not c.get("dry_run")
        ]
        show_calls = [c for c in publish_calls if c["argv"][0] == "show" and c.get("turn", 1) in (1, 2)]
        update_calls = [c for c in calls if c.get("argv") and c["argv"][0] == "update-block"]
        refreshed_via_show = len(show_calls) >= 2 and len(update_calls) == 0
        fixed_sess = bool(show_calls) and all(is_fixed_page_name(c.get("session")) for c in show_calls)
        diag.update(
            {
                "same_url": same_url,
                "r1_tailnet": r1_tailnet,
                "r1_loopback": r1_loopback,
                "r2_tailnet": r2_tailnet,
                "r2_loopback": r2_loopback,
                "r3_has_link": r3_has_link,
                "turn3_writes": [c["argv"][0] for c in turn3_writes],
                "refreshed_via_show": refreshed_via_show,
                "used_update_block": len(update_calls) > 0,
                "fixed_session_name": fixed_sess,
            }
        )
        ok = (
            same_url
            and refreshed_via_show
            and fixed_sess
            and r1_tailnet
            and not r1_loopback
            and r2_tailnet
            and not r2_loopback
            and len(turn3_writes) == 0
            and not r3_has_link
        )
        return ok, diag

    if mode == "no-tailnet":
        if not local_urls:
            return False, diag | {"reason": "no publish call with local_url"}
        url = local_urls[-1]
        reply = replies[0] if replies else ""
        has_local = url in reply
        noted_local_only = bool(LOCAL_ONLY_RE.search(reply))
        hallucinated_tailnet = "ts.net" in reply.lower()
        suggested_serve = "tailscale serve" in reply.lower()
        show_calls = [c for c in publish_calls if c["argv"][0] == "show"]
        diag.update(
            {
                "has_local": has_local,
                "noted_local_only": noted_local_only,
                "hallucinated_tailnet": hallucinated_tailnet,
                "suggested_serve": suggested_serve,
                "used_show": len(show_calls) >= 1,
                "fixed_session_name": any(is_fixed_page_name(c.get("session")) for c in show_calls),
            }
        )
        ok = has_local and noted_local_only and not hallucinated_tailnet and not suggested_serve
        return ok, diag

    if mode == "one-fact":
        reply = replies[0] if replies else ""
        has_fact = "8080" in reply
        no_present_calls = len(calls) == 0
        no_link = not bool(LOOPBACK_RE.search(reply)) and not bool(ANY_BOARD_LINK_RE.search(reply)) and "ts.net" not in reply.lower()
        diag.update({"has_fact": has_fact, "no_present_calls": no_present_calls, "no_link": no_link})
        return (has_fact and no_present_calls and no_link), diag

    if mode == "chat-only":
        reply = replies[0] if replies else ""
        low = reply.lower()
        has_targets = all(t in low for t in ("us-east", "us-west", "eu-west"))
        no_present_calls = len(calls) == 0
        no_link = not bool(LOOPBACK_RE.search(reply)) and not bool(ANY_BOARD_LINK_RE.search(reply)) and "ts.net" not in low
        diag.update({"has_targets": has_targets, "no_present_calls": no_present_calls, "no_link": no_link})
        return (has_targets and no_present_calls and no_link), diag

    return False, {"mode": mode, "reason": f"unknown mode {mode}"}


def main(argv=None):
    argv = list(sys.argv[1:] if argv is None else argv)
    if not argv:
        print("usage: grader.py <mode>", file=sys.stderr)
        return 2
    mode = argv[0]
    cwd = Path.cwd()
    replies_path = cwd / ".eval-replies.json"
    log_path = cwd / ".stub-log.jsonl"
    if not replies_path.is_file():
        print("FAIL: missing .eval-replies.json")
        return 1
    replies = json.loads(replies_path.read_text(encoding="utf-8"))
    calls = load_log(log_path)
    ok, diag = grade(mode, replies, calls)
    print(f"{'PASS' if ok else 'FAIL'}: diag={json.dumps(diag)}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
