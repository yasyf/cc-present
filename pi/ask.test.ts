import { afterEach, describe, expect, test } from "bun:test";
import { EventEmitter } from "node:events";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { PassThrough } from "node:stream";
import type { ChildProcess, execFile, spawn } from "node:child_process";
import type { promisify } from "node:util";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import askExtension from "./ask.ts";

type ExecFileAsync = ReturnType<typeof promisify<typeof execFile>>;

type FakeWatch = {
  args: string[];
  killed: boolean;
  stdout: PassThrough;
  child: ChildProcess;
  emitLine(ev: unknown): Promise<void>;
  emitRaw(line: string): Promise<void>;
  close(code?: number): Promise<void>;
  fail(err: Error): Promise<void>;
};

type ExecCall = { args: string[]; input: string };
type ExecReply = { out?: string; err?: string; code?: number };
type Sent = { msg: Record<string, unknown>; opts: Record<string, unknown> };

const flush = () => new Promise<void>((r) => setTimeout(r, 10));
const origClaude = process.env.CLAUDE_CODE_SESSION_ID;
const origPresent = process.env.CC_PRESENT_SESSION_ID;

afterEach(() => {
  if (origClaude === undefined) delete process.env.CLAUDE_CODE_SESSION_ID;
  else process.env.CLAUDE_CODE_SESSION_ID = origClaude;
  if (origPresent === undefined) delete process.env.CC_PRESENT_SESSION_ID;
  else process.env.CC_PRESENT_SESSION_ID = origPresent;
});

function harness(replies: ExecReply[] = []) {
  const handlers = new Map<string, (...a: unknown[]) => unknown>();
  const sent: Sent[] = [];
  const execs: ExecCall[] = [];
  const watches: FakeWatch[] = [];
  let tool: {
    name: string;
    description: string;
    promptSnippet: string;
    promptGuidelines: string[];
    parameters: Record<string, unknown>;
    execute: (
      id: string,
      params: { question: string; options?: string[] },
      sig: unknown,
      upd: unknown,
      ctx: unknown,
    ) => Promise<{
      content: { type: string; text: string }[];
      details: { id: string; url: string };
    }>;
  } | null = null;

  const pi = {
    on(event: string, fn: (...a: unknown[]) => unknown) {
      handlers.set(event, fn);
      return () => {};
    },
    registerTool(def: NonNullable<typeof tool>) {
      tool = def;
    },
    sendMessage(msg: Record<string, unknown>, opts: Record<string, unknown>) {
      sent.push({ msg, opts });
    },
  } as unknown as ExtensionAPI;

  const spawnFn = ((_cmd: string, args: string[]) => {
    const child = new EventEmitter() as ChildProcess;
    const stdout = new PassThrough();
    Object.assign(child, { stdout });
    const w: FakeWatch = {
      args,
      killed: false,
      stdout,
      child,
      async emitLine(ev) {
        stdout.write(`${JSON.stringify(ev)}\n`);
        await flush();
      },
      async emitRaw(line) {
        stdout.write(`${line}\n`);
        await flush();
      },
      async close(code = 0) {
        stdout.end();
        await flush();
        child.emit("close", code);
        await flush();
      },
      async fail(err) {
        child.emit("error", err);
        await flush();
      },
    };
    child.kill = (() => {
      w.killed = true;
      return true;
    }) as ChildProcess["kill"];
    watches.push(w);
    return child;
  }) as unknown as typeof spawn;

  const execFn = ((_cmd: string, args: string[]) => {
    const reply = replies.shift() ?? { out: "" };
    const stdin = new PassThrough();
    let input = "";
    stdin.on("data", (d) => (input += d));
    const done = new Promise<{ stdout: string; stderr: string }>((res, rej) => {
      const finish = () => {
        execs.push({ args, input });
        if (reply.code) rej(new Error(reply.err || `exit ${reply.code}`));
        else res({ stdout: reply.out ?? "", stderr: reply.err ?? "" });
      };
      if (args.includes("-")) stdin.on("end", finish);
      else queueMicrotask(finish);
    });
    return Object.assign(done, { child: { stdin } as unknown as ChildProcess });
  }) as unknown as ExecFileAsync;

  askExtension(pi, spawnFn, execFn);
  const ctx = (sid: string) => ({
    sessionManager: { getSessionId: () => sid },
  });
  return {
    tool: tool!,
    sent,
    execs,
    watches,
    start: (sid: string) => handlers.get("session_start")!({}, ctx(sid)),
    toolResult: (toolName: string, command: string, isError = false) =>
      handlers.get("tool_result")!(
        { toolName, input: { command }, isError },
        undefined,
      ),
    shutdown: () => handlers.get("session_shutdown")!({}, undefined),
    ask: (params: { question: string; options?: string[] }) =>
      tool!.execute("t1", params, undefined, undefined, undefined),
  };
}

