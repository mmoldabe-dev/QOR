import { defineConfig, devices } from '@playwright/test'

// Сквозные тесты. Браузеры ставятся один раз: npx playwright install chromium
// По умолчанию dev-сервер поднимается на моках MSW (smoke.spec.ts).
// E2E_BACKEND=1 — dev-сервер без моков, проксирует на E2E_BACKEND_URL (backend.spec.ts).
const port = process.env['E2E_PORT'] ?? '5174'
const realBackend = process.env['E2E_BACKEND'] === '1'
const realSigner = process.env['E2E_SIGNER_WASM'] === '1'
const backendUrl = process.env['E2E_BACKEND_URL'] ?? 'http://127.0.0.1:8080'
const deployedUrl = process.env['E2E_BASE_URL']

// Прежние сценарии идут с «уменьшить движение»: анимации не мешают селекторам и срокам ожидания.
// motion.spec.ts проверяет движение само, поэтому работает в отдельном проекте без этой настройки.
const reducedMotion = process.env['E2E_REDUCED_MOTION'] === '0' ? 'no-preference' : 'reduce'

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
  retries: process.env['CI'] ? 2 : 0,
  reporter: 'list',
  use: {
    baseURL: deployedUrl ?? `http://localhost:${port}`,
    trace: 'retain-on-failure',
    launchOptions: { executablePath: process.env['E2E_CHROMIUM_PATH'] },
  },
  webServer: deployedUrl ? undefined : {
    command: `npm run dev -- --port ${port} --strictPort --bypass-lock`,
    env: realBackend ? { VITE_UI_LANGUAGE: 'ru', VITE_BACKEND_URL: backendUrl, VITE_SIGNER_MODE: realSigner ? '' : 'stub' } : { VITE_UI_LANGUAGE: 'ru', VITE_ENABLE_MSW: '1' },
    url: `http://localhost:${port}`,
    reuseExistingServer: !process.env['CI'],
    timeout: 60_000,
  },
  projects: [
    { name: 'chromium', testIgnore: /motion\.spec\.ts/, use: { ...devices['Desktop Chrome'], reducedMotion } },
    { name: 'motion', testMatch: /motion\.spec\.ts/, use: { ...devices['Desktop Chrome'], reducedMotion: 'no-preference' } },
  ],
})
