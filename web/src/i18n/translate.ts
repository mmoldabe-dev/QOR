import { en } from './en'

export type Language = 'en' | 'ru'

function getLanguage(): Language {
  if (import.meta.env.MODE === 'test') return 'ru'
  const fallback = import.meta.env.VITE_UI_LANGUAGE === 'ru' ? 'ru' : 'en'
  if (typeof window === 'undefined') return fallback
  const requested = new URLSearchParams(window.location.search).get('lang')
  try {
    if (requested === 'en' || requested === 'ru') {
      sessionStorage.setItem('qor.ui-language', requested)
      return requested
    }
    const saved = sessionStorage.getItem('qor.ui-language')
    if (saved === 'en' || saved === 'ru') return saved
  } catch {
    if (requested === 'en' || requested === 'ru') return requested
  }
  return fallback
}

export const language = getLanguage()
export const dateLocale = language === 'en' ? 'en-GB' : 'ru-RU'

/** Format interface copy without translating arguments such as names, amounts or addresses. */
export function translate(source: string, ...values: unknown[]): string {
  const message = language === 'en' ? (en[source] ?? source) : source
  if (!values.length) return message
  return message.replace(/\{(\d+)\}/g, (marker: string, index: string) => (
    Number(index) < values.length ? String(values[Number(index)]) : marker
  ))
}
