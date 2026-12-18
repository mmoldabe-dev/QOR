import { useEffect, useRef, useState, useSyncExternalStore, type RefObject } from 'react'
import {
  COUNT_UP_MS,
  DUR,
  easeOutCubic,
  freshKeys,
  interpolateBigint,
  mergeGhosts,
  removedGhosts,
  type ExitGhost,
  type ExitingItem,
} from './pure'

const REDUCED_QUERY = '(prefers-reduced-motion: reduce)'

function subscribeReduced(listener: () => void): () => void {
  if (typeof window.matchMedia !== 'function') return () => undefined
  const media = window.matchMedia(REDUCED_QUERY)
  media.addEventListener('change', listener)
  return () => media.removeEventListener('change', listener)
}

/** Сейчас ли действует «уменьшить движение» (системная настройка). */
export function prefersReducedMotion(): boolean {
  return typeof window.matchMedia === 'function' && window.matchMedia(REDUCED_QUERY).matches
}

/** Реактивная версия prefersReducedMotion: пользователь может переключить настройку на лету. */
export function usePrefersReducedMotion(): boolean {
  return useSyncExternalStore(subscribeReduced, prefersReducedMotion, () => false)
}

/**
 * Число, плавно догоняющее целевое значение в zatoshi. Первый рендер и «уменьшить движение»
 * показывают цель сразу; последний кадр всегда ровно цель.
 */
export function useCountUp(target: bigint, durationMs: number = COUNT_UP_MS): bigint {
  const reduced = usePrefersReducedMotion()
  const [display, setDisplay] = useState(target)
  const shown = useRef(target)

  useEffect(() => {
    if (shown.current === target) return
    if (reduced) {
      shown.current = target
      return
    }
    const from = shown.current
    const start = performance.now()
    let frame = 0
    const tick = (now: number) => {
      const t = Math.min(1, (now - start) / durationMs)
      const value = interpolateBigint(from, target, easeOutCubic(t))
      shown.current = value
      setDisplay(value)
      if (t < 1) frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(frame)
  }, [target, reduced, durationMs])

  return reduced ? target : display
}

/** Сколько раз значение менялось с первого рендера: ключ для одноразовой анимации «изменилось». */
export function useChanged(value: unknown): number {
  const [state, setState] = useState({ value, count: 0 })
  if (!Object.is(state.value, value)) setState({ value, count: state.count + 1 })
  return state.count
}

const NO_KEYS: ReadonlySet<string> = new Set()

/**
 * Ключи, пришедшие в список уже после первой загрузки (по WebSocket или от самого пользователя):
 * им даём подсветку и появление, а историю при открытии экрана не анимируем.
 */
export function useFreshKeys(keys: readonly string[], edge: 'head' | 'tail', ready: boolean = true): ReadonlySet<string> {
  const signature = keys.join('\u0000')
  const [state, setState] = useState<{ signature: string | null; keys: readonly string[]; fresh: ReadonlySet<string> }>({
    signature: null,
    keys: [],
    fresh: NO_KEYS,
  })
  if (ready && state.signature !== signature) {
    // Первый набор данных — базовая линия; пустой список, в котором что-то появилось, — всё новое
    const added = state.signature === null ? [] : state.keys.length === 0 ? keys : freshKeys(state.keys, keys, edge)
    setState({ signature, keys, fresh: added.length === 0 ? state.fresh : new Set([...state.fresh, ...added]) })
  }
  return state.fresh
}

/** Время ухода элемента из списка; совпадает с --dur-base. */
export const EXIT_MS = DUR.base + 40

/**
 * Список, из которого удалённые элементы не исчезают мгновенно, а ещё EXIT_MS остаются с пометкой
 * `exiting`, чтобы успеть свернуться. Передавать только там, где удаление реальное (не смена фильтра).
 */
export function useExitingItems<T>(items: readonly T[], keyOf: (item: T) => string, ms: number = EXIT_MS): ExitingItem<T>[] {
  const signature = items.map(keyOf).join('\u0000')
  const [state, setState] = useState<{ signature: string; items: readonly T[]; ghosts: ExitGhost<T>[] }>({ signature, items, ghosts: [] })
  if (state.signature !== signature) {
    const alive = new Set(items.map(keyOf))
    setState({
      signature,
      items,
      ghosts: [...state.ghosts.filter((g) => !alive.has(keyOf(g.item))), ...removedGhosts(state.items, items, keyOf)],
    })
  }
  const pending = state.ghosts.length > 0
  useEffect(() => {
    if (!pending) return
    const timer = setTimeout(() => setState((s) => ({ ...s, ghosts: [] })), ms)
    return () => clearTimeout(timer)
  }, [pending, state.ghosts, ms])
  return mergeGhosts(items, state.ghosts, keyOf)
}

/** Размонтирование с задержкой под анимацию ухода: `closing` — идёт анимация закрытия. */
export function useDelayedUnmount(open: boolean, ms: number = EXIT_MS): { mounted: boolean; closing: boolean } {
  const [mounted, setMounted] = useState(open)
  if (open && !mounted) setMounted(true)
  useEffect(() => {
    if (open || !mounted) return
    const timer = setTimeout(() => setMounted(false), ms)
    return () => clearTimeout(timer)
  }, [open, mounted, ms])
  return { mounted: open || mounted, closing: !open && mounted }
}

/** Один раз сообщает, что элемент вошёл в окно просмотра. Без IntersectionObserver и при «уменьшить движение» — сразу true. */
export function useInView<T extends Element>(ref: RefObject<T | null>, rootMargin: string = '0px 0px -8% 0px'): boolean {
  const reduced = usePrefersReducedMotion()
  const supported = typeof IntersectionObserver === 'function'
  const [seen, setSeen] = useState(false)
  useEffect(() => {
    const el = ref.current
    if (reduced || !supported || !el || seen) return
    const observer = new IntersectionObserver(
      (entries) => {
        // Блок, который прокрутка уже оставила выше окна (прыжок по якорю), тоже считается увиденным
        if (entries.some((e) => e.isIntersecting || e.boundingClientRect.top < 0)) {
          setSeen(true)
          observer.disconnect()
        }
      },
      { rootMargin },
    )
    observer.observe(el)
    return () => observer.disconnect()
  }, [ref, reduced, supported, seen, rootMargin])
  return seen || reduced || !supported
}
