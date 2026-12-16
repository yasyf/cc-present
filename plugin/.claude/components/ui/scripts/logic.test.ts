import { describe, expect, test } from 'bun:test';
import { validate as validateArch } from 'cc-ui/arch-map';
import type { PageDoc, RowsMap } from 'cc-ui';
import ccUiSchema from 'cc-ui/schema';
import example from '../examples/page.json';
import packSchema from '../schema/page.json';
import {
  applyAnswersToRows,
  isDuplicateInput,
  liveVisuals,
  parsePageEvent,
  reduceInteraction,
  resolveAssetUrl,
  resolveBlocksAssets,
  resolveRowsAssets,
  upsertVisual,
} from '../src/logic';
import type { Visual } from '../src/logic';

describe('parsePageEvent', () => {
  test('parses cc-answer with optional head and fromCustom', () => {
    expect(parsePageEvent('cc-answer', { card: 'pr-1', label: 'Approve', head: 'abc1234' })).toEqual({
      type: 'cc-answer',
      card: 'pr-1',
      label: 'Approve',
      head: 'abc1234',
    });
    expect(parsePageEvent('cc-answer', { card: 'dec-1', label: 'Ship', fromCustom: true })).toEqual({
      type: 'cc-answer',
      card: 'dec-1',
      label: 'Ship',
      fromCustom: true,
    });
    expect(parsePageEvent('cc-answer', { card: '', label: 'Ship' })).toBeNull();
  });

  test('parses cc-answers and ignores empty or malformed picks', () => {
    expect(
      parsePageEvent('cc-answers', {
        picks: [
          { card: 'pr-1', label: 'Approve' },
          { card: '', label: 'Approve' },
          { card: 'pr-2', label: 'Approve' },
        ],
      }),
    ).toEqual({
      type: 'cc-answers',
      picks: [
        { card: 'pr-1', label: 'Approve' },
        { card: 'pr-2', label: 'Approve' },
      ],
    });
    expect(parsePageEvent('cc-answers', { picks: [] })).toBeNull();
  });

  test('parses cc-ask with trimmed text and optional about', () => {
    expect(parsePageEvent('cc-ask', { text: '  why canary?  ', about: 'rollout-strategy' })).toEqual({
      type: 'cc-ask',
      text: 'why canary?',
      about: 'rollout-strategy',
    });
    expect(parsePageEvent('cc-ask', { text: '   ' })).toBeNull();
  });

  test('parses cc-input including empty string value', () => {
    expect(parsePageEvent('cc-input', { name: 'pct', value: '', blockId: 'blk-1' })).toEqual({
      type: 'cc-input',
      name: 'pct',
      value: '',
      blockId: 'blk-1',
    });
    expect(parsePageEvent('cc-input', { name: '', value: '10' })).toBeNull();
  });

  test('ignores unrelated events', () => {
    expect(parsePageEvent('cc-open', { route: '/foo' })).toBeNull();
  });
});

describe('reduceInteraction', () => {
  test('accumulates answers, asks, and inputs across events', () => {
    const first = reduceInteraction(undefined, { type: 'cc-answer', card: 'rollout', label: 'Canary 10%' });
    expect(first).toEqual({
      last: { type: 'cc-answer', card: 'rollout', label: 'Canary 10%' },
      answers: { rollout: { label: 'Canary 10%' } },
    });

    const second = reduceInteraction(first, {
      type: 'cc-answers',
      picks: [
        { card: 'pr-1', label: 'Approve' },
        { card: 'pr-2', label: 'Approve' },
      ],
    });
    expect(second.answers).toEqual({
      rollout: { label: 'Canary 10%' },
      'pr-1': { label: 'Approve' },
      'pr-2': { label: 'Approve' },
    });

    const third = reduceInteraction(second, { type: 'cc-ask', text: 'What is rollback time?', about: 'rollout' });
    expect(third.asks).toEqual([{ text: 'What is rollback time?', about: 'rollout' }]);

    const fourth = reduceInteraction(third, { type: 'cc-input', name: 'window', value: '24h', blockId: 'cfg' });
    expect(fourth.inputs).toEqual({ window: { value: '24h', blockId: 'cfg' } });
    expect(fourth.answers?.rollout?.label).toBe('Canary 10%');
    expect(fourth.asks?.length).toBe(1);
    expect(isDuplicateInput(fourth, { type: 'cc-input', name: 'window', value: '24h', blockId: 'cfg' })).toBe(true);
    expect(isDuplicateInput(fourth, { type: 'cc-input', name: 'window', value: '48h', blockId: 'cfg' })).toBe(false);
  });
});

