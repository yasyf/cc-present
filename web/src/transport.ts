// Transport abstraction separating HTTP+SSE (localhost/tailnet/iOS) from the
// MCP Apps JSON-RPC 2.0 postMessage bridge (Cursor IDE inline iframe).
// Published on window.CcPresentTransport so embedded packs and tests share one
// surface without altering browser behavior.

import { request } from '@cc-interact/react';
import { withToken } from './token';
import type { Interaction, PresentState, RoundRecord } from './events';
import type { DroppedInfo, PackInfo } from './packs/manifest';

export interface SnapshotPayload {
  seq: number;
  revision: number;
  state: PresentState;
}

export interface InteractResponse {
  ok?: boolean;
  seq?: number;
  prefill_message?: string;
  [key: string]: unknown;
}

export interface EmbeddedPacksPayload {
  hostApi: number;
  packs: PackInfo[];
  dropped: DroppedInfo[];
  bundles: Record<string, string>;
  styles: Record<string, string>;
}

export interface McpAppBootstrap {
  mode?: 'mcp-app';
  subjectId: string;
  slug?: string;
  url?: string;
  stateTool?: string;
  interactTool?: string;
  initialSnapshot?: SnapshotPayload;
  packs?: EmbeddedPacksPayload;
}

export interface CcPresentTransport {
  readonly mode: 'http' | 'mcp-app';
  getInitialSubject(): string | null;
  loadSnapshot(subject: string): Promise<SnapshotPayload>;
  loadRounds(subject: string): Promise<RoundRecord[]>;
  postInteraction(subject: string, nonce: string, interaction: Interaction): Promise<InteractResponse>;
  reportTouching(subject: string, blockId: string): void;
  loadEmbeddedPacks(): EmbeddedPacksPayload | null;
  subscribeSnapshot?(subject: string, onSnapshot: (snap: SnapshotPayload) => void): () => void;
}

declare global {
  interface Window {
    CcPresentTransport?: CcPresentTransport;
    __CC_PRESENT_MCP_APP__?: McpAppBootstrap;
  }
}

export function subjectFromPath(): string | null {
  const match = /^\/p\/(.+)$/.exec(window.location.pathname);
  return match && match[1] ? decodeURIComponent(match[1]) : null;
}

export function createHttpTransport(): CcPresentTransport {
  return {
    mode: 'http',
    getInitialSubject: subjectFromPath,
    loadSnapshot(subject: string): Promise<SnapshotPayload> {
      return request<SnapshotPayload>(withToken(`/api/state?session=${encodeURIComponent(subject)}`));
    },
    loadRounds(subject: string): Promise<RoundRecord[]> {
      return request<{ history: RoundRecord[] }>(
        withToken(`/api/rounds?session=${encodeURIComponent(subject)}`),
      ).then((res) => res.history);
    },
    postInteraction(subject: string, nonce: string, interaction: Interaction): Promise<InteractResponse> {
      return request<InteractResponse>(withToken('/api/interactions'), {
        method: 'POST',
        body: JSON.stringify({ subject, nonce, interaction }),
      });
    },
    reportTouching(subject: string, blockId: string): void {
      void request(withToken('/api/touching'), {
        method: 'POST',
        body: JSON.stringify({ subject, blockId }),
      }).catch(() => undefined);
    },
    loadEmbeddedPacks(): EmbeddedPacksPayload | null {
      return null;
    },
  };
}

interface JsonRpcRequest {
  jsonrpc: '2.0';
  id: number;
  method: string;
  params?: Record<string, unknown>;
}

interface JsonRpcNotification {
  jsonrpc: '2.0';
  method: string;
  params?: Record<string, unknown>;
}

interface JsonRpcResponse {
  jsonrpc?: '2.0';
  id?: number | string;
  method?: string;
  params?: Record<string, unknown>;
  result?: unknown;
  error?: { code?: number; message?: string };
}

interface PendingCall {
  resolve: (value: unknown) => void;
  reject: (err: Error) => void;
  timer: ReturnType<typeof setTimeout>;
}

