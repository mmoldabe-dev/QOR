import type { components } from '../api/types.gen'
import { shareBps } from './money-forms'

type Contribution = components['schemas']['Contribution']

/** Вклад по формуле до отсечения нуля; сервер отдаёт net_zat не меньше нуля. */
export function rawEquity(c: Pick<Contribution, 'deposits_zat' | 'borrowed_zat' | 'cover_paid_zat' | 'cover_received_zat'>): bigint {
  return BigInt(c.deposits_zat) - BigInt(c.borrowed_zat) + BigInt(c.cover_received_zat) - BigInt(c.cover_paid_zat)
}

export type EquityRow = { contribution: Contribution; bps: number; clamped: boolean }

/** Строки с долями в общем чистом вкладе; от большего вклада к меньшему. */
export function equityRows(items: readonly Contribution[]): { rows: EquityRow[]; total: bigint } {
  const total = items.reduce((sum, c) => sum + BigInt(c.net_zat), 0n)
  const rows = items
    .map((contribution) => ({ contribution, bps: shareBps(contribution.net_zat, total), clamped: rawEquity(contribution) < 0n }))
    .sort((a, b) => (BigInt(b.contribution.net_zat) > BigInt(a.contribution.net_zat) ? 1 : BigInt(b.contribution.net_zat) < BigInt(a.contribution.net_zat) ? -1 : 0))
  return { rows, total }
}
