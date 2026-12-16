import type { AnswerPick, CcPageEvent, CcPageEventDetail, DecisionRow, PageDoc, PrMediaItem, PrRow, RowsMap, ScopeRows } from 'cc-ui';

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

export function resolveAssetUrl(src: string, search?: string): string {
  if (!src.startsWith('asset:')) return src;
  const path = `/assets/${src.slice('asset:'.length)}`;
  const raw = search ?? (typeof window === 'undefined' ? '' : window.location.search);
  const token = new URLSearchParams(raw).get('token');
  return token ? `${path}?token=${encodeURIComponent(token)}` : path;
}

function resolveMediaItem(item: PrMediaItem, search?: string): PrMediaItem {
  if (item.kind === 'video') {
    const src = resolveAssetUrl(item.src, search);
    const poster = item.poster ? resolveAssetUrl(item.poster, search) : item.poster;
    if (src === item.src && poster === item.poster) return item;
    return { ...item, src, ...(poster !== undefined ? { poster } : {}) };
  }
  const src = resolveAssetUrl(item.src, search);
  return src === item.src ? item : { ...item, src };
}

function resolveMediaList(items: PrMediaItem[], search?: string): PrMediaItem[] {
  let changed = false;
  const next = items.map((item) => {
    const resolved = resolveMediaItem(item, search);
    if (resolved !== item) changed = true;
    return resolved;
  });
  return changed ? next : items;
}

export function resolveBlocksAssets(blocks: PageDoc['blocks'], search?: string): PageDoc['blocks'] {
  let changed = false;
  const next = blocks.map((block) => {
    switch (block.kind) {
      case 'video': {
        const src = resolveAssetUrl(block.src, search);
        const poster = block.poster ? resolveAssetUrl(block.poster, search) : block.poster;
        if (src === block.src && poster === block.poster) return block;
        changed = true;
        return { ...block, src, ...(poster !== undefined ? { poster } : {}) };
      }
      case 'image': {
        const src = resolveAssetUrl(block.src, search);
        if (src === block.src) return block;
        changed = true;
        return { ...block, src };
      }
      case 'before_after': {
        const before =
          typeof block.before === 'string'
            ? block.before
            : (() => {
                const src = resolveAssetUrl(block.before.src, search);
                return src === block.before.src ? block.before : { ...block.before, src };
              })();
        const after =
          typeof block.after === 'string'
            ? block.after
            : (() => {
                const src = resolveAssetUrl(block.after.src, search);
                return src === block.after.src ? block.after : { ...block.after, src };
              })();
        if (before === block.before && after === block.after) return block;
        changed = true;
        return { ...block, before, after };
      }
      case 'change': {
        if (!block.media) return block;
        const media = resolveMediaList(block.media, search);
        if (media === block.media) return block;
        changed = true;
        return { ...block, media };
      }
      case 'path':
      case 'progress': {
        if (!block.steps) return block;
        let stepsChanged = false;
        const steps = block.steps.map((step) => {
          if (!step.image) return step;
          const src = resolveAssetUrl(step.image.src, search);
          if (src === step.image.src) return step;
          stepsChanged = true;
          return { ...step, image: { ...step.image, src } };
        });
        if (!stepsChanged) return block;
        changed = true;
        return { ...block, steps };
      }
      default:
        return block;
    }
  });
  return changed ? next : blocks;
}

function resolvePrRowsAssets(rows: PrRow[] | undefined, search?: string): PrRow[] | undefined {
  if (!rows) return undefined;
  let changed = false;
  const next = rows.map((row) => {
    if (!row.media) return row;
    const media = resolveMediaList(row.media, search);
    if (media === row.media) return row;
    changed = true;
    return { ...row, media };
  });
  return changed ? next : rows;
}

export function resolveRowsAssets(rows: RowsMap, search?: string): RowsMap {
  let changed = false;
  const out: RowsMap = {};
  for (const [scope, data] of Object.entries(rows)) {
    const prs = resolvePrRowsAssets(data.prs, search);
    if (prs !== data.prs) {
      changed = true;
      const copy: ScopeRows = { ...data };
      if (prs) copy.prs = prs;
      out[scope] = copy;
    } else {
      out[scope] = data;
    }
  }
  return changed ? out : rows;
}
