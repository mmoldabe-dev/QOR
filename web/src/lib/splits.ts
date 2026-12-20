import { translate } from '../i18n/translate'
import { parseZecToZat } from './money'
import { formatKztInput, formatMoneyPrimary, parseKztToZat, zatToKztMinor, type KztRate } from './fiat'

/** Четыре режима раздела расхода из ТЗ: поровну между всеми, суммами, процентами, между выбранными. */
export type SplitMode = 'equal' | 'exact' | 'percent' | 'selected'

export type ShareDraft = { memberId: string; shareZat: bigint }

/** Проценты считаем в сотых долях процента: 100% = 10000. */
export const FULL_BPS = 10_000n

/** Поровну; остаток в zatoshi по одному первым в порядке списка (так же делит бэкенд). */
export function equalShares(total: bigint, memberIds: readonly string[]): ShareDraft[] {
  const n = BigInt(memberIds.length)
  if (n === 0n) return []
  const base = total / n
  const rest = total % n
  return memberIds.map((memberId, i) => ({ memberId, shareZat: base + (BigInt(i) < rest ? 1n : 0n) }))
}

/** «33,33» → 3333; до двух знаков, от 0 до 100. Пустая строка это 0. */
export function parsePercentBps(input: string): bigint | null {
  const s = input.trim().replace(',', '.')
  if (s === '') return 0n
  if (!/^\d{1,3}(\.\d{1,2})?$/.test(s)) return null
  const [whole = '0', frac = ''] = s.split('.')
  const bps = BigInt(whole) * 100n + BigInt(frac.padEnd(2, '0'))
  return bps > FULL_BPS ? null : bps
}

/** 3333 → «33,33 %»; целые без дроби. */
export function formatBps(bps: bigint): string {
  const negative = bps < 0n
  const abs = negative ? -bps : bps
  const whole = abs / 100n
  const frac = (abs % 100n).toString().padStart(2, '0').replace(/0+$/, '')
  return `${negative ? '\u2212' : ''}${whole}${frac ? `,${frac}` : ''}\u00A0%`
}

/**
 * Доли по процентам: floor(total·bps/10000), остаток по 1 zatoshi получают самые большие
 * дробные остатки, при равенстве первый в списке. Сумма долей всегда равна total (если сумма процентов 100).
 */
export function percentShares(total: bigint, entries: ReadonlyArray<{ memberId: string; bps: bigint }>): ShareDraft[] {
  const parts = entries.map((e) => ({ memberId: e.memberId, floor: (total * e.bps) / FULL_BPS, rem: (total * e.bps) % FULL_BPS }))
  let left = total - parts.reduce((acc, p) => acc + p.floor, 0n)
  const order = parts.map((_, i) => i).sort((a, b) => {
    const ra = parts[a]!.rem
    const rb = parts[b]!.rem
    return ra === rb ? a - b : ra > rb ? -1 : 1
  })
  const extra = new Set<number>()
  for (const i of order) {
    if (left <= 0n) break
    extra.add(i)
    left -= 1n
  }
  return parts.map((p, i) => ({ memberId: p.memberId, shareZat: p.floor + (extra.has(i) ? 1n : 0n) }))
}

export function sumShares(shares: readonly ShareDraft[]): bigint {
  return shares.reduce((acc, s) => acc + s.shareZat, 0n)
}

export type SplitInput = {
  /** Все участники фонда в стабильном порядке. */
  memberIds: readonly string[]
  /** Отмеченные в режиме «между выбранными». */
  selected: ReadonlySet<string>
  /** Ввод по участникам: ZEC для «суммами», проценты для «процентами». */
  values: Readonly<Record<string, string>>
  rate?: KztRate
}

export type SplitPreview = {
  /** Доли, которые уйдут на сервер; пусто, пока ввод некорректен. */
  shares: ShareDraft[]
  /** Что не так с вводом; null, если доли готовы к отправке. */
  problem: string | null
  /** Сколько ещё не распределено: zatoshi для «суммами», сотые доли процента для «процентами». */
  remaining: bigint | null
  /** Участники со строкой, которую не удалось разобрать. */
  invalid: ReadonlySet<string>
}

const EMPTY_SET: ReadonlySet<string> = new Set()

