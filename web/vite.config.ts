import { defineConfig } from 'vitest/config';

// Avoids depending on @types/node just for process.env.
declare const process: { env: Record<string, string | undefined> };

// Go backend address in development (see config.toml [server] addr).
const backend = process.env.CHESSLAB_BACKEND ?? 'http://127.0.0.1:8080';

export default defineConfig({
  server: {
    host: '127.0.0.1',
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': backend,
      '/ws': { target: backend.replace(/^http/, 'ws'), ws: true },
    },
  },
  build: {
    target: 'es2022',
    outDir: 'dist',
    emptyOutDir: true,
  },
  test: {
    include: ['src/**/*.test.ts'],
  },
});
