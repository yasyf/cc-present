#!/usr/bin/env python3
"""Deterministic stub `cc-present` CLI for the link-rule paired eval."""

import hashlib
import json
import os
import re
import sys
from pathlib import Path

PORT = os.environ.get("STUB_PORT", "41331")
TAILNET_HOST = os.environ.get("STUB_TAILNET_HOST", "workstation.example.ts.net:41443")
NO_TAILNET = os.environ.get("STUB_NO_TAILNET", "0") == "1"
STATE_PATH = Path(os.environ.get("STUB_STATE", ".stub-state.json"))
LOG_PATH = Path(os.environ.get("STUB_LOG", ".stub-log.jsonl"))
DEFAULT_SESSION = os.environ.get("CC_PRESENT_SESSION_ID", "sess-9921a")
REPO_ROOT = Path(os.environ.get("EVAL_REPO_ROOT") or Path(__file__).resolve().parents[2])


def load_state():
    if STATE_PATH.is_file():
        return json.loads(STATE_PATH.read_text(encoding="utf-8"))
    return {"sessions": {}, "rev": 0}


def save_state(state):
    STATE_PATH.write_text(json.dumps(state, indent=2), encoding="utf-8")


def log_call(argv, extra=None):
    rec = {"argv": argv, "turn": int(os.environ.get("STUB_TURN", "1"))}
    if extra:
        rec.update(extra)
    with LOG_PATH.open("a", encoding="utf-8") as f:
        f.write(json.dumps(rec) + "\n")


def slugify(text):
    s = re.sub(r"[^a-z0-9]+", "-", (text or "artifact").lower()).strip("-")
    return (s or "artifact")[:40]


def get_flag(args, flag, default=None):
    for i, a in enumerate(args):
        if a == flag and i + 1 < len(args):
            return args[i + 1]
        if a.startswith(flag + "="):
            return a.split("=", 1)[1]
    return default


def has_flag(args, flag):
    return flag in args


def positional_args(args, value_flags):
    out = []
    i = 0
    while i < len(args):
        a = args[i]
        if a in value_flags:
            i += 2
            continue
        if any(a.startswith(f + "=") for f in value_flags):
            i += 1
            continue
        if a.startswith("-"):
            i += 1
            continue
        out.append(a)
        i += 1
    return out


def ensure_session(state, session_key, title, replace=False):
    existing = state["sessions"].get(session_key)
    if replace or existing is None:
        slug = slugify(title or session_key)
        nonce = (existing["rev"] + 1) if (replace and existing) else 0
        seed = f"{session_key}:{slug}" if nonce == 0 else f"{session_key}:{slug}:{nonce}"
        h = hashlib.sha256(seed.encode()).hexdigest()[:8]
        subj = f"subj-{h}"
        state["sessions"][session_key] = {
            "subject": subj,
            "slug": slug,
            "hash": h,
            "ref": f"{slug}--{h}",
            "rev": 1,
            "revision": 1,
            "closed": False,
        }
    else:
        existing["rev"] += 1
        existing["revision"] += 1
    return state["sessions"][session_key]


def print_links(sess):
    ref = sess["ref"]
    local_url = f"http://127.0.0.1:{PORT}/p/{ref}"
    tailnet_url = f"https://{TAILNET_HOST}/p/{ref}"
    print(f"session: {sess['subject']}")
    print(f"url: {local_url}")
    if not NO_TAILNET:
        print(f"tailnet: {tailnet_url}")
    print("channel: active")
    return local_url, (None if NO_TAILNET else tailnet_url)


def validate_json_file(path_str):
    if path_str == "-":
        raw = sys.stdin.read()
    else:
        p = Path(path_str)
        if not p.is_file():
            return None, f"open {path_str}: no such file or directory"
        raw = p.read_text(encoding="utf-8")
    try:
        return json.loads(raw), None
    except json.JSONDecodeError as e:
        return None, f"invalid JSON: {e.msg} (line {e.lineno}, column {e.colno})"


