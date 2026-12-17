/** Чистые функции слоя анимаций: расчёты без DOM, чтобы их можно было проверить тестами. */

/** Длительности в миллисекундах; зеркалят токены --dur-* в app.css. */
export const DUR = { fast: 120, base: 180, slow: 260 } as const

/** Шаг каскада между соседними элементами и верхний предел индекса: хвост длинного списка не ждёт. */
export const STAGGER_STEP_MS = 40
export const STAGGER_MAX_INDEX = 8

/** Длительность счётчика суммы. */
export const COUNT_UP_MS = 600

/** Задержка появления i-го элемента каскада, мс. */
export function staggerDelay(index: number, step: number = STAGGER_STEP_MS, maxIndex: number = STAGGER_MAX_INDEX): number {
  if (!Number.isFinite(index) || index <= 0) return 0
  return Math.min(Math.floor(index), maxIndex) * step
}

/** Ease-out cubic: быстрый старт и мягкая остановка. */
export function easeOutCubic(t: number): number {
  const x = Math.min(1, Math.max(0, t))
  return 1 - (1 - x) ** 3
}

const PROGRESS_SCALE = 10_000
const PROGRESS_SCALE_BIG = 10_000n

/**
 * Промежуточное значение счётчика между двумя суммами в zatoshi. Всё в bigint: float не трогает
 * деньги; при t ≥ 1 возвращается ровно `to`, как бы ни шли кадры.
 */
export function interpolateBigint(from: bigint, to: bigint, t: number): bigint {
  if (from === to || t >= 1) return to
  if (!(t > 0)) return from
  const step = BigInt(Math.round(t * PROGRESS_SCALE))
  return from + ((to - from) * step) / PROGRESS_SCALE_BIG
}

/**
 * Ключи, появившиеся после прошлого рендера у выбранного края списка: «голова» — новые сверху
 * (WebSocket-события), «хвост» — новые снизу (чат). Подгрузка страниц с другого края не считается новой.
 */
export function freshKeys(prev: readonly string[], next: readonly string[], edge: 'head' | 'tail'): string[] {
  if (prev.length === 0) return []
  const known = new Set(prev)
  if (edge === 'head') {
    const at = next.indexOf(prev[0] as string)
    return at <= 0 ? [] : next.slice(0, at).filter((k) => !known.has(k))
  }
  const at = next.lastIndexOf(prev[prev.length - 1] as string)
  return at === -1 ? [] : next.slice(at + 1).filter((k) => !known.has(k))
}

export type ExitGhost<T> = { item: T; index: number }
export type ExitingItem<T> = { item: T; key: string; exiting: boolean }

/**
 * Живые элементы плюс «призраки» удалённых на прежних местах: призрак доигрывает анимацию ухода.
 * Порядок живых сохраняется, призраки вставляются по индексам, которые у них были.
 */
export function mergeGhosts<T>(items: readonly T[], ghosts: readonly ExitGhost<T>[], keyOf: (item: T) => string): ExitingItem<T>[] {
  const out: ExitingItem<T>[] = items.map((item) => ({ item, key: keyOf(item), exiting: false }))
  const live = new Set(out.map((entry) => entry.key))
  const sorted = [...ghosts].sort((a, b) => a.index - b.index)
  for (const ghost of sorted) {
    const key = keyOf(ghost.item)
    if (live.has(key)) continue
    out.splice(Math.min(ghost.index, out.length), 0, { item: ghost.item, key, exiting: true })
  }
  return out
}

/** Какие из прежних элементов исчезли из нового списка. */
export function removedGhosts<T>(prev: readonly T[], next: readonly T[], keyOf: (item: T) => string): ExitGhost<T>[] {
  const alive = new Set(next.map(keyOf))
  const gone: ExitGhost<T>[] = []
  prev.forEach((item, index) => {
    if (!alive.has(keyOf(item))) gone.push({ item, index })
  })
  return gone
}
