import { formatMoneyPrimary, type KztRate } from '../fiat'
import { parseZatString } from '../money'

/** Типы событий из api/events/envelope.schema.json. */
export const FUND_EVENT_TYPES = [
  'chat.message',
  'debt.settled',
  'deposit.confirmed',
  'deposit.detected',
  'fund.closed',
  'fund.closing',
  'guarantee.created',
  'keygen.completed',
  'keygen.round_ready',
  'loan.created',
  'loan.repayment_recorded',
  'loan.written_off',
  'member.joined',
  'member.left',
  'pot.created',
  'pot.updated',
  'proposal.approved',
  'proposal.cancelled',
  'proposal.created',
  'proposal.expired',
  'proposal.rejected',
  'proposal.updated',
  'reminder.due',
  'signing.package_ready',
  'split.created',
  'tx.broadcast',
  'tx.confirmed',
  'tx.failed',
  'vote.cast',
] as const

export type FundEventType = (typeof FUND_EVENT_TYPES)[number]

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

/** Сумма из события в основной валюте интерфейса. */
function zatText(data: Record<string, unknown>, key: string, rate?: KztRate): string {
  const value = data[key]
  if (typeof value !== 'string') return ''
  try {
    parseZatString(value)
  } catch {
    return ''
  }
  return formatMoneyPrimary(value, rate)
}

const TX_FAILED_REASONS: Record<string, string> = {
  rejected_by_network: 'сеть отклонила транзакцию',
  expired: 'истёк срок подписи',
  signing_failed: 'не удалось собрать подпись',
}

/** Короткий человекочитаемый текст для ленты фонда. */
export function describeEvent(event: FundEvent, rate?: KztRate): string {
  const data = event.data
  const zat = zatText(data, 'amount_zat', rate)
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
      return zat ? `Пополнение ${zat} увидено в сети` : 'Пополнение увидено в сети'
    case 'deposit.confirmed':
      return zat ? `Пополнение ${zat} зачислено` : 'Пополнение зачислено'
    case 'proposal.created': {
      const purpose = typeof data['purpose'] === 'string' ? `«${data['purpose']}» ` : ''
      return zat ? `Новая заявка: ${purpose}${zat}` : 'Новая заявка'
    }
    case 'proposal.updated':
      return 'Заявка изменена, голоса сброшены'
    case 'vote.cast':
      return data['decision'] === 'reject' ? 'Голос «против» отдан' : 'Голос «за» отдан'
    case 'proposal.approved':
      return 'Заявка одобрена'
    case 'proposal.rejected':
      return 'Заявка отклонена'
    case 'proposal.expired':
      return 'Голосование истекло'
    case 'proposal.cancelled':
      return 'Заявка отменена автором'
    case 'signing.package_ready':
      return 'Пакет подписи готов, ждём частичные подписи'
    case 'tx.broadcast':
      return zat ? `Транзакция на ${zat} отправлена в сеть` : 'Транзакция отправлена в сеть'
    case 'tx.confirmed':
      return 'Транзакция подтверждена сетью'
    case 'tx.failed': {
      const reason = typeof data['reason'] === 'string' ? (TX_FAILED_REASONS[data['reason']] ?? data['reason']) : null
      return reason ? `Транзакция не удалась: ${reason}` : 'Транзакция не удалась'
    }
    case 'pot.created':
      return typeof data['name'] === 'string' ? `Создана копилка «${data['name']}»` : 'Создана копилка'
    case 'pot.updated':
      return data['status'] === 'closed' ? 'Копилка закрыта' : 'Копилка изменена'
    case 'loan.created': {
      const principal = zatText(data, 'principal_zat', rate)
      return principal ? `Выдан заём на ${principal}` : 'Выдан заём'
    }
    case 'loan.repayment_recorded':
      return data['status'] === 'repaid'
        ? 'Заём полностью возвращён'
        : zat
          ? `Возврат по займу ${zat} засчитан`
          : 'Возврат по займу засчитан'
    case 'loan.written_off': {
      const written = zatText(data, 'written_off_zat', rate)
      return written ? `Долг по займу списан: ${written}` : 'Долг по займу списан'
    }
    case 'guarantee.created':
      return zat ? `Участник поручился по займу на ${zat}` : 'Участник поручился по займу'
    case 'split.created': {
      const title = typeof data['title'] === 'string' ? `«${data['title']}» ` : ''
      const total = zatText(data, 'total_zat', rate)
      return `Расход разделён: ${title}${total}`.trimEnd()
    }
    case 'debt.settled':
      return zat ? `Долг между участниками погашен: ${zat}` : 'Долг между участниками погашен'
    case 'fund.closing':
      return data['initiated_by'] === 'schedule' ? 'Срок фонда истёк: фонд закрывается' : 'Владелец запустил закрытие фонда'
    case 'fund.closed':
      return 'Фонд закрыт, деньги выплачены участникам'
    case 'chat.message':
      return typeof data['body'] === 'string' ? `Сообщение в чате: ${data['body']}` : 'Новое сообщение в чате'
    case 'reminder.due':
      return typeof data['title'] === 'string' ? `Напоминание: ${data['title']}` : 'Напоминание из календаря'
  }
}

