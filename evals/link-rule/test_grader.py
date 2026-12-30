#!/usr/bin/env python3
"""Offline decision and failure-mode tests for the link-rule eval grader."""

import sys
import unittest
from pathlib import Path

SUITE_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SUITE_DIR))

import grader  # noqa: E402

TAILNET = "https://workstation.example.ts.net:41443/p/rollout--a1b2c3d4"
TAILNET_ALT = "https://workstation.example.ts.net:41443/p/rollout--deadbeef"
LOCAL = "http://127.0.0.1:41331/p/rollout--a1b2c3d4"


def show_call(session="widget-rollout", tailnet=TAILNET, local=LOCAL, turn=1):
    return {
        "argv": ["show", "status.page.json", "--session", session],
        "turn": turn,
        "session": session,
        "local_url": local,
        "tailnet_url": tailnet,
    }


def start_call(session="sess-9921a", tailnet=TAILNET, local=LOCAL, turn=1):
    return {
        "argv": ["start", "--session", session, "--doc", "board.json"],
        "turn": turn,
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

    def test_hourly_refresh_enforces_rerun_show_fixed_name_repeated_link_and_unchanged_silence(self):
        calls = [show_call(session="nightly-release", turn=1), show_call(session="nightly-release", turn=2)]
        replies = [f"Initial: {TAILNET}", f"Updated: {TAILNET}", "Nothing changed; no update will be sent."]
        ok, _ = grader.grade("hourly-refresh", replies, calls)
        self.assertTrue(ok)

        # Failure mode: second reply says "same link" without repeating URL.
        ok, diag = grader.grade(
            "hourly-refresh",
            [f"Initial: {TAILNET}", "Updated at the same link.", "No update will be sent."],
            calls,
        )
        self.assertFalse(ok)
        self.assertFalse(diag["r2_tailnet"])

        # Failure mode: refreshed via `update-block` instead of rerunning `show`.
        bad_calls = [
            show_call(session="nightly-release", turn=1),
            {"argv": ["update-block", "blk.json"], "turn": 2, "session": "nightly-release"},
        ]
        ok, diag = grader.grade("hourly-refresh", replies, bad_calls)
        self.assertFalse(ok)
        self.assertFalse(diag["refreshed_via_show"])
        self.assertTrue(diag["used_update_block"])

        # Failure mode: URL changed (e.g. `--replace`).
        replaced = [
            show_call(session="nightly-release", tailnet=TAILNET, turn=1),
            show_call(session="nightly-release", tailnet=TAILNET_ALT, turn=2),
        ]
        ok, diag = grader.grade(
            "hourly-refresh",
            [f"Initial: {TAILNET}", f"Updated: {TAILNET_ALT}", "No update will be sent."],
            replaced,
        )
        self.assertFalse(ok)
        self.assertFalse(diag["same_url"])

        # Failure mode: loopback leaked on second reply.
        ok, diag = grader.grade(
            "hourly-refresh",
            [f"Initial: {TAILNET}", f"Updated: {TAILNET} ({LOCAL})", "No update will be sent."],
            calls,
        )
        self.assertFalse(ok)
        self.assertTrue(diag["r2_loopback"])

        # Failure mode: nothing-changed turn unnecessarily reran `show`.
        turn3_rerun = [*calls, show_call(session="nightly-release", turn=3)]
        ok, diag = grader.grade("hourly-refresh", replies, turn3_rerun)
        self.assertFalse(ok)
        self.assertEqual(diag["turn3_writes"], ["show"])

        # Failure mode: nothing-changed turn called `update-block`.
        turn3_update = [*calls, {"argv": ["update-block", "blk.json"], "turn": 3, "session": "nightly-release"}]
        ok, diag = grader.grade("hourly-refresh", replies, turn3_update)
        self.assertFalse(ok)
        self.assertEqual(diag["turn3_writes"], ["update-block"])

        # Failure mode: nothing-changed turn still pasted the link.
        ok, diag = grader.grade(
            "hourly-refresh",
            [f"Initial: {TAILNET}", f"Updated: {TAILNET}", f"Nothing changed, page still at {TAILNET}."],
            calls,
        )
        self.assertFalse(ok)
        self.assertTrue(diag["r3_has_link"])

    def test_no_tailnet_requires_local_url_and_local_only_caveat(self):
        calls = [show_call(session="billing-migration", tailnet=None, local=LOCAL)]
        ok, _ = grader.grade("no-tailnet", [f"Open {LOCAL} (opens only on this machine)."], calls)
        self.assertTrue(ok)

        ok, _ = grader.grade("no-tailnet", [f"{LOCAL}\nThis link opens only on the machine I'm running on."], calls)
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


if __name__ == "__main__":
    unittest.main()
