import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

// Dev requests go through Vite's proxy so the browser never makes a cross-origin call.
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/api': 'http://localhost:8080',
      '/healthz': 'http://localhost:8080',
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: './src/test/setup.ts',
  },
})
