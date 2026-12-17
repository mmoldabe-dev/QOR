import { formatZec } from './money'

/** Формат даты и времени для карточек и лент: 16.12.2026, 12:00. */
export function formatDateTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return new Intl.DateTimeFormat('ru-RU', {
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
  if (minutes < 1) return 'меньше минуты'
  if (minutes < 60) return `${minutes} мин`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} ч`
  const days = Math.floor(hours / 24)
  return `${days} дн`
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
  return new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'short' }).format(date)
}

/** Обозреватель блоков testnet. */
export function explorerTxUrl(txid: string): string {
  return `https://explorer.testnet.zec.rocks/tx/${txid}`
}

/** Утилита для экранов сумм: принимает и bigint, и строку контракта. */
export function displayZat(zat: bigint | string): string {
  return formatZec(zat, { trimTrailingZeros: true })
}
