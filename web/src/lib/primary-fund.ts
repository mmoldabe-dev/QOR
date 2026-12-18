import type { components } from '../api/types.gen'

type Fund = components['schemas']['Fund']

const RANK: Record<Fund['status'], number> = { active: 0, keygen: 1, closing: 2, closed: 3 }

/** Фонд по умолчанию для дашборда, кнопки «+» и общей истории: действующий раньше закрытых, внутри статуса порядок API. */
export function primaryFund(funds: readonly Fund[] | undefined): Fund | undefined {
  if (!funds?.length) return undefined
  return funds.reduce((best, fund) => (RANK[fund.status] < RANK[best.status] ? fund : best))
}
