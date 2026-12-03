// The pack loader: one fetch of GET /api/packs on boot, then a dynamic import of
// each bundle into the registry. A module-scope singleton promise makes it
// StrictMode/HMR-safe (the second call reuses the first). Every failure is
// per-pack fail-soft — a bad bundle marks that pack failed and the rest load.

import { markFailed, markPacksLoaded, registerPack } from './registry';
import type { PackComponent } from './registry';
import type { PackInfo, PacksResponse } from './manifest';
import { withToken } from '../token';
import { getTransport } from '../transport';
import type { EmbeddedPacksPayload } from '../transport';

type FetchFn = typeof fetch;
type ImportFn = (url: string) => Promise<unknown>;

interface PackModule {
  default?: { hostApi?: unknown; blocks?: Record<string, unknown> };
}

// HOST_API is the exact pack host API this SPA implements. Manifests and bundles
// with any other identity are rejected before registration.
const HOST_API = 1;

function hostApiSupported(v: unknown): boolean {
  return v === HOST_API;
}

const defaultImportFn: ImportFn = (url) => import(/* @vite-ignore */ url);

let loadPromise: Promise<void> | null = null;

// loadPacks fetches the manifest and imports every bundle, once per page. The
// injectable fetch/import let tests drive it without a network or real modules.
export function loadPacks(
  fetchFn: FetchFn = fetch,
  importFn: ImportFn = defaultImportFn,
): Promise<void> {
  if (!loadPromise) loadPromise = doLoad(fetchFn, importFn);
  return loadPromise;
}

export function resetLoadForTest(): void {
  loadPromise = null;
}

async function doLoad(fetchFn: FetchFn, importFn: ImportFn): Promise<void> {
  const embedded = fetchFn === fetch ? getTransport().loadEmbeddedPacks() : null;
  const packs = embedded ? registerEmbeddedManifest(embedded) : await loadManifest(fetchFn);
  markPacksLoaded();
  await Promise.all(packs.map((def) => importPack(def, importFn, embedded)));
}

function registerEmbeddedManifest(embedded: EmbeddedPacksPayload): PackInfo[] {
  if (!isPacksResponse(embedded)) return [];
  for (const def of embedded.packs) registerPack(def);
  return embedded.packs;
}

// loadManifest fetches GET /api/packs and registers every pack it declares. It
// never rejects: a network error or non-ok status yields no packs silently, and a
// contract-violating 200 body is warned once and also yields none. The caller then
// markPacksLoaded so unresolved dotted blocks fall through to "unknown".
async function loadManifest(fetchFn: FetchFn): Promise<PackInfo[]> {
  let body: unknown;
  try {
    const res = await fetchFn(withToken('/api/packs'));
    if (!res.ok) return [];
    body = await res.json();
  } catch {
    return [];
  }
  if (!isPacksResponse(body)) {
    console.warn('cc-present: /api/packs returned an unusable manifest; pack blocks render as unknown', body);
    return [];
  }
  for (const def of body.packs) registerPack(def);
  return body.packs;
}

// isPacksResponse gates the whole manifest before any pack registers, so a
// contract-violating body registers nothing rather than a partial set.
function isPacksResponse(body: unknown): body is PacksResponse {
  return isPlainObject(body) && hostApiSupported(body.hostApi) && Array.isArray(body.packs) && body.packs.every(isPackInfo);
}

function isPackInfo(def: unknown): def is PackInfo {
  return (
    isPlainObject(def) &&
    typeof def.name === 'string' &&
    typeof def.bundle === 'string' &&
    Array.isArray(def.blocks) &&
    def.blocks.every(isPlainObject)
  );
}

async function importEmbeddedSource(source: string, importFn: ImportFn): Promise<unknown> {
  if (typeof URL !== 'undefined' && typeof URL.createObjectURL === 'function' && typeof Blob !== 'undefined') {
    const blobUrl = URL.createObjectURL(new Blob([source], { type: 'text/javascript' }));
    try {
      return await importFn(blobUrl);
    } catch {
      // Fall back to a data URL if blob: imports are blocked by the host CSP.
    } finally {
      URL.revokeObjectURL(blobUrl);
    }
  }
  const dataUrl = `data:text/javascript;charset=utf-8,${encodeURIComponent(source)}`;
  return importFn(dataUrl);
}

async function importPack(
  def: PackInfo,
  importFn: ImportFn,
  embedded: EmbeddedPacksPayload | null,
): Promise<void> {
  try {
    const embeddedSource = embedded?.bundles?.[def.bundle];
    const mod = (embeddedSource !== undefined
      ? await importEmbeddedSource(embeddedSource, importFn)
      : await importFn(withToken(def.bundle))) as PackModule;
    const bundle = mod.default;
    if (!bundle || !hostApiSupported(bundle.hostApi) || !isPlainObject(bundle.blocks)) {
      markFailed(def.name);
      return;
    }
    // Qualify components off the MANIFEST's declared types, never the bundle's
    // own keys, so a bundle cannot register a type it did not declare.
    const bundleBlocks = bundle.blocks;
    const components: Record<string, PackComponent> = {};
    for (const bt of def.blocks) {
      const bare = bt.type.slice(bt.type.indexOf('.') + 1);
      const comp = bundleBlocks[bare];
      if (isComponent(comp)) components[bare] = comp as PackComponent;
    }
    if (def.styles) {
      const embeddedCSS = embedded?.styles?.[def.styles];
      if (embeddedCSS !== undefined) {
        injectInlineStyles(def.styles, embeddedCSS);
      } else {
        injectStyles(withToken(def.styles));
      }
    }
    registerPack(def, components);
  } catch {
    markFailed(def.name);
  }
}

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null;
}

function isComponent(v: unknown): boolean {
  return typeof v === 'function' || isPlainObject(v);
}

function injectStyles(href: string): void {
  if (document.querySelector(`link[data-pack-style="${href}"]`)) return;
  const link = document.createElement('link');
  link.rel = 'stylesheet';
  link.href = href;
  link.dataset.packStyle = href;
  document.head.appendChild(link);
}

function injectInlineStyles(key: string, css: string): void {
  if (document.querySelector(`style[data-pack-style="${key}"]`)) return;
  const style = document.createElement('style');
  style.dataset.packStyle = key;
  style.textContent = css;
  document.head.appendChild(style);
}
