import { useContext, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { PR as PRBlock } from '../schema';
import { useSubject } from '../api';
import { PresentContext } from '../present';
import {
  buildPRBlockChange,
  commitUrl,
  fetchPR,
  fetchedAgo,
  filePatch,
  prUrl,
  type PRFile,
  type PRLive,
} from '../pr';
import { uuid } from '../uuid';
import { CCPRCard } from './CCPRCard';
import { DiffView } from './DiffView';

const FILE_STATUS: Record<string, string> = {
  added: 'A',
  removed: 'D',
  modified: 'M',
  renamed: 'R',
  copied: 'C',
  changed: 'M',
  unchanged: '=',
};

export function prQueryKey(subject: string, block: { id: string; repo: string; number: number; files?: string[] }) {
  return ['pr', subject, block.id, block.repo, block.number, block.files ?? []] as const;
}

export function PRView({ block }: { block: PRBlock }) {
  const { subject } = useSubject();
  const present = useContext(PresentContext);
  const locked = Boolean(present?.closed || present?.roundOver);
  const query = useQuery<PRLive, Error>({
    queryKey: prQueryKey(subject, block),
    queryFn: () => fetchPR(subject, block),
    staleTime: 60_000,
    retry: false,
  });
  const pr = query.data;
  const url = pr?.url ?? prUrl(block.repo, block.number);
  const change = useMemo(() => buildPRBlockChange(block, pr), [block, pr]);

  return (
    <article className={`pr-block pr-${pr?.state ?? 'loading'}`}>
      <CCPRCard
        block={change}
        onAsk={
          present && !locked
            ? (text) => {
                void present.post({ type: 'feedback.created', id: uuid(), blockId: block.id, text });
              }
            : undefined
        }
      />
      {query.isPending && <div className="pr-status">Loading from GitHub…</div>}
      {query.isError && (
        <div className="pr-status pr-error" role="alert">
          {query.error.message}
        </div>
      )}
      {pr && <PRFiles pr={pr} filtered={(block.files?.length ?? 0) > 0} />}
      <div className="pr-card-bar">
        {pr?.mergedSha && (
          <a className="pr-sha" href={commitUrl(block.repo, pr.mergedSha)} target="_blank" rel="noopener noreferrer">
            {pr.mergedSha.slice(0, 10)}
          </a>
        )}
        {pr && <span className="pr-fetched">fetched {fetchedAgo(pr.fetchedAt, Date.now())}</span>}
        <span className="pr-actions">
          <button
            type="button"
            className="pr-refresh"
            onClick={() => void query.refetch()}
            disabled={query.isFetching}
          >
            {query.isFetching ? 'Refreshing…' : 'Refresh'}
          </button>
          <a className="pr-open" href={url} target="_blank" rel="noopener noreferrer">
            Open on GitHub
          </a>
        </span>
      </div>
    </article>
  );
}

export function PRFiles({ pr, filtered }: { pr: PRLive; filtered: boolean }) {
  if (pr.files.length === 0) {
    return <div className="pr-status">{filtered ? 'No changed file matches this block’s files filter.' : 'No changed files.'}</div>;
  }
  return (
    <details className="pr-files-fold">
      <summary className="pr-files-head">
        {filtered ? `${pr.files.length} of ${pr.changedFiles} files` : `${pr.files.length} ${pr.files.length === 1 ? 'file' : 'files'}`}
      </summary>
      <ul className="pr-file-list">
        {pr.files.map((file) => (
          <PRFileRow key={file.path} file={file} />
        ))}
      </ul>
    </details>
  );
}

function PRFileRow({ file }: { file: PRFile }) {
  const [open, setOpen] = useState(false);
  const hasPatch = Boolean(file.patch);
  return (
    <li className={`pr-file${open ? ' is-open' : ''}`}>
      <button
        type="button"
        className="pr-file-head"
        aria-expanded={hasPatch ? open : undefined}
        disabled={!hasPatch}
        onClick={() => setOpen(!open)}
      >
        <span className="pr-file-caret" aria-hidden="true">
          {hasPatch ? (open ? '▾' : '▸') : ''}
        </span>
        <span className={`pr-file-status pr-file-${file.status}`} title={file.status}>
          {FILE_STATUS[file.status] ?? file.status}
        </span>
        <span className="pr-file-path">{file.previousPath ? `${file.previousPath} → ${file.path}` : file.path}</span>
        {!hasPatch && <span className="pr-file-note">no text diff</span>}
        <span className="pr-file-stat">
          <span className="pr-add">+{file.additions}</span> <span className="pr-del">−{file.deletions}</span>
        </span>
      </button>
      {open && hasPatch && <DiffView block={{ id: `pr-file:${file.path}`, type: 'diff', diff: filePatch(file) }} />}
    </li>
  );
}
