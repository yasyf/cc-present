from __future__ import annotations

import ast
import json
import pathlib
import subprocess
import unittest

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
SESSION_START = REPO_ROOT / "plugin" / "hooks" / "cursor-session-start.sh"
PRE_TOOL_USE = REPO_ROOT / "plugin" / "hooks" / "cursor-pre-tool-use.sh"


class CursorPluginPackagingTests(unittest.TestCase):
    def test_cursor_manifest_matches_claude_manifest_and_points_to_shared_assets(self) -> None:
        claude_manifest = json.loads((REPO_ROOT / "plugin" / ".claude-plugin" / "plugin.json").read_text())
        cursor_manifest = json.loads((REPO_ROOT / ".cursor-plugin" / "plugin.json").read_text())
        binrun_lines = (REPO_ROOT / "plugin" / "bin" / "cc-present.binrun").read_text().splitlines()
        binrun_meta = json.loads("\n".join(binrun_lines[1:]))

        self.assertEqual(cursor_manifest["name"], claude_manifest["name"])
        self.assertEqual(cursor_manifest["version"], claude_manifest["version"])
        self.assertEqual(cursor_manifest["version"], binrun_meta["version"]["static"])

        for key in ("skills", "agents", "hooks", "mcpServers"):
            rel = cursor_manifest[key]
            target = (REPO_ROOT / rel).resolve()
            self.assertTrue(target.exists(), f"{key} path {rel!r} does not exist at {target}")

    def test_mcp_cursor_json_uses_plugin_root_and_mcp_subcommand(self) -> None:
        cfg = json.loads((REPO_ROOT / "mcp.cursor.json").read_text())
        srv = cfg["mcpServers"]["cc-present"]
        self.assertEqual(srv["command"], "${CURSOR_PLUGIN_ROOT}/plugin/bin/cc-present")
        self.assertEqual(srv["args"], ["mcp"])

    def test_cursor_hooks_json_schema_and_scripts(self) -> None:
        cfg = json.loads((REPO_ROOT / "hooks" / "cursor-hooks.json").read_text())
        self.assertEqual(cfg["version"], 1)
        self.assertIn("sessionStart", cfg["hooks"])
        self.assertIn("preToolUse", cfg["hooks"])
        self.assertNotIn("Stop", cfg["hooks"])

        # Ensure referenced hook scripts exist and are executable.
        for script in (SESSION_START, PRE_TOOL_USE):
            self.assertTrue(script.is_file(), f"missing {script}")
            self.assertTrue(bool(script.stat().st_mode & 0o111), f"{script} is not executable")

    def test_session_start_exports_cc_present_session_id(self) -> None:
        proc = subprocess.run(
            [str(SESSION_START)],
            input=json.dumps({"conversation_id": "conv-abc-123"}),
            text=True,
            capture_output=True,
            check=True,
        )
        out = json.loads(proc.stdout)
        self.assertTrue(out["continue"])
        self.assertEqual(out["env"]["CC_PRESENT_SESSION_ID"], "conv-abc-123")

    def test_pre_tool_use_blocks_piped_watch(self) -> None:
        proc = subprocess.run(
            [str(PRE_TOOL_USE)],
            input=json.dumps({
                "tool_name": "Shell",
                "tool_input": {"command": "cc-present watch --session s | jq .type"},
            }),
            text=True,
            capture_output=True,
            check=True,
        )
        out = json.loads(proc.stdout)
        self.assertEqual(out["permission"], "deny")
        self.assertIn("bare", out["agent_message"])

    def test_pre_tool_use_allows_bare_watch(self) -> None:
        proc = subprocess.run(
            [str(PRE_TOOL_USE)],
            input=json.dumps({
                "tool_name": "Shell",
                "tool_input": {"command": "cc-present watch --session s"},
            }),
            text=True,
            capture_output=True,
            check=True,
        )
        out = json.loads(proc.stdout)
        self.assertEqual(out["permission"], "allow")

    def test_pre_tool_use_guides_ad_hoc_html_to_canvas_and_cc_present(self) -> None:
        proc = subprocess.run(
            [str(PRE_TOOL_USE)],
            input=json.dumps({
                "tool_name": "Write",
                "tool_input": {"file_path": "/tmp/approval-board.html"},
            }),
            text=True,
            capture_output=True,
            check=True,
        )
        out = json.loads(proc.stdout)
        self.assertEqual(out["permission"], "allow")
        ctx = out["additional_context"]
        self.assertIn("WriteCanvas", ctx)
        self.assertIn("cc-present", ctx)
        self.assertNotIn("Artifact", ctx)

    def test_pre_tool_use_ignores_normal_web_app_html(self) -> None:
        proc = subprocess.run(
            [str(PRE_TOOL_USE)],
            input=json.dumps({
                "tool_name": "Write",
                "tool_input": {"file_path": "web/index.html"},
            }),
            text=True,
            capture_output=True,
            check=True,
        )
        out = json.loads(proc.stdout)
        self.assertEqual(out["permission"], "allow")
        self.assertNotIn("additional_context", out)

    def test_capt_hook_python_files_parse_cleanly(self) -> None:
        hooks_dir = REPO_ROOT / "plugin" / "capt-hook" / "hooks"
        for py_file in sorted(hooks_dir.glob("*.py")):
            ast.parse(py_file.read_text(), filename=str(py_file))


if __name__ == "__main__":
    unittest.main()
