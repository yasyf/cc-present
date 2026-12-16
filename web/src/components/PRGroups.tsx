import { useEffect, useMemo, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useGroupReadOnly } from '@cc-interact/react';
import type { PRGroup, PRGroups as PRGroupsBlock, PRRow } from '../schema';
import type { Decision, Interactions } from '../events';
import { useSubject } from '../api';
import { draftStore, useDrafts } from '../drafts';
import { usePresent } from '../present';
import { useDecidable } from '../keyboard';
import { renderInlineMarkdown } from '../markdown';
import { buildPRRowChange, fetchPR, type PRLive } from '../pr';
import {
  allRows,
  approveGroup,
  givenLine,
  prRowId,
  rowVerdict,
  tally,
  toggleEntry,
  type VerdictEntry,
} from '../prgroups';
import { uuid } from '../uuid';
import { Button } from './Button';
import { CCPRCard } from './CCPRCard';
import { PRFiles, prQueryKey } from './PRView';

const ROW_NOTES = 'row-notes';
const STATE_LABEL = { approved: 'Approved', held: 'Held' } as const;

function useVisible(ref: RefObject<HTMLElement | null>): boolean {
  const [visible, setVisible] = useState(() => typeof IntersectionObserver === 'undefined');
  useEffect(() => {
    if (visible) return;
    const node = ref.current;
    if (!node) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { rootMargin: '300px' },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [ref, visible]);
  return visible;
}

export function PRGroups({ block, interactions }: { block: PRGroupsBlock; interactions: Interactions }) {
  const { post, closed, roundOver } = usePresent();
  const readOnly = useGroupReadOnly();
  const locked = closed || readOnly || (roundOver ?? false);
  const verdicts = interactions.triage[block.id] ?? {};
  const all = allRows(block);
  const total = tally(all, verdicts);
  const waiting = (row: PRRow) => rowVerdict(row, verdicts[prRowId(row.number)]).kind !== 'current';
  const rows = all.filter(waiting);
  const groups = block.groups.map((g) => ({ ...g, prs: g.prs.filter(waiting) })).filter((g) => g.prs.length > 0);
  const answered = all.filter((row) => !waiting(row));
  const [rowCursor, setRowCursor] = useState(0);

  function send(merge: Record<string, VerdictEntry>) {
    if (Object.keys(merge).length === 0) return Promise.resolve(true);
    return post({ type: 'triage.decided', blockId: block.id, verdicts: merge });
  }

  function ask(rowNumber: number, text: string) {
    if (locked) return;
    void post({ type: 'feedback.created', id: uuid(), blockId: block.id, text: `#${rowNumber}: ${text}` });
  }

  const { ref, cursor } = useDecidable(block.id, {
    kind: 'triage',
    disabled: locked,
    verdict: (target) => {
      const row = rows[rowCursor];
      if (row) void send({ [prRowId(row.number)]: toggleEntry(row, verdicts[prRowId(row.number)], target) });
    },
    clear: () => {
      const row = rows[rowCursor];
      if (row && verdicts[prRowId(row.number)]) void send({ [prRowId(row.number)]: { verdict: 'cleared' } });
    },
    choose: (n) => {
      if (n >= 1 && n <= rows.length) setRowCursor(n - 1);
    },
  });
  const cursorId = cursor && rows[rowCursor] ? prRowId(rows[rowCursor]!.number) : undefined;

  return (
    <div className="prg" ref={ref} data-kbd-cursor={cursor || undefined}>
      <div className="prg-head">
        {block.prompt && <p className="prg-prompt">{block.prompt}</p>}
        <p className="prg-tally" aria-live="polite">
          <span className="prg-tally-approved">{total.approved} approved</span>
          {total.held > 0 && <span className="prg-tally-held">{total.held} held</span>}
          {total.open > 0 && <span className="prg-tally-open">{total.open} waiting on you</span>}
        </p>
      </div>
      {groups.map((group) => (
        <Group
          key={group.id}
          block={block}
          group={group}
          verdicts={verdicts}
          locked={locked}
          cursorId={cursorId}
          onFocusRow={(id) => setRowCursor(rows.findIndex((r) => prRowId(r.number) === id))}
          onAsk={ask}
          send={send}
        />
      ))}
      {answered.length > 0 && <Answered block={block} rows={answered} verdicts={verdicts} locked={locked} send={send} />}
    </div>
  );
}

function Answered({
  block,
  rows,
  verdicts,
  locked,
  send,
}: {
  block: PRGroupsBlock;
  rows: PRRow[];
  verdicts: Record<string, Decision>;
  locked: boolean;
  send: (merge: Record<string, VerdictEntry>) => Promise<boolean>;
}) {
  const t = tally(rows, verdicts);
  const summary = [`${t.approved} approved, landing`, ...(t.held > 0 ? [`${t.held} held`] : [])].join(' · ');
  return (
    <details className="prg-answered">
      <summary className="prg-answered-summary">{summary}</summary>
      <ul className="prg-answered-rows">
        {rows.map((row) => {
          const id = prRowId(row.number);
          const v = rowVerdict(row, verdicts[id]);
          if (v.kind !== 'current') return null;
          const state = v.decision.verdict === 'approved' ? 'approved' : 'held';
          return (
            <li key={id} className={`prg-answered-row prg-${state}`} data-row={id}>
              <span className="prg-row-line">
                <span className="prg-num">#{row.number}</span>
                <span className={`prg-state prg-state-${state}`}>{STATE_LABEL[state]}</span>
              </span>
              <span className="prg-title">{row.title}</span>
              <p className="prg-given">{givenLine(v, row)}</p>
              {v.decision.note && <p className="prg-note">{v.decision.note}</p>}
              {!locked && <RowNote block={block} row={row} decision={v.decision} send={send} />}
            </li>
          );
        })}
      </ul>
    </details>
  );
}

interface GroupProps {
  block: PRGroupsBlock;
  group: PRGroup;
  verdicts: Record<string, Decision>;
  locked: boolean;
  cursorId: string | undefined;
  onFocusRow: (id: string) => void;
  onAsk: (rowNumber: number, text: string) => void;
  send: (merge: Record<string, VerdictEntry>) => Promise<boolean>;
}

function Group({ block, group, verdicts, locked, cursorId, onFocusRow, onAsk, send }: GroupProps) {
  return (
    <section className="prg-group" aria-labelledby={`${block.id}-${group.id}`}>
      <header className="prg-group-head">
        <h3 className="prg-group-title" id={`${block.id}-${group.id}`}>
          {group.title}
        </h3>
        <p className="prg-group-summary" dangerouslySetInnerHTML={{ __html: renderInlineMarkdown(group.summary) }} />
        <div className="prg-group-bar">
          <span className="prg-group-count">{group.prs.length} waiting on you</span>
          {!locked && (
            <Button variant="secondary" className="prg-approve-all" onClick={() => void send(approveGroup(group, verdicts))}>
              Approve all in this group
            </Button>
          )}
        </div>
      </header>
      <ol className="prg-rows">
        {group.prs.map((row) => {
          const id = prRowId(row.number);
          return (
            <Row
              key={id}
              block={block}
              row={row}
              decision={verdicts[id]}
              locked={locked}
              cursored={cursorId === id}
              onFocus={() => onFocusRow(id)}
              onAsk={(text) => onAsk(row.number, text)}
              send={send}
            />
          );
        })}
      </ol>
    </section>
  );
}

interface RowProps {
  block: PRGroupsBlock;
  row: PRRow;
  decision: Decision | undefined;
  locked: boolean;
  cursored: boolean;
  onFocus: () => void;
  onAsk: (text: string) => void;
  send: (merge: Record<string, VerdictEntry>) => Promise<boolean>;
}

function Row({ block, row, decision, locked, cursored, onFocus, onAsk, send }: RowProps) {
  const { subject } = useSubject();
  const itemRef = useRef<HTMLLIElement>(null);
  const visible = useVisible(itemRef);
  const id = prRowId(row.number);
  const v = rowVerdict(row, decision);
  const state = v.kind === 'stale' ? 'stale' : 'open';

  const query = useQuery<PRLive, Error>({
    queryKey: prQueryKey(subject, { id: block.id, repo: block.repo, number: row.number, files: row.files }),
    queryFn: () => fetchPR(subject, { id: block.id, repo: block.repo, number: row.number }),
    staleTime: 60_000,
    retry: false,
    enabled: visible,
  });

  const change = useMemo(
    () => buildPRRowChange(block.repo, row, decision, query.data, locked),
    [block.repo, row, decision, query.data, locked],
  );

  function decide(target: 'approved' | 'rejected') {
    if (locked) return;
    void send({ [id]: toggleEntry(row, decision, target) });
  }

  return (
    <li
      ref={itemRef}
      className={`prg-row prg-${state}${cursored ? ' cursor' : ''}`}
      data-row={id}
      onFocus={onFocus}
    >
      <CCPRCard
        block={change}
        onAnswer={
          locked
            ? undefined
            : (label) => {
                if (label === 'Approve') decide('approved');
                else if (label === 'Hold') decide('rejected');
              }
        }
        onAsk={locked ? undefined : onAsk}
      />
      {decision?.note && <p className="prg-note">{decision.note}</p>}
      {query.data && query.data.files.length > 0 && (
        <PRFiles pr={query.data} filtered={(row.files?.length ?? 0) > 0} />
      )}
    </li>
  );
}

function RowNote({
  block,
  row,
  decision,
  send,
}: {
  block: PRGroupsBlock;
  row: PRRow;
  decision: Decision;
  send: (merge: Record<string, VerdictEntry>) => Promise<boolean>;
}) {
  const id = prRowId(row.number);
  const drafts = useDrafts<string>(block.id, ROW_NOTES);
  const draft = drafts.get(id);
  const ref = useRef<HTMLTextAreaElement>(null);

  function openEditor() {
    draftStore.setEntry(block.id, ROW_NOTES, id, decision.note ?? '');
    requestAnimationFrame(() => ref.current?.focus());
  }

  async function save() {
    const sent = draft ?? '';
    const entry: VerdictEntry = { verdict: decision.verdict, head: row.head };
    if (sent.trim()) entry.note = sent.trim();
    const ok = await send({ [id]: entry });
    if (ok && draftStore.entries<string>(block.id, ROW_NOTES).get(id) === sent) {
      draftStore.clearEntry(block.id, ROW_NOTES, id);
    }
  }

  if (draft === undefined) {
    return (
      <button type="button" className="link-btn prg-note-open" onClick={openEditor}>
        {decision.note ? 'Edit note' : 'Add a note for the agent'}
      </button>
    );
  }
  return (
    <div className="prg-note-editor">
      <textarea
        ref={ref}
        className="prg-note-input"
        rows={3}
        value={draft}
        placeholder="Why approve or hold, for the agent…"
        onChange={(e) => draftStore.setEntry(block.id, ROW_NOTES, id, e.target.value)}
      />
      <div className="prg-note-actions">
        <Button variant="primary" onClick={() => void save()}>
          Save note
        </Button>
        <Button variant="ghost" onClick={() => draftStore.clearEntry(block.id, ROW_NOTES, id)}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