describe('applyAnswersToRows', () => {
  test('overlays recorded answers onto decision and pr rows', () => {
    const rows: RowsMap = {
      all: {
        decisions: [{ id: 'd1', card: 'rollout', title: 'Rollout', options: ['Canary 10%'] }],
        prs: [{ id: 'p1', title: 'PR 1' }],
      },
    };
    const updated = applyAnswersToRows(rows, { rollout: { label: 'Canary 10%' }, p1: { label: 'Approve' } });
    expect(updated.all?.decisions?.[0]?.answered).toEqual({ label: 'Canary 10%' });
    expect(updated.all?.prs?.[0]?.answered).toEqual({ label: 'Approve' });
    expect(rows.all?.decisions?.[0]?.answered).toBeUndefined();
  });
});

describe('visuals', () => {
  const host = (name: string) => ({ name }) as unknown as HTMLElement;

  test('upsertVisual adds, replaces on change, and keeps identity when unchanged', () => {
    const a = host('a');
    const one = upsertVisual([], { key: 'k1', source: 'graph LR', host: a });
    expect(one).toEqual([{ key: 'k1', source: 'graph LR', host: a }]);
    expect(upsertVisual(one, { key: 'k1', source: 'graph LR', host: a })).toBe(one);
    expect(upsertVisual(one, { key: 'k1', source: 'graph TD', host: a })).toEqual([{ key: 'k1', source: 'graph TD', host: a }]);
    expect(upsertVisual(one, { key: 'k2', source: 'graph TD', host: host('b') })).toHaveLength(2);
  });

  test('liveVisuals drops dead hosts and keeps identity when all live', () => {
    const live = host('live');
    const list: Visual[] = [
      { key: 'k1', source: 'a', host: live },
      { key: 'k2', source: 'b', host: host('dead') },
    ];
    expect(liveVisuals(list, () => true)).toBe(list);
    expect(liveVisuals(list, (v) => v.host === live).map((v) => v.key)).toEqual(['k1']);
  });
});

