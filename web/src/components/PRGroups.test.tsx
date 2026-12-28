// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import type { Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { SubjectProvider } from '../api';
import { draftStore } from '../drafts';
import { PresentContext } from '../present';
import type { PresentApi } from '../present';
import { KeyboardProvider } from '../keyboard';
import { emptyState } from '../reduce';
import type { Interactions } from '../events';
import type { PRLive } from '../pr';
import type { PRGroups as PRGroupsBlock, PRRow } from '../schema';

vi.mock('../mermaid', () => ({ renderDiagram: vi.fn() }));
import { renderDiagram } from '../mermaid';
import { PRGroups } from './PRGroups';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
Element.prototype.scrollIntoView = () => {};
window.matchMedia = ((query: string) => ({
  matches: false,
  media: query,
  onchange: null,
  addEventListener() {},
  removeEventListener() {},
  addListener() {},
  removeListener() {},
  dispatchEvent: () => false,
})) as typeof window.matchMedia;
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;

const mockRender = vi.mocked(renderDiagram);

const row = (number: number, head: string): PRRow => ({
  number,
  head,
  title: `Title ${number}`,
  change: `Users see change ${number}.`,
  plan: 'Matches the plan.',
  risk: 'Low.',
  review: 'Approved; CI green.',
  blocker: 'Nothing; lands on your approval.',
  md: `Full text for ${number}.`,
});

const block: PRGroupsBlock = {
  id: 'pg',
  type: 'pr-groups',
  repo: 'a/b',
  groups: [{ id: 'g1', title: 'Opening chats', summary: 'Every chat opens.', prs: [row(8, 'abc1234'), row(9, 'def5678')] }],
};

const withVerdicts = (triage: Interactions['triage']): Interactions => ({ ...emptyState().interactions, triage });

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  mockRender.mockReset();
  mockRender.mockResolvedValue('<svg data-mmd="1" viewBox="0 0 200 100"><g></g></svg>');
  vi.stubGlobal('fetch', vi.fn(async () => new Response('not found', { status: 404 })));
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});
afterEach(() => {
  act(() => root.unmount());
  container.remove();
  draftStore.reset();
  vi.unstubAllGlobals();
});

function render(interactions: Interactions, overrides: Partial<PresentApi> = {}, shown: PRGroupsBlock = block): unknown[] {
  const posted: unknown[] = [];
  const present: PresentApi = {
    post: async (ev) => {
      posted.push(ev);
      return true;
    },
    closed: false,
    currentRound: 1,
    ...overrides,
  };
  act(() =>
    root.render(
      <QueryClientProvider client={new QueryClient()}>
        <SubjectProvider value={{ subject: 'board--abcd', scope: undefined }}>
          <PresentContext.Provider value={present}>
            <KeyboardProvider blocks={[shown]} interactions={interactions} closed={false} round={1}>
              <PRGroups block={shown} interactions={interactions} />
            </KeyboardProvider>
          </PresentContext.Provider>
        </SubjectProvider>
      </QueryClientProvider>,
    ),
  );
  return posted;
}

function rowEl(n: number): HTMLElement {
  return container.querySelector(`[data-row="${n}"]`)!;
}

function rowShadow(n: number): ShadowRoot {
  const el = rowEl(n).querySelector('cc-page');
  if (!el?.shadowRoot) throw new Error(`cc-page shadowRoot missing on row ${n}`);
  return el.shadowRoot;
}

function shadowButton(n: number, text: string): HTMLButtonElement | undefined {
  return [...rowShadow(n).querySelectorAll('button')].find((b) => b.textContent?.includes(text));
}

function button(scope: HTMLElement, text: string): HTMLButtonElement {
  return [...scope.querySelectorAll('button')].find((b) => b.textContent?.includes(text))!;
}

