import { describe, expect, test } from 'bun:test';
import { validate as validateArch } from 'cc-ui/arch-map';
import type { RowsMap } from 'cc-ui';
import ccUiSchema from 'cc-ui/schema';
import example from '../examples/page.json';
import packSchema from '../schema/page.json';
import { applyAnswersToRows, isDuplicateInput, liveVisuals, parsePageEvent, reduceInteraction, upsertVisual } from '../src/logic';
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
  const slot = (name: string) => ({ name }) as unknown as HTMLElement;

  test('upsertVisual adds, replaces on change, and keeps identity when unchanged', () => {
    const a = slot('a');
    const one = upsertVisual([], { key: 'k1', source: 'graph LR', slot: a });
    expect(one).toEqual([{ key: 'k1', source: 'graph LR', slot: a }]);
    expect(upsertVisual(one, { key: 'k1', source: 'graph LR', slot: a })).toBe(one);
    expect(upsertVisual(one, { key: 'k1', source: 'graph TD', slot: a })).toEqual([{ key: 'k1', source: 'graph TD', slot: a }]);
    expect(upsertVisual(one, { key: 'k2', source: 'graph TD', slot: slot('b') })).toHaveLength(2);
  });

  test('liveVisuals drops dead slots and keeps identity when all live', () => {
    const live = slot('live');
    const list: Visual[] = [
      { key: 'k1', source: 'a', slot: live },
      { key: 'k2', source: 'b', slot: slot('dead') },
    ];
    expect(liveVisuals(list, () => true)).toBe(list);
    expect(liveVisuals(list, (v) => v.slot === live).map((v) => v.key)).toEqual(['k1']);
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
