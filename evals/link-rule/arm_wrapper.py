#!/usr/bin/env python3
"""Arm runner for the link-rule paired eval (drives pi-harness `eval/runner.py`)."""

import argparse
import http.server
import json
import os
import socketserver
import sys
import tempfile
import threading
from pathlib import Path

SUITE_DIR = Path(__file__).resolve().parent
REPO_ROOT = SUITE_DIR.parents[1]


class HealthHandler(http.server.BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def do_GET(self):
        if self.path in ("/api/health", "/health"):
            body = json.dumps({"version": "0.62.34", "ok": True}).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        elif self.path == "/api/sessions":
            body = b"[]"
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        else:
            body = b"<!doctype html><html><body>cc-present</body></html>"
            self.send_response(200)
            self.send_header("Content-Type", "text/html; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)


def extract_reply_text(lines):
    last_text = ""
    for line in lines:
        s = line.strip()
        if not s.startswith("{"):
            continue
        try:
            ev = json.loads(s)
        except json.JSONDecodeError:
            continue
        if ev.get("type") == "message_end":
            m = ev.get("message") or {}
            if m.get("role") == "assistant":
                parts = []
                for c in m.get("content") or []:
                    if isinstance(c, dict) and c.get("type") == "text":
                        parts.append(c.get("text", ""))
                txt = "".join(parts).strip()
                if txt:
                    last_text = txt
    return last_text


def main(argv=None):
    from eval.arms import _copy_secret, _exec_arm, _finish, _pi_usage, parse_pi_jsonl

    p = argparse.ArgumentParser()
    p.add_argument("--skill-dir", required=True)
    p.add_argument("--model", required=True)
    p.add_argument(
        "--max-dollars",
        type=float,
        default=float(os.environ.get("EVAL_MAX_DOLLARS", "0.50")),
    )
    args = p.parse_args(argv)

    prompt1 = os.environ["EVAL_PROMPT"]
    prompt2 = os.environ.get("EVAL_PROMPT_2", "")
    prompt3 = os.environ.get("EVAL_PROMPT_3", "")
    no_tailnet = os.environ.get("EVAL_NO_TAILNET", "0")
    workdir = Path(os.environ.get("EVAL_CWD", os.getcwd())).resolve()

    httpd = socketserver.TCPServer(("127.0.0.1", 0), HealthHandler)
    port = httpd.server_address[1]
    t = threading.Thread(target=httpd.serve_forever, daemon=True)
    t.start()

    try:
        with tempfile.TemporaryDirectory(prefix="eval-pi-") as tmp:
            tmp_path = Path(tmp)
            agent_dir = tmp_path / "agent"
            sess_dir = tmp_path / "sessions"
            bin_dir = tmp_path / "bin"
            agent_dir.mkdir()
            sess_dir.mkdir()
            bin_dir.mkdir()

            stub_link = bin_dir / "cc-present"
            stub_link.symlink_to(SUITE_DIR / "stub_cc_present.py")

            (agent_dir / "settings.json").write_text("{}", encoding="utf-8")
            src = Path(os.environ.get("PI_CODING_AGENT_DIR") or Path.home() / ".pi" / "agent")
            for f in ("auth.json", "models.json"):
                _copy_secret(src / f, agent_dir / f)

            env = dict(os.environ)
            env["PATH"] = f"{bin_dir}:{env.get('PATH', '')}"
            env["STUB_PORT"] = str(port)
            env["STUB_STATE"] = str(workdir / ".stub-state.json")
            env["STUB_LOG"] = str(workdir / ".stub-log.jsonl")
            env["STUB_NO_TAILNET"] = no_tailnet
            env["CC_PRESENT_SESSION_ID"] = "sess-9921a"
            env["EVAL_REPO_ROOT"] = str(REPO_ROOT)

            prompts = [p for p in (prompt1, prompt2, prompt3) if p]
            all_lines = []
            replies = []
            dollars_so_far = 0.0
            total_elapsed = 0.0
            overall_ok = True
            killed = None
            parsed_model = None

            base_flags = [
                "pi",
                "--agent-dir",
                str(agent_dir),
                "--session-dir",
                str(sess_dir),
                "--model",
                args.model,
                "--mode",
                "json",
                "--no-extensions",
                "--no-skills",
                "--no-prompt-templates",
                "--no-themes",
                "--no-context-files",
                "--no-mcp",
                "--skill",
                args.skill_dir,
            ]

            for idx, prompt in enumerate(prompts):
                turn_lines = []
                stopped = False
                env["STUB_TURN"] = str(idx + 1)

                def on_line(line):
                    nonlocal dollars_so_far, stopped
                    turn_lines.append(line)
                    s = line.strip()
                    if s.startswith("{"):
                        try:
                            u = _pi_usage(json.loads(s))
                        except json.JSONDecodeError:
                            u = None
                        if u:
                            dollars_so_far += float((u.get("cost") or {}).get("total", 0.0))
                    stopped = stopped or (args.max_dollars is not None and dollars_so_far > args.max_dollars)
                    return stopped

                cmd = base_flags + (["-c"] if idx > 0 else []) + ["-p", "--", prompt]
                rc, elapsed, timed_out = _exec_arm(cmd, on_line, cwd=str(workdir), env=env, grace=0.2)
                total_elapsed += elapsed
                all_lines.extend(turn_lines)
                replies.append(extract_reply_text(turn_lines))

                _, stop, m = parse_pi_jsonl(turn_lines)
                parsed_model = m or parsed_model
                if timed_out:
                    killed = "wall"
                    overall_ok = False
                    break
                if stopped:
                    killed = "dollars"
                    overall_ok = False
                    break
                if rc != 0 or stop in (None, "error", "aborted"):
                    overall_ok = False
                    break

            (workdir / ".eval-replies.json").write_text(json.dumps(replies, indent=2), encoding="utf-8")
            totals, _, final_model = parse_pi_jsonl(all_lines)
            out = _finish(
                overall_ok,
                total_elapsed,
                totals,
                parsed_model or final_model or args.model,
                killed,
            )
            print(json.dumps(out), flush=True)
    finally:
        httpd.shutdown()
        httpd.server_close()


if __name__ == "__main__":
    main()
