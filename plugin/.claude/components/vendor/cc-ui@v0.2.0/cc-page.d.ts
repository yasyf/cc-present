export interface PageGlance {
  tone: 'plain' | 'good' | 'warn' | 'bad';
  status: string;
  changed?: string;
  next: string;
  why?: string;
}

export interface PageDoc {
  title: string;
  summary?: string;
  glance?: PageGlance;
  blocks: Record<string, unknown>[];
}

export interface AnsweredRow {
  id: string;
  card?: string;
  answered?: { label: string; at?: number; error?: string };
  [key: string]: unknown;
}

export interface ScopeRows {
  decisions?: AnsweredRow[];
  prs?: AnsweredRow[];
  [key: string]: unknown;
}

export type RowsMap = Record<string, ScopeRows>;

export class CcPage extends HTMLElement {
  doc: PageDoc | null;
  rows: RowsMap;
  now: number | null;
}

export function defineCcPage(tag?: string): void;
