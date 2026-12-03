// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { emptyState } from './reduce';
import { createMcpAppTransport, getTransport, resetTransportForTest } from './transport';
import type { McpAppBootstrap, SnapshotPayload } from './transport';
import { installHost } from './packs/host';
import { loadPacks, resetLoadForTest } from './packs/load';
import { getPackComponent, resetPacksForTest } from './packs/registry';

interface PostedMessage {
  jsonrpc: '2.0';
  id?: number;
  method?: string;
  params?: Record<string, unknown>;
}

function makeHostBridge() {
  const posted: PostedMessage[] = [];
  const listeners = new Set<(event: MessageEvent) => void>();

  const targetWindow = {
    postMessage: (msg: unknown) => {
      posted.push(msg as PostedMessage);
    },
  };

  const listenWindow = {
    addEventListener: (_type: string, fn: EventListenerOrEventListenerObject) => {
      if (typeof fn === 'function') listeners.add(fn as (event: MessageEvent) => void);
    },
    removeEventListener: (_type: string, fn: EventListenerOrEventListenerObject) => {
      if (typeof fn === 'function') listeners.delete(fn as (event: MessageEvent) => void);
    },
  };

  const deliver = (data: unknown) => {
    const ev = { data } as MessageEvent;
    for (const fn of listeners) fn(ev);
  };

  return { posted, targetWindow, listenWindow, deliver };
}

function makeSnapshot(seq: number, title: string): SnapshotPayload {
  const state = emptyState();
  state.doc = { version: 1, title, blocks: [] };
  return { seq, revision: seq, state };
}

