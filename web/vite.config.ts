/// <reference types="vitest/config" />
import { defineConfig, loadEnv, type ProxyOptions } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

/** Origin, который бэкенд стенда принимает на изменяющих запросах и WebSocket. */
const DEFAULT_APP_ORIGIN = 'http://localhost:5173'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'VITE_')
  const backend = env['VITE_BACKEND_URL'] || 'http://127.0.0.1:8080'
  const appOrigin = env['VITE_APP_ORIGIN'] || DEFAULT_APP_ORIGIN

  // Бэкенд сверяет Origin со своим списком; dev-порт у каждого свой, поэтому
  // подставляем разрешённый Origin и на HTTP, и на апгрейд WebSocket.
  const proxy: Record<string, ProxyOptions> = {
    '/api/v1': {
      target: backend,
      changeOrigin: true,
      ws: true,
      headers: { Origin: appOrigin },
      configure: (server) => {
        server.on('proxyReqWs', (proxyReq) => {
          proxyReq.setHeader('Origin', appOrigin)
        })
      },
    },
  }

  return {
    plugins: [react(), tailwindcss()],
    server: { port: 5173, proxy },
    preview: { proxy },
    test: {
      environment: 'jsdom',
      setupFiles: ['./src/test/setup.ts'],
      include: ['src/**/*.test.{ts,tsx}'],
      css: false,
    },
  }
})
