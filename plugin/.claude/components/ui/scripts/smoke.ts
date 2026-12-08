import * as React from 'react';
import * as jsxRuntime from 'react/jsx-runtime';

(globalThis as { HTMLElement?: unknown }).HTMLElement = class {};

(globalThis as { window?: unknown }).window = {
  CcPresent: {
    hostApi: 1,
    React,
    jsxRuntime,
    reactDom: { createPortal: () => null },
    ui: {
      Clamped: () => null,
      DiagramView: () => null,
      DiffView: () => null,
      renderMarkdown: (md: string) => md,
      renderInlineMarkdown: (md: string) => md,
      tokens: {},
      toast: () => {},
      usePackState: <T>(_key: string, initial: T) => [initial, () => {}],
    },
  },
};

const mod = (await import('../dist/pack.js')) as {
  default?: { hostApi?: unknown; blocks?: Record<string, unknown> };
};

const def = mod.default;
const problems: string[] = [];
if (!def) {
  problems.push('missing default export');
} else {
  if (def.hostApi !== 1) problems.push(`hostApi = ${String(def.hostApi)}, want 1`);
  const blocks = def.blocks ?? {};
  if (typeof blocks.page !== 'function') {
    problems.push(`blocks.page is ${typeof blocks.page}, want function`);
  }
}

if (problems.length > 0) {
  console.error('pack smoke failed:');
  for (const p of problems) console.error('  -', p);
  process.exit(1);
}

console.log('pack smoke ok: default export { hostApi: 1, blocks: { page } }');
