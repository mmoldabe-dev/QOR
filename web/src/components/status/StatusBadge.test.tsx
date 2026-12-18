import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { ProposalStatusBadge, FundStatusBadge } from './StatusBadge'

describe('StatusBadge', () => {
  it('показывает русскую подпись статуса заявки', () => {
    render(<ProposalStatusBadge status="voting" />)
    expect(screen.getByText('Голосование')).toBeDefined()
  })

  it('confirmed — зелёный тон', () => {
    const { container } = render(<ProposalStatusBadge status="confirmed" />)
    expect(screen.getByText('Подтверждена')).toBeDefined()
    expect(container.firstElementChild?.className).toContain('bg-[#DDF3E4]')
  })

  it('статусы фонда', () => {
    render(<FundStatusBadge status="keygen" />)
    expect(screen.getByText('Создание ключа')).toBeDefined()
  })

  it('неизвестный статус не роняет UI', () => {
    render(<ProposalStatusBadge status={'что-то новое' as never} />)
    expect(screen.getByText('что-то новое')).toBeDefined()
  })
})
