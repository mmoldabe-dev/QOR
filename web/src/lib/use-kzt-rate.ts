import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { zecKztRateOptions } from '../api/queries'
import { parseKztRate, type KztRate } from './fiat'

export function useKztQuote(): { rate: KztRate | undefined; isPending: boolean } {
  const { data, isPending } = useQuery(zecKztRateOptions)
  const raw = data?.rate
  const rate = useMemo(() => (raw === undefined ? undefined : (parseKztRate(raw) ?? undefined)), [raw])
  return { rate, isPending }
}

export function useKztRate(): KztRate | undefined {
  return useKztQuote().rate
}
