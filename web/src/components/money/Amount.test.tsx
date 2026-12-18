import { describe, expect, it, vi } from 'vitest'
import { act, render as rtlRender, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactElement } from 'react'
import { zecKztRateOptions } from '../../api/queries'
import { Amount } from './Amount'

/** Клиент с готовым курсом или без него: сеть в тестах не нужна (свежий кэш не перезапрашивается). */
function clientWith(rate?: string): QueryClient {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  if (rate) client.setQueryData(zecKztRateOptions.queryKey, { rate, source: 'live', updated_at: '2026-12-16T09:00:00Z' })
  else client.setQueryData(zecKztRateOptions.queryKey, undefined)
  return client
}
const wrap = (ui: ReactElement, client: QueryClient) => <QueryClientProvider client={client}>{ui}</QueryClientProvider>
const render = (ui: ReactElement, rate?: string) => {
  const client = clientWith(rate)
  const result = rtlRender(wrap(ui, client))
  return { ...result, rerender: (next: ReactElement) => result.rerender(wrap(next, client)) }
}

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

  it('с курсом: тенге первой строкой, точная сумма в ZEC второй', () => {
    const { container } = render(<Amount zat="124590000000" />, '20000')
    expect(container.textContent).toBe('≈ 24\u00A0918\u00A0000\u00A0₸1\u00A0245,90 ZEC')
  })

  it('fiat="none" и пустой курс: только ZEC, без ошибок', () => {
    const hidden = render(<Amount zat="100000000" fiat="none" />, '20000')
    expect(hidden.container.textContent).toBe('1,00 ZEC')
    hidden.unmount()
    const noRate = render(<Amount zat="100000000" />)
    expect(noRate.container.textContent).toBe('1,00 ZEC')
  })

  it('курс-мусор от сервера не ломает суммы', () => {
    const { container } = render(<Amount zat="100000000" />, 'abc')
    expect(container.textContent).toBe('1,00 ZEC')
  })
})
