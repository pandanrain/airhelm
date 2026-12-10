import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import path from 'path'

export default defineConfig({
  base: '/',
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