describe("cc-present pi ask extension", () => {
  test("matches pi-harness ask schema and guidelines", () => {
    const h = harness();
    expect(h.tool.parameters).toEqual({
      type: "object",
      properties: {
        question: {
          type: "string",
          description: "The question to ask the user",
        },
        options: {
          type: "array",
          items: { type: "string", minLength: 1 },
          description: "Choices for the user; omit for free-text input",
        },
      },
      required: ["question"],
      additionalProperties: false,
    });
    expect(h.tool.description).toBe(
      "Ask once for a decision the repo cannot settle; non-blocking, answer arrives as follow-up.",
    );
    expect(h.tool.promptSnippet).toBe(
      "Ask once for a real decision you cannot settle from the repo (non-blocking)",
    );
    expect(h.tool.promptGuidelines).toEqual([
      "Only ask for a real decision you cannot settle from the repo; otherwise keep working.",
      "Combine related unknowns into one ask call; never ask follow-up or clarifying chains.",
      "After calling ask, continue independent work or end your turn to wait for the answer.",
    ]);
  });

  test("posts choice card with mirror:false and prefers tailnet URL", async () => {
    const h = harness([
      {
        out: [
          "session: sub-1",
          "url: http://127.0.0.1:7431/p/questions--abcd",
          "tailnet: https://box.ts.net:7432/p/questions--abcd",
          "channel: inactive",
        ].join("\n"),
      },
      { out: "rev: 2\n" },
    ]);
    h.start("pi-sess-1");
    const res = await h.ask({
      question: "Retry policy?",
      options: ["Full jitter", "Decorrelated"],
    });
    const card = JSON.parse(h.execs[1]!.input);
    expect(card).toMatchObject({
      type: "card",
      title: "Retry policy?",
      mirror: false,
      children: [
        {
          id: `${card.id}-q`,
          type: "choice",
          options: [
            { id: "Full jitter", label: "Full jitter" },
            { id: "Decorrelated", label: "Decorrelated" },
          ],
        },
      ],
    });
    expect(res.details.url).toBe("https://box.ts.net:7432/p/questions--abcd");
    expect(res.content[0]!.text).toContain(
      "https://box.ts.net:7432/p/questions--abcd",
    );
  });

  test("posts input card when options are omitted or empty and uses loopback URL without tailnet", async () => {
    const h = harness([
      {
        out: "session: sub-2\nurl: http://127.0.0.1:7431/p/questions--ef01\nchannel: inactive\n",
      },
      { out: "rev: 2\n" },
      {
        out: "session: sub-2\nurl: http://127.0.0.1:7431/p/questions--ef01\nchannel: inactive\n",
      },
      { out: "rev: 3\n" },
    ]);
    h.start("pi-sess-2");
    const r1 = await h.ask({ question: "Branch name?" });
    const r2 = await h.ask({ question: "Commit note?", options: [] });
    expect(JSON.parse(h.execs[1]!.input)).toMatchObject({
      type: "card",
      title: "Branch name?",
      mirror: false,
      children: [{ type: "input", label: "Branch name?" }],
    });
    expect(JSON.parse(h.execs[3]!.input)).toMatchObject({
      type: "card",
      title: "Commit note?",
      mirror: false,
      children: [{ type: "input", label: "Commit note?" }],
    });
    expect(r1.details.url).toBe("http://127.0.0.1:7431/p/questions--ef01");
    expect(r2.details.url).toBe("http://127.0.0.1:7431/p/questions--ef01");
  });

  test("sets CC_PRESENT_SESSION_ID on session_start and ignores CLAUDE_CODE_SESSION_ID", async () => {
    process.env.CLAUDE_CODE_SESSION_ID = "claude-env-leak";
    delete process.env.CC_PRESENT_SESSION_ID;
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 1\n" },
    ]);
    h.start("pi-own-id");
    expect(process.env.CC_PRESENT_SESSION_ID).toBe("pi-own-id");
    expect(h.watches).toHaveLength(0);
    await h.ask({ question: "Proceed?" });
    expect(h.watches).toHaveLength(1);
    expect(h.watches[0]!.args).toContain("pi-own-id");
    expect(h.watches[0]!.args).not.toContain("claude-env-leak");
    expect(h.execs[0]!.args).not.toContain("--session");
    expect(h.execs[1]!.args).not.toContain("--session");
  });

  test("starts watch lazily only on ask or successful bash cc-present show/start", async () => {
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 1\n" },
    ]);
    h.start("pi-lazy");
    h.toolResult("bash", "git status");
    h.toolResult("bash", "cc-present status");
    h.toolResult("bash", "cc-present show page.json", true);
    h.toolResult("read", "cc-present show page.json");
    expect(h.watches).toHaveLength(0);

    h.toolResult("bash", "cc-present show page.json");
    expect(h.watches).toHaveLength(1);
    await h.ask({ question: "Ship?" });
    expect(h.watches).toHaveLength(1);

    h.toolResult("bash", "cc-present show --replace page.json");
    expect(h.watches[0]!.killed).toBe(true);
    expect(h.watches).toHaveLength(2);
    await h.watches[0]!.close(0);
    expect(h.watches).toHaveLength(2);
  });

  test("formats ask answers, write-ins, dismissals, ev.shown, and show artifact taps without raw JSON", async () => {
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 1\n" },
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 2\n" },
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 3\n" },
    ]);
    h.start("pi-msg");
    const rChoice = await h.ask({
      question: "Deploy?",
      options: ["Canary", "All"],
    });
    const rInput = await h.ask({ question: "Tag name?" });
    const rDismiss = await h.ask({ question: "Optional note?" });
    expect(h.watches).toHaveLength(1);

    await h.watches[0]!.emitLine({
      schemaVersion: 1,
      type: "choice.selected",
      blockId: `${rChoice.details.id}-q`,
      optionIds: ["Canary"],
    });
    await h.watches[0]!.emitLine({
      schemaVersion: 1,
      type: "input.submitted",
      blockId: `${rInput.details.id}-q`,
      text: "v1.2.3",
    });
    await h.watches[0]!.emitLine({
      schemaVersion: 1,
      type: "input.submitted",
      blockId: `${rDismiss.details.id}-q`,
      text: "   ",
    });
    await h.watches[0]!.emitLine({
      schemaVersion: 1,
      type: "decision.created",
      blockId: "plan-card",
      shown: "Rollout plan",
      verdict: "approved",
    });
    await h.watches[0]!.emitLine({
      schemaVersion: 1,
      type: "pack.interaction",
      blockId: "page-status-1234",
      payload: { last: { type: "cc-answer", card: "rollout", label: "Pause" } },
    });

    expect(
      h.sent.map((s) => ({ content: s.msg.content, opts: s.opts })),
    ).toEqual([
      {
        content: 'Answer to "Deploy?": Canary',
        opts: { deliverAs: "followUp", triggerTurn: true },
      },
      {
        content: 'Answer to "Tag name?": v1.2.3',
        opts: { deliverAs: "followUp", triggerTurn: true },
      },
      {
        content: 'Question dismissed: "Optional note?"',
        opts: { deliverAs: "followUp", triggerTurn: true },
      },
      {
        content: 'Decision on "Rollout plan": approved',
        opts: { deliverAs: "followUp", triggerTurn: true },
      },
      {
        content: 'Answer to "rollout": Pause',
        opts: { deliverAs: "followUp", triggerTurn: true },
      },
    ]);
  });

  test("wakes model on present.closed when an ask is still open, and stays silent when none are", async () => {
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 1\n" },
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 2\n" },
    ]);
    h.start("pi-close");
    await h.ask({ question: "Keep cache?" });
    await h.watches[0]!.emitLine({ schemaVersion: 1, type: "present.closed" });
    await h.watches[0]!.close(0);
    expect(h.sent).toHaveLength(1);
    expect(h.sent[0]!.msg.content).toContain("Keep cache?");
    expect(h.sent[0]!.opts).toEqual({
      deliverAs: "followUp",
      triggerTurn: true,
    });
    expect(h.watches).toHaveLength(1);

    const r2 = await h.ask({ question: "Run migrations?" });
    expect(h.watches).toHaveLength(2);
    await h.watches[1]!.emitLine({
      schemaVersion: 1,
      type: "input.submitted",
      blockId: `${r2.details.id}-q`,
      text: "yes",
    });
    await h.watches[1]!.emitLine({ schemaVersion: 1, type: "present.closed" });
    await h.watches[1]!.close(0);
    expect(h.sent).toHaveLength(2);
    expect(h.watches).toHaveLength(2);
  });

  test("wakes model with dismissal when --replace supersedes an open ask", async () => {
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 1\n" },
    ]);
    h.start("pi-replace");
    await h.ask({ question: "Ship canary?" });
    h.toolResult("bash", "cc-present show --replace page.json");
    expect(h.watches[0]!.killed).toBe(true);
    expect(h.watches).toHaveLength(2);
    expect(h.sent).toHaveLength(1);
    expect(h.sent[0]!.msg.customType).toBe("ask-answer");
    expect(h.sent[0]!.msg.content).toBe(
      'Question dismissed (board closed): "Ship canary?"',
    );
    expect(h.sent[0]!.opts).toEqual({
      deliverAs: "followUp",
      triggerTurn: true,
    });
    await h.watches[0]!.emitLine({ schemaVersion: 1, type: "present.closed" });
    await h.watches[0]!.close(0);
    expect(h.sent).toHaveLength(1);
  });

  test("skips non-JSON and malformed watch lines without crashing", async () => {
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 1\n" },
    ]);
    h.start("pi-bad");
    const r = await h.ask({ question: "Mode?", options: ["Fast", "Safe"] });
    await h.watches[0]!.emitRaw("not json {");
    await h.watches[0]!.emitRaw("null");
    await h.watches[0]!.emitRaw("{}");
    await h.watches[0]!.emitLine({ type: "channel.changed", connected: true });
    expect(h.sent).toHaveLength(0);
    await h.watches[0]!.emitLine({
      schemaVersion: 1,
      type: "choice.selected",
      blockId: `${r.details.id}-q`,
      optionIds: ["Safe"],
    });
    expect(h.sent).toHaveLength(1);
    expect(h.sent[0]!.msg.content).toBe('Answer to "Mode?": Safe');
  });

  test("session_shutdown kills watcher and drops late events", async () => {
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { out: "rev: 1\n" },
    ]);
    h.start("pi-stop");
    await h.ask({ question: "Proceed?" });
    h.shutdown();
    expect(h.watches[0]!.killed).toBe(true);
    await h.watches[0]!.emitLine({
      schemaVersion: 1,
      type: "input.submitted",
      blockId: "ask-1-q",
      text: "late",
    });
    await h.watches[0]!.close(0);
    expect(h.sent).toHaveLength(0);
    expect(h.watches).toHaveLength(1);
  });

  test("surfaces CLI failure stderr from start or update-block without starting watch", async () => {
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { err: "daemon refused update", code: 1 },
    ]);
    h.start("pi-err");
    await expect(h.ask({ question: "Fail?" })).rejects.toThrow(
      "daemon refused update",
    );
    expect(h.watches).toHaveLength(0);
  });

  test("keeps pi/ask.ts within the formatted line cap", () => {
    const src = readFileSync(join(import.meta.dir, "ask.ts"), "utf8");
    const lines = src.replace(/\n$/, "").split("\n");
    expect(lines.length).toBeLessThanOrEqual(183);
  });
});
