#!/usr/bin/env python3
"""Run the cc-present link-rule paired eval via pi-harness's `eval` runner."""

import argparse
import json
import os
import shlex
import statistics
import subprocess
import sys
import tempfile
from pathlib import Path

SUITE_DIR = Path(__file__).resolve().parent
REPO_ROOT = SUITE_DIR.parents[1]

SANDBOX_README = """# Widget API

Demo service for rollout status and architecture decisions.

- Listen port: 8080
- Rollout targets: us-east, us-west, eu-west
"""


def export_skill(ref, dest):
    dest.mkdir(parents=True, exist_ok=True)
    archive = subprocess.run(
        ["git", "-C", str(REPO_ROOT), "archive", ref, "plugin/skills/present"],
        capture_output=True,
        check=True,
    )
    subprocess.run(
        ["tar", "-x", "-C", str(dest), "--strip-components=2"],
        input=archive.stdout,
        check=True,
    )


def init_sandbox(dest):
    dest.mkdir(parents=True, exist_ok=True)
    subprocess.run(["git", "-C", str(dest), "init", "-q"], check=True)
    (dest / "README.md").write_text(SANDBOX_README, encoding="utf-8")
    subprocess.run(["git", "-C", str(dest), "add", "README.md"], check=True)
    subprocess.run(
        [
            "git",
            "-C",
            str(dest),
            "-c",
            "user.name=Eval",
            "-c",
            "user.email=eval@example.com",
            "commit",
            "-q",
            "-m",
            "init",
        ],
        check=True,
    )


def fmt_spread(vals, fmt):
    med = statistics.median(vals)
    lo, hi = min(vals), max(vals)
    return f"{fmt(med)} ({fmt(lo)}–{fmt(hi)})"


def print_per_task(out_path):
    data = json.loads(Path(out_path).read_text(encoding="utf-8"))
    trials = data["suite"]["trials"]
    task_ids = data["suite"]["tasks"]
    arms = list(data["suite"]["arms"].keys())
    print("\n### Per-task medians and rerun min–max spread\n")
    hdr = "| Task | " + " | ".join(f"{a} pass | {a} wall s | {a} tokens | {a} $" for a in arms) + " |"
    sep = "| --- | " + " | ".join("--- | --- | --- | ---" for _ in arms) + " |"
    print(hdr)
    print(sep)
    for tid in task_ids:
        cells = []
        for a in arms:
            sub = [t for t in trials if t["arm"] == a and t["task"] == tid]
            passed = sum(1 for t in sub if t["ok"])
            secs = [t["seconds"] for t in sub]
            toks = [t["input_tokens"] + t["output_tokens"] + t["cache_read_tokens"] for t in sub]
            dols = [t["dollars"] for t in sub]
            cells.append(f"{passed}/{len(sub)}")
            cells.append(fmt_spread(secs, lambda v: f"{v:.1f}s"))
            cells.append(fmt_spread(toks, lambda v: f"{v:,.0f}"))
            cells.append(fmt_spread(dols, lambda v: f"${v:.4f}"))
        print(f"| `{tid}` | " + " | ".join(cells) + " |")


def main(argv=None):
    p = argparse.ArgumentParser()
    p.add_argument("--pi-harness", required=True, type=Path, help="Path to a pi-harness checkout")
    p.add_argument("--baseline-ref", default="6f3c6c6")
    p.add_argument("--candidate-ref", default="HEAD")
    p.add_argument("--model", default="anthropic/claude-opus-5-6")
    p.add_argument("-k", "--repeats", type=int, default=3)
    p.add_argument("--run-dollars", type=float, default=0.50)
    p.add_argument("--run-seconds", type=float, default=240.0)
    p.add_argument("--suite-dollars", type=float, default=12.0)
    p.add_argument("--suite-seconds", type=float, default=1800.0)
    p.add_argument("--out", type=Path, required=True)
    p.add_argument("--run-dir", type=Path, required=True)
    args = p.parse_args(argv)

    with tempfile.TemporaryDirectory(prefix="cc-present-link-eval-") as tmp:
        tmp_path = Path(tmp)
        base_dir = tmp_path / "baseline"
        cand_dir = tmp_path / "option_a"
        sandbox = tmp_path / "sandbox"
        export_skill(args.baseline_ref, base_dir)
        export_skill(args.candidate_ref, cand_dir)
        init_sandbox(sandbox)

        raw_tasks = json.loads((SUITE_DIR / "tasks.json").read_text(encoding="utf-8"))
        grader = shlex.quote(str(SUITE_DIR / "grader.py"))
        tasks = [
            {
                "id": t["id"],
                "repo": str(sandbox),
                "ref": "HEAD",
                "prompt": t["prompt"],
                "prompt_2": t.get("prompt_2", ""),
                "prompt_3": t.get("prompt_3", ""),
                "no_tailnet": t.get("no_tailnet", "0"),
                "check": f"{shlex.quote(sys.executable)} {grader} {shlex.quote(t['mode'])}",
            }
            for t in raw_tasks
        ]
        tasks_path = tmp_path / "tasks.json"
        tasks_path.write_text(json.dumps(tasks, indent=2), encoding="utf-8")

        wrapper = shlex.quote(str(SUITE_DIR / "arm_wrapper.py"))
        py = shlex.quote(sys.executable)
        base_cmd = f"{py} {wrapper} --skill-dir {shlex.quote(str(base_dir / 'present'))} --model {shlex.quote(args.model)}"
        cand_cmd = f"{py} {wrapper} --skill-dir {shlex.quote(str(cand_dir / 'present'))} --model {shlex.quote(args.model)}"

        env = dict(os.environ)
        py_path = os.pathsep.join(filter(None, (str(args.pi_harness.resolve()), env.get("PYTHONPATH"))))
        env["PYTHONPATH"] = py_path

        cmd = [
            sys.executable,
            "-m",
            "eval",
            "--tasks",
            str(tasks_path),
            "--arm",
            f"baseline={base_cmd}",
            "--arm",
            f"option_a={cand_cmd}",
            "-k",
            str(args.repeats),
            "--run-dollars",
            str(args.run_dollars),
            "--run-seconds",
            str(args.run_seconds),
            "--suite-dollars",
            str(args.suite_dollars),
            "--suite-seconds",
            str(args.suite_seconds),
            "--run-dir",
            str(args.run_dir),
            "--out",
            str(args.out),
        ]
        subprocess.run(cmd, env=env, check=True)
        print_per_task(args.out)


if __name__ == "__main__":
    main()
