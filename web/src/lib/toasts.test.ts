import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { toastStore } from './toasts'

describe('toastStore', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => {
    toastStore.clear()
    vi.useRealTimers()
  })

  it('держит не больше четырёх и сам убирает по таймеру', () => {
    for (let i = 0; i < 6; i++) toastStore.push({ title: `t${i}` })
    expect(toastStore.getSnapshot().map((t) => t.title)).toEqual(['t2', 't3', 't4', 't5'])
    vi.advanceTimersByTime(13_000)
    expect(toastStore.getSnapshot()).toHaveLength(0)
  })

  it('закрывается вручную и уведомляет подписчиков', () => {
    let calls = 0
    const off = toastStore.subscribe(() => calls++)
    toastStore.push({ title: 'x' })
    const [toast] = toastStore.getSnapshot()
    toastStore.dismiss(toast!.id)
    off()
    expect(toastStore.getSnapshot()).toHaveLength(0)
    expect(calls).toBe(2)
  })
})