/** Доли расхода из ввода формы: чистая функция, по ней строятся превью и запрос. */
export function buildShares(mode: SplitMode, total: bigint | null, input: SplitInput): SplitPreview {
  const empty = (problem: string, remaining: bigint | null = null, invalid = EMPTY_SET): SplitPreview => ({
    shares: [],
    problem,
    remaining,
    invalid,
  })
  if (mode === 'equal' || mode === 'selected') {
    const ids = mode === 'equal' ? input.memberIds : input.memberIds.filter((id) => input.selected.has(id))
    if (ids.length === 0) return empty(translate("Отметьте хотя бы одного участника"))
    if (total === null) return empty(translate("Укажите сумму расхода"))
    return { shares: equalShares(total, ids), problem: null, remaining: null, invalid: EMPTY_SET }
  }

  const invalid = new Set<string>()
  const parsed: Array<{ memberId: string; amount: bigint }> = []
  for (const memberId of input.memberIds) {
    const raw = input.values[memberId] ?? ''
    const value = mode === 'exact' ? (raw.trim() === '' ? 0n : parseZecToZat(raw)) : parsePercentBps(raw)
    if (value === null) invalid.add(memberId)
    else if (value > 0n) parsed.push({ memberId, amount: value })
  }
  if (invalid.size > 0) {
    return empty(mode === 'exact' ? translate("Проверьте суммы долей") : translate("Проверьте проценты: до двух знаков, от 0 до 100"), null, invalid)
  }

  if (mode === 'exact') {
    const sum = parsed.reduce((acc, p) => acc + p.amount, 0n)
    const remaining = total === null ? null : total - sum
    if (total === null) return empty(translate("Укажите сумму расхода"), remaining)
    if (parsed.length === 0) return empty(translate("Укажите доли участников"), remaining)
    const shares = parsed.map((p) => ({ memberId: p.memberId, shareZat: p.amount }))
    if (remaining !== 0n) {
      const rounded = input.rate && reconcileKztShares(shares, total, input.rate)
      if (rounded) return { shares: rounded, problem: null, remaining: 0n, invalid }
      return empty(remaining! > 0n ? translate("Суммы долей меньше суммы расхода") : translate("Суммы долей больше суммы расхода"), remaining)
    }
    return { shares, problem: null, remaining, invalid }
  }

  const sumBps = parsed.reduce((acc, p) => acc + p.amount, 0n)
  const remaining = FULL_BPS - sumBps
  if (parsed.length === 0) return empty(translate("Укажите доли участников"), remaining)
  if (remaining !== 0n) {
    return empty(remaining > 0n ? translate("Проценты в сумме меньше 100") : translate("Проценты в сумме больше 100"), remaining)
  }
  if (total === null) return empty(translate("Укажите сумму расхода"), remaining)
  const shares = percentShares(
    total,
    parsed.map((p) => ({ memberId: p.memberId, bps: p.amount })),
  )
  return { shares, problem: null, remaining, invalid }
}

/** Когда введённые тиыны сходятся, распределяем разницу округления по одному zatoshi. */
function reconcileKztShares(shares: ShareDraft[], total: bigint, rate: KztRate): ShareDraft[] | null {
  const amounts = [total, ...shares.map((share) => share.shareZat)]
  if (amounts.some((zat) => parseKztToZat(formatKztInput(zat, rate), rate) !== zat)) return null
  const minorSum = shares.reduce((sum, share) => sum + zatToKztMinor(share.shareZat, rate), 0n)
  if (minorSum !== zatToKztMinor(total, rate)) return null

  let remainder = total - sumShares(shares)
  const step = remainder > 0n ? 1n : -1n
  const adjusted = shares.map((share) => {
    if (remainder === 0n || share.shareZat + step <= 0n) return share
    remainder -= step
    return { ...share, shareZat: share.shareZat + step }
  })
  return remainder === 0n ? adjusted : null
}

/** Подпись остатка под полями: «Осталось распределить 1,5 ZEC» / «Превышение 0,2 ZEC». */
export function remainingText(mode: SplitMode, remaining: bigint | null, rate?: KztRate): string | null {
  if (remaining === null) return null
  if (mode === 'exact') {
    if (remaining === 0n) return translate("Всё распределено")
    return remaining > 0n
      ? translate("Осталось распределить {0}", formatMoneyPrimary(remaining, rate, true))
      : translate("Превышение на {0}", formatMoneyPrimary(-remaining, rate, true))
  }
  if (mode === 'percent') {
    if (remaining === 0n) return translate("Всё распределено")
    return remaining > 0n ? translate("Осталось распределить {0}", formatBps(remaining)) : translate("Превышение на {0}", formatBps(-remaining))
  }
  return null
}
