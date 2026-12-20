import { dateLocale, translate } from '../i18n/translate'
import type { components } from '../api/types.gen'

export type ChatMessage = components['schemas']['ChatMessage']

export const MAX_CHAT_LENGTH = 2000
export const CHAT_RATE_LIMIT = 30
export const CHAT_RATE_WINDOW_MS = 60_000

/** Сообщение, отправленное с этого экрана и ещё не подтверждённое сервером. */
export type PendingMessage = { tempId: string; body: string; createdAt: string }

export type ChatItem = (ChatMessage & { pending?: false }) | (PendingMessage & { pending: true; authorMemberId: string })

/** Текст как увидит сервер: без пробелов по краям; пустой не отправляем. */
export function normalizeBody(raw: string): string {
  return raw.trim()
}

/** Длина в символах Unicode, как считает бэкенд (руны), а не в UTF-16. */
export function bodyLength(raw: string): number {
  return [...normalizeBody(raw)].length
}

/** Серверное сообщение, которое подтверждает неотправленное (тот же автор, текст и время не раньше отправки). */
function findTwin(real: readonly ChatMessage[], claimed: ReadonlySet<string>, pending: PendingMessage, meId: string | undefined): ChatMessage | undefined {
  if (!meId) return undefined
  return real.find(
    (m) => !claimed.has(m.id) && m.author_member_id === meId && m.body === pending.body && Date.parse(m.created_at) >= Date.parse(pending.createdAt) - 5_000,
  )
}

/** Какое серверное сообщение (id) подтвердило какое неотправленное (tempId): экран оставляет им один ключ, пузырь не пересоздаётся. */
export function claimedTwins(newestFirst: readonly ChatMessage[], pending: readonly PendingMessage[], meId: string | undefined): Map<string, string> {
  const real = [...newestFirst].reverse()
  const claimed = new Set<string>()
  const twins = new Map<string, string>()
  for (const p of pending) {
    const twin = findTwin(real, claimed, p, meId)
    if (!twin) continue
    claimed.add(twin.id)
    twins.set(twin.id, p.tempId)
  }
  return twins
}

/**
 * Хронологический список: серверные сообщения (в API они от новых к старым) плюс неподтверждённые.
 * Неподтверждённое скрывается, если событие WebSocket уже принесло то же сообщение автора:
 * ответ POST и событие приходят в любом порядке.
 */
export function mergeMessages(newestFirst: readonly ChatMessage[], pending: readonly PendingMessage[], meId: string | undefined): ChatItem[] {
  const real = [...newestFirst].reverse()
  const claimed = new Set<string>()
  const visible: ChatItem[] = []
  for (const p of pending) {
    const twin = findTwin(real, claimed, p, meId)
    if (twin) claimed.add(twin.id)
    else visible.push({ ...p, pending: true, authorMemberId: meId ?? '' })
  }
  return [...real, ...visible]
}

export type DayGroup<T> = { key: string; date: Date; items: T[] }

const dayOf = (iso: string): string => {
  const d = new Date(iso)
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`
}

/** Группы по локальным дням в исходном порядке. */
export function groupByDate<T>(items: readonly T[], at: (item: T) => string): DayGroup<T>[] {
  const groups: DayGroup<T>[] = []
  for (const item of items) {
    const iso = at(item)
    const key = dayOf(iso)
    const last = groups[groups.length - 1]
    if (last?.key === key) last.items.push(item)
    else groups.push({ key, date: new Date(iso), items: [item] })
  }
  return groups
}

/** «Сегодня», «Вчера» или «5 декабря» («5 декабря 2025» для прошлых лет). */
export function dayLabel(date: Date, now: Date = new Date()): string {
  const diff = Math.round(
    (new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime() - new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()) /
      86_400_000,
  )
  if (diff === 0) return translate("Сегодня")
  if (diff === 1) return translate("Вчера")
  return new Intl.DateTimeFormat(dateLocale, {
    day: 'numeric',
    month: 'long',
    ...(date.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }),
  }).format(date)
}

/**
 * Когда снова можно писать: окно скользящее, 30 сообщений за минуту. Берём собственные сообщения
 * в окне; пока их меньше лимита, точного момента не знаем и ждём целое окно.
 */
export function rateLimitResetAt(ownCreatedAt: readonly string[], now: number): number {
  const inWindow = ownCreatedAt.map((s) => Date.parse(s)).filter((t) => t > now - CHAT_RATE_WINDOW_MS).sort((a, b) => a - b)
  const blocking = inWindow[inWindow.length - CHAT_RATE_LIMIT]
  return (blocking ?? now) + CHAT_RATE_WINDOW_MS
}

type Page = { items: ChatMessage[]; next_cursor?: string }

/** Новое сообщение в начало первой страницы кэша (страницы идут от новых к старым); повтор по id игнорируется. */
export function prependMessage<T extends { pages: Page[] }>(data: T | undefined, message: ChatMessage): T | undefined {
  if (!data || data.pages.length === 0) return data
  if (data.pages.some((p) => p.items.some((m) => m.id === message.id))) return data
  const [first, ...rest] = data.pages as [Page, ...Page[]]
  return { ...data, pages: [{ ...first, items: [message, ...first.items] }, ...rest] }
}