describe('asset resolution', () => {
  const sha = 'a'.repeat(64);
  const sha2 = 'b'.repeat(64);

  test('resolveAssetUrl rewrites asset: refs on loopback and preserves page token off-loopback', () => {
    expect(resolveAssetUrl(`asset:${sha}`, '')).toBe(`/assets/${sha}`);
    expect(resolveAssetUrl(`asset:${sha}`, '?token=deadbeef')).toBe(`/assets/${sha}?token=deadbeef`);
    expect(resolveAssetUrl(`asset:${sha}`, '?block=b1&token=a%20b')).toBe(`/assets/${sha}?token=a%20b`);
    expect(resolveAssetUrl('https://example.com/demo.mp4', '?token=deadbeef')).toBe('https://example.com/demo.mp4');
    expect(resolveAssetUrl('data:image/png;base64,AAAA', '?token=deadbeef')).toBe('data:image/png;base64,AAAA');
  });

  test('resolveBlocksAssets resolves video, image, before_after image pair, and change media', () => {
    const blocks: PageDoc['blocks'] = [
      { kind: 'video', src: `asset:${sha}`, poster: `asset:${sha2}` },
      { kind: 'image', src: `asset:${sha}`, alt: 'Shot' },
      {
        kind: 'before_after',
        before: { src: `asset:${sha}`, alt: 'Before' },
        after: { src: `asset:${sha2}`, alt: 'After' },
      },
      { kind: 'before_after', before: 'old text', after: 'new text' },
      {
        kind: 'change',
        media: [
          { kind: 'video', src: `asset:${sha}`, poster: `asset:${sha2}` },
          { kind: 'image', src: `asset:${sha}`, alt: 'PR shot' },
        ],
      },
      {
        kind: 'path',
        steps: [
          { label: 'Plain step', text: 'Run check.' },
          { label: 'Shot step', image: { src: `asset:${sha}`, alt: 'Step shot' } },
        ],
      },
    ];
    const resolved = resolveBlocksAssets(blocks, '?token=tok1');
    expect(resolved[0]).toEqual({
      kind: 'video',
      src: `/assets/${sha}?token=tok1`,
      poster: `/assets/${sha2}?token=tok1`,
    });
    expect(resolved[1]).toEqual({ kind: 'image', src: `/assets/${sha}?token=tok1`, alt: 'Shot' });
    expect(resolved[2]).toEqual({
      kind: 'before_after',
      before: { src: `/assets/${sha}?token=tok1`, alt: 'Before' },
      after: { src: `/assets/${sha2}?token=tok1`, alt: 'After' },
    });
    expect(resolved[3]).toBe(blocks[3]);
    expect(resolved[4]).toEqual({
      kind: 'change',
      media: [
        { kind: 'video', src: `/assets/${sha}?token=tok1`, poster: `/assets/${sha2}?token=tok1` },
        { kind: 'image', src: `/assets/${sha}?token=tok1`, alt: 'PR shot' },
      ],
    });
    expect(resolved[5]).toEqual({
      kind: 'path',
      steps: [
        { label: 'Plain step', text: 'Run check.' },
        { label: 'Shot step', image: { src: `/assets/${sha}?token=tok1`, alt: 'Step shot' } },
      ],
    });

    const unchanged: PageDoc['blocks'] = [{ kind: 'image', src: 'https://example.com/a.png', alt: 'A' }];
    expect(resolveBlocksAssets(unchanged, '')).toBe(unchanged);
  });

  test('resolveRowsAssets resolves asset: media inside PR rows', () => {
    const rows: RowsMap = {
      all: {
        prs: [
          {
            id: 'p1',
            title: 'PR 1',
            media: [{ kind: 'video', src: `asset:${sha}`, poster: `asset:${sha2}` }],
          },
        ],
      },
    };
    const resolved = resolveRowsAssets(rows, '?token=t9');
    expect(resolved.all?.prs?.[0]?.media).toEqual([
      { kind: 'video', src: `/assets/${sha}?token=t9`, poster: `/assets/${sha2}?token=t9` },
    ]);

    const plain: RowsMap = { all: { prs: [{ id: 'p2', title: 'PR 2' }] } };
    expect(resolveRowsAssets(plain, '')).toBe(plain);
  });
});

describe('schema and example', () => {
  test('pack schema is cc-ui page.schema.json plus the block wrapper', () => {
    const { $id: _, title: __, ...page } = ccUiSchema;
    expect(packSchema).toEqual({
      ...page,
      title: 'ui.page',
      description: 'A cc-ui page document rendered via <cc-page>.',
      required: ['id', 'type', ...page.required],
      properties: {
        id: { type: 'string', minLength: 1 },
        type: { const: 'ui.page' },
        ...page.properties,
        rows: { type: 'object', additionalProperties: { type: 'object' } },
        headless: { type: 'boolean' },
      },
    });
  });

  test('example includes an interactive decision and valid arch diagram', () => {
    const hasDecision = example.blocks.some((b) => b.kind === 'options' && 'card' in b && typeof b.card === 'string');
    const archBlock = example.blocks.find((b) => b.kind === 'diagram' && 'arch' in b);
    expect(hasDecision).toBe(true);
    expect(archBlock).toBeDefined();
    expect(validateArch(archBlock && 'arch' in archBlock ? archBlock.arch : null)).toEqual([]);
  });
});
