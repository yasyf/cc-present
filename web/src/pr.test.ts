import { describe, expect, it } from 'vitest';
import type { ArchDoc } from 'cc-ui';
import {
  buildPRBlockChange,
  buildPRRowChange,
  checksSummary,
  fetchedAgo,
  filePatch,
  verdictTone,
  type PRLive,
} from './pr';
import type { PR, PRRow } from './schema';

const sampleArch: ArchDoc = {
  arch: 1,
  name: 'PR card',
  title: 'Board fetches GitHub PR body and renders it inside cc-ui',
  nodes: [
    { id: 'daemon', kind: 'service', name: 'cc-presentd', role: 'fetches GitHub PR body' },
    { id: 'board', kind: 'app', name: 'Board SPA', role: 'renders cc-ui change card' },
  ],
  edges: [{ from: 'daemon', to: 'board', label: '/api/pr JSON' }],
};

const sampleLive: PRLive = {
  repo: 'yasyf/cc-present',
  number: 47,
  title: 'web: render cc-ui PR card',
  body: '## Summary\n\nReplaces hand-built PR rows.',
  sections: {
    summary: 'Replaces hand-built PR rows.',
    staging: 'Verified at desktop and phone widths.',
  },
  media: [
    { kind: 'video', src: 'https://cdn.example.com/demo.mp4?sig=abc', caption: 'Live board demo' },
  ],
  diagrams: [
    { title: 'Data flow', arch: sampleArch },
    { title: 'Render loop', format: 'mermaid', source: 'graph LR\n  A --> B' },
  ],
  url: 'https://github.com/yasyf/cc-present/pull/47',
  author: 'octocat',
  state: 'open',
  base: 'main',
  head: 'ccui-pr-card',
  headSha: '713f07d2c9e1b4a5f60718293a4b5c6d7e8f9012',
  additions: 120,
  deletions: 80,
  changedFiles: 4,
  checks: {
    state: 'failure',
    total: 3,
    passed: 2,
    failed: 1,
    pending: 0,
    skipped: 0,
    failing: ['web'],
    items: [
      { name: 'go', state: 'success', url: 'https://github.com/yasyf/cc-present/runs/1' },
      { name: 'web', state: 'failure', url: 'https://github.com/yasyf/cc-present/runs/2' },
    ],
  },
  reviewDecision: 'review_required',
  reviews: [{ author: 'rev', state: 'changes_requested' }],
  labels: ['web'],
  files: [],
  fetchedAt: '2026-10-14T20:59:30Z',
};

describe('pr helpers', () => {
  it('summarizes checks, omitting empty buckets', () => {
    expect(checksSummary({ state: 'success', total: 4, passed: 4, failed: 0, pending: 0, skipped: 0 })).toBe('4/4 passed');
    expect(checksSummary({ state: 'failure', total: 6, passed: 2, failed: 1, pending: 2, skipped: 1 })).toBe(
      '2/6 passed · 1 failed · 2 pending · 1 skipped',
    );
  });

  it('heads a patch with the old and new paths', () => {
    expect(filePatch({ path: 'b.ts', previousPath: 'a.ts', status: 'renamed', additions: 1, deletions: 1, patch: '@@ -1 +1 @@\n-x\n+y' })).toBe(
      '--- a/a.ts\n+++ b/b.ts\n@@ -1 +1 @@\n-x\n+y',
    );
  });

  it('maps verdicts to tones', () => {
    expect(['approved', 'changes_requested', 'review_required', 'none'].map(verdictTone)).toEqual(['good', 'bad', 'warn', 'dim']);
  });

  it('ages the fetch instant', () => {
    const now = Date.parse('2026-10-14T21:00:00Z');
    expect(fetchedAgo('2026-10-14T20:59:30Z', now)).toBe('just now');
    expect(fetchedAgo('2026-10-14T20:45:00Z', now)).toBe('15m ago');
    expect(fetchedAgo('2026-10-14T18:00:00Z', now)).toBe('3h ago');
  });
});

describe('buildPRBlockChange', () => {
  it('maps live PR sections, video, diagrams, checks, reviews, and poster asset into a cc-ui change block', () => {
    const block: PR = {
      id: 'pr1',
      type: 'pr',
      repo: 'yasyf/cc-present',
      number: 47,
      head: '713f07d',
      poster: 'asset:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789',
      summary: 'Ships today.',
    };
    const change = buildPRBlockChange(block, sampleLive);
    expect(change.kind).toBe('change');
    expect(change.headline).toBe('web: render cc-ui PR card');
    expect(change.askedHead).toBeUndefined();
    expect(change.media).toEqual([
      {
        kind: 'video',
        src: 'https://cdn.example.com/demo.mp4?sig=abc',
        poster: '/assets/abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789',
        caption: 'Live board demo',
      },
    ]);
    expect(change.diagrams).toHaveLength(2);
    expect(change.sections?.summary).toContain('Ships today.');
    expect(change.sections?.staging).toBe('Verified at desktop and phone widths.');
    expect(change.checks).toMatchObject({ state: 'fail', total: 3, failed: 1, failing: ['web'] });
    expect(change.review).toEqual({ decision: 'pending', reviewers: [{ author: 'rev', state: 'changes_requested' }] });
  });

  it('sets askedHead when live headSha moved past block.head', () => {
    const block: PR = { id: 'pr1', type: 'pr', repo: 'yasyf/cc-present', number: 47, head: '0000000' };
    const change = buildPRBlockChange(block, sampleLive);
    expect(change.askedHead).toBe('0000000');
    expect(change.head).toBe(sampleLive.headSha);
  });
});

