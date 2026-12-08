import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

const fromHere = (p: string): string => fileURLToPath(new URL(p, import.meta.url));

export default defineConfig({
  esbuild: { jsx: 'automatic' },
  resolve: {
    alias: {
      'react/jsx-runtime': fromHere('./src/host/jsx-runtime.ts'),
      react: fromHere('./src/host/react.ts'),
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    lib: {
      entry: fromHere('./src/pack.tsx'),
      formats: ['es'],
      fileName: () => 'pack.js',
      cssFileName: 'pack',
    },
  },
});
