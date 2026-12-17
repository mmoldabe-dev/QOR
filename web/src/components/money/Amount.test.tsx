import { describe, expect, it, vi } from 'vitest'
import { act, render, screen } from '@testing-library/react'
import { Amount } from './Amount'

describe('Amount', () => {
  it('форматирует zatoshi в ZEC', () => {
    render(<Amount zat="150000000" />)
    expect(screen.getByText('1,50 ZEC')).toBeDefined()
  })

  it('крупный размер и без единицы', () => {
    render(<Amount zat={100_000_000n} size="lg" withUnit={false} />)
    expect(screen.getByText('1,00')).toBeDefined()
  })

  it('не теряет точность на больших суммах', () => {
    render(<Amount zat="90000000000" />)
    expect(screen.getByText('900,00 ZEC')).toBeDefined()
  })

  it('animate: первый показ сразу точный, при смене значения докручивает и садится ровно на новую сумму', () => {
    vi.useFakeTimers({ toFake: ['requestAnimationFrame', 'cancelAnimationFrame', 'performance'] })
    try {
      const { container, rerender } = render(<Amount zat="100000000" animate />)
      expect(container.textContent).toBe('1,00 ZEC')
      rerender(<Amount zat="1234567891" animate />)
      act(() => void vi.advanceTimersByTime(250))
      expect(container.textContent).not.toBe('1,00 ZEC')
      expect(container.textContent).not.toBe('12,34567891 ZEC')
      act(() => void vi.advanceTimersByTime(1000))
      expect(container.textContent).toBe('12,34567891 ZEC')
    } finally {
      vi.useRealTimers()
    }
  })
})