describe('transport', () => {
  beforeEach(() => {
    resetTransportForTest();
    resetLoadForTest();
    resetPacksForTest();
    delete window.__CC_PRESENT_MCP_APP__;
    delete document.documentElement.dataset.theme;
  });

  afterEach(() => {
    resetTransportForTest();
    delete window.__CC_PRESENT_MCP_APP__;
  });

  it('defaults to http transport and publishes window.CcPresentTransport', () => {
    const transport = getTransport();
    expect(transport.mode).toBe('http');
    expect(window.CcPresentTransport).toBe(transport);
    expect(transport.loadEmbeddedPacks()).toBeNull();
  });

  it('performs MCP Apps handshake, persists interactions, and prefills composer on submit', async () => {
    const host = makeHostBridge();
    const bootstrap: McpAppBootstrap = {
      mode: 'mcp-app',
      subjectId: 'board-alpha',
      stateTool: 'present_board_state',
      interactTool: 'present_interact',
      initialSnapshot: makeSnapshot(1, 'Round 1'),
    };

    const transport = createMcpAppTransport(bootstrap, {
      targetWindow: host.targetWindow,
      listenWindow: host.listenWindow,
      pollIntervalMs: 60_000,
    });

    // Handshake starts immediately with ui/initialize.
    expect(host.posted).toHaveLength(1);
    expect(host.posted[0]?.method).toBe('ui/initialize');
    const initId = host.posted[0]!.id!;

    // Reply with dark theme host context.
    host.deliver({
      jsonrpc: '2.0',
      id: initId,
      result: { hostContext: { theme: 'dark' } },
    });
    await Promise.resolve();
    await Promise.resolve();

    expect(document.documentElement.dataset.theme).toBe('dark');
    expect(host.posted.some((m) => m.method === 'ui/notifications/initialized')).toBe(true);

    // First loadSnapshot returns the embedded bootstrap immediately without a round trip.
    const first = await transport.loadSnapshot('board-alpha');
    expect(first.seq).toBe(1);
    expect(first.state.doc.title).toBe('Round 1');

    // Second loadSnapshot queries present_board_state over tools/call and unwraps AppStateSnapshot.
    const nextPromise = transport.loadSnapshot('board-alpha');
    await Promise.resolve();
    const stateCall = host.posted.find((m) => m.method === 'tools/call');
    expect(stateCall?.params).toEqual({
      name: 'present_board_state',
      arguments: { subject_id: 'board-alpha', since_seq: 0 },
    });
    host.deliver({
      jsonrpc: '2.0',
      id: stateCall!.id,
      result: {
        content: [
          {
            type: 'text',
            text: JSON.stringify({
              subject_id: 'board-alpha',
              cursor: 2,
              events: [],
              state: makeSnapshot(2, 'Round 2'),
            }),
          },
        ],
      },
    });
    const second = await nextPromise;
    expect(second.seq).toBe(2);
    expect(second.state.doc.title).toBe('Round 2');

    // Posting a submit interaction calls present_interact AND sends ui/message with prefill_message.
    const submitPromise = transport.postInteraction('board-alpha', 'nonce-1', { type: 'submit', revision: 2 });
    await Promise.resolve();
    const interactCall = host.posted.filter((m) => m.method === 'tools/call').at(-1);
    expect(interactCall?.params).toEqual({
      name: 'present_interact',
      arguments: {
        subject_id: 'board-alpha',
        type: 'submit',
        payload: { revision: 2, nonce: 'nonce-1' },
      },
    });
    host.deliver({
      jsonrpc: '2.0',
      id: interactCall!.id,
      result: {
        content: [
          {
            type: 'text',
            text: JSON.stringify({
              ok: true,
              seq: 3,
              prefill_message: 'Board submitted: approved ship-it.',
            }),
          },
        ],
      },
    });
    const submitRes = await submitPromise;
    expect(submitRes.ok).toBe(true);
    expect(submitRes.prefill_message).toBe('Board submitted: approved ship-it.');

    await Promise.resolve();
    await Promise.resolve();
    const uiMessage = host.posted.find((m) => m.method === 'ui/message');
    expect(uiMessage?.params).toEqual({
      role: 'user',
      content: [{ type: 'text', text: 'Board submitted: approved ship-it.' }],
    });

    // Host theme changes and tool-result snapshot pushes apply live.
    host.deliver({
      jsonrpc: '2.0',
      method: 'ui/notifications/host-context-changed',
      params: { theme: 'light' },
    });
    expect(document.documentElement.dataset.theme).toBe('light');

    const received: SnapshotPayload[] = [];
    const unsubscribe = transport.subscribeSnapshot!('board-alpha', (snap) => received.push(snap));
    host.deliver({
      jsonrpc: '2.0',
      method: 'ui/notifications/tool-result',
      params: { structuredContent: makeSnapshot(4, 'Round 4') },
    });
    expect(received).toHaveLength(1);
    expect(received[0]!.state.doc.title).toBe('Round 4');

    unsubscribe();
    transport.dispose();
  });

  it('loads embedded window.CcPresent v1 packs without fetching /api/packs', async () => {
    installHost();
    const Card = () => null;
    const importSpy = vi.fn().mockResolvedValue({
      default: { hostApi: 1, blocks: { card: Card } },
    });

    window.__CC_PRESENT_MCP_APP__ = {
      mode: 'mcp-app',
      subjectId: 'board-packs',
      initialSnapshot: makeSnapshot(1, 'With Packs'),
      packs: {
        hostApi: 1,
        packs: [
          {
            name: 'demo',
            version: '1.0.0',
            description: 'Demo pack',
            bundle: '/packs/demo/dist/pack.js?v=1.0.0',
            styles: '/packs/demo/dist/pack.css?v=1.0.0',
            blocks: [{ type: 'demo.card', interactive: false, optional: false, schema: {} }],
          },
        ],
        dropped: [],
        bundles: {
          '/packs/demo/dist/pack.js?v=1.0.0': 'export default { hostApi: 1, blocks: { card: () => null } };',
        },
        styles: {
          '/packs/demo/dist/pack.css?v=1.0.0': '.demo-card { color: red; }',
        },
      },
    };

    const transport = getTransport();
    expect(transport.mode).toBe('mcp-app');

    await loadPacks(fetch, importSpy);
    expect(importSpy).toHaveBeenCalledTimes(1);
    expect(getPackComponent('demo.card')).toBe(Card);
    expect(document.querySelector('style[data-pack-style="/packs/demo/dist/pack.css?v=1.0.0"]')?.textContent).toBe(
      '.demo-card { color: red; }',
    );
  });
});
