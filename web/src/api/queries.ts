import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
/**
 * Ключи запросов едины с картой инвалидации в lib/ws/events.ts:
 * ['funds'], ['fund', id], ['members', fundId], ['balance', fundId],
 * ['transactions', fundId], ['proposals', fundId], ['proposal', id],
 * ['keygen', id], ['signing', id].
 */

export const meOptions = queryOptions({
  queryKey: ['me'],
  queryFn: async () => unwrap(await api.GET('/me'), 'GET /me'),
})

export const fundsOptions = queryOptions({
  queryKey: ['funds'],
  queryFn: async () => unwrap(await api.GET('/funds'), 'GET /funds'),
})

export const fundOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['fund', fundId],
    queryFn: async () =>
      unwrap(await api.GET('/funds/{fund_id}', { params: { path: { fund_id: fundId } } }), 'GET /funds/{fund_id}'),
  })

export const membersOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['members', fundId],
    queryFn: async () =>
      unwrap(await api.GET('/funds/{fund_id}/members', { params: { path: { fund_id: fundId } } }), 'GET members'),
  })

export const balanceOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['balance', fundId],
    queryFn: async () =>
      unwrap(await api.GET('/funds/{fund_id}/balance', { params: { path: { fund_id: fundId } } }), 'GET balance'),
  })

export const depositAddressOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['depositAddress', fundId],
    queryFn: async () =>
      unwrap(await api.GET('/funds/{fund_id}/deposit-address', { params: { path: { fund_id: fundId } } }), 'GET deposit-address'),
  })

export const transactionsOptions = (fundId: string, cursor?: string) =>
  queryOptions({
    queryKey: ['transactions', fundId, cursor ?? null],
    queryFn: async () =>
      unwrap(
        await api.GET('/funds/{fund_id}/transactions', { params: { path: { fund_id: fundId }, query: { cursor, limit: 20 } } }),
        'GET transactions',
      ),
  })

export const proposalsOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['proposals', fundId],
    queryFn: async () =>
      unwrap(await api.GET('/funds/{fund_id}/proposals', { params: { path: { fund_id: fundId }, query: { limit: 50 } } }), 'GET proposals'),
  })

export const proposalOptions = (proposalId: string) =>
  queryOptions({
    queryKey: ['proposal', proposalId],
    queryFn: async () =>
      unwrap(await api.GET('/proposals/{proposal_id}', { params: { path: { proposal_id: proposalId } } }), 'GET proposal'),
  })

export const keygenSessionOptions = (sessionId: string) =>
  queryOptions({
    queryKey: ['keygen', sessionId],
    queryFn: async () =>
      unwrap(await api.GET('/keygen/{keygen_session_id}', { params: { path: { keygen_session_id: sessionId } } }), 'GET keygen session'),
  })

export const signingSessionOptions = (sessionId: string) =>
  queryOptions({
    queryKey: ['signing', sessionId],
    queryFn: async () =>
      unwrap(await api.GET('/signing/{signing_session_id}', { params: { path: { signing_session_id: sessionId } } }), 'GET signing session'),
  })

export const signingPackageOptions = (sessionId: string) =>
  queryOptions({
    queryKey: ['signingPackage', sessionId],
    queryFn: async () =>
      unwrap(
        await api.GET('/signing/{signing_session_id}/package', { params: { path: { signing_session_id: sessionId } } }),
        'GET signing package',
      ),
  })

export type AuditVerification = {
  valid: boolean
  entries: number
  broken_seq?: number
}

/** Проверка целостности журнала действий фонда (владелец или админ). */
export async function verifyAudit(fundId: string): Promise<AuditVerification> {
  return unwrap(
    await api.GET('/funds/{fund_id}/audit/verify', { params: { path: { fund_id: fundId } } }),
    'GET audit verify',
  )
}
