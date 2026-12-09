import type { AnswerPick, CcPageEvent, CcPageEventDetail, DecisionRow, PrRow, RowsMap, ScopeRows } from 'cc-ui';

export const PAGE_EVENTS = ['cc-answer', 'cc-answers', 'cc-ask', 'cc-input'] as const;

export type PageEvent = Extract<CcPageEvent, { type: (typeof PAGE_EVENTS)[number] }>;
export type PageAnswer = Omit<CcPageEventDetail['cc-answer'], 'card'>;
export type PageAsk = CcPageEventDetail['cc-ask'];
export type PageInput = Omit<CcPageEventDetail['cc-input'], 'name'>;

export interface PageInteraction {
  last: PageEvent;
  answers?: Record<string, PageAnswer>;
  asks?: PageAsk[];
  inputs?: Record<string, PageInput>;
}

function asRecord(v: unknown): Record<string, unknown> | null {
  return typeof v === 'object' && v !== null ? (v as Record<string, unknown>) : null;
}

function nonEmptyString(v: unknown): string | undefined {
  return typeof v === 'string' && v.length > 0 ? v : undefined;
}

export function parsePageEvent(type: string, detail: unknown): PageEvent | null {
  const d = asRecord(detail);
  if (!d) return null;

  switch (type) {
    case 'cc-answer': {
      const card = nonEmptyString(d.card);
      const label = nonEmptyString(d.label);
      if (!card || !label) return null;
      const head = nonEmptyString(d.head);
      return {
        type: 'cc-answer',
        card,
        label,
        ...(head ? { head } : {}),
        ...(d.fromCustom === true ? { fromCustom: true as const } : {}),
      };
    }
    case 'cc-answers': {
      if (!Array.isArray(d.picks)) return null;
      const picks: AnswerPick[] = [];
      for (const item of d.picks) {
        const rec = asRecord(item);
        if (!rec) continue;
        const card = nonEmptyString(rec.card);
        const label = nonEmptyString(rec.label);
        if (card && label) picks.push({ card, label });
      }
      if (picks.length === 0) return null;
      return {
        type: 'cc-answers',
        picks,
        ...(d.fromCustom === true ? { fromCustom: true as const } : {}),
      };
    }
    case 'cc-ask': {
      const raw = typeof d.text === 'string' ? d.text.trim() : '';
      if (!raw) return null;
      const about = nonEmptyString(d.about);
      return {
        type: 'cc-ask',
        text: raw,
        ...(about ? { about } : {}),
        ...(d.fromCustom === true ? { fromCustom: true as const } : {}),
      };
    }
    case 'cc-input': {
      const name = nonEmptyString(d.name);
      if (!name || typeof d.value !== 'string') return null;
      const blockId = nonEmptyString(d.blockId);
      return {
        type: 'cc-input',
        name,
        value: d.value,
        ...(blockId ? { blockId } : {}),
      };
    }
    default:
      return null;
  }
}

export function isDuplicateInput(prior: PageInteraction | undefined, event: PageEvent): boolean {
  if (event.type !== 'cc-input' || prior?.last.type !== 'cc-input') return false;
  return (
    prior.last.name === event.name &&
    prior.last.value === event.value &&
    prior.last.blockId === event.blockId
  );
}

export function reduceInteraction(prior: PageInteraction | undefined, event: PageEvent): PageInteraction {
  let answers = prior?.answers ? { ...prior.answers } : undefined;
  let asks = prior?.asks ? [...prior.asks] : undefined;
  let inputs = prior?.inputs ? { ...prior.inputs } : undefined;

  switch (event.type) {
    case 'cc-answer':
      answers = {
        ...(answers ?? {}),
        [event.card]: {
          label: event.label,
          ...(event.head ? { head: event.head } : {}),
          ...(event.fromCustom ? { fromCustom: true as const } : {}),
        },
      };
      break;
    case 'cc-answers': {
      const merged: Record<string, PageAnswer> = { ...(answers ?? {}) };
      for (const pick of event.picks) {
        merged[pick.card] = {
          label: pick.label,
          ...(event.fromCustom ? { fromCustom: true as const } : {}),
        };
      }
      answers = merged;
      break;
    }
    case 'cc-ask':
      asks = [
        ...(asks ?? []),
        {
          text: event.text,
          ...(event.about ? { about: event.about } : {}),
          ...(event.fromCustom ? { fromCustom: true as const } : {}),
        },
      ];
      break;
    case 'cc-input':
      inputs = {
        ...(inputs ?? {}),
        [event.name]: {
          value: event.value,
          ...(event.blockId ? { blockId: event.blockId } : {}),
        },
      };
      break;
  }

  return {
    last: event,
    ...(answers && Object.keys(answers).length > 0 ? { answers } : {}),
    ...(asks && asks.length > 0 ? { asks } : {}),
    ...(inputs && Object.keys(inputs).length > 0 ? { inputs } : {}),
  };
}

function patchRows<R extends DecisionRow | PrRow>(rows: R[] | undefined, answers: Record<string, PageAnswer>): R[] | undefined {
  if (!rows) return undefined;
  let changed = false;
  const next = rows.map((row) => {
    const key = row.card ?? row.id;
    const ans = answers[key];
    if (!ans) return row;
    changed = true;
    return { ...row, answered: { label: ans.label } };
  });
  return changed ? next : rows;
}

export function applyAnswersToRows(rows: RowsMap, answers: Record<string, PageAnswer> | undefined): RowsMap {
  if (!answers || Object.keys(answers).length === 0) return rows;
  let changed = false;
  const out: RowsMap = {};
  for (const [scope, data] of Object.entries(rows)) {
    const decisions = patchRows(data.decisions, answers);
    const prs = patchRows(data.prs, answers);
    if (decisions !== data.decisions || prs !== data.prs) {
      changed = true;
      const copy: ScopeRows = { ...data };
      if (decisions) copy.decisions = decisions;
      if (prs) copy.prs = prs;
      out[scope] = copy;
    } else {
      out[scope] = data;
    }
  }
  return changed ? out : rows;
}

// Visual is one mermaid diagram cc-ui handed to visualRenderer, drawn by DiagramView into its light-DOM host.
export interface Visual {
  key: string;
  source: string;
  host: HTMLElement;
}

export function upsertVisual(list: Visual[], next: Visual): Visual[] {
  const i = list.findIndex((v) => v.key === next.key);
  if (i < 0) return [...list, next];
  const cur = list[i]!;
  if (cur.source === next.source && cur.host === next.host) return list;
  return list.map((v, j) => (j === i ? next : v));
}

export function liveVisuals(list: Visual[], isLive: (v: Visual) => boolean): Visual[] {
  const kept = list.filter(isLive);
  return kept.length === list.length ? list : kept;
}
