import { translate } from '../i18n/translate'
/** Пример адреса для подсказки: формат без реального адреса. */
export const ADDRESS_EXAMPLE = 'utest1q7x…k4m2'

/** Короткая запись адреса для списков: начало и конец. */
export function shortAddress(address: string): string {
  return address.length > 22 ? `${address.slice(0, 10)}…${address.slice(-6)}` : address
}

export type AddressHint = { tone: 'ok' | 'warn'; text: string }

/**
 * Мягкая проверка до отправки: ловит типичные ошибки (пробелы, адрес основной сети, обрезанная строка).
 * Окончательно адрес проверяет сервер, поэтому здесь ничего не запрещаем.
 */
export function addressHint(raw: string): AddressHint | null {
  const value = raw.trim()
  if (value === '') return null
  if (/\s/.test(value)) return { tone: 'warn', text: translate("В адресе есть пробелы или переносы: скопируйте его целиком, без лишнего.") }
  if (/^u1/.test(value)) return { tone: 'warn', text: translate("Это адрес основной сети Zcash. Нужен адрес тестовой сети: он начинается с utest1…") }
  if (!value.startsWith('utest1')) return { tone: 'warn', text: translate("Адрес тестовой сети начинается с utest1…, например {0}.", ADDRESS_EXAMPLE) }
  if (value.length < 60) return { tone: 'warn', text: translate("Адрес выглядит обрезанным: единый адрес Zcash — длинная строка из букв и цифр. Скопируйте его целиком.") }
  return { tone: 'ok', text: translate("Формат похож на адрес тестовой сети.") }
}
