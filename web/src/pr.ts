import type {
  ArchDoc,
  ChangeBlock,
  PrAnswered,
  PrCheckItem,
  PrChecksSummary,
  PrDiagramItem,
  PrLead,
  PrMediaItem,
  PrReviewDetail,
  PrSections,
  PrStack,
  Tone as CcTone,
} from 'cc-ui';
import type { Decision } from './events';
import { rowVerdict, sameHead } from './prgroups';
import type { PR as PRBlock, PRRow } from './schema';
import { withToken } from './token';

export type PRStateName = 'open' | 'draft' | 'merged' | 'landed' | 'closed';

export interface PRCheckItem {
  name: string;
  state: string;
  url?: string;
}

export interface PRChecks {
  state: string;
  total: number;
  passed: number;
  failed: number;
  pending: number;
  skipped: number;
  failing?: string[];
  items?: PRCheckItem[];
}

export interface PRSections {
  summary?: string;
  refresher?: string;
  stored_data?: string;
  surprise?: string;
  hate_most?: string;
  show_me?: string;
  plan?: string;
  port?: string;
  staging?: string;
  body?: string;
}

export interface PRMediaItem {
  kind: 'video' | 'image';
  src: string;
  alt?: string;
  title?: string;
  caption?: string;
  poster?: string;
}

export interface PRDiagramItem {
  title?: string;
  caption?: string;
  format?: 'mermaid' | 'dot';
  source?: string;
  arch?: ArchDoc;
}

export interface PRFile {
  path: string;
  previousPath?: string;
  status: string;
  additions: number;
  deletions: number;
  patch?: string;
}

export interface PRLive {
  repo: string;
  number: number;
  title: string;
  body?: string;
  sections?: PRSections;
  media?: PRMediaItem[];
  diagrams?: PRDiagramItem[];
  url: string;
  author: string;
  state: PRStateName;
  base: string;
  head: string;
  headSha: string;
  mergedSha?: string;
  additions: number;
  deletions: number;
  changedFiles: number;
  checks: PRChecks;
  reviewDecision: string;
  reviews: { author: string; state: string }[];
  labels: string[];
  files: PRFile[];
  fetchedAt: string;
}

export function prUrl(repo: string, number: number): string {
  return `https://github.com/${repo}/pull/${number}`;
}

export function commitUrl(repo: string, sha: string): string {
  return `https://github.com/${repo}/commit/${sha}`;
}

export async function fetchPR(subject: string, block: { id: string; repo: string; number: number }): Promise<PRLive> {
  const query = new URLSearchParams({ subject, block: block.id, repo: block.repo, number: String(block.number) });
  const res = await fetch(withToken(`/api/pr?${query.toString()}`));
  if (!res.ok) throw new Error((await res.text()).trim() || `GitHub fetch failed (${res.status})`);
  return (await res.json()) as PRLive;
}

export function filePatch(file: PRFile): string {
  return `--- a/${file.previousPath ?? file.path}\n+++ b/${file.path}\n${file.patch ?? ''}`;
}

export function checksSummary(c: PRChecks): string {
  const parts = [`${c.passed}/${c.total} passed`];
  if (c.failed > 0) parts.push(`${c.failed} failed`);
  if (c.pending > 0) parts.push(`${c.pending} pending`);
  if (c.skipped > 0) parts.push(`${c.skipped} skipped`);
  return parts.join(' · ');
}

export type Tone = 'good' | 'warn' | 'bad' | 'dim';

export function verdictTone(verdict: string): Tone {
  if (verdict === 'approved' || verdict === 'success') return 'good';
  if (verdict === 'changes_requested' || verdict === 'failure' || verdict === 'error') return 'bad';
  if (verdict === 'pending' || verdict === 'expected' || verdict === 'review_required') return 'warn';
  return 'dim';
}

export function fetchedAgo(iso: string, now: number): string {
  const seconds = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (seconds < 60) return 'just now';
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  return `${Math.round(minutes / 60)}h ago`;
}

const VIDEO_LINE = /^<?(https?:\/\/[^\s<>"]+\.(?:webm|mp4|mov|m4v)(?:[?#][^\s<>"]*)?)>?$/i;
const IMAGE_LINE = /^!\[([^\]\n]*)\]\(\s*(?:<([^<>\n]+)>|([^\s()<>]+))(?:\s+"([^"\n]*)")?\s*\)$/;
const FENCE_OPEN = /^([ \t]*)(`{3,})[ \t]*([^`\s]*)[ \t]*$/;
const SUBHEADING = /^#{3,6}[ \t]+(.+?)[ \t#]*$/;

