import { execFile, spawn, type ChildProcess } from "node:child_process";
import { randomUUID } from "node:crypto";
import { createInterface } from "node:readline";
import { promisify } from "node:util";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const execFileAsync = promisify(execFile);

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

function formatEvent(ev: Record<string, any>, open: Map<string, string>) {
  const id = String(ev.blockId ?? "");
  const q = open.get(id) ?? ev.shown ?? id;
  if (ev.type === "choice.selected" || ev.type === "input.submitted") {
    open.delete(id);
    const raw =
      ev.type === "input.submitted"
        ? [ev.text]
        : [
            ...(ev.picked?.length ? ev.picked : (ev.optionIds ?? [])),
            ev.other,
          ];
    const val = raw
      .map((s) => String(s ?? "").trim())
      .filter(Boolean)
      .join(", ");
    return val ? `Answer to "${q}": ${val}` : `Question dismissed: "${q}"`;
  }
  const last = ev.type === "pack.interaction" ? ev.payload?.last : null;
  if (last?.type === "cc-answer")
    return `Answer to "${last.card}": ${last.label}`;
  if (last?.type === "cc-input")
    return `Answer to "${last.name}": ${last.value}`;
  if (last?.type === "cc-ask") {
    return `Artifact question${last.about ? ` (${last.about})` : ""}: ${last.text}`;
  }
  if (last?.type === "cc-answers") {
    const picks = (last.picks ?? [])
      .map((p: any) => `${p.card}: ${p.label}`)
      .join(", ");
    return `Artifact answers: ${picks}`;
  }
  if (ev.type === "decision.created") {
    return `Decision on "${q}": ${ev.verdict}${ev.note ? ` (${ev.note})` : ""}`;
  }
  if (ev.type === "feedback.created") return `Note on "${q}": ${ev.text}`;
  if (ev.type === "submit") return `Board submitted (revision ${ev.revision})`;
  return `${ev.type} on ${id || "board"}`;
}

export default function (
  pi: ExtensionAPI,
  spawnFn: typeof spawn = spawn,
  execFn = execFileAsync,
) {
  let watcher: ChildProcess | null = null;
  let closed = false;
  const open = new Map<string, string>();
  const send = (customType: string, content: string, details: unknown) =>
    pi.sendMessage(
      { customType, content, display: true, details },
      { deliverAs: "followUp", triggerTurn: true },
    );
  const dismissOpen = (details: unknown) => {
    for (const q of open.values()) {
      send("ask-answer", `Question dismissed (board closed): "${q}"`, details);
    }
    open.clear();
  };

  const follow = (replace = false) => {
    if (replace) dismissOpen({ type: "present.closed" });
    if (watcher) {
      if (!replace && !closed) return;
      watcher.kill();
      watcher = null;
    }
    closed = false;
    const child = spawnFn(
      "cc-present",
      ["watch", "--session", process.env.CC_PRESENT_SESSION_ID!],
      { stdio: ["ignore", "pipe", "ignore"] },
    );
    watcher = child;
    createInterface({ input: child.stdout! }).on("line", (line) => {
      if (!line || watcher !== child) return;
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
      const kind = String(ev.blockId ?? "").startsWith("ask-")
        ? "ask-answer"
        : "cc-present";
      send(kind, formatEvent(ev, open), ev);
    });
    child.on("error", () => (watcher = watcher === child ? null : watcher));
    child.on("close", () => (watcher = watcher === child ? null : watcher));
  };

  pi.on("session_start", (_e, ctx) => {
    process.env.CC_PRESENT_SESSION_ID = ctx.sessionManager.getSessionId();
  });
  pi.on("tool_result", (e) => {
    const cmd =
      e.toolName === "bash" && !e.isError ? String(e.input.command ?? "") : "";
    if (/\bcc-present\s+(show|start)\b/.test(cmd)) {
      follow(/\s--(replace|new)\b/.test(cmd));
    }
  });
  pi.on("session_shutdown", () => {
    watcher?.kill();
    watcher = null;
  });

  pi.registerTool({
    name: "ask",
    label: "Ask",
    description:
      "Ask once for a decision the repo cannot settle; non-blocking, answer arrives as follow-up.",
    promptSnippet:
      "Ask once for a real decision you cannot settle from the repo (non-blocking)",
    promptGuidelines: [
      "Only ask for a real decision you cannot settle from the repo; otherwise keep working.",
      "Combine related unknowns into one ask call; never ask follow-up or clarifying chains.",
      "After calling ask, continue independent work or end your turn to wait for the answer.",
    ],
    parameters: AskParams,
    async execute(_id, rawParams) {
      const { question, options } = rawParams as {
        question: string;
        options?: string[];
      };
      const id = `ask-${randomUUID().slice(0, 8)}`;
      const qid = `${id}-q`;
      const opts = options?.map((label) => ({ id: label, label }));
      const block = opts?.length
        ? { id: qid, type: "choice", options: opts }
        : { id: qid, type: "input", label: question };
      const card = {
        id,
        type: "card",
        title: question,
        mirror: false,
        children: [block],
      };
      const { stdout } = await execFn("cc-present", [
        "start",
        "--title",
        "Questions",
      ]);
      const up = execFn("cc-present", [
        "update-block",
        "-",
        "--round",
        "current",
      ]);
      up.child.stdin!.end(JSON.stringify(card));
      await up;
      open.set(qid, question);
      follow();
      const url =
        stdout.match(/^tailnet: (.+)$/m)?.[1] ??
        stdout.match(/^url: (.+)$/m)?.[1] ??
        "";
      return {
        content: [
          { type: "text", text: url ? `asked ${id} (${url})` : `asked ${id}` },
        ],
        details: { id, url },
      };
    },
  });
}
