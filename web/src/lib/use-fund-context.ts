import { translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { fundOptions, meOptions, membersOptions } from '../api/queries'
import type { components } from '../api/types.gen'

type Member = components['schemas']['Member']

/**
 * Что нужно экранам денег про фонд: роль, свой участник, имена, и можно ли совершать операции.
 * Операции доступны только в активном фонде и не ограниченным участникам.
 */
export function useFundContext(fundId: string) {
  const fundQuery = useQuery(fundOptions(fundId))
  const membersQuery = useQuery(membersOptions(fundId))
  const meQuery = useQuery(meOptions)
  const fund = fundQuery.data
  const members: Member[] = membersQuery.data?.items ?? []
  const myMember = members.find((m) => m.user_id === meQuery.data?.id)
  const role = fund?.my_role
  const isManager = role === 'owner' || role === 'admin'
  const fundActive = fund?.status === 'active'
  const canTransact = fundActive && role !== undefined && role !== 'restricted'
  const nameOf = (memberId: string): string => members.find((m) => m.id === memberId)?.name ?? translate("Участник")
  return { fund, fundQuery, members, myMember, role, isManager, fundActive, canTransact, nameOf }
}