function resolveAsset(src: string): string {
  return src.startsWith('asset:') ? withToken(`/assets/${src.slice('asset:'.length)}`) : src;
}

function mapStateTone(state: PRStateName): CcTone {
  if (state === 'merged' || state === 'landed') return 'good';
  if (state === 'closed') return 'bad';
  return 'plain';
}

function mapCheckState(state: string): 'pass' | 'fail' | 'pending' | 'none' {
  const s = state.toLowerCase();
  if (s === 'success' || s === 'pass' || s === 'passed') return 'pass';
  if (s === 'failure' || s === 'error' || s === 'fail' || s === 'failed') return 'fail';
  if (s === 'pending' || s === 'expected' || s === 'queued' || s === 'in_progress') return 'pending';
  return 'none';
}

function mapChecks(checks: PRChecks | undefined): PrChecksSummary | undefined {
  if (!checks) return undefined;
  const items: PrCheckItem[] | undefined = checks.items?.length
    ? checks.items.map((it) => ({ name: it.name, state: it.state, ...(it.url ? { url: it.url } : {}) }))
    : undefined;
  if (checks.total === 0 && !items?.length) return undefined;
  const total = Math.max(0, checks.total - checks.skipped);
  return {
    state: mapCheckState(checks.state),
    total,
    passed: checks.passed,
    failed: checks.failed,
    pending: checks.pending,
    skipped: checks.skipped,
    ...(checks.failing?.length ? { failing: checks.failing } : {}),
    ...(items ? { items } : {}),
  };
}

function mapReviewDecision(decision: string | undefined): PrReviewDetail['decision'] {
  if (!decision || decision === 'none') return undefined;
  if (decision === 'approved') return 'approved';
  if (decision === 'changes_requested') return 'changes';
  if (decision === 'review_required') return 'pending';
  return undefined;
}

function isArchDoc(raw: string): ArchDoc | null {
  try {
    const parsed = JSON.parse(raw) as unknown;
    if (
      parsed &&
      typeof parsed === 'object' &&
      'arch' in parsed &&
      (parsed as { arch?: unknown }).arch === 1 &&
      'nodes' in parsed &&
      Array.isArray((parsed as { nodes?: unknown }).nodes) &&
      (parsed as { nodes: unknown[] }).nodes.length > 0
    ) {
      return parsed as ArchDoc;
    }
  } catch {
    return null;
  }
  return null;
}

