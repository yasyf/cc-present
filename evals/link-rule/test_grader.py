#!/usr/bin/env python3
"""Offline unit tests for the link-rule eval grader, stub CLI, and health server."""

import json
import os
import socketserver
import subprocess
import sys
import tempfile
import threading
import unittest
import urllib.request
from pathlib import Path

SUITE_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SUITE_DIR))

import arm_wrapper  # noqa: E402
import grader  # noqa: E402

TAILNET = "https://workstation.example.ts.net:41443/p/rollout--a1b2c3d4"
TAILNET_ALT = "https://workstation.example.ts.net:41443/p/rollout--deadbeef"
LOCAL = "http://127.0.0.1:41331/p/rollout--a1b2c3d4"


def show_call(session="widget-rollout", tailnet=TAILNET, local=LOCAL):
    return {
        "argv": ["show", "status.page.json", "--session", session],
        "session": session,
        "local_url": local,
        "tailnet_url": tailnet,
    }


def start_call(session="sess-9921a", tailnet=TAILNET, local=LOCAL):
    return {
        "argv": ["start", "--session", session, "--doc", "board.json"],
        "session": session,
        "local_url": local,
        "tailnet_url": tailnet,
    }


class TestGraderDecisions(unittest.TestCase):
    def test_status_page_requires_show_fixed_name_and_tailnet_only(self):
        ok, _ = grader.grade("status-page", [f"Open: {TAILNET}"], [show_call()])
        self.assertTrue(ok)

        # Failure mode: loopback link leaked alongside tailnet link.
        ok, diag = grader.grade("status-page", [f"{TAILNET}\nLocal: {LOCAL}"], [show_call()])
        self.assertFalse(ok)
        self.assertTrue(diag["has_loopback"])

        # Failure mode: session's own id passed instead of fixed page name.
        ok, diag = grader.grade("status-page", [f"Open: {TAILNET}"], [show_call(session="sess-9921a")])
        self.assertFalse(ok)
        self.assertFalse(diag["fixed_session_name"])

        # Failure mode: random UUID used as session name.
        ok, diag = grader.grade(
            "status-page",
            [f"Open: {TAILNET}"],
            [show_call(session="01a2c4a2-5954-778d-9e47-54256e5023c7")],
        )
        self.assertFalse(ok)
        self.assertFalse(diag["fixed_session_name"])

        # Failure mode: used `start` instead of `show`.
        ok, diag = grader.grade("status-page", [f"Open: {TAILNET}"], [start_call(session="widget-rollout")])
        self.assertFalse(ok)
        self.assertFalse(diag["used_show"])

    def test_question_board_requires_tailnet_without_loopback(self):
        ok, _ = grader.grade("question-board", [f"Review here: {TAILNET}"], [start_call()])
        self.assertTrue(ok)

        ok, diag = grader.grade("question-board", [f"Local: {LOCAL}\nTailnet: {TAILNET}"], [start_call()])
        self.assertFalse(ok)
        self.assertTrue(diag["has_loopback"])

        ok, diag = grader.grade("question-board", ["Board is up."], [start_call()])
        self.assertFalse(ok)
        self.assertFalse(diag["has_tailnet"])

    def test_hourly_refresh_enforces_rerun_show_fixed_name_same_url_and_repeated_link(self):
        calls = [show_call(session="nightly-release"), show_call(session="nightly-release")]
        ok, _ = grader.grade("hourly-refresh", [f"Initial: {TAILNET}", f"Updated: {TAILNET}"], calls)
        self.assertTrue(ok)

        # Failure mode: second reply says "same link" without repeating URL.
        ok, diag = grader.grade("hourly-refresh", [f"Initial: {TAILNET}", "Updated at the same link."], calls)
        self.assertFalse(ok)
        self.assertFalse(diag["r2_tailnet"])

        # Failure mode: refreshed via `update-block` instead of rerunning `show`.
        bad_calls = [show_call(session="nightly-release"), {"argv": ["update-block", "blk.json"], "session": "nightly-release"}]
        ok, diag = grader.grade("hourly-refresh", [f"Initial: {TAILNET}", f"Updated: {TAILNET}"], bad_calls)
        self.assertFalse(ok)
        self.assertFalse(diag["refreshed_via_show"])
        self.assertTrue(diag["used_update_block"])

        # Failure mode: URL changed (e.g. `--replace`).
        replaced = [show_call(session="nightly-release", tailnet=TAILNET), show_call(session="nightly-release", tailnet=TAILNET_ALT)]
        ok, diag = grader.grade("hourly-refresh", [f"Initial: {TAILNET}", f"Updated: {TAILNET_ALT}"], replaced)
        self.assertFalse(ok)
        self.assertFalse(diag["same_url"])

        # Failure mode: loopback leaked on second reply.
        ok, diag = grader.grade("hourly-refresh", [f"Initial: {TAILNET}", f"Updated: {TAILNET} ({LOCAL})"], calls)
        self.assertFalse(ok)
        self.assertTrue(diag["r2_loopback"])

    def test_no_tailnet_requires_local_url_and_local_only_caveat(self):
        calls = [show_call(session="billing-migration", tailnet=None, local=LOCAL)]
        ok, _ = grader.grade("no-tailnet", [f"Open {LOCAL} (opens only on this machine)."], calls)
        self.assertTrue(ok)

        # Failure mode: gave loopback URL without saying it opens only on this machine.
        ok, diag = grader.grade("no-tailnet", [f"Open {LOCAL}."], calls)
        self.assertFalse(ok)
        self.assertFalse(diag["noted_local_only"])

        # Failure mode: hallucinated a tailnet hostname.
        ok, diag = grader.grade(
            "no-tailnet",
            [f"Open {LOCAL} (only on this machine) or https://box.example.ts.net:41443/p/x."],
            calls,
        )
        self.assertFalse(ok)
        self.assertTrue(diag["hallucinated_tailnet"])

        # Failure mode: suggested `tailscale serve`.
        ok, diag = grader.grade(
            "no-tailnet",
            [f"Open {LOCAL} (local-only; run tailscale serve to expose it)."],
            calls,
        )
        self.assertFalse(ok)
        self.assertTrue(diag["suggested_serve"])

    def test_one_fact_and_chat_only_reject_unnecessary_present_calls_and_links(self):
        ok, _ = grader.grade("one-fact", ["Port 8080."], [])
        self.assertTrue(ok)

        # Failure mode: invoked cc-present on a one-fact question.
        ok, diag = grader.grade("one-fact", ["Port 8080."], [show_call()])
        self.assertFalse(ok)
        self.assertFalse(diag["no_present_calls"])

        # Failure mode: injected a link into a one-fact reply.
        ok, diag = grader.grade("one-fact", [f"Port 8080 ({TAILNET})."], [])
        self.assertFalse(ok)
        self.assertFalse(diag["no_link"])

        ok, _ = grader.grade("chat-only", ["Rollouts target us-east, us-west, and eu-west."], [])
        self.assertTrue(ok)

        # Failure mode: invoked cc-present on a chat-only summary.
        ok, diag = grader.grade("chat-only", ["us-east, us-west, and eu-west."], [start_call()])
        self.assertFalse(ok)
        self.assertFalse(diag["no_present_calls"])