// ——— Инвалидация TanStack Query по событиям ———

export type QueryKeyFilter = readonly unknown[]

const BALANCE: QueryKeyFilter = ['balance']
const TRANSACTIONS: QueryKeyFilter = ['transactions']
const PROPOSALS: QueryKeyFilter = ['proposals']

function idOf(data: Record<string, unknown>, key: string): string | null {
  const value = data[key]
  return typeof value === 'string' ? value : null
}

/** Ключ конкретной сущности, если событие её назвало. */
function entity(name: string, id: string | null): QueryKeyFilter[] {
  return id === null ? [] : [[name, id]]
}

/**
 * Какие запросы устаревают от события. Ключи соответствуют queryOptions из api/queries.ts
 * (карта ключей в его шапке). Данные события берём из схем api/events/<type>.schema.json.
 * Списки фонда содержат fund_id вторым элементом, поэтому ['pots', fundId] задевает
 * и обычную, и бесконечную выборку.
 */
export function queryKeysToInvalidate(event: FundEvent): QueryKeyFilter[] {
  const data = event.data
  const fundId = event.fund_id
  const feed: QueryKeyFilter = ['feed', fundId]
  const proposal = entity('proposal', idOf(data, 'proposal_id'))
  const loanId = idOf(data, 'loan_id')
  switch (event.type) {
    case 'member.joined':
    case 'member.left':
      return [['funds'], ['fund', fundId], ['members', fundId], ['contributions', fundId], feed]
    case 'keygen.round_ready':
      return [['keygen', idOf(data, 'keygen_session_id') ?? '*'], ['fund', fundId], feed]
    case 'keygen.completed':
      return [['funds'], ['fund', fundId], ...entity('keygen', idOf(data, 'keygen_session_id')), BALANCE, ['depositAddress', fundId], feed]
    case 'deposit.detected':
      return [BALANCE, TRANSACTIONS, ['fund', fundId], feed]
    case 'deposit.confirmed':
      return [BALANCE, TRANSACTIONS, ['fund', fundId], ['contributions', fundId], ['analytics', fundId], ['closing', fundId], feed]
    case 'proposal.created':
      return [PROPOSALS, BALANCE, ['calendar', fundId], feed]
    case 'proposal.cancelled':
    case 'proposal.updated':
      return [...proposal, PROPOSALS, BALANCE, ['calendar', fundId], feed]
    case 'vote.cast':
      return [...proposal, PROPOSALS, feed]
    case 'proposal.approved':
    case 'proposal.rejected':
    case 'proposal.expired':
      return [...proposal, PROPOSALS, BALANCE, ['pots', fundId], ['pot'], ['loans', fundId], ['closing', fundId], feed]
    case 'signing.package_ready':
      return [...entity('signing', idOf(data, 'signing_session_id')), ...proposal, feed]
    case 'tx.broadcast':
      return [...proposal, BALANCE, TRANSACTIONS, feed]
    case 'tx.confirmed':
      return [...proposal, BALANCE, TRANSACTIONS, ['pots', fundId], ['pot'], ['loans', fundId], ['analytics', fundId], ['closing', fundId], feed]
    case 'tx.failed':
      return [...proposal, BALANCE, TRANSACTIONS, ['closing', fundId], feed]
    case 'pot.created':
    case 'pot.updated':
      return [['pots', fundId], ...entity('pot', idOf(data, 'pot_id')), BALANCE, ['closing', fundId], feed]
    case 'loan.created':
      return [['loans', fundId], ...entity('loan', loanId), BALANCE, ['contributions', fundId], ['calendar', fundId], ['closing', fundId], feed]
    case 'loan.repayment_recorded':
      return [
        ['loans', fundId],
        ...entity('loan', loanId),
        ...entity('loanRepayments', loanId),
        ...entity('loanGuarantees', loanId),
        BALANCE,
        ['contributions', fundId],
        ['closing', fundId],
        feed,
      ]
    case 'loan.written_off':
      return [
        ['loans', fundId],
        ...entity('loan', loanId),
        ...entity('loanGuarantees', loanId),
        BALANCE,
        ['contributions', fundId],
        ['closing', fundId],
        feed,
      ]
    case 'guarantee.created':
      return [...entity('loanGuarantees', loanId), ...entity('loan', loanId), ['loans', fundId], BALANCE, ['contributions', fundId], feed]
    case 'split.created':
    case 'debt.settled':
      return [['splits', fundId], ['debts', fundId], feed]
    case 'fund.closing':
      return [['funds'], ['fund', fundId], ['closing', fundId], PROPOSALS, ['calendar', fundId], feed]
    case 'fund.closed':
      return [['funds'], ['fund', fundId], ['closing', fundId], PROPOSALS, BALANCE, TRANSACTIONS, ['contributions', fundId], feed]
    case 'chat.message':
      return [['chat', fundId]]
    case 'reminder.due':
      return [['calendar', fundId]]
  }
}
