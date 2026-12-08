const host = window.CcPresent;
if (!host) {
  throw new Error('cc-present: window.CcPresent unavailable; a pack bundle loaded before the host installed it');
}

export const jsx = host.jsxRuntime.jsx;
export const jsxs = host.jsxRuntime.jsxs;
export const Fragment = host.jsxRuntime.Fragment;
