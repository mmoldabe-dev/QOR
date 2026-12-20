import { translate } from '../i18n/translate'
import type { CalendarEntry } from '../api/queries'

export const MAX_RANGE_DAYS = 366
const DAY_MS = 86_400_000

export type CalendarSource = CalendarEntry['source']

export const SOURCE_META: Record<CalendarSource, { label: string; chip: string; dot: string }> = {
  custom: { label: translate("Событие"), chip: 'bg-[#E4EAF8] text-[#2F56A5]', dot: 'bg-[#4A78C2]' },
  proposal: { label: translate("Голосование"), chip: 'bg-[#DDF3E4] text-[#13683A]', dot: 'bg-[#13804A]' },
  loan: { label: translate("Заём"), chip: 'bg-[#FDE6D2] text-[#B54708]', dot: 'bg-[#D9822B]' },
  fund: { label: translate("Фонд"), chip: 'bg-[#EADFF7] text-[#6B3FA0]', dot: 'bg-[#7A6BC4]' },
}

export function startOfDay(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate())
}

export function addDays(date: Date, days: number): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate() + days, date.getHours(), date.getMinutes())
}

/** Ключ дня в локальной зоне: «2026-12-05». */
export function dayKey(date: Date): string {
  const m = String(date.getMonth() + 1).padStart(2, '0')
  const d = String(date.getDate()).padStart(2, '0')
  return `${date.getFullYear()}-${m}-${d}`
}

/** Ключ из «YYYY-MM-DD» поля date в локальную полночь. */
export function parseDayKey(key: string): Date | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key)
  if (!match) return null
  const date = new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]))
  return Number.isNaN(date.getTime()) ? null : date
}

export type GridDay = { date: Date; key: string; inMonth: boolean }

/** Сетка месяца неделями с понедельника: 5 или 6 строк по 7 дней. */
export function monthGrid(year: number, month: number): GridDay[][] {
  const first = new Date(year, month, 1)
  const offset = (first.getDay() + 6) % 7
  const daysInMonth = new Date(year, month + 1, 0).getDate()
  const weeks = Math.ceil((offset + daysInMonth) / 7)
  const start = new Date(year, month, 1 - offset)
  return Array.from({ length: weeks }, (_, w) =>
    Array.from({ length: 7 }, (_, d) => {
      const date = new Date(start.getFullYear(), start.getMonth(), start.getDate() + w * 7 + d)
      return { date, key: dayKey(date), inMonth: date.getMonth() === month }
    }),
  )
}

/** Границы запроса для сетки: с первого дня первой недели до дня после последней (to не включается). */
export function gridRange(weeks: GridDay[][]): { from: Date; to: Date } {
  const first = weeks[0]![0]!.date
  const last = weeks[weeks.length - 1]![6]!.date
  return { from: first, to: new Date(last.getFullYear(), last.getMonth(), last.getDate() + 1) }
}

/** Включительный диапазон дат [from, to] → запрос [from 00:00, to+1 00:00). null и сообщение, если он не годится. */
export function periodRange(fromKey: string, toKey: string): { range: { from: Date; to: Date } | null; error: string | null } {
  const from = parseDayKey(fromKey)
  const to = parseDayKey(toKey)
  if (!from || !to) return { range: null, error: translate("Укажите обе даты") }
  if (to < from) return { range: null, error: translate("Конец периода раньше начала") }
  const end = addDays(to, 1)
  // Сравниваем в миллисекундах, как бэкенд: переход на летнее время не должен пробить лимит
  if (end.getTime() - from.getTime() > MAX_RANGE_DAYS * DAY_MS) return { range: null, error: translate("Период не больше {0} дней", MAX_RANGE_DAYS) }
  return { range: { from, to: end }, error: null }
}

/** Записи по локальным дням, внутри дня по времени. */
export function groupByDay(entries: readonly CalendarEntry[]): Map<string, CalendarEntry[]> {
  const map = new Map<string, CalendarEntry[]>()
  const sorted = [...entries].sort((a, b) => a.starts_at.localeCompare(b.starts_at) || a.id.localeCompare(b.id))
  for (const entry of sorted) {
    const key = dayKey(new Date(entry.starts_at))
    const list = map.get(key)
    if (list) list.push(entry)
    else map.set(key, [entry])
  }
  return map
}

/** Идентификатор своего события из id записи «custom:<uuid>». */
export function customEventId(entry: CalendarEntry): string | null {
  if (entry.source !== 'custom') return null
  return entry.id.slice('custom:'.length) || null
}

export type EntryTarget =
  | { to: '/funds/$fundId/proposals/$proposalId'; params: { fundId: string; proposalId: string } }
  | { to: '/funds/$fundId/loans'; params: { fundId: string } }
  | { to: '/funds/$fundId'; params: { fundId: string } }

/** Куда ведёт запись: заявка, займы или сам фонд; у своих событий перехода нет. */
export function entryTarget(entry: CalendarEntry, fundId: string): EntryTarget | null {
  switch (entry.source) {
    case 'proposal':
      return entry.ref_id ? { to: '/funds/$fundId/proposals/$proposalId', params: { fundId, proposalId: entry.ref_id } } : null
    case 'loan':
      return { to: '/funds/$fundId/loans', params: { fundId } }
    case 'fund':
      return { to: '/funds/$fundId', params: { fundId } }
    case 'custom':
      return null
  }
}

/** Значение datetime-local («2026-12-05T09:30») для даты в локальной зоне. */
export function toLocalInput(date: Date): string {
  return `${dayKey(date)}T${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

const MONTHS = [translate("январь"), translate("февраль"), translate("март"), translate("апрель"), translate("май"), translate("июнь"), translate("июль"), translate("август"), translate("сентябрь"), translate("октябрь"), translate("ноябрь"), translate("декабрь")]

export function monthTitle(year: number, month: number): string {
  const name = MONTHS[month] ?? ''
  return `${name.charAt(0).toUpperCase()}${name.slice(1)} ${year}`
}
