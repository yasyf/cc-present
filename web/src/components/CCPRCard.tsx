import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { defineCcPage } from 'cc-ui';
import type { CcPage, ChangeBlock, PageDoc, VisualRenderer } from 'cc-ui';
import { DiagramView } from './DiagramView';

interface VisualSlot {
  key: string;
  source: string;
  host: HTMLElement;
}

const SHADOW_THEME_PATCH = `
.cc-focus-card { background: var(--cc-paper); }
.cc-quote, .cc-code-wrap, .cc-pre { background: var(--cc-panel); }
.cc-pr-alert.tone-bad { border-color: var(--cc-line); border-left-color: var(--cc-line); background: var(--cc-panel); }
.cc-pr-section.highlight-warn { border-color: color-mix(in srgb, var(--cc-warn) 45%, var(--cc-line)); }
.cc-pr-section.highlight-good { border-color: color-mix(in srgb, var(--cc-good) 45%, var(--cc-line)); }
:host([data-no-ask]) [data-key^="ask-"] { display: none; }
`;

function upsertVisual(list: VisualSlot[], next: VisualSlot): VisualSlot[] {
  const idx = list.findIndex((v) => v.key === next.key);
  if (idx < 0) return [...list, next];
  const prev = list[idx]!;
  if (prev.source === next.source && prev.host === next.host) return list;
  const copy = [...list];
  copy[idx] = next;
  return copy;
}

function liveVisuals(list: VisualSlot[], keep: (v: VisualSlot) => boolean): VisualSlot[] {
  const filtered = list.filter(keep);
  return filtered.length === list.length ? list : filtered;
}

export interface CCPRCardProps {
  block: ChangeBlock;
  onAnswer?: (label: string, head?: string) => void;
  onAsk?: (text: string) => void;
}

export function CCPRCard({ block, onAnswer, onAsk }: CCPRCardProps) {
  const hostRef = useRef<HTMLDivElement>(null);
  const elRef = useRef<CcPage | null>(null);
  const onAnswerRef = useRef(onAnswer);
  const onAskRef = useRef(onAsk);
  const slotsRef = useRef(new Map<string, { host: HTMLElement; slot: HTMLSlotElement }>());
  const pruneRef = useRef(() => {});
  const mountedDocRef = useRef<PageDoc | null>(null);
  const [visuals, setVisuals] = useState<VisualSlot[]>([]);

  onAnswerRef.current = onAnswer;
  onAskRef.current = onAsk;

  const doc = useMemo<PageDoc>(
    () => ({
      title: block.headline ?? block.title ?? `Pull request #${block.number ?? ''}`,
      blocks: [block],
    }),
    [block],
  );
  const docRef = useRef(doc);
  docRef.current = doc;

  useEffect(() => {
    defineCcPage();
    const container = hostRef.current;
    if (!container) return;

    const el = document.createElement('cc-page') as CcPage;
    el.setAttribute('headless', '');
    if (!onAskRef.current) el.setAttribute('data-no-ask', '');
    if (el.shadowRoot) {
      const patchStyle = document.createElement('style');
      patchStyle.textContent = SHADOW_THEME_PATCH;
      el.shadowRoot.appendChild(patchStyle);
    }

    const slots = slotsRef.current;
    const prune = () => {
      for (const [key, s] of slots) {
        if (s.slot.getRootNode() === el.shadowRoot) continue;
        s.host.remove();
        slots.delete(key);
      }
      setVisuals((prev) => liveVisuals(prev, (v) => slots.get(v.key)?.host === v.host));
    };

    const drawVisual: VisualRenderer = (fig, format, source) => {
      const key = fig.dataset.ccVisualKey;
      if (format !== 'mermaid' || !key) return false;
      let s = slots.get(key);
      if (!s) {
        const lightHost = document.createElement('div');
        lightHost.slot = `cc-pr-visual-${key}`;
        lightHost.style.display = 'block';
        lightHost.style.minWidth = '0';
        el.appendChild(lightHost);
        const slot = document.createElement('slot');
        slot.name = lightHost.slot;
        s = { host: lightHost, slot };
        slots.set(key, s);
      }
      for (const child of Array.from(fig.children)) {
        if (child !== s.slot && child.tagName !== 'FIGCAPTION') child.remove();
      }
      if (fig.firstElementChild !== s.slot) fig.prepend(s.slot);
      setVisuals((prev) => upsertVisual(prev, { key, source, host: s.host }));
      return true;
    };

    pruneRef.current = prune;
    el.visualRenderer = drawVisual;
    el.doc = docRef.current;
    mountedDocRef.current = docRef.current;
    prune();

    const handleAnswer = (event: Event) => {
      const detail = (event as CustomEvent<{ label?: unknown; head?: unknown }>).detail;
      if (typeof detail?.label === 'string') {
        onAnswerRef.current?.(detail.label, typeof detail.head === 'string' ? detail.head : undefined);
      }
    };
    const handleAsk = (event: Event) => {
      const detail = (event as CustomEvent<{ text?: unknown }>).detail;
      if (typeof detail?.text === 'string' && detail.text.trim()) {
        onAskRef.current?.(detail.text.trim());
      }
    };
    const handleOpen = (event: Event) => {
      const detail = (event as CustomEvent<{ route?: unknown }>).detail;
      if (typeof detail?.route === 'string' && detail.route.startsWith('https://')) {
        window.open(detail.route, '_blank', 'noopener,noreferrer');
      }
    };

    el.addEventListener('cc-answer', handleAnswer);
    el.addEventListener('cc-ask', handleAsk);
    el.addEventListener('cc-open', handleOpen);
    container.replaceChildren(el);
    elRef.current = el;

    return () => {
      el.removeEventListener('cc-answer', handleAnswer);
      el.removeEventListener('cc-ask', handleAsk);
      el.removeEventListener('cc-open', handleOpen);
      el.remove();
      for (const s of slots.values()) s.host.remove();
      slots.clear();
      pruneRef.current = () => {};
      setVisuals([]);
      elRef.current = null;
      mountedDocRef.current = null;
    };
  }, []);

  const hasAsk = Boolean(onAsk);
  useEffect(() => {
    const el = elRef.current;
    if (!el) return;
    if (hasAsk) el.removeAttribute('data-no-ask');
    else el.setAttribute('data-no-ask', '');
  }, [hasAsk]);

  useEffect(() => {
    if (!elRef.current || mountedDocRef.current === doc) return;
    mountedDocRef.current = doc;
    elRef.current.doc = doc;
    pruneRef.current();
  }, [doc]);

  const diagrams = useMemo(
    () =>
      visuals.map((v) =>
        createPortal(
          <DiagramView block={{ id: `pr-diag:${v.key}`, type: 'diagram', kind: 'mermaid', source: v.source }} />,
          v.host,
          v.key,
        ),
      ),
    [visuals],
  );

  return (
    <div className="cc-pr-host">
      <div ref={hostRef} />
      {diagrams}
    </div>
  );
}