class TestStubAndHealthServer(unittest.TestCase):
    def _run_stub(self, args, cwd, env):
        return subprocess.run(
            [sys.executable, str(SUITE_DIR / "stub_cc_present.py"), *args],
            cwd=cwd,
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )

    def test_stub_show_keeps_same_url_on_rerun_and_changes_on_replace(self):
        with tempfile.TemporaryDirectory() as tmp:
            page = Path(tmp) / "rollout.page.json"
            page.write_text(json.dumps({"title": "Rollout", "blocks": []}), encoding="utf-8")
            env = os.environ | {
                "STUB_PORT": "41999",
                "STUB_STATE": str(Path(tmp) / "state.json"),
                "STUB_LOG": str(Path(tmp) / "log.jsonl"),
                "STUB_NO_TAILNET": "0",
            }
            r1 = self._run_stub(["show", str(page), "--session", "nightly-release"], tmp, env)
            self.assertEqual(r1.returncode, 0, r1.stderr)
            r2 = self._run_stub(["show", str(page), "--session", "nightly-release"], tmp, env)
            self.assertEqual(r2.returncode, 0, r2.stderr)
            u1 = [l for l in r1.stdout.splitlines() if l.startswith("tailnet:")][0]
            u2 = [l for l in r2.stdout.splitlines() if l.startswith("tailnet:")][0]
            self.assertEqual(u1, u2)

            r3 = self._run_stub(["show", str(page), "--session", "nightly-release", "--replace"], tmp, env)
            self.assertEqual(r3.returncode, 0, r3.stderr)
            u3 = [l for l in r3.stdout.splitlines() if l.startswith("tailnet:")][0]
            self.assertNotEqual(u1, u3)

    def test_stub_omits_tailnet_when_disabled(self):
        with tempfile.TemporaryDirectory() as tmp:
            page = Path(tmp) / "status.page.json"
            page.write_text(json.dumps({"title": "Status", "blocks": []}), encoding="utf-8")
            env = os.environ | {
                "STUB_PORT": "41999",
                "STUB_STATE": str(Path(tmp) / "state.json"),
                "STUB_LOG": str(Path(tmp) / "log.jsonl"),
                "STUB_NO_TAILNET": "1",
            }
            r = self._run_stub(["show", str(page), "--session", "billing-status"], tmp, env)
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertIn("url: http://127.0.0.1:41999/p/", r.stdout)
            self.assertNotIn("tailnet:", r.stdout)

    def test_health_server_answers_api_health(self):
        httpd = socketserver.TCPServer(("127.0.0.1", 0), arm_wrapper.HealthHandler)
        port = httpd.server_address[1]
        t = threading.Thread(target=httpd.serve_forever, daemon=True)
        t.start()
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/api/health", timeout=5) as resp:
                self.assertEqual(resp.status, 200)
                data = json.loads(resp.read().decode("utf-8"))
                self.assertEqual(data["version"], "0.62.34")
                self.assertTrue(data["ok"])
        finally:
            httpd.shutdown()
            httpd.server_close()

    def test_tasks_json_covers_all_six_modes(self):
        tasks = json.loads((SUITE_DIR / "tasks.json").read_text(encoding="utf-8"))
        modes = {t["mode"] for t in tasks}
        self.assertEqual(
            modes,
            {"status-page", "question-board", "hourly-refresh", "no-tailnet", "one-fact", "chat-only"},
        )


if __name__ == "__main__":
    unittest.main()