function extractMarkdownExtras(md: string | undefined): {
  prose: string;
  media: PrMediaItem[];
  diagrams: PrDiagramItem[];
} {
  if (!md?.trim()) return { prose: '', media: [], diagrams: [] };
  const lines = md.replace(/\r\n?/g, '\n').split('\n');
  const proseLines: string[] = [];
  const media: PrMediaItem[] = [];
  const diagrams: PrDiagramItem[] = [];
  let pendingHeading = '';
  let pendingHeadingIdx = -1;

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i] ?? '';
    const trimmed = line.trim();
    const fence = FENCE_OPEN.exec(line);
    if (fence) {
      const ticks = fence[2]!.length;
      const lang = (fence[3] ?? '').toLowerCase();
      const start = i;
      const codeLines: string[] = [];
      i++;
      while (i < lines.length) {
        const cur = (lines[i] ?? '').trim();
        if (cur.length >= ticks && /^`+$/.test(cur)) break;
        codeLines.push(lines[i] ?? '');
        i++;
      }
      const code = codeLines.join('\n').trim();
      if (code && (lang === 'arch' || lang === 'arch-map' || lang === 'json')) {
        const arch = isArchDoc(code);
        if (arch) {
          if (pendingHeadingIdx >= 0) proseLines.splice(pendingHeadingIdx, 1);
          diagrams.push({ ...(pendingHeading ? { title: pendingHeading } : {}), arch });
          pendingHeading = '';
          pendingHeadingIdx = -1;
          continue;
        }
      } else if (code && (lang === 'mermaid' || lang === 'dot' || lang === 'graphviz')) {
        if (pendingHeadingIdx >= 0) proseLines.splice(pendingHeadingIdx, 1);
        diagrams.push({
          ...(pendingHeading ? { title: pendingHeading } : {}),
          format: lang === 'mermaid' ? 'mermaid' : 'dot',
          source: code,
        });
        pendingHeading = '';
        pendingHeadingIdx = -1;
        continue;
      }
      pendingHeading = '';
      pendingHeadingIdx = -1;
      proseLines.push(...lines.slice(start, Math.min(i + 1, lines.length)));
      continue;
    }

    const vid = VIDEO_LINE.exec(trimmed);
    if (vid?.[1]) {
      let caption: string | undefined;
      const next = (lines[i + 1] ?? '').trim();
      if (next && !next.startsWith('#') && !next.startsWith('```') && !VIDEO_LINE.test(next) && !IMAGE_LINE.test(next)) {
        caption = next.replace(/^([*_])([^*_].*)\1$/, '$2').trim();
        i++;
      }
      media.push({ kind: 'video', src: vid[1], ...(caption ? { caption } : {}) });
      pendingHeading = '';
      pendingHeadingIdx = -1;
      continue;
    }

    const img = IMAGE_LINE.exec(trimmed);
    if (img) {
      const rawSrc = img[2] || img[3] || '';
      if (rawSrc.startsWith('https://') || rawSrc.startsWith('http://') || rawSrc.startsWith('asset:') || rawSrc.startsWith('data:')) {
        const alt = (img[1] ?? '').trim() || 'Image';
        const cap = (img[4] ?? '').trim() || (img[1] ?? '').trim();
        media.push({ kind: 'image', src: resolveAsset(rawSrc), alt, ...(cap ? { caption: cap } : {}) });
        pendingHeading = '';
        pendingHeadingIdx = -1;
        continue;
      }
    }

    const sub = SUBHEADING.exec(trimmed);
    if (sub?.[1]) {
      pendingHeading = sub[1].trim();
      pendingHeadingIdx = proseLines.length;
      proseLines.push(line);
      continue;
    }
    if (trimmed) {
      pendingHeading = '';
      pendingHeadingIdx = -1;
    }
    proseLines.push(line);
  }

  return { prose: proseLines.join('\n').trim(), media, diagrams };
}

function toCcMedia(items: PRMediaItem[] | undefined): PrMediaItem[] {
  if (!items?.length) return [];
  return items.map((m) =>
    m.kind === 'video'
      ? {
          kind: 'video',
          src: m.src,
          ...(m.poster ? { poster: resolveAsset(m.poster) } : {}),
          ...(m.alt ? { alt: m.alt } : {}),
          ...(m.caption ? { caption: m.caption } : {}),
        }
      : {
          kind: 'image',
          src: resolveAsset(m.src),
          alt: m.alt || m.caption || 'Image',
          ...(m.caption ? { caption: m.caption } : {}),
        },
  );
}

function mergeMedia(
  explicitVideo: string | undefined,
  explicitPoster: string | undefined,
  liveMedia: PRMediaItem[] | undefined,
  extraMedia: PrMediaItem[],
): PrMediaItem[] | undefined {
  const resolvedPoster = explicitPoster ? resolveAsset(explicitPoster) : undefined;
  const all = [...toCcMedia(liveMedia), ...extraMedia];
  const videos: Extract<PrMediaItem, { kind: 'video' }>[] = [];
  const images: Extract<PrMediaItem, { kind: 'image' }>[] = [];
  const seen = new Set<string>();

  if (explicitVideo) {
    seen.add(explicitVideo);
    videos.push({ kind: 'video', src: explicitVideo, ...(resolvedPoster ? { poster: resolvedPoster } : {}) });
  }
  for (const item of all) {
    if (!item.src || seen.has(item.src)) continue;
    seen.add(item.src);
    if (item.kind === 'video') videos.push({ ...item });
    else images.push({ ...item });
  }
  if (resolvedPoster) {
    const firstNoPoster = videos.find((v) => !v.poster);
    if (firstNoPoster) {
      firstNoPoster.poster = resolvedPoster;
    } else if (videos.length === 0 && !seen.has(resolvedPoster)) {
      images.unshift({ kind: 'image', src: resolvedPoster, alt: 'Demo poster' });
    }
  }
  const merged: PrMediaItem[] = [...videos, ...images];
  return merged.length > 0 ? merged : undefined;
}