const RPC_TIMEOUT_MS = 15_000;
const POLL_INTERVAL_MS = 2500;
const MCP_APP_PROTOCOL_VERSION = '2026-01-26';

export interface McpAppTransportOptions {
  targetWindow?: Pick<Window, 'postMessage'>;
  listenWindow?: Pick<Window, 'addEventListener' | 'removeEventListener'>;
  pollIntervalMs?: number;
  rpcTimeoutMs?: number;
}

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null;
}

function extractToolPayload(result: unknown): Record<string, unknown> {
  if (!isPlainObject(result)) return {};
  const isError = result.isError === true;
  if (isPlainObject(result.structuredContent) && !isError) {
    return result.structuredContent;
  }
  const content = Array.isArray(result.content) ? result.content : [];
  const textEntry = content.find(
    (entry): entry is { type: string; text: string } =>
      isPlainObject(entry) && entry.type === 'text' && typeof entry.text === 'string',
  );
  if (isError) {
    throw new Error(textEntry?.text || 'MCP tool call failed');
  }
  if (!textEntry) return {};
  try {
    const parsed: unknown = JSON.parse(textEntry.text);
    return isPlainObject(parsed) ? parsed : {};
  } catch {
    return {};
  }
}

function parseSnapshot(payload: Record<string, unknown>): SnapshotPayload | null {
  // Handle cc-interact AppStateSnapshot envelope: { subject_id, cursor, events, state: { seq, revision, state } }
  const candidate =
    isPlainObject(payload.state) && isPlainObject(payload.state.state)
      ? payload.state
      : payload;
  if (!isPlainObject(candidate.state)) return null;
  const seq = typeof candidate.seq === 'number' ? candidate.seq : 0;
  const revision = typeof candidate.revision === 'number' ? candidate.revision : 0;
  return {
    seq,
    revision,
    state: candidate.state as unknown as PresentState,
  };
}

function applyHostTheme(theme: unknown): void {
  if (typeof document === 'undefined') return;
  if (theme === 'light' || theme === 'dark') {
    document.documentElement.dataset.theme = theme;
  }
}

