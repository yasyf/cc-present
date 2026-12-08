import { useEffect, useMemo, useRef } from 'react';
import type { PackComponentProps } from './host/present';
import { defineCcPage } from '../../vendor/cc-ui@v0.2.0/cc-page.js';
import type { CcPage, PageDoc, RowsMap } from '../../vendor/cc-ui@v0.2.0/cc-page.js';
import { applyAnswersToRows, isDuplicateInput, PAGE_EVENTS, parsePageEvent, reduceInteraction } from './logic';
import type { PageInteraction } from './logic';

interface PageBlock extends PageDoc {
  rows?: RowsMap;
  headless?: boolean;
}

const EMPTY_ROWS: RowsMap = {};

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
      el.remove();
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
