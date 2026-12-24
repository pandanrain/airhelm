import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import path from 'path'
import { execSync } from 'node:child_process'

function resolveAppVersion(): string {
  const fromEnv = (process.env.AIRHELM_VERSION || process.env.VERSION || '').trim()
  if (fromEnv) {
    return fromEnv.startsWith('v') ? fromEnv : `v${fromEnv}`
  }
  try {
    const tag = execSync('git describe --tags --always --abbrev=0', {
      cwd: path.resolve(__dirname, '..'),
      stdio: ['ignore', 'pipe', 'ignore'],
    }).toString().trim()
    if (tag) {
      return tag.startsWith('v') ? tag : `v${tag}`
    }
  } catch {
    // ignore when git metadata is unavailable
  }
  return 'dev'
}

export default defineConfig({
  base: process.env.VITE_BASE_PATH || '/',
  define: {
    __AIRHELM_VERSION__: JSON.stringify(resolveAppVersion()),
  },
  plugins: [vue()],
  resolve: {
    alias: {
      '@agent': path.resolve(__dirname, './src'),
    },
  },
  preview: { port: 5174 },
  server: {
    port: 5174,
    strictPort: true,
    proxy: {
      '/api/agent': {
        target: 'http://127.0.0.1:6790',
        changeOrigin: true,
      },
      '/downloads': {
        target: 'http://127.0.0.1:6790',
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 1000,
  },
})
