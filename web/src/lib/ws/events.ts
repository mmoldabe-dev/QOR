/** Типы событий из api/events/envelope.schema.json. */
export type FundEventType =
  | 'deposit.confirmed'
  | 'deposit.detected'
  | 'keygen.completed'
  | 'keygen.round_ready'
  | 'member.joined'
  | 'member.left'
  | 'proposal.approved'
  | 'proposal.cancelled'
  | 'proposal.created'
  | 'proposal.expired'
  | 'proposal.rejected'
  | 'proposal.updated'
  | 'signing.package_ready'
  | 'tx.broadcast'
  | 'tx.confirmed'
  | 'tx.failed'
  | 'vote.cast'

export const FUND_EVENT_TYPES: readonly FundEventType[] = [
  'deposit.confirmed',
  'deposit.detected',
  'keygen.completed',
  'keygen.round_ready',
  'member.joined',
  'member.left',
  'proposal.approved',
  'proposal.cancelled',
  'proposal.created',
  'proposal.expired',
  'proposal.rejected',
  'proposal.updated',
  'signing.package_ready',
  'tx.broadcast',
  'tx.confirmed',
  'tx.failed',
  'vote.cast',
] as const

export function isFundEventType(type: string): type is FundEventType {
  return (FUND_EVENT_TYPES as readonly string[]).includes(type)
}

export type FundEvent = {
  id: string
  type: FundEventType
  fund_id: string
  occurred_at: string
  data: Record<string, unknown>
}

export function toFundEvent(envelope: unknown): FundEvent | null {
  if (typeof envelope !== 'object' || envelope === null) return null
  const v = envelope as Record<string, unknown>
  if (!isFundEventType(String(v['type']))) return null
  return envelope as FundEvent
}

/** Короткий человекочитаемый текст для ленты фонда. */
export function describeEvent(event: FundEvent): string {
  const data = event.data
  const amount = typeof data['amount_zat'] === 'string' ? data['amount_zat'] : null
  const zat = amount !== null ? Number(amount) / 1e8 : null
  const zatText = zat !== null ? `${zat} ZEC` : ''
  switch (event.type) {
    case 'member.joined':
      return typeof data['name'] === 'string' ? `${data['name']} присоединился к фонду` : 'Новый участник'
    case 'member.left':
      return 'Участник покинул фонд'
    case 'keygen.round_ready': {
      const round = typeof data['round'] === 'number' ? data['round'] : ''
      return round === '' ? 'Раунд создания ключа готов' : `Раунд ${round} создания ключа готов`
    }
    case 'keygen.completed':
      return 'Ключ фонда создан'
    case 'deposit.detected':
      return zatText ? `Пополнение ${zatText} увидено в сети` : 'Пополнение увидено в сети'
    case 'deposit.confirmed':
      return zatText ? `Пополнение ${zatText} зачислено` : 'Пополнение зачислено'
    case 'proposal.created':
      return zatText ? `Новая заявка: ${data['purpose'] && typeof data['purpose'] === 'string' ? `«${data['purpose']}»` : ''} ${zatText}`.trimEnd() : 'Новая заявка'
    case 'proposal.updated':
      return 'Заявка изменена, голоса сброшены'
    case 'vote.cast':
      return data['decision'] === 'reject' ? 'Голос «против» отдан' : 'Голос «за» отдан'
    case 'proposal.approved':
      return 'Заявка одобрена: набирается подпись'
    case 'proposal.rejected':
      return 'Заявка отклонена'
    case 'proposal.expired':
      return 'Голосование истекло'
    case 'proposal.cancelled':
      return 'Заявка отменена автором'
    case 'signing.package_ready':
      return 'Пакет подписи готов, ждём частичные подписи'
    case 'tx.broadcast':
      return zatText ? `Транзакция на ${zatText} отправлена в сеть` : 'Транзакция отправлена в сеть'
    case 'tx.confirmed':
      return 'Транзакция подтверждена сетью'
    case 'tx.failed':
      return typeof data['reason'] === 'string' ? `Транзакция не удалась: ${data['reason']}` : 'Транзакция не удалась'
  }
}

// ——— Инвалидация TanStack Query по событиям ———

export type QueryKeyFilter = readonly unknown[]

const BALANCE: QueryKeyFilter = ['balance']
const TRANSACTIONS: QueryKeyFilter = ['transactions']
const FUNDS: QueryKeyFilter = ['funds']
const MEMBERS: QueryKeyFilter = ['members']
const PROPOSALS: QueryKeyFilter = ['proposals']

/**
 * Какие запросы устаревают от события. Ключи соответствуют queryOptions из api/queries.ts.
 * Данные события берём из схем api/events/<type>.schema.json.
 */
export function queryKeysToInvalidate(event: FundEvent): QueryKeyFilter[] {
  const data = event.data
  const proposalId = typeof data['proposal_id'] === 'string' ? data['proposal_id'] : null
  switch (event.type) {
    case 'member.joined':
    case 'member.left':
      return [[FUNDS], ['fund', event.fund_id], [...MEMBERS, event.fund_id], ['feed', event.fund_id]]
    case 'keygen.round_ready':
      return [
        ['keygen', typeof data['keygen_session_id'] === 'string' ? data['keygen_session_id'] : '*'],
        ['fund', event.fund_id],
        ['feed', event.fund_id],
      ]
    case 'keygen.completed':
      return [[FUNDS], ['fund', event.fund_id], ['feed', event.fund_id]]
    case 'deposit.detected':
    case 'deposit.confirmed':
      return [BALANCE, TRANSACTIONS, ['fund', event.fund_id], ['feed', event.fund_id]]
    case 'proposal.created':
      return [PROPOSALS, BALANCE, ['feed', event.fund_id]]
    case 'proposal.cancelled':
      return [...(proposalId ? [['proposal', proposalId] as QueryKeyFilter] : []), PROPOSALS, BALANCE, ['feed', event.fund_id]]
    case 'proposal.updated':
      return [PROPOSALS, ...(proposalId ? [['proposal', proposalId] as QueryKeyFilter] : []), ['feed', event.fund_id]]
    case 'vote.cast':
      return [...(proposalId ? [['proposal', proposalId] as QueryKeyFilter] : []), PROPOSALS, ['feed', event.fund_id]]
    case 'proposal.approved':
    case 'proposal.rejected':
    case 'proposal.expired':
      return [
        ...(proposalId ? [['proposal', proposalId] as QueryKeyFilter] : []),
        PROPOSALS,
        BALANCE,
        ['feed', event.fund_id],
      ]
    case 'signing.package_ready': {
      const sessionId = typeof data['signing_session_id'] === 'string' ? data['signing_session_id'] : null
      return [
        ...(sessionId ? [['signing', sessionId] as QueryKeyFilter] : []),
        ...(proposalId ? [['proposal', proposalId] as QueryKeyFilter] : []),
        ['feed', event.fund_id],
      ]
    }
    case 'tx.broadcast':
    case 'tx.confirmed':
      return [
        ...(proposalId ? [['proposal', proposalId] as QueryKeyFilter] : []),
        BALANCE,
        TRANSACTIONS,
        ['feed', event.fund_id],
      ]
    case 'tx.failed':
      return [...(proposalId ? [['proposal', proposalId] as QueryKeyFilter] : []), BALANCE, ['feed', event.fund_id]]
  }
}
