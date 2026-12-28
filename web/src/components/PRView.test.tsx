// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import type { Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ArchDoc } from 'cc-ui';
import { SubjectProvider } from '../api';
import { PresentContext, type PresentApi } from '../present';
import type { PR as PRBlock } from '../schema';
import type { PRLive } from '../pr';

vi.mock('../mermaid', () => ({ renderDiagram: vi.fn() }));
import { renderDiagram } from '../mermaid';
import { PRView } from './PRView';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

class ResizeObserverStub {
  observe(): void {}
  unobserve(): void {}
  disconnect(): void {}
}
(globalThis as { ResizeObserver?: unknown }).ResizeObserver = ResizeObserverStub;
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

const mockRender = vi.mocked(renderDiagram);
let container: HTMLDivElement;
let root: Root;

const archDoc: ArchDoc = {
  arch: 1,
  name: 'PR pipeline',
  title: 'Daemon parses PR body and board renders cc-ui card',
  nodes: [
    { id: 'gh', kind: 'external', name: 'GitHub', role: 'serves GraphQL PR body' },
    { id: 'spa', kind: 'app', name: 'Board', role: 'renders video and diagrams' },
  ],
  edges: [{ from: 'gh', to: 'spa', label: 'PR JSON' }],
};

const live: PRLive = {
  repo: 'yasyf/cc-present',
  number: 47,
  title: 'web: add the pr block',
  body: '## Summary\n\nAdds live PR cards.',
  sections: {
    summary: 'Adds live PR cards.',
    staging: 'Checked desktop and phone widths.',
  },
  media: [
    {
      kind: 'video',
      src: 'https://cdn.example.com/pr-47-demo.mp4?Expires=999999',
      poster: 'https://cdn.example.com/pr-47-poster.png',
      caption: 'Full flow demo',
    },
  ],
  diagrams: [
    { title: 'Architecture', arch: archDoc },
    { title: 'Sequence', format: 'mermaid', source: 'graph LR\n  A --> B' },
  ],
  url: 'https://github.com/yasyf/cc-present/pull/47',
  author: 'octocat',
  state: 'open',
  base: 'main',
  head: 'pr-builtin-card',
  headSha: '713f07d2c9e1b4a5f60718293a4b5c6d7e8f9012',
  additions: 12,
  deletions: 3,
  changedFiles: 3,
  checks: {
    state: 'failure',
    total: 5,
    passed: 3,
    failed: 1,
    pending: 1,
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
  files: [
    { path: 'web/src/pr.ts', status: 'added', additions: 10, deletions: 0, patch: '@@ -0,0 +1,2 @@\n+export const a = 1;\n+export const b = 2;' },
    { path: 'docs/logo.png', status: 'modified', additions: 0, deletions: 0 },
  ],
  fetchedAt: new Date().toISOString(),
};

function respond(body: unknown, status = 200): Response {
  return new Response(typeof body === 'string' ? body : JSON.stringify(body), { status });
}

function cardShadow(): ShadowRoot {
  const el = container.querySelector('cc-page');
  if (!el?.shadowRoot) throw new Error('cc-page shadowRoot not mounted');
  return el.shadowRoot;
}

beforeEach(() => {
  mockRender.mockReset();
  mockRender.mockResolvedValue('<svg data-mmd="1" viewBox="0 0 200 100"><g></g></svg>');
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  vi.unstubAllGlobals();
});

async function renderPR(block: PRBlock): Promise<void> {
  const client = new QueryClient();
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <SubjectProvider value={{ subject: 'board--abcd', scope: undefined }}>
          <PRView block={block} />
        </SubjectProvider>
      </QueryClientProvider>,
    );
  });
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
}

const block: PRBlock = { id: 'pr1', type: 'pr', repo: 'yasyf/cc-present', number: 47, summary: 'Ships **today**.' };

