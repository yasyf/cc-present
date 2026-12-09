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
  upsertVisual,
} from './logic';
import type { PageInteraction, Visual } from './logic';

interface PageBlock extends PageDoc {
  rows?: RowsMap;
  headless?: boolean;
}

const EMPTY_ROWS: RowsMap = {};

// portal mounts a host React element into a light-DOM node inside <cc-page>'s shadow root.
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
      blocks: b.blocks,
      ...(b.summary !== undefined ? { summary: b.summary } : {}),
      ...(b.glance !== undefined ? { glance: b.glance } : {}),
    }),
    [b],
  );

  const effectiveRows = useMemo<RowsMap>(
    () => (b.rows ? applyAnswersToRows(b.rows, current?.answers) : EMPTY_ROWS),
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
  const slotsRef = useRef(new Map<string, HTMLElement>());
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
    // cc-ui hands every mermaid diagram's <figure> to the host after each render. One slot per
    // diagram key survives cc-ui's DOM patch, so the board's DiagramView keeps its drawn SVG
    // across row updates; DOT sources keep cc-ui's code block.
    const prune = () => {
      const isLive = (v: Visual) => v.slot.getRootNode() === el.shadowRoot;
      for (const [key, slot] of slots) if (slot.getRootNode() !== el.shadowRoot) slots.delete(key);
      setVisuals((prev) => liveVisuals(prev, isLive));
    };
    const drawVisual: VisualRenderer = (fig, format, source) => {
      const key = fig.dataset.ccVisualKey;
      if (format !== 'mermaid' || !key) return false;
      let slot = slots.get(key);
      if (!slot) {
        // A tag cc-ui never draws, so its DOM patch cannot reuse the slot for its code block.
        slot = document.createElement('ccpu-visual');
        slot.dataset.preserve = '';
        slot.style.display = 'block';
        slot.style.minWidth = '0';
        slots.set(key, slot);
      }
      for (const child of Array.from(fig.children)) {
        if (child !== slot && child.tagName !== 'FIGCAPTION') child.remove();
      }
      if (fig.firstElementChild !== slot) fig.prepend(slot);
      setVisuals((prev) => upsertVisual(prev, { key, source, slot }));
      queueMicrotask(prune);
      return true;
    };
    el.visualRenderer = drawVisual;
    el.toggleAttribute('headless', headlessRef.current);
    el.rows = rowsRef.current;
    el.doc = docRef.current;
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

    for (const name of PAGE_EVENTS) el.addEventListener(name, onEvent);
    host.replaceChildren(el);
    elRef.current = el;

    return () => {
      for (const name of PAGE_EVENTS) el.removeEventListener(name, onEvent);
      el.visualRenderer = null;
      el.remove();
      slots.clear();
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
    }
  }, [effectiveRows]);

  useEffect(() => {
    if (elRef.current && mountedDocRef.current !== doc) {
      mountedDocRef.current = doc;
      elRef.current.doc = doc;
    }
  }, [doc]);

  const answerEntries = current?.answers ? Object.entries(current.answers) : [];
  const asks = current?.asks ?? [];
  const inputEntries = current?.inputs ? Object.entries(current.inputs) : [];
  const hasRecorded = answerEntries.length > 0 || asks.length > 0 || inputEntries.length > 0;

  return (
    <section className={disabled ? 'ccpu-page ccpu-disabled' : 'ccpu-page'}>
      <div className="ccpu-host" ref={hostRef} />
      {visuals.map((v) => portal(<DiagramView source={v.source} />, v.slot, v.key))}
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
