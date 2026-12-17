import { describe, expect, it } from 'vitest'
import type { components } from '../api/types.gen'
import { primaryFund } from './primary-fund'

type Fund = components['schemas']['Fund']

const fund = (id: string, status: Fund['status']): Fund => ({ id, status }) as Fund

describe('primaryFund', () => {
  it('действующий фонд важнее более нового закрытого и фонда без ключа', () => {
    const funds = [fund('closed', 'closed'), fund('keygen', 'keygen'), fund('active', 'active'), fund('active-2', 'active')]
    expect(primaryFund(funds)?.id).toBe('active')
  })

  it('без действующих берёт первый по порядку API с самым «живым» статусом', () => {
    expect(primaryFund([fund('closed', 'closed'), fund('closing', 'closing'), fund('closing-2', 'closing')])?.id).toBe('closing')
  })

  it('пустой список даёт undefined', () => {
    expect(primaryFund([])).toBeUndefined()
    expect(primaryFund(undefined)).toBeUndefined()
  })
})
