import { translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { membersOptions, meOptions } from '../api/queries'
import type { components } from '../api/types.gen'

type Member = components['schemas']['Member']

export type FundMembers = {
  isPending: boolean
  isError: boolean
  error: unknown
  refetch: () => void
  members: Member[]
  /** Участник-я в этом фонде. */
  me: Member | undefined
  byId: ReadonlyMap<string, Member>
  nameOf: (memberId: string) => string
}

/** Участники фонда, кто из них я, и имя по id: общая основа экранов долгов, календаря и чата. */
export function useFundMembers(fundId: string): FundMembers {
  const query = useQuery(membersOptions(fundId))
  const meQuery = useQuery(meOptions)
  const members = useMemo(() => query.data?.items ?? [], [query.data])
  const byId = useMemo(() => new Map(members.map((m) => [m.id, m])), [members])
  const me = members.find((m) => m.user_id === meQuery.data?.id)
  return {
    isPending: query.isPending,
    isError: query.isError,
    error: query.error,
    refetch: () => void query.refetch(),
    members,
    me,
    byId,
    nameOf: (memberId) => byId.get(memberId)?.name ?? translate("Участник"),
  }
}

/** Ограниченный участник только читает, пополняет и пишет в чат. */
export function canWriteFinance(role: Member['role'] | undefined): boolean {
  return role === 'owner' || role === 'admin' || role === 'member'
}
