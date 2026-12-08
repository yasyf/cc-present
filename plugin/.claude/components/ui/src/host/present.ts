export interface ThemeTokens {
  readonly bg: string;
  readonly bgSoft: string;
  readonly surface: string;
  readonly surfaceRaised: string;
  readonly text: string;
  readonly dim: string;
  readonly border: string;
  readonly borderStrong: string;
  readonly accent: string;
  readonly accentFg: string;
  readonly ok: string;
  readonly warn: string;
  readonly danger: string;
  readonly focusRing: string;
  readonly radiusSm: string;
  readonly radiusMd: string;
  readonly radiusLg: string;
  readonly fontProse: string;
  readonly fontMono: string;
  readonly trackCaps: string;
}

export interface PackToast {
  kind: 'info' | 'error';
  text: string;
}

export interface DiagramViewProps {
  source: string;
  title?: string;
}

export interface DiffViewProps {
  diff: string;
  title?: string;
}

export interface CcPresentHost {
  hostApi: 1;
  React: typeof import('react');
  jsxRuntime: typeof import('react/jsx-runtime');
  reactDom: { createPortal: (...args: unknown[]) => unknown };
  ui: {
    Clamped: import('react').ComponentType<{
      lines?: number;
      children?: import('react').ReactNode;
      contentKey?: string;
    }>;
    DiagramView: import('react').ComponentType<DiagramViewProps>;
    DiffView: import('react').ComponentType<DiffViewProps>;
    renderMarkdown: (md: string) => string;
    renderInlineMarkdown: (md: string) => string;
    tokens: ThemeTokens;
    toast: (toast: PackToast) => void;
    usePackState: <T>(key: string, initial: T) => [T, (next: T) => void];
  };
}

export interface PackBlock {
  id: string;
  type: string;
  [key: string]: unknown;
}

export interface PackBlockContext {
  closed: boolean;
  roundOver: boolean;
  round: number;
}

export interface PackComponentProps {
  block: PackBlock;
  value: unknown;
  submit: (payload: unknown) => void;
  disabled: boolean;
  context: PackBlockContext;
}

function requireHost(): CcPresentHost {
  const host = window.CcPresent;
  if (!host) {
    throw new Error('cc-present: window.CcPresent unavailable; the host must install it before a pack bundle loads');
  }
  return host;
}

export function renderMarkdown(md: string): string {
  return requireHost().ui.renderMarkdown(md);
}

export function renderInlineMarkdown(md: string): string {
  return requireHost().ui.renderInlineMarkdown(md);
}

export function tokens(): ThemeTokens {
  return requireHost().ui.tokens;
}

export function toast(t: PackToast): void {
  requireHost().ui.toast(t);
}

export function usePackState<T>(key: string, initial: T): [T, (next: T) => void] {
  return requireHost().ui.usePackState(key, initial);
}

export function DiagramView(props: DiagramViewProps): import('react').ReactElement {
  const host = requireHost();
  return host.React.createElement(host.ui.DiagramView, props);
}

export function DiffView(props: DiffViewProps): import('react').ReactElement {
  const host = requireHost();
  return host.React.createElement(host.ui.DiffView, props);
}
