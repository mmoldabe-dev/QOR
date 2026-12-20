import { translate } from '../i18n/translate'
import type { components } from '../api/types.gen'

export type ProposalStatus = components['schemas']['ProposalStatus']
export type FundStatus = components['schemas']['FundStatus']
export type FundType = components['schemas']['FundType']
export type KeygenStatus = components['schemas']['KeygenStatus']
export type SigningStatus = components['schemas']['SigningStatus']
export type Role = components['schemas']['Role']
export type VoteDecision = components['schemas']['VoteDecision']

export type Tone = 'info' | 'success' | 'warning' | 'destructive' | 'accent' | 'muted'

export interface StatusMeta {
  label: string
  tone: Tone
}

export const PROPOSAL_STATUS_META: Record<ProposalStatus, StatusMeta> = {
  voting: { label: translate("Голосование"), tone: 'info' },
  approved: { label: translate("Одобрена"), tone: 'success' },
  insufficient_funds: { label: translate("Недостаточно средств"), tone: 'warning' },
  rejected: { label: translate("Отклонена"), tone: 'destructive' },
  cancelled: { label: translate("Отменена"), tone: 'muted' },
  expired: { label: translate("Истекла"), tone: 'muted' },
  signing: { label: translate("Сбор подписей"), tone: 'accent' },
  broadcast: { label: translate("Отправлена"), tone: 'info' },
  confirmed: { label: translate("Подтверждена"), tone: 'success' },
  failed: { label: translate("Не удалась"), tone: 'destructive' },
}

export const FUND_STATUS_META: Record<FundStatus, StatusMeta> = {
  keygen: { label: translate("Создание ключа"), tone: 'accent' },
  active: { label: translate("Активен"), tone: 'success' },
  closing: { label: translate("Закрывается"), tone: 'warning' },
  closed: { label: translate("Закрыт"), tone: 'muted' },
}

/** Почему адрес пополнения недоступен: пополнять можно только действующий фонд. */
export const DEPOSIT_BLOCKED_TEXT: Partial<Record<FundStatus, string>> = {
  keygen: translate("Адрес появится после создания ключа: пройдите церемонию на экране фонда."),
  closing: translate("Фонд закрывается и больше не принимает пополнения."),
  closed: translate("Фонд закрыт и не принимает пополнения."),
}

export const FUND_TYPE_META: Record<FundType, StatusMeta> = {
  permanent: { label: translate("Постоянный"), tone: 'muted' },
  temporary: { label: translate("Временный"), tone: 'muted' },
  family: { label: translate("Семейный"), tone: 'muted' },
}

export const KEYGEN_STATUS_META: Record<KeygenStatus, StatusMeta> = {
  round1: { label: translate("Раунд 1"), tone: 'info' },
  round2: { label: translate("Раунд 2"), tone: 'info' },
  finalizing: { label: translate("Финализация"), tone: 'info' },
  registering_wallet: { label: translate("Регистрация кошелька"), tone: 'accent' },
  completed: { label: translate("Ключ создан"), tone: 'success' },
  failed: { label: translate("Не удалась"), tone: 'destructive' },
  expired: { label: translate("Истекла"), tone: 'muted' },
}

export const SIGNING_STATUS_META: Record<SigningStatus, StatusMeta> = {
  collecting_commitments: { label: translate("Сбор commitments"), tone: 'info' },
  preparing_package: { label: translate("Подготовка пакета"), tone: 'info' },
  collecting_shares: { label: translate("Сбор подписей"), tone: 'info' },
  broadcasting: { label: translate("Отправка"), tone: 'accent' },
  broadcast: { label: translate("Отправлена"), tone: 'success' },
  expired: { label: translate("Истекла"), tone: 'warning' },
  failed: { label: translate("Не удалась"), tone: 'destructive' },
}

export const ROLE_META: Record<Role, { label: string }> = {
  owner: { label: translate("Владелец") },
  admin: { label: translate("Админ") },
  member: { label: translate("Участник") },
  restricted: { label: translate("Ограниченный") },
}

export const VOTE_DECISION_META: Record<VoteDecision, { label: string; tone: Tone }> = {
  approve: { label: translate("За"), tone: 'success' },
  reject: { label: translate("Против"), tone: 'destructive' },
}

export type ProposalKind = components['schemas']['ProposalKind']
export type PotDirection = components['schemas']['PotDirection']

export const PROPOSAL_KIND_META: Record<ProposalKind, { label: string }> = {
  spend: { label: translate("Расход") },
  pot_transfer: { label: translate("Перевод в копилку") },
  loan: { label: translate("Заём") },
  reimbursement: { label: translate("Возмещение") },
  loan_writeoff: { label: translate("Списание долга") },
  closing: { label: translate("Выплата при закрытии") },
}

export const POT_DIRECTION_META: Record<PotDirection, { label: string }> = {
  to_pot: { label: translate("В копилку") },
  from_pot: { label: translate("Из копилки") },
}

export type PotStatus = components['schemas']['Pot']['status']
export type LoanStatus = components['schemas']['Loan']['status']
export type GuaranteeStatus = components['schemas']['LoanGuarantee']['status']

export const POT_STATUS_META: Record<PotStatus, StatusMeta> = {
  active: { label: translate("Активна"), tone: 'success' },
  closed: { label: translate("Закрыта"), tone: 'muted' },
}

export const LOAN_STATUS_META: Record<LoanStatus, StatusMeta> = {
  active: { label: translate("Действует"), tone: 'info' },
  repaid: { label: translate("Возвращён"), tone: 'success' },
  written_off: { label: translate("Списан"), tone: 'muted' },
}

export const GUARANTEE_STATUS_META: Record<GuaranteeStatus, StatusMeta> = {
  active: { label: translate("Действует"), tone: 'info' },
  released: { label: translate("Снята"), tone: 'success' },
  called: { label: translate("Покрыла долг"), tone: 'warning' },
}