describe('PRView', () => {
  it('fetches the block through the daemon and renders the cc-ui PR card with video, diagrams, checks, and sections', async () => {
    const fetchMock = vi.fn(async () => respond(live));
    vi.stubGlobal('fetch', fetchMock);
    await renderPR(block);

    expect(fetchMock).toHaveBeenCalledWith('/api/pr?subject=board--abcd&block=pr1&repo=yasyf%2Fcc-present&number=47');
    expect(container.querySelector('.pr-block')?.classList.contains('pr-open')).toBe(true);
    const shadow = cardShadow();
    expect(shadow.querySelector('.cc-card-title')?.textContent).toBe('web: add the pr block');
    expect(shadow.querySelector('.cc-pr-top-left [data-cc-open]')?.getAttribute('data-cc-open')).toBe(live.url);
    expect(shadow.querySelector('.cc-pr-ref')?.textContent).toBe('pr-builtin-card → main');
    expect(shadow.querySelector('.cc-pr-section[data-pr-body="summary"] strong')?.textContent).toBe('today');
    expect(shadow.querySelector('.cc-pr-section[data-pr-body="staging"]')?.textContent).toContain('Checked desktop and phone widths.');
    expect(shadow.querySelector('.cc-pr-checks-fold')?.textContent).toContain('web');
    const video = shadow.querySelector<HTMLVideoElement>('video');
    expect(video?.getAttribute('src')).toBe('https://cdn.example.com/pr-47-demo.mp4?Expires=999999');
    expect(video?.getAttribute('poster')).toBe('https://cdn.example.com/pr-47-poster.png');
    expect(shadow.querySelector('.cc-arch-host')).not.toBeNull();
    expect(mockRender).toHaveBeenCalledWith('graph LR\n  A --> B');
    expect(container.querySelector('.diagram-svg svg')).not.toBeNull();
    expect(container.querySelector('.pr-fetched')?.textContent).toBe('fetched just now');
  });

  it('shows the live head and flags a head that moved past the one asked about', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => respond(live)));
    await renderPR({ ...block, head: '713f07d' });
    expect(cardShadow().querySelector('.cc-head')?.textContent).toBe('713f07d');
    expect(cardShadow().querySelector('.cc-pr-stale')).toBeNull();

    act(() => root.unmount());
    root = createRoot(container);
    vi.stubGlobal('fetch', vi.fn(async () => respond({ ...live, headSha: 'c3fa5679538ba87b9ca6' })));
    await renderPR({ ...block, head: '713f07d' });
    expect(cardShadow().querySelector('.cc-pr-stale')?.textContent).toBe('Asked at 713f07d; head is now c3fa567.');
  });

  it('expands a file to its diff and leaves a patchless file closed', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => respond(live)));
    await renderPR(block);

    const heads = [...container.querySelectorAll<HTMLButtonElement>('.pr-file-head')];
    expect(heads).toHaveLength(2);
    expect(container.querySelector('.diff-block')).toBeNull();
    await act(async () => heads[0]!.click());
    expect(heads[0]!.getAttribute('aria-expanded')).toBe('true');
    const added = [...container.querySelectorAll('.diff-add .diff-text')].map((el) => el.textContent);
    expect(added).toEqual(['export const a = 1;', 'export const b = 2;']);
    expect(heads[1]!.disabled).toBe(true);
    expect(heads[1]!.textContent).toContain('no text diff');
  });

  it('prefers the block title and reports a filtered file count', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => respond({ ...live, files: live.files.slice(0, 1) })));
    await renderPR({ ...block, title: 'The pr block', files: ['web/src'] });

    expect(cardShadow().querySelector('.cc-card-title')?.textContent).toBe('The pr block');
    expect(cardShadow().querySelector('.cc-card-why')?.textContent).toBe('web: add the pr block');
    expect(container.querySelector('.pr-files-head')?.textContent).toBe('1 of 3 files');
  });

  it('refetches on refresh', async () => {
    const fetchMock = vi.fn(async () => respond(live));
    vi.stubGlobal('fetch', fetchMock);
    await renderPR(block);

    vi.stubGlobal('fetch', fetchMock.mockImplementation(async () => respond({ ...live, state: 'merged', mergedSha: 'c3fa5679538ba87b9ca6' })));
    await act(async () => container.querySelector<HTMLButtonElement>('.pr-refresh')!.click());
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(container.querySelector('.pr-block')?.classList.contains('pr-merged')).toBe(true);
    expect(container.querySelector('.pr-sha')?.textContent).toBe('c3fa567953');
  });

  it('shows the daemon error and keeps the link to GitHub', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => respond('gh api graphql: exit status 1: HTTP 401\n', 502)));
    await renderPR(block);

    expect(container.querySelector('.pr-error')?.textContent).toBe('gh api graphql: exit status 1: HTTP 401');
    expect(cardShadow().querySelector('.cc-card-title')?.textContent).toBe('Pull request #47');
    expect(container.querySelector('.pr-open')?.getAttribute('href')).toBe('https://github.com/yasyf/cc-present/pull/47');
  });

  it('renders cleanly when a PR has no video or diagrams', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => respond({ ...live, media: undefined, diagrams: undefined })));
    await renderPR({ id: 'pr2', type: 'pr', repo: 'yasyf/cc-present', number: 47 });

    const shadow = cardShadow();
    expect(shadow.querySelector('video')).toBeNull();
    expect(shadow.querySelector('.cc-pr-diagrams')).toBeNull();
    expect(shadow.querySelector('.cc-card-title')?.textContent).toBe('web: add the pr block');
  });

  it('posts feedback with a generated id when asking a question from the card', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => respond(live)));
    const posted: unknown[] = [];
    const present: PresentApi = {
      post: async (ev) => {
        posted.push(ev);
        return true;
      },
      closed: false,
      currentRound: 1,
    };
    const client = new QueryClient();
    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <SubjectProvider value={{ subject: 'board--abcd', scope: undefined }}>
            <PresentContext.Provider value={present}>
              <PRView block={block} />
            </PresentContext.Provider>
          </SubjectProvider>
        </QueryClientProvider>,
      );
    });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const form = cardShadow().querySelector<HTMLFormElement>('.cc-ask-form')!;
    const textarea = form.querySelector<HTMLTextAreaElement>('textarea')!;
    textarea.value = 'Is staging clean?';
    act(() => {
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(posted).toEqual([{ type: 'feedback.created', id: expect.any(String), blockId: 'pr1', text: 'Is staging clean?' }]);
  });
});
