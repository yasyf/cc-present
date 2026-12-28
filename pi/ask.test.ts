import { describe, expect, test } from "bun:test";
import { EventEmitter } from "node:events";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { PassThrough } from "node:stream";
import type { ChildProcess, spawn } from "node:child_process";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import askExtension from "./ask.ts";

type FakeWatch = {
  args: string[];
  killed: boolean;
  stdout: PassThrough;
  child: ChildProcess;
  emitLine(ev: unknown): Promise<void>;
  close(code?: number): Promise<void>;
  fail(err: Error): Promise<void>;
};

type ExecCall = { args: string[]; input: string };
type ExecReply = { out?: string; err?: string; code?: number };
type Sent = { msg: Record<string, unknown>; opts: Record<string, unknown> };

const flush = () => new Promise<void>((r) => setTimeout(r, 10));

function harness(replies: ExecReply[] = []) {
  const handlers = new Map<string, (...a: unknown[]) => unknown>();
  const sent: Sent[] = [];
  const execs: ExecCall[] = [];
  const watches: FakeWatch[] = [];
  let tool: {
    name: string;
    parameters: Record<string, unknown>;
    execute: (
      id: string,
      params: { question: string; options?: string[] },
      sig: unknown,
      upd: unknown,
      ctx: { sessionManager: { getSessionId(): string } },
    ) => Promise<{ content: { type: string; text: string }[]; details: { id: string; url: string } }>;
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
    const stderr = new PassThrough();
    const stdin = new PassThrough();
    Object.assign(child, { stdout, stderr, stdin });
    if (args[0] === "watch") {
      const w: FakeWatch = {
        args,
        killed: false,
        stdout,
        child,
        async emitLine(ev) {
          stdout.write(`${JSON.stringify(ev)}\n`);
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
    }
    const reply = replies.shift() ?? { out: "" };
    let input = "";
    stdin.on("data", (d) => (input += d));
    stdin.on("end", () => {
      execs.push({ args, input });
      let done = 0;
      const finish = () => {
        if (++done === 2) child.emit("close", reply.code ?? 0);
      };
      stdout.once("end", finish);
      stderr.once("end", finish);
      if (reply.out) stdout.write(reply.out);
      if (reply.err) stderr.write(reply.err);
      stdout.end();
      stderr.end();
    });
    return child;
  }) as unknown as typeof spawn;

  askExtension(pi, spawnFn);
  const ctx = (sid: string) => ({ sessionManager: { getSessionId: () => sid } });
  return {
    tool: tool!,
    sent,
    execs,
    watches,
    start: (sid: string) => handlers.get("session_start")!({}, ctx(sid)),
    shutdown: () => handlers.get("session_shutdown")!({}, ctx("")),
    ask: (sid: string, params: { question: string; options?: string[] }) =>
      tool!.execute("t1", params, undefined, undefined, ctx(sid)),
  };
}

describe("cc-present pi ask extension", () => {
  test("posts choice card with mirror:false, --round current, and prefers tailnet URL", async () => {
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
    const res = await h.ask("pi-sess-1", {
      question: "Retry policy?",
      options: ["Full jitter", "Decorrelated"],
    });
    expect(h.execs[0]).toEqual({
      args: ["start", "--session", "pi-sess-1", "--title", "Questions"],
      input: "",
    });
    expect(h.execs[1]!.args).toEqual([
      "update-block",
      "-",
      "--session",
      "pi-sess-1",
      "--round",
      "current",
    ]);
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
    expect(res.content[0]!.text).toContain("https://box.ts.net:7432/p/questions--abcd");
  });

  test("posts input card when options are omitted or empty and uses loopback URL without tailnet", async () => {
    const h = harness([
      { out: "session: sub-2\nurl: http://127.0.0.1:7431/p/questions--ef01\nchannel: inactive\n" },
      { out: "rev: 2\n" },
      { out: "session: sub-2\nurl: http://127.0.0.1:7431/p/questions--ef01\nchannel: inactive\n" },
      { out: "rev: 3\n" },
    ]);
    const r1 = await h.ask("pi-sess-2", { question: "Branch name?" });
    const r2 = await h.ask("pi-sess-2", { question: "Commit note?", options: [] });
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

  test("derives session id from pi session, ignoring CLAUDE_CODE_SESSION_ID", async () => {
    const prev = process.env.CLAUDE_CODE_SESSION_ID;
    process.env.CLAUDE_CODE_SESSION_ID = "claude-env-leak";
    try {
      const h = harness([{ out: "url: http://127.0.0.1:7431/p/q\n" }, { out: "rev: 1\n" }]);
      h.start("pi-own-id");
      await h.ask("pi-own-id", { question: "Proceed?" });
      expect(h.watches[0]!.args).toEqual(["watch", "--session", "pi-own-id"]);
      expect(h.execs[0]!.args).toContain("pi-own-id");
      expect(h.execs[1]!.args).toContain("pi-own-id");
      expect(h.watches[0]!.args).not.toContain("claude-env-leak");
    } finally {
      if (prev === undefined) delete process.env.CLAUDE_CODE_SESSION_ID;
      else process.env.CLAUDE_CODE_SESSION_ID = prev;
    }
  });

  test("shares one watch for ask answers and show artifact taps as followUp messages", async () => {
    const h = harness([{ out: "url: http://127.0.0.1:7431/p/q\n" }, { out: "rev: 1\n" }]);
    h.start("pi-shared");
    await h.ask("pi-shared", { question: "Deploy?", options: ["Canary", "All"] });
    expect(h.watches).toHaveLength(1);
    const askEv = {
      schemaVersion: 1,
      type: "choice.selected",
      blockId: "ask-1-q",
      optionIds: ["Canary"],
    };
    const tapEv = {
      schemaVersion: 1,
      type: "pack.interaction",
      blockId: "page-status-1234",
      payload: { last: { type: "cc-answer", card: "rollout", label: "Pause" } },
    };
    await h.watches[0]!.emitLine(askEv);
    await h.watches[0]!.emitLine(tapEv);
    expect(h.sent).toEqual([
      {
        msg: { customType: "cc-present", content: JSON.stringify(askEv), display: true, details: askEv },
        opts: { deliverAs: "followUp", triggerTurn: true },
      },
      {
        msg: { customType: "cc-present", content: JSON.stringify(tapEv), display: true, details: tapEv },
        opts: { deliverAs: "followUp", triggerTurn: true },
      },
    ]);
  });

  test("ignores presence and close frames, respawns after present.closed, not after crash", async () => {
    const h = harness([{ out: "url: http://127.0.0.1:7431/p/q\n" }, { out: "rev: 1\n" }]);
    h.start("pi-life");
    await h.watches[0]!.emitLine({ type: "channel.changed", connected: true });
    await h.watches[0]!.emitLine({ schemaVersion: 1, type: "present.closed" });
    expect(h.sent).toHaveLength(0);
    await h.watches[0]!.close(0);
    expect(h.watches).toHaveLength(2);
    expect(h.watches[1]!.args).toEqual(["watch", "--session", "pi-life"]);
    await h.watches[1]!.fail(new Error("ENOENT"));
    await h.watches[1]!.close(1);
    expect(h.watches).toHaveLength(2);
    await h.ask("pi-life", { question: "Retry?" });
    expect(h.watches).toHaveLength(3);
  });

  test("session_shutdown kills watcher, drops late events, and does not respawn", async () => {
    const h = harness();
    h.start("pi-stop");
    await h.watches[0]!.emitLine({ schemaVersion: 1, type: "present.closed" });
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

  test("surfaces CLI failure stderr from start or update-block", async () => {
    const h = harness([
      { out: "url: http://127.0.0.1:7431/p/q\n" },
      { err: "daemon refused update", code: 1 },
    ]);
    await expect(h.ask("pi-err", { question: "Fail?" })).rejects.toThrow("daemon refused update");
  });

  test("keeps pi/ask.ts within the 80-line budget and 100-column formatting width", () => {
    const src = readFileSync(join(import.meta.dir, "ask.ts"), "utf8");
    const lines = src.replace(/\n$/, "").split("\n");
    expect(lines.length).toBeLessThanOrEqual(80);
    for (const line of lines) {
      expect(line.length).toBeLessThanOrEqual(100);
    }
  });
});