function toCcDiagrams(items: PRDiagramItem[] | undefined): PrDiagramItem[] {
  if (!items?.length) return [];
  const out: PrDiagramItem[] = [];
  for (const d of items) {
    if (d.arch) {
      out.push({
        ...(d.title ? { title: d.title } : {}),
        ...(d.caption ? { caption: d.caption } : {}),
        arch: d.arch,
      });
    } else if (d.source) {
      out.push({
        ...(d.title ? { title: d.title } : {}),
        ...(d.caption ? { caption: d.caption } : {}),
        format: d.format ?? 'mermaid',
        source: d.source,
      });
    }
  }
  return out;
}

function mergeDiagrams(liveDiagrams: PRDiagramItem[] | undefined, extraDiagrams: PrDiagramItem[]): PrDiagramItem[] | undefined {
  const seen = new Set<string>();
  const out: PrDiagramItem[] = [];
  for (const d of [...toCcDiagrams(liveDiagrams), ...extraDiagrams]) {
    const sig = d.arch ? JSON.stringify(d.arch) : `${d.format ?? 'mermaid'}:${d.source ?? ''}`;
    if (seen.has(sig)) continue;
    seen.add(sig);
    out.push(d);
  }
  return out.length > 0 ? out : undefined;
}

const NO_BLOCKER = /^none\.?$/i;

function activeBlocker(raw: string | undefined): string | undefined {
  const trimmed = raw?.trim();
  if (!trimmed || NO_BLOCKER.test(trimmed)) return undefined;
  return trimmed;
}

