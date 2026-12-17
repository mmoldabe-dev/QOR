import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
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
})