export function createMcpAppTransport(
  bootstrap: McpAppBootstrap,
  options: McpAppTransportOptions = {},
): CcPresentTransport & { dispose(): void } {
  const stateTool = bootstrap.stateTool || 'present_board_state';
  const interactTool = bootstrap.interactTool || 'present_interact';
  const targetWindow = options.targetWindow ?? window.parent;
  const listenWindow = options.listenWindow ?? window;
  const pollIntervalMs = options.pollIntervalMs ?? POLL_INTERVAL_MS;
  const rpcTimeoutMs = options.rpcTimeoutMs ?? RPC_TIMEOUT_MS;

  let nextId = 1;
  const pending = new Map<number, PendingCall>();
  const listeners = new Set<(snap: SnapshotPayload) => void>();
  let usedInitialSnapshot = false;
  let lastSnapshot: SnapshotPayload | null = bootstrap.initialSnapshot ?? null;
  let initPromise: Promise<void> | null = null;
  let disposed = false;

  const post = (msg: JsonRpcRequest | JsonRpcNotification | { jsonrpc: '2.0'; id: number | string; result: Record<string, unknown> }) => {
    if (disposed || !targetWindow || targetWindow === window) return;
    targetWindow.postMessage(msg, '*');
  };

  const rpc = (method: string, params?: Record<string, unknown>): Promise<unknown> => {
    if (disposed) return Promise.reject(new Error('MCP App transport disposed'));
    if (!targetWindow || targetWindow === window) {
      return Promise.reject(new Error('No parent MCP Apps host window available'));
    }
    const id = nextId++;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        pending.delete(id);
        reject(new Error(`MCP Apps ${method} timed out`));
      }, rpcTimeoutMs);
      pending.set(id, { resolve, reject, timer });
      post({ jsonrpc: '2.0', id, method, params });
    });
  };

  const ensureInitialized = (): Promise<void> => {
    if (initPromise) return initPromise;
    initPromise = (async () => {
      try {
        const res = await rpc('ui/initialize', {
          appInfo: { name: 'cc-present', version: '1.0.0' },
          appCapabilities: {},
          protocolVersion: MCP_APP_PROTOCOL_VERSION,
        });
        if (isPlainObject(res) && isPlainObject(res.hostContext)) {
          applyHostTheme(res.hostContext.theme);
        }
        post({ jsonrpc: '2.0', method: 'ui/notifications/initialized', params: {} });
      } catch {
        // Host may already be initialized or answer tools/call directly.
      }
    })();
    return initPromise;
  };

  const notifyListeners = (snap: SnapshotPayload) => {
    if (
      lastSnapshot &&
      snap.seq === lastSnapshot.seq &&
      snap.revision === lastSnapshot.revision
    ) {
      return;
    }
    lastSnapshot = snap;
    for (const cb of listeners) cb(snap);
  };

  const onMessage = (event: MessageEvent) => {
    if (!isPlainObject(event.data) || event.data.jsonrpc !== '2.0') return;
    const data = event.data as JsonRpcResponse;

    if (typeof data.id === 'number' && pending.has(data.id) && !data.method) {
      const call = pending.get(data.id)!;
      pending.delete(data.id);
      clearTimeout(call.timer);
      if (data.error) {
        call.reject(new Error(data.error.message || `MCP Apps error (${data.error.code ?? -1})`));
      } else {
        call.resolve(data.result);
      }
      return;
    }

    if (data.method === 'ui/notifications/host-context-changed' && isPlainObject(data.params)) {
      applyHostTheme(data.params.theme);
      return;
    }

    if (data.method === 'ui/notifications/tool-result' && isPlainObject(data.params)) {
      try {
        const payload = extractToolPayload(data.params);
        const snap = parseSnapshot(payload);
        if (snap) notifyListeners(snap);
      } catch {
        // Ignore error tool-result notifications from unrelated tools.
      }
      return;
    }

    if (data.method === 'ui/resource-teardown' && (typeof data.id === 'number' || typeof data.id === 'string')) {
      post({ jsonrpc: '2.0', id: data.id, result: {} });
    }
  };

  listenWindow.addEventListener('message', onMessage as EventListener);

  let resizeObserver: ResizeObserver | null = null;
  if (typeof ResizeObserver !== 'undefined' && typeof document !== 'undefined' && document.body) {
    resizeObserver = new ResizeObserver(() => {
      if (disposed) return;
      const height = Math.ceil(document.documentElement.scrollHeight);
      const width = Math.ceil(document.documentElement.scrollWidth);
      post({
        jsonrpc: '2.0',
        method: 'ui/notifications/size-changed',
        params: { width, height },
      });
    });
    resizeObserver.observe(document.body);
  }

  // Kick off the MCP Apps handshake immediately so theme and host notifications flow early.
  void ensureInitialized();

  const callTool = async (name: string, args: Record<string, unknown>): Promise<Record<string, unknown>> => {
    await ensureInitialized();
    const res = await rpc('tools/call', { name, arguments: args });
    return extractToolPayload(res);
  };

  const fetchSnapshot = async (subject: string): Promise<SnapshotPayload> => {
    const payload = await callTool(stateTool, { subject_id: subject, since_seq: 0 });
    const snap = parseSnapshot(payload);
    if (!snap) throw new Error('MCP App state tool returned an invalid board snapshot');
    return snap;
  };

  const sendPrefillMessage = async (text: string): Promise<void> => {
    const trimmed = text.trim();
    if (!trimmed) return;
    try {
      await ensureInitialized();
      await rpc('ui/message', {
        role: 'user',
        content: [{ type: 'text', text: trimmed }],
      });
    } catch {
      // Host may not support ui/message; interaction is already persisted in SQLite.
    }
  };

  return {
    mode: 'mcp-app',
    getInitialSubject(): string | null {
      return bootstrap.subjectId || subjectFromPath();
    },
    async loadSnapshot(subject: string): Promise<SnapshotPayload> {
      if (!usedInitialSnapshot && bootstrap.initialSnapshot && (!bootstrap.subjectId || bootstrap.subjectId === subject)) {
        usedInitialSnapshot = true;
        lastSnapshot = bootstrap.initialSnapshot;
        return bootstrap.initialSnapshot;
      }
      const snap = await fetchSnapshot(subject);
      lastSnapshot = snap;
      return snap;
    },
    async loadRounds(subject: string): Promise<RoundRecord[]> {
      const snap = await fetchSnapshot(subject);
      return snap.state.rounds.history.filter(
        (entry): entry is RoundRecord => 'blocks' in entry,
      );
    },
    async postInteraction(subject: string, nonce: string, interaction: Interaction): Promise<InteractResponse> {
      const { type, ...rest } = interaction;
      const res = (await callTool(interactTool, {
        subject_id: subject,
        type,
        payload: { ...rest, nonce },
      })) as InteractResponse;
      if (type === 'submit') {
        const prefill =
          typeof res.prefill_message === 'string' && res.prefill_message.trim()
            ? res.prefill_message
            : 'I have submitted my decisions on the board.';
        void sendPrefillMessage(prefill);
      }
      return res;
    },
    reportTouching(): void {
      // No HTTP /api/touching endpoint in MCP App iframe mode.
    },
    loadEmbeddedPacks(): EmbeddedPacksPayload | null {
      return bootstrap.packs ?? null;
    },
    subscribeSnapshot(subject: string, onSnapshot: (snap: SnapshotPayload) => void): () => void {
      listeners.add(onSnapshot);
      let active = true;
      const poll = async () => {
        if (!active || disposed) return;
        if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;
        try {
          const snap = await fetchSnapshot(subject);
          if (active) notifyListeners(snap);
        } catch {
          // Transient host RPC failure; retry on next poll tick.
        }
      };
      const timer = setInterval(() => {
        void poll();
      }, pollIntervalMs);
      return () => {
        active = false;
        clearInterval(timer);
        listeners.delete(onSnapshot);
      };
    },
    dispose(): void {
      disposed = true;
      listenWindow.removeEventListener('message', onMessage as EventListener);
      resizeObserver?.disconnect();
      for (const call of pending.values()) {
        clearTimeout(call.timer);
        call.reject(new Error('MCP App transport disposed'));
      }
      pending.clear();
      listeners.clear();
    },
  };
}

