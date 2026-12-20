import { dateLocale, translate } from '../i18n/translate'
import { formatZec } from './money'

/** Формат даты и времени для карточек и лент: 16.12.2026, 12:00. */
export function formatDateTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return new Intl.DateTimeFormat(dateLocale, {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  }).format(date)
}

/** Склонённая форма «истекает через …» без внешних библиотек. */
export function timeLeft(iso: string, now: Date = new Date()): string | null {
  const then = new Date(iso).getTime()
  if (Number.isNaN(then)) return null
  const diffMs = then - now.getTime()
  if (diffMs <= 0) return null
  const minutes = Math.floor(diffMs / 60_000)
  if (minutes < 1) return translate("меньше минуты")
  if (minutes < 60) return translate("{0} мин", minutes)
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return translate("{0} ч", hours)
  const days = Math.floor(hours / 24)
  return translate("{0} дн", days)
}

/** Короткий txid для списков: первые 8 и последние 6 символов. */
export function shortTxid(txid: string): string {
  if (txid.length <= 16) return txid
  return `${txid.slice(0, 8)}…${txid.slice(-6)}`
}

/** Короткая дата для периодов: «20 фев». */
export function formatDateShort(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return new Intl.DateTimeFormat(dateLocale, { day: 'numeric', month: 'short' }).format(date)
}

/** Обозреватель блоков testnet. */
export function explorerTxUrl(txid: string): string {
  return `https://explorer.testnet.zec.rocks/tx/${txid}`
}

/** Утилита для экранов сумм: принимает и bigint, и строку контракта. */
export function displayZat(zat: bigint | string): string {
  return formatZec(zat, { trimTrailingZeros: true })
}

/** «Сегодня, 12:14», «Вчера, 19:27», «14 янв, 16:05» (с годом, если он не текущий). */
export function formatDayTime(iso: string, now: Date = new Date()): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  const time = new Intl.DateTimeFormat(dateLocale, { hour: '2-digit', minute: '2-digit' }).format(date)
  if (date.toDateString() === now.toDateString()) return translate("Сегодня, {0}", time)
  if (date.toDateString() === new Date(now.getTime() - 86_400_000).toDateString()) return translate("Вчера, {0}", time)
  const day = new Intl.DateTimeFormat(dateLocale, {
    day: 'numeric',
    month: 'short',
    ...(date.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }),
  })
    .format(date)
    .replace(/\.(?=,|$)/, '')
    .replace(' г', '')
  return `${day}, ${time}`
}
