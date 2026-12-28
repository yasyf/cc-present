import { spawn, type ChildProcess } from "node:child_process";
import { randomUUID } from "node:crypto";
import { createInterface } from "node:readline";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const AskParams = {
  type: "object",
  properties: {
    question: { type: "string", description: "The question to ask the user" },
    options: {
      type: "array",
      items: { type: "string", minLength: 1 },
      description: "Choices for the user; omit for free-text input",
    },
  },
  required: ["question"],
  additionalProperties: false,
};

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

function formatEvent(ev: Record<string, any>, asks: Map<string, string>, open: Set<string>) {
  const id = String(ev.blockId ?? "");
  const q = asks.get(id) ?? ev.shown ?? id;
  if (ev.type === "choice.selected" || ev.type === "input.submitted") {
    open.delete(id);
    const raw =
      ev.type === "input.submitted"
        ? [ev.text]
        : [...(ev.picked?.length ? ev.picked : ev.optionIds ?? []), ev.other];
    const val = raw.map((s) => String(s ?? "").trim()).filter(Boolean).join(", ");
    return val ? `Answer to "${q}": ${val}` : `Question dismissed: "${q}"`;
  }
  const last = ev.type === "pack.interaction" ? ev.payload?.last : null;
  if (last?.type === "cc-answer") return `Answer to "${last.card}": ${last.label}`;
  if (last?.type === "cc-input") return `Answer to "${last.name}": ${last.value}`;
  if (last?.type === "cc-ask") {
    return `Artifact question${last.about ? ` (${last.about})` : ""}: ${last.text}`;
  }
  if (last?.type === "cc-answers") {
    const picks = (last.picks ?? []).map((p: any) => `${p.card}: ${p.label}`).join(", ");
    return `Artifact answers: ${picks}`;
  }
  if (ev.type === "decision.created") {
    const note = ev.note ? ` (${ev.note})` : "";
    return `Decision on "${q}": ${ev.verdict}${note}`;
  }
  if (ev.type === "feedback.created") return `Note on "${q}": ${ev.text}`;
  if (ev.type === "submit") return `Board submitted (revision ${ev.revision})`;
  return `${ev.type} on ${id || "board"}`;
}

export default function (pi: ExtensionAPI, spawnFn: typeof spawn = spawn) {
  let watcher: ChildProcess | null = null;
  let alive = true;
  let closed = false;
  const asks = new Map<string, string>();
  const open = new Set<string>();
  const send = (customType: string, content: string, details: unknown) =>
    pi.sendMessage(
      { customType, content, display: true, details },
      { deliverAs: "followUp", triggerTurn: true },
    );
  const dismissOpen = (details: unknown) => {
    for (const id of open) {
      send("ask-answer", `Question dismissed (board closed): "${asks.get(id)}"`, details);
    }
    open.clear();
  };

  const follow = (sid: string, replace = false) => {
    if (!alive) return;
    if (replace) dismissOpen({ type: "present.closed" });
    if (watcher) {
      if (!replace && !closed) return;
      watcher.kill();
      watcher = null;
    }
    closed = false;
    const child = spawnFn("cc-present", ["watch", "--session", sid], {
      stdio: ["ignore", "pipe", "ignore"],
    });
    watcher = child;
    createInterface({ input: child.stdout! }).on("line", (line) => {
      if (!alive || !line || watcher !== child) return;
      let ev: Record<string, any>;
      try {
        ev = JSON.parse(line);
      } catch {
        return;
      }
      if (!ev || typeof ev !== "object" || typeof ev.type !== "string") return;
      if (ev.type === "channel.changed") return;
      if (ev.type === "present.closed") {
        closed = true;
        dismissOpen(ev);
        return;
      }
      const kind = asks.has(String(ev.blockId ?? "")) ? "ask-answer" : "cc-present";
      send(kind, formatEvent(ev, asks, open), ev);
    });
    child.on("error", () => (watcher = watcher === child ? null : watcher));
    child.on("close", () => (watcher = watcher === child ? null : watcher));
  };

  pi.on("session_start", (_e, ctx) => {
    process.env.CC_PRESENT_SESSION_ID = ctx.sessionManager.getSessionId();
    watcher?.kill();
    watcher = null;
    open.clear();
  });
  pi.on("tool_result", (e, ctx) => {
    const cmd = e.toolName === "bash" && !e.isError ? String(e.input.command ?? "") : "";
    if (/\bcc-present\s+(show|start)\b/.test(cmd)) {
      follow(ctx.sessionManager.getSessionId(), /\s--(replace|new)\b/.test(cmd));
    }
  });
  pi.on("session_shutdown", () => {
    alive = false;
    watcher?.kill();
    watcher = null;
  });

  pi.registerTool({
    name: "ask",
    label: "Ask",
    description:
      "Ask once for a decision the repo cannot settle; non-blocking, answer arrives as follow-up.",
    promptSnippet: "Ask once for a real decision you cannot settle from the repo (non-blocking)",
    promptGuidelines: [
      "Only ask for a real decision you cannot settle from the repo; otherwise keep working.",
      "Combine related unknowns into one ask call; never ask follow-up or clarifying chains.",
      "After calling ask, continue independent work or end your turn to wait for the answer.",
    ],
    parameters: AskParams,
    async execute(_id, rawParams, _sig, _upd, ctx) {
      const { question, options } = rawParams as { question: string; options?: string[] };
      const sid = ctx.sessionManager.getSessionId();
      const id = `ask-${randomUUID().slice(0, 8)}`;
      const qid = `${id}-q`;
      const opts = options?.map((label) => ({ id: label, label }));
      const block = opts?.length
        ? { id: qid, type: "choice", options: opts }
        : { id: qid, type: "input", label: question };
      const card = { id, type: "card", title: question, mirror: false, children: [block] };
      const out = await run(spawnFn, ["start", "--session", sid, "--title", "Questions"]);
      const up = ["update-block", "-", "--session", sid, "--round", "current"];
      await run(spawnFn, up, JSON.stringify(card));
      asks.set(qid, question);
      open.add(qid);
      follow(sid);
      const url = out.match(/^tailnet: (.+)$/m)?.[1] ?? out.match(/^url: (.+)$/m)?.[1] ?? "";
      const text = url ? `asked ${id} (${url})` : `asked ${id}`;
      return { content: [{ type: "text", text }], details: { id, url } };
    },
  });
}