def main(argv=None):
    argv = list(sys.argv[1:] if argv is None else argv)
    if not argv or argv[0] in ("-h", "--help"):
        print("cc-present 0.62.34")
        return 0
    cmd, rest = argv[0], argv[1:]
    state = load_state()

    if cmd in ("version", "--version"):
        log_call(argv)
        print("cc-present 0.62.34")
        return 0

    if cmd == "status":
        log_call(argv)
        sess_id = get_flag(rest, "--session", DEFAULT_SESSION)
        s = state["sessions"].get(sess_id)
        print(f"cc-present daemon 0.62.34 · http://127.0.0.1:{PORT}")
        if s:
            status = "closed" if s["closed"] else "open"
            print(f"session: {s['subject']} ({status}) http://127.0.0.1:{PORT}/p/{s['ref']}")
        else:
            print("session: none")
        return 0

    if cmd == "trust":
        log_call(argv)
        if NO_TAILNET:
            print("synckit mesh trust: inactive (no mesh state)")
            print("tailnet listeners: none")
        else:
            print("synckit mesh trust: active")
            print(f"tailnet listeners: https://{TAILNET_HOST}")
        return 0

    if cmd == "sessions":
        log_call(argv)
        print(f"cc-present daemon 0.62.34 · port {PORT}")
        for k, s in state["sessions"].items():
            st = "closed" if s["closed"] else "open"
            print(f"{s['subject']}  {s['slug']}  {k}  {st}  {s['rev']}  http://127.0.0.1:{PORT}/p/{s['ref']}")
        return 0

    if cmd == "pack" and rest and rest[0] == "list":
        log_call(argv)
        ui_dir = REPO_ROOT / "plugin" / ".claude" / "components" / "ui"
        disp_dir = REPO_ROOT / "plugin" / ".claude" / "components" / "display"
        print(f"ui 0.1.0  {ui_dir}")
        print(f"  reference: {ui_dir / 'reference' / 'blocks.md'}")
        print("  ui.page (interactive)")
        print(f"display 0.1.0  {disp_dir}")
        print(f"  reference: {disp_dir / 'reference' / 'blocks.md'}")
        print("  display.page  display.compare  display.timeline  display.artifact")
        return 0

    if cmd == "push":
        dry = has_flag(rest, "--dry-run")
        pos = positional_args(
            rest,
            {"--session", "--round", "--round-title", "--root", "--reopen", "--owner-reask", "--reason", "--lane", "--rev"},
        )
        if not pos:
            print("error: push requires a document file path", file=sys.stderr)
            return 1
        doc, err = validate_json_file(pos[0])
        if err:
            print(err, file=sys.stderr)
            return 1
        if dry:
            log_call(argv, {"dry_run": True})
            print("ok")
            return 0
        sess_id = get_flag(rest, "--session", DEFAULT_SESSION)
        s = ensure_session(state, sess_id, doc.get("title") if isinstance(doc, dict) else sess_id)
        save_state(state)
        local_url = f"http://127.0.0.1:{PORT}/p/{s['ref']}"
        tailnet_url = None if NO_TAILNET else f"https://{TAILNET_HOST}/p/{s['ref']}"
        log_call(argv, {"session": sess_id, "local_url": local_url, "tailnet_url": tailnet_url})
        print(f"revision: {s['revision']}")
        print(f"rev: {s['rev']}")
        print(f"url: {local_url}")
        if tailnet_url:
            print(f"tailnet: {tailnet_url}")
        return 0

    if cmd == "start":
        sess_id = get_flag(rest, "--session", DEFAULT_SESSION)
        doc_path = get_flag(rest, "--doc")
        title = get_flag(rest, "--title")
        if doc_path:
            doc, err = validate_json_file(doc_path)
            if err:
                print(err, file=sys.stderr)
                return 1
            if not title and isinstance(doc, dict):
                title = doc.get("title")
        s = ensure_session(state, sess_id, title or sess_id, replace=has_flag(rest, "--replace"))
        save_state(state)
        local_url, tailnet_url = print_links(s)
        log_call(argv, {"session": sess_id, "local_url": local_url, "tailnet_url": tailnet_url})
        return 0

    if cmd == "show":
        pos = positional_args(rest, {"--session", "--title", "--height", "--lane", "--rev"})
        if not pos:
            print("error: show requires a file path", file=sys.stderr)
            return 1
        fpath = pos[0]
        title = get_flag(rest, "--title")
        if fpath.endswith(".json"):
            doc, err = validate_json_file(fpath)
            if err:
                print(err, file=sys.stderr)
                return 1
            if not title and isinstance(doc, dict):
                title = doc.get("title")
        else:
            if not Path(fpath).is_file():
                print(f"open {fpath}: no such file or directory", file=sys.stderr)
                return 1
            if not title:
                title = Path(fpath).stem
        sess_id = get_flag(rest, "--session", DEFAULT_SESSION)
        s = ensure_session(state, sess_id, title or sess_id, replace=has_flag(rest, "--replace"))
        save_state(state)
        local_url, tailnet_url = print_links(s)
        log_call(argv, {"session": sess_id, "file": fpath, "local_url": local_url, "tailnet_url": tailnet_url})
        return 0

    if cmd == "update-block":
        pos = positional_args(
            rest,
            {"--session", "--after", "--round", "--round-title", "--root", "--reopen", "--owner-reask", "--reason", "--lane", "--rev"},
        )
        if not pos:
            print("error: update-block requires a block file", file=sys.stderr)
            return 1
        _, err = validate_json_file(pos[0])
        if err:
            print(err, file=sys.stderr)
            return 1
        sess_id = get_flag(rest, "--session", DEFAULT_SESSION)
        s = ensure_session(state, sess_id, sess_id)
        save_state(state)
        log_call(argv, {"session": sess_id})
        print(f"rev: {s['rev']}")
        return 0

    if cmd == "outcomes":
        log_call(argv)
        print(json.dumps({"rev": 1, "interactions": {}, "rounds": {"current": 1}}))
        return 0

    if cmd == "close":
        sess_id = get_flag(rest, "--session", DEFAULT_SESSION)
        s = state["sessions"].get(sess_id)
        if s:
            s["closed"] = True
            save_state(state)
            print(f"closed: {s['slug']}")
        else:
            print("closed: artifact")
        log_call(argv, {"session": sess_id})
        return 0

    log_call(argv)
    return 0


if __name__ == "__main__":
    sys.exit(main())
