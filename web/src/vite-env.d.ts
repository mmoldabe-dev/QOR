/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_UI_LANGUAGE?: 'en' | 'ru'
  /** Базовый URL API, по умолчанию /api/v1 */
  readonly VITE_API_BASE_URL?: string
  /** Куда проксировать /api/v1 в dev без моков */
  readonly VITE_BACKEND_URL?: string
  /** 1 — включить моки MSW в dev (по умолчанию настоящий бэкенд через прокси) */
  readonly VITE_ENABLE_MSW?: string
  /** Явный режим заглушки для локального FakePaymentProvider. */
  readonly VITE_SIGNER_MODE?: 'stub'
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
