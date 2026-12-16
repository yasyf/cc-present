import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { DiagramView } from './host/present';
import type { PackComponentProps } from './host/present';
import { defineCcPage } from 'cc-ui';
import type { CcPage, PageDoc, RowsMap, VisualRenderer } from 'cc-ui';
import {
  applyAnswersToRows,
  isDuplicateInput,
  liveVisuals,
  PAGE_EVENTS,
  parsePageEvent,
  reduceInteraction,
  resolveBlocksAssets,
  resolveRowsAssets,
  upsertVisual,
} from './logic';
import type { PageInteraction, Visual } from './logic';

interface PageBlock extends PageDoc {
  rows?: RowsMap;
  headless?: boolean;
}

const EMPTY_ROWS: RowsMap = {};

// portal mounts a host React element into a light-DOM child of <cc-page>, projected into its figure.
function portal(children: ReactNode, container: HTMLElement, key: string): ReactNode {
  return window.CcPresent!.reactDom.createPortal(children, container, key) as ReactNode;
}

export function Page({ block, value, submit, disabled }: PackComponentProps) {
  const b = block as unknown as PageBlock;
  const current = value as PageInteraction | undefined;
  const headless = Boolean(b.headless);

  const doc = useMemo<PageDoc>(
    () => ({
      title: b.title,
      blocks: resolveBlocksAssets(b.blocks),
      ...(b.summary !== undefined ? { summary: b.summary } : {}),
      ...(b.glance !== undefined ? { glance: b.glance } : {}),
    }),
    [b],
  );

  const effectiveRows = useMemo<RowsMap>(
    () => (b.rows ? applyAnswersToRows(resolveRowsAssets(b.rows), current?.answers) : EMPTY_ROWS),
    [b.rows, current?.answers],
  );

  const hostRef = useRef<HTMLDivElement>(null);
  const elRef = useRef<CcPage | null>(null);
  const latestRef = useRef<PageInteraction | undefined>(current);
  const submitRef = useRef(submit);
  const disabledRef = useRef(disabled);
  const docRef = useRef(doc);
  const rowsRef = useRef(effectiveRows);
  const headlessRef = useRef(headless);
  const mountedDocRef = useRef<PageDoc | null>(null);
  const mountedRowsRef = useRef<RowsMap | null>(null);
  const slotsRef = useRef(new Map<string, { host: HTMLElement; slot: HTMLSlotElement }>());
  const pruneRef = useRef(() => {});
  const [visuals, setVisuals] = useState<Visual[]>([]);

  submitRef.current = submit;
  disabledRef.current = disabled;
  docRef.current = doc;
  rowsRef.current = effectiveRows;
  headlessRef.current = headless;

  useEffect(() => {
    latestRef.current = current;
  }, [current]);

  useEffect(() => {
    defineCcPage();
    const host = hostRef.current;
    if (!host) return;
    const el = document.createElement('cc-page') as CcPage;
    const slots = slotsRef.current;
    // cc-ui hands every mermaid diagram's <figure> to the host after each render. Each diagram
    // key gets a light-DOM host inside <cc-page>, projected into the figure through a named
    // <slot>, as cc-ui does for hosted cards. cc-ui's DOM patch may drop and re-add the <slot>,
    // but the host never leaves the document, so an open Expand dialog stays modal and the
    // board's diagram CSS reaches it. DOT sources keep cc-ui's code block.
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
        const host = document.createElement('div');
        host.slot = `ccpu-visual-${key}`;
        host.style.display = 'block';
        host.style.minWidth = '0';
        el.appendChild(host);
        const slot = document.createElement('slot');
        slot.name = host.slot;
        s = { host, slot };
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
    el.toggleAttribute('headless', headlessRef.current);
    el.rows = rowsRef.current;
    el.doc = docRef.current;
    prune();
    mountedRowsRef.current = rowsRef.current;
    mountedDocRef.current = docRef.current;

    const onEvent = (event: Event) => {
      if (disabledRef.current) return;
      const parsed = parsePageEvent(event.type, (event as CustomEvent<unknown>).detail);
      if (!parsed) return;
      if (isDuplicateInput(latestRef.current, parsed)) return;
      const next = reduceInteraction(latestRef.current, parsed);
      latestRef.current = next;
      submitRef.current(next);
    };

    const onOpen = (event: Event) => {
      const route = (event as CustomEvent<{ route?: unknown }>).detail?.route;
      if (typeof route === 'string' && route.startsWith('https://')) {
        window.open(route, '_blank', 'noopener,noreferrer');
      }
    };

    for (const name of PAGE_EVENTS) el.addEventListener(name, onEvent);
    el.addEventListener('cc-open', onOpen);
    host.replaceChildren(el);
    elRef.current = el;

    return () => {
      for (const name of PAGE_EVENTS) el.removeEventListener(name, onEvent);
      el.removeEventListener('cc-open', onOpen);
      el.remove();
      for (const s of slots.values()) s.host.remove();
      slots.clear();
      pruneRef.current = () => {};
      setVisuals([]);
      elRef.current = null;
      mountedDocRef.current = null;
      mountedRowsRef.current = null;
    };
  }, []);

  useEffect(() => {
    elRef.current?.toggleAttribute('headless', headless);
  }, [headless]);

  useEffect(() => {
    if (elRef.current && mountedRowsRef.current !== effectiveRows) {
      mountedRowsRef.current = effectiveRows;
      elRef.current.rows = effectiveRows;
      pruneRef.current();
    }
  }, [effectiveRows]);

  useEffect(() => {
    if (elRef.current && mountedDocRef.current !== doc) {
      mountedDocRef.current = doc;
      elRef.current.doc = doc;
      pruneRef.current();
    }
  }, [doc]);

  // Memoized so a rows update re-renders <cc-page> but leaves each DiagramView untouched.
  const diagrams = useMemo(() => visuals.map((v) => portal(<DiagramView source={v.source} />, v.host, v.key)), [visuals]);

  const answerEntries = current?.answers ? Object.entries(current.answers) : [];
  const asks = current?.asks ?? [];
  const inputEntries = current?.inputs ? Object.entries(current.inputs) : [];
  const hasRecorded = answerEntries.length > 0 || asks.length > 0 || inputEntries.length > 0;

  return (
    <section className={disabled ? 'ccpu-page ccpu-disabled' : 'ccpu-page'}>
      <div className="ccpu-host" ref={hostRef} />
      {diagrams}
      {hasRecorded && (
        <div className="ccpu-recorded" role="status">
          {answerEntries.map(([card, ans]) => (
            <span key={`ans:${card}`} className="ccpu-chip">
              <span className="ccpu-chip-k">{card}</span>
              <span className="ccpu-chip-v">{ans.label}</span>
            </span>
          ))}
          {inputEntries.map(([name, inp]) => (
            <span key={`inp:${name}`} className="ccpu-chip">
              <span className="ccpu-chip-k">{name}</span>
              <span className="ccpu-chip-v">{inp.value}</span>
            </span>
          ))}
          {asks.map((ask, i) => (
            <span key={`ask:${i}`} className="ccpu-chip">
              <span className="ccpu-chip-k">{ask.about ?? 'ask'}</span>
              <span className="ccpu-chip-v">{ask.text}</span>
            </span>
          ))}
        </div>
      )}
    </section>
  );
}
