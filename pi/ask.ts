import { spawn, type ChildProcess } from "node:child_process";
import { randomUUID } from "node:crypto";
import { createInterface } from "node:readline";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

function run(spawnFn: typeof spawn, args: string[], input?: string): Promise<string> {
  return new Promise((res, rej) => {
    const p = spawnFn("cc-present", args, { stdio: ["pipe", "pipe", "pipe"] });
    let out = "";
    let err = "";
    p.stdout!.on("data", (d) => (out += d));
    p.stderr!.on("data", (d) => (err += d));
    p.stdin!.on("error", () => {});
    p.on("error", rej);
    p.on("close", (c) => (c === 0 ? res(out) : rej(new Error(err.trim() || `exit ${c}`))));
    p.stdin!.end(input);
  });
}

export default function (pi: ExtensionAPI, spawnFn: typeof spawn = spawn) {
  let watcher: ChildProcess | null = null;
  let alive = true;
  const follow = (sid: string) => {
    if (watcher || !alive) return;
    const child = spawnFn("cc-present", ["watch", "--session", sid], {
      stdio: ["ignore", "pipe", "ignore"],
    });
    watcher = child;
    let closed = false;
    createInterface({ input: child.stdout! }).on("line", (line) => {
      if (!alive || !line) return;
      const ev = JSON.parse(line) as { type: string };
      if (ev.type === "present.closed") return void (closed = true);
      if (ev.type === "channel.changed") return;
      const msg = { customType: "cc-present", content: line, display: true, details: ev };
      pi.sendMessage(msg, { deliverAs: "followUp", triggerTurn: true });
    });
    child.on("error", () => (watcher = watcher === child ? null : watcher));
    child.on("close", () => {
      if (watcher === child) watcher = null;
      if (alive && closed) follow(sid);
    });
  };
  pi.on("session_start", (_e, ctx) => follow(ctx.sessionManager.getSessionId()));
  pi.on("session_shutdown", () => {
    alive = false;
    watcher?.kill();
    watcher = null;
  });
  pi.registerTool({
    name: "ask",
    label: "Ask",
    description: "Ask the human a non-blocking question on a cc-present board.",
    promptSnippet: "Ask the human a non-blocking question via cc-present",
    parameters: {
      type: "object",
      properties: {
        question: { type: "string", description: "Question to ask" },
        options: { type: "array", items: { type: "string" }, description: "Optional choices" },
      },
      required: ["question"],
    } as never,
    async execute(_id, p: { question: string; options?: string[] }, _sig, _upd, ctx) {
      const sid = ctx.sessionManager.getSessionId();
      const id = `ask-${randomUUID().slice(0, 8)}`;
      const opts = p.options?.map((label) => ({ id: label, label }));
      const block = opts?.length
        ? { id: `${id}-q`, type: "choice", options: opts }
        : { id: `${id}-q`, type: "input", label: p.question };
      const card = { id, type: "card", title: p.question, mirror: false, children: [block] };
      follow(sid);
      const out = await run(spawnFn, ["start", "--session", sid, "--title", "Questions"]);
      const up = ["update-block", "-", "--session", sid, "--round", "current"];
      await run(spawnFn, up, JSON.stringify(card));
      const url = out.match(/^tailnet: (.+)$/m)?.[1] ?? out.match(/^url: (.+)$/m)?.[1] ?? "";
      const text = url ? `asked ${id} (${url})` : `asked ${id}`;
      return { content: [{ type: "text" as const, text }], details: { id, url } };
    },
  });
}