function cleanSections(sec: PrSections): PrSections | undefined {
  const out: PrSections = {};
  for (const [k, v] of Object.entries(sec) as [keyof PrSections, string | undefined][]) {
    if (v?.trim()) out[k] = v.trim();
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

export function buildPRBlockChange(block: PRBlock, live: PRLive | undefined): ChangeBlock {
  const extra = extractMarkdownExtras(block.summary);
  const sections: PrSections = { ...live?.sections };
  if (extra.prose) {
    if (!sections.summary) sections.summary = extra.prose;
    else if (sections.summary !== extra.prose) sections.summary = `${extra.prose}\n\n${sections.summary}`;
  }
  if (block.plan && !sections.plan) sections.plan = block.plan;

  const lead: PrLead = {};
  if (block.eli5) lead.why = block.eli5;
  if (block.change) lead.what = block.change;

  const head = live?.headSha ?? block.head;
  const askedHead = block.head && live?.headSha && !sameHead(block.head, live.headSha) ? block.head : undefined;
  const checks = mapChecks(live?.checks);
  const reviewed = live && (live.reviewDecision !== 'none' || live.reviews.length > 0);
  const review: PrReviewDetail | undefined = reviewed
    ? {
        ...(mapReviewDecision(live.reviewDecision) ? { decision: mapReviewDecision(live.reviewDecision) } : {}),
        ...(live.reviews.length > 0 ? { reviewers: live.reviews } : {}),
      }
    : undefined;
  const media = mergeMedia(block.video, block.poster, live?.media, extra.media);
  const diagrams = mergeDiagrams(live?.diagrams, extra.diagrams);
  const finalSections = cleanSections(sections);
  const blocker = activeBlocker(block.blocker);

  const primaryTitle = block.title ?? live?.title ?? `Pull request #${block.number}`;
  const subTitle = block.title && live?.title && block.title !== live.title ? live.title : undefined;

  return {
    kind: 'change',
    id: block.id,
    card: block.id,
    repo: block.repo,
    number: block.number,
    url: live?.url ?? prUrl(block.repo, block.number),
    headline: primaryTitle,
    ...(subTitle ? { title: subTitle } : {}),
    ...(live ? { status: live.state, tone: mapStateTone(live.state) } : {}),
    ...(live?.author ? { author: live.author } : {}),
    ...(live?.base ? { base: live.base } : {}),
    ...(live?.head ? { branch: live.head } : {}),
    ...(head ? { head } : {}),
    ...(askedHead ? { askedHead } : {}),
    ...(live ? { additions: live.additions, deletions: live.deletions, changedFiles: live.changedFiles } : {}),
    ...(live?.labels.length ? { labels: live.labels } : {}),
    ...(Object.keys(lead).length > 0 ? { lead } : {}),
    ...(block.risk ? { risk: block.risk } : {}),
    ...(blocker ? { blocker } : {}),
    ...(checks ? { checks } : {}),
    ...(review ? { review } : {}),
    ...(media ? { media } : {}),
    ...(diagrams ? { diagrams } : {}),
    ...(finalSections ? { sections: finalSections } : {}),
  };
}

export function buildPRRowChange(
  repo: string,
  row: PRRow,
  decision: Decision | undefined,
  live: PRLive | undefined,
  locked: boolean,
): ChangeBlock {
  const v = rowVerdict(row, decision);
  const isStale = v.kind === 'stale';
  const extra = extractMarkdownExtras(row.md);

  const sections: PrSections = { ...live?.sections };
  if (row.plan && !sections.plan) sections.plan = row.plan;
  if (extra.prose) {
    if (!sections.body) sections.body = extra.prose;
    else if (!sections.body.includes(extra.prose)) sections.body = `${extra.prose}\n\n${sections.body}`;
  }

  const headMoved = Boolean(live?.headSha && !sameHead(row.head, live.headSha));
  const head = headMoved ? live!.headSha : row.head;
  const askedHead = headMoved ? row.head : undefined;

  let answered: PrAnswered | undefined;
  if (isStale) {
    const oldHead = v.decision.carriedFrom ?? v.decision.head;
    if (oldHead && !sameHead(oldHead, head)) {
      const atMs = v.decision.at ? Date.parse(v.decision.at) : Number.NaN;
      answered = {
        label: v.decision.verdict === 'approved' ? 'Approve' : 'Hold',
        head: oldHead,
        ...(Number.isFinite(atMs) ? { at: atMs } : {}),
      };
    }
  }

  const checks = mapChecks(live?.checks);
  const reviewDecision = mapReviewDecision(live?.reviewDecision);
  const review: PrReviewDetail | undefined =
    row.review || reviewDecision || (live?.reviews.length ?? 0) > 0
      ? {
          ...(reviewDecision ? { decision: reviewDecision } : {}),
          ...(row.review ? { summary: row.review } : {}),
          ...(live?.reviews.length ? { reviewers: live.reviews } : {}),
        }
      : undefined;

  const stack: PrStack | undefined = row.stack?.length
    ? {
        decides: true,
        items: [
          { number: row.number, title: live?.title ?? row.title, head: row.head, url: prUrl(repo, row.number), current: true },
          ...row.stack.map((m) => ({ number: m.number, head: m.head, url: prUrl(repo, m.number) })),
        ],
      }
    : undefined;

  const media = mergeMedia(row.video, row.poster, live?.media, extra.media);
  const diagrams = mergeDiagrams(live?.diagrams, extra.diagrams);
  const finalSections = cleanSections(sections);
  const blocker = activeBlocker(row.blocker);
  const status = isStale ? 'Needs your tap' : (live?.state ?? 'Waiting on you');
  const tone: CcTone = isStale ? 'warn' : live ? mapStateTone(live.state) : 'warn';

  return {
    kind: 'change',
    id: `pr-${row.number}`,
    card: `pr-${row.number}`,
    repo,
    number: row.number,
    url: live?.url ?? prUrl(repo, row.number),
    headline: row.title,
    ...(live?.title && live.title !== row.title ? { title: live.title } : {}),
    status,
    tone,
    ...(live?.author ? { author: live.author } : {}),
    ...(live?.base ? { base: live.base } : {}),
    ...(live?.head ? { branch: live.head } : {}),
    head,
    ...(askedHead ? { askedHead } : {}),
    ...(row.carried?.length ? { carried: row.carried } : {}),
    ...(live ? { additions: live.additions, deletions: live.deletions, changedFiles: live.changedFiles } : {}),
    ...(live?.labels.length ? { labels: live.labels } : {}),
    ...(row.change ? { lead: { what: row.change } } : {}),
    ...(row.risk ? { risk: row.risk } : {}),
    ...(blocker ? { blocker } : {}),
    ...(checks ? { checks } : {}),
    ...(review ? { review } : {}),
    ...(media ? { media } : {}),
    ...(diagrams ? { diagrams } : {}),
    ...(finalSections ? { sections: finalSections } : {}),
    ...(stack ? { stack } : {}),
    ...(answered ? { answered } : {}),
    ...(!locked ? { options: ['Approve', 'Hold'] } : {}),
  };
}