let cachedTransport: CcPresentTransport | null = null;

export function getTransport(): CcPresentTransport {
  if (typeof window !== 'undefined' && window.CcPresentTransport) {
    return window.CcPresentTransport;
  }
  if (!cachedTransport) {
    const bootstrap = typeof window !== 'undefined' ? window.__CC_PRESENT_MCP_APP__ : undefined;
    cachedTransport = bootstrap ? createMcpAppTransport(bootstrap) : createHttpTransport();
    if (typeof window !== 'undefined') {
      window.CcPresentTransport = cachedTransport;
    }
  }
  return cachedTransport;
}

export interface ClientStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

const memoryBacking = new Map<string, string>();
const memoryStorage: ClientStorage = {
  getItem: (key) => memoryBacking.get(key) ?? null,
  setItem: (key, value) => {
    memoryBacking.set(key, value);
  },
  removeItem: (key) => {
    memoryBacking.delete(key);
  },
};

export function getClientStorage(): ClientStorage {
  if (getTransport().mode !== 'mcp-app') return localStorage;
  try {
    void localStorage.getItem('cc-present:probe');
    return localStorage;
  } catch {
    return memoryStorage;
  }
}

export function resetTransportForTest(): void {
  if (cachedTransport && 'dispose' in cachedTransport && typeof cachedTransport.dispose === 'function') {
    cachedTransport.dispose();
  }
  cachedTransport = null;
  memoryBacking.clear();
  if (typeof window !== 'undefined') {
    delete window.CcPresentTransport;
  }
}