describe('buildPRRowChange', () => {
  const baseRow: PRRow = {
    number: 47,
    head: '713f07d',
    title: 'Render cc-ui PR card',
    change: 'Users see the demo video and diagrams directly in the PR row.',
    plan: 'Matches the brief.',
    risk: 'Low.',
    review: 'Approved; CI green.',
    blocker: 'Nothing.',
    md: 'https://cdn.example.com/fallback.webm\nShort walkthrough\n\n```mermaid\ngraph TD\n  X --> Y\n```',
    stack: [{ number: 46, head: '1112223aaa' }],
  };

  it('extracts fallback video and diagrams from row.md and builds stack with decides', () => {
    const change = buildPRRowChange('yasyf/cc-present', baseRow, undefined, undefined, false);
    expect(change.lead).toEqual({ what: baseRow.change });
    expect(change.media).toEqual([{ kind: 'video', src: 'https://cdn.example.com/fallback.webm', caption: 'Short walkthrough' }]);
    expect(change.diagrams).toEqual([{ format: 'mermaid', source: 'graph TD\n  X --> Y' }]);
    expect(change.stack).toEqual({
      decides: true,
      items: [
        { number: 47, title: 'Render cc-ui PR card', head: '713f07d', url: 'https://github.com/yasyf/cc-present/pull/47', current: true },
        { number: 46, head: '1112223aaa', url: 'https://github.com/yasyf/cc-present/pull/46' },
      ],
    });
    expect(change.options).toEqual(['Approve', 'Hold']);
  });

  it('records stale answered banner and omits options when locked', () => {
    const staleDecision = { verdict: 'approved' as const, head: '0001111', at: '2026-10-26T20:03:00Z' };
    const stale = buildPRRowChange('yasyf/cc-present', baseRow, staleDecision, undefined, false);
    expect(stale.status).toBe('Needs your tap');
    expect(stale.tone).toBe('warn');
    expect(stale.answered).toMatchObject({ label: 'Approve', head: '0001111' });
    expect(stale.options).toEqual(['Approve', 'Hold']);

    const locked = buildPRRowChange('yasyf/cc-present', baseRow, undefined, undefined, true);
    expect(locked.options).toBeUndefined();
  });

  it('omits blocker when empty or None', () => {
    for (const blocker of ['', '   ', 'None', 'none', 'None.']) {
      expect(buildPRRowChange('yasyf/cc-present', { ...baseRow, blocker }, undefined, undefined, false).blocker).toBeUndefined();
      expect(buildPRBlockChange({ id: 'pr1', type: 'pr', repo: 'yasyf/cc-present', number: 47, blocker }, undefined).blocker).toBeUndefined();
    }
    expect(buildPRRowChange('yasyf/cc-present', { ...baseRow, blocker: 'CI is red.' }, undefined, undefined, false).blocker).toBe('CI is red.');
  });

  it('excludes skipped and neutral checks from the check total denominator', () => {
    const greenWithSkipped: PRLive = {
      ...sampleLive,
      checks: {
        state: 'success',
        total: 10,
        passed: 4,
        failed: 0,
        pending: 0,
        skipped: 6,
        items: [
          { name: 'go', state: 'pass' },
          { name: 'web', state: 'pass' },
          { name: 'ios', state: 'skipped' },
        ],
      },
    };
    const rowChange = buildPRRowChange('yasyf/cc-present', baseRow, undefined, greenWithSkipped, false);
    expect(rowChange.checks).toMatchObject({ state: 'pass', total: 4, passed: 4, failed: 0, pending: 0, skipped: 6 });

    const allSkipped: PRLive = {
      ...sampleLive,
      checks: { state: 'success', total: 6, passed: 0, failed: 0, pending: 0, skipped: 6 },
    };
    expect(buildPRBlockChange({ id: 'pr1', type: 'pr', repo: 'yasyf/cc-present', number: 47 }, allSkipped).checks).toMatchObject({
      state: 'pass',
      total: 0,
      passed: 0,
      skipped: 6,
    });
  });
});
