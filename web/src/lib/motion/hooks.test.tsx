import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { EXIT_MS, useCountUp, useDelayedUnmount, useExitingItems, useFreshKeys, usePrefersReducedMotion } from './hooks'

type Listener = () => void

/** matchMedia с переключаемым «уменьшить движение» и событием change. */
function mockReducedMotion(initial: boolean) {
  let matches = initial
  const listeners = new Set<Listener>()
  vi.stubGlobal('matchMedia', () => ({
    get matches() {
      return matches
    },
    addEventListener: (_: string, l: Listener) => listeners.add(l),
    removeEventListener: (_: string, l: Listener) => listeners.delete(l),
  }))
  return {
    set(value: boolean) {
      matches = value
      listeners.forEach((l) => l())
    },
  }
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'requestAnimationFrame', 'cancelAnimationFrame', 'performance'] })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('usePrefersReducedMotion', () => {
  it('следит за системной настройкой на лету', () => {
    const media = mockReducedMotion(false)
    const { result } = renderHook(() => usePrefersReducedMotion())
    expect(result.current).toBe(false)
    act(() => media.set(true))
    expect(result.current).toBe(true)
  })

  it('без matchMedia считает, что движение разрешено', () => {
    const { result } = renderHook(() => usePrefersReducedMotion())
    expect(result.current).toBe(false)
  })
})

describe('useCountUp', () => {
  it('первый показ без анимации, затем докручивает и останавливается ровно на цели', () => {
    mockReducedMotion(false)
    const { result, rerender } = renderHook(({ value }) => useCountUp(value, 400), { initialProps: { value: 100_000_000n } })
    expect(result.current).toBe(100_000_000n)

    rerender({ value: 2_100_000_007n })
    act(() => void vi.advanceTimersByTime(200))
    expect(result.current > 100_000_000n && result.current < 2_100_000_007n).toBe(true)

    act(() => void vi.advanceTimersByTime(400))
    expect(result.current).toBe(2_100_000_007n)
  })

  it('смена цели посреди анимации продолжает с показанного значения, без скачков назад', () => {
    mockReducedMotion(false)
    const { result, rerender } = renderHook(({ value }) => useCountUp(value, 400), { initialProps: { value: 0n } })
    rerender({ value: 1_000n })
    act(() => void vi.advanceTimersByTime(160))
    const midway = result.current
    expect(midway > 0n).toBe(true)
    rerender({ value: 5_000n })
    act(() => void vi.advanceTimersByTime(16))
    expect(result.current >= midway).toBe(true)
    act(() => void vi.advanceTimersByTime(1000))
    expect(result.current).toBe(5_000n)
  })

  it('при «уменьшить движение» значение меняется мгновенно', () => {
    mockReducedMotion(true)
    const { result, rerender } = renderHook(({ value }) => useCountUp(value), { initialProps: { value: 1n } })
    rerender({ value: 99_999_999_999_999n })
    expect(result.current).toBe(99_999_999_999_999n)
  })
})

describe('useFreshKeys', () => {
  it('первую загрузку не подсвечивает, пришедшее позже — подсвечивает', () => {
    const { result, rerender } = renderHook(({ keys, ready }) => useFreshKeys(keys, 'head', ready), {
      initialProps: { keys: [] as string[], ready: false },
    })
    rerender({ keys: ['b', 'c'], ready: true })
    expect([...result.current]).toEqual([])
    rerender({ keys: ['a', 'b', 'c'], ready: true })
    expect([...result.current]).toEqual(['a'])
    // подгрузка старых внизу новой не считается
    rerender({ keys: ['a', 'b', 'c', 'd'], ready: true })
    expect([...result.current]).toEqual(['a'])
  })

  it('в списке, который был пустым, первое появившееся — новое', () => {
    const { result, rerender } = renderHook(({ keys }) => useFreshKeys(keys, 'head'), { initialProps: { keys: [] as string[] } })
    rerender({ keys: ['x'] })
    expect([...result.current]).toEqual(['x'])
  })
})

describe('useExitingItems', () => {
  it('удалённый элемент остаётся на месте с пометкой и пропадает после ухода', () => {
    const key = (s: string) => s
    const { result, rerender } = renderHook(({ items }) => useExitingItems(items, key), { initialProps: { items: ['a', 'b', 'c'] } })
    rerender({ items: ['a', 'c'] })
    expect(result.current.map((e) => `${e.key}${e.exiting ? '*' : ''}`)).toEqual(['a', 'b*', 'c'])
    act(() => void vi.advanceTimersByTime(EXIT_MS + 10))
    expect(result.current.map((e) => e.key)).toEqual(['a', 'c'])
  })
})

describe('useDelayedUnmount', () => {
  it('держит содержимое, пока играет закрытие', () => {
    const { result, rerender } = renderHook(({ open }) => useDelayedUnmount(open), { initialProps: { open: true } })
    expect(result.current).toEqual({ mounted: true, closing: false })
    rerender({ open: false })
    expect(result.current).toEqual({ mounted: true, closing: true })
    act(() => void vi.advanceTimersByTime(EXIT_MS + 10))
    expect(result.current).toEqual({ mounted: false, closing: false })
  })
})