describe('PRGroups', () => {
  it('names the stack the row tap also decides', () => {
    const stacked = { ...row(8, 'abc1234'), stack: [{ number: 6, head: '1112223aaa' }, { number: 7, head: '4445556' }] };
    render(withVerdicts({}), {}, { ...block, groups: [{ ...block.groups[0]!, prs: [stacked] }] });
    expect(rowShadow(8).querySelector('.cc-stack-decides')?.textContent).toBe('One tap also decides #6 at 1112223, #7 at 4445556.');
  });

  it('shows the group summary and renders the cc-ui PR card facts on each waiting row', () => {
    render(withVerdicts({}));
    expect(container.textContent).toContain('Every chat opens.');
    const shadow = rowShadow(8);
    expect(shadow.textContent).toContain('What changes');
    expect(shadow.textContent).toContain('Users see change 8.');
    expect(shadow.textContent).toContain('Against the plan');
    expect(shadow.textContent).toContain('Risk');
    expect(shadow.textContent).toContain('Blocks landing');
    expect(shadow.textContent).toContain('Approved; CI green.');
    expect(shadow.querySelector('.cc-pr-raw-body')?.textContent).toContain('Full text for 8.');
  });

  it('renders live GitHub demo video, mermaid diagram, and parsed body sections in a row', async () => {
    const liveRow: PRLive = {
      repo: 'a/b',
      number: 8,
      title: 'Title 8',
      sections: { summary: 'Live summary from GitHub.', staging: 'Tested on staging.' },
      media: [{ kind: 'video', src: 'https://cdn.example.com/row-8.mp4', caption: 'Walkthrough' }],
      diagrams: [{ title: 'Flow', format: 'mermaid', source: 'graph LR\n  One --> Two' }],
      url: 'https://github.com/a/b/pull/8',
      author: 'octocat',
      state: 'open',
      base: 'main',
      head: 'feat-8',
      headSha: 'abc1234999999',
      additions: 15,
      deletions: 2,
      changedFiles: 1,
      checks: { state: 'success', total: 1, passed: 1, failed: 0, pending: 0, skipped: 0 },
      reviewDecision: 'approved',
      reviews: [{ author: 'rev', state: 'approved' }],
      labels: [],
      files: [{ path: 'a.ts', status: 'modified', additions: 15, deletions: 2, patch: '@@ -1 +1 @@\n-x\n+y' }],
      fetchedAt: new Date().toISOString(),
    };
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(liveRow), { status: 200 })));
    render(withVerdicts({}));
    await act(async () => {
      await Promise.resolve();
    });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const shadow = rowShadow(8);
    expect(shadow.querySelector<HTMLVideoElement>('video')?.getAttribute('src')).toBe('https://cdn.example.com/row-8.mp4');
    expect(shadow.querySelector('.cc-pr-section[data-pr-body="summary"]')?.textContent).toContain('Live summary from GitHub.');
    expect(shadow.querySelector('.cc-pr-section[data-pr-body="staging"]')?.textContent).toContain('Tested on staging.');
    expect(mockRender).toHaveBeenCalledWith('graph LR\n  One --> Two');
    expect(rowEl(8).querySelector('.diagram-svg svg')).not.toBeNull();
    expect(rowEl(8).querySelector('.pr-files-head')?.textContent).toBe('1 file');
  });

  it('posts an approval pinned to the row head when clicking Approve in the cc-ui card', () => {
    const posted = render(withVerdicts({}));
    act(() => shadowButton(8, 'Approve')!.click());
    expect(posted).toEqual([{ type: 'triage.decided', blockId: 'pg', verdicts: { '8': { verdict: 'approved', head: 'abc1234' } } }]);
  });

  it('posts a follow-up question prefixed with the PR number', () => {
    const posted = render(withVerdicts({}));
    const form = rowShadow(8).querySelector<HTMLFormElement>('.cc-ask-form')!;
    const textarea = form.querySelector<HTMLTextAreaElement>('textarea')!;
    textarea.value = 'Did staging run?';
    act(() => {
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(posted).toEqual([{ type: 'feedback.created', id: expect.any(String), blockId: 'pg', text: '#8: Did staging run?' }]);
  });

  it('omits the blocker box when blocker is empty or None', () => {
    const unblocked: PRGroupsBlock = {
      ...block,
      groups: [
        {
          ...block.groups[0]!,
          prs: [
            { ...row(8, 'abc1234'), blocker: '' },
            { ...row(9, 'def5678'), blocker: 'None' },
          ],
        },
      ],
    };
    render(withVerdicts({}), {}, unblocked);
    expect(rowShadow(8).textContent).not.toContain('Blocks landing');
    expect(rowShadow(9).textContent).not.toContain('Blocks landing');
  });

  it('fans the group approval out to every row', () => {
    const posted = render(withVerdicts({}));
    act(() => button(container, 'Approve all in this group').click());
    expect(posted).toEqual([
      {
        type: 'triage.decided',
        blockId: 'pg',
        verdicts: { '8': { verdict: 'approved', head: 'abc1234' }, '9': { verdict: 'approved', head: 'def5678' } },
      },
    ]);
  });

  it('keeps a verdict from an older head visible and asks for a new tap', () => {
    render(withVerdicts({ pg: { '8': { verdict: 'approved', head: '0001111', at: '2026-10-26T20:03:00Z' } } }));
    expect(rowEl(8).className).toContain('prg-stale');
    expect(rowShadow(8).querySelector('.cc-pr-stale')?.textContent).toBe('Decided at 0001111; head is now abc1234.');
    expect(shadowButton(8, 'Approve')?.disabled).toBe(false);
  });

  it('moves a row answered at its head out of the tap list into the collapsed answered list', () => {
    render(withVerdicts({ pg: { '8': { verdict: 'approved', head: 'abc1234', at: '2026-10-26T20:03:00Z' } } }));
    const answered = container.querySelector<HTMLDetailsElement>('details.prg-answered')!;
    expect(answered.open).toBe(false);
    expect(answered.querySelector('summary')!.textContent).toBe('1 approved, landing');
    expect(answered.contains(rowEl(8))).toBe(true);
    expect(rowEl(8).querySelector('cc-page')).toBeNull();
    expect(container.querySelectorAll('.prg-rows .prg-row')).toHaveLength(1);
    expect(container.querySelector('.prg-group-count')!.textContent).toBe('1 waiting on you');
  });

  it('hides a group with nothing waiting and shows a carried tap with its reason', () => {
    render(
      withVerdicts({
        pg: {
          '8': { verdict: 'approved', head: 'abc1234', at: '2026-10-26T20:03:00Z' },
          '9': { verdict: 'approved', head: 'def5678', at: '2026-10-26T20:03:00Z', carriedFrom: '0001111', carryNote: 'patch-identical replay' },
        },
      }),
    );
    expect(container.querySelector('.prg-group')).toBeNull();
    expect(rowEl(9).querySelector('.prg-given')!.textContent).toMatch(/^Your tap at 0001111 on .+ carries to def5678: patch-identical replay$/);
  });

  it('applies a key verdict to the row holding focus', () => {
    const posted = render(withVerdicts({}));
    act(() => shadowButton(9, 'Approve')!.dispatchEvent(new FocusEvent('focusin', { bubbles: true, composed: true })));
    act(() => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', bubbles: true })));
    expect(posted).toEqual([{ type: 'triage.decided', blockId: 'pg', verdicts: { '9': { verdict: 'approved', head: 'def5678' } } }]);
  });

  it('locks every verdict once its round is over', () => {
    render(withVerdicts({}), { roundOver: true });
    expect(shadowButton(8, 'Approve')).toBeUndefined();
    expect(shadowButton(9, 'Hold')).toBeUndefined();
    expect(rowEl(8).querySelector('cc-page')?.hasAttribute('data-no-ask')).toBe(true);
    expect(container.textContent).not.toContain('Approve all in this group');
  });

  it('draws the blocker box neutrally and reports passing checks without counting skipped checks as missing', async () => {
    const liveRow: PRLive = {
      repo: 'a/b',
      number: 8,
      title: 'Title 8',
      url: 'https://github.com/a/b/pull/8',
      author: 'octocat',
      state: 'open',
      base: 'main',
      head: 'feat-8',
      headSha: 'abc1234999999',
      additions: 10,
      deletions: 2,
      changedFiles: 1,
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
          { name: 'swift', state: 'skipped' },
        ],
      },
      reviewDecision: 'approved',
      reviews: [{ author: 'rev', state: 'approved' }],
      labels: [],
      files: [],
      fetchedAt: new Date().toISOString(),
    };
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(liveRow), { status: 200 })));
    const onlyTap: PRGroupsBlock = {
      ...block,
      groups: [{ ...block.groups[0]!, prs: [{ ...row(8, 'abc1234'), blocker: 'Only your tap.' }] }],
    };
    render(withVerdicts({}), {}, onlyTap);
    await act(async () => {
      await Promise.resolve();
    });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const shadow = rowShadow(8);
    const chip = shadow.querySelector('.cc-facts .cc-fact.tone-good');
    expect(chip?.textContent).toBe('4/4 checks');
    expect(shadow.textContent).not.toContain('4/10 checks');
    const patchCSS = [...shadow.querySelectorAll('style')].map((s) => s.textContent ?? '').join('\n');
    expect(patchCSS).toContain('.cc-pr-alert.tone-bad { border-color: var(--cc-line); border-left-color: var(--cc-line); background: var(--cc-panel); }');
  });
});
