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
  voting: { label: 'Голосование', tone: 'info' },
  approved: { label: 'Одобрена', tone: 'success' },
  insufficient_funds: { label: 'Недостаточно средств', tone: 'warning' },
  rejected: { label: 'Отклонена', tone: 'destructive' },
  cancelled: { label: 'Отменена', tone: 'muted' },
  expired: { label: 'Истекла', tone: 'muted' },
  signing: { label: 'Сбор подписей', tone: 'accent' },
  broadcast: { label: 'Отправлена', tone: 'info' },
  confirmed: { label: 'Подтверждена', tone: 'success' },
  failed: { label: 'Не удалась', tone: 'destructive' },
}

export const FUND_STATUS_META: Record<FundStatus, StatusMeta> = {
  keygen: { label: 'Создание ключа', tone: 'accent' },
  active: { label: 'Активен', tone: 'success' },
  closing: { label: 'Закрывается', tone: 'warning' },
  closed: { label: 'Закрыт', tone: 'muted' },
}

/** Почему адрес пополнения недоступен: пополнять можно только действующий фонд. */
export const DEPOSIT_BLOCKED_TEXT: Partial<Record<FundStatus, string>> = {
  keygen: 'Адрес появится после создания ключа: пройдите церемонию на экране фонда.',
  closing: 'Фонд закрывается и больше не принимает пополнения.',
  closed: 'Фонд закрыт и не принимает пополнения.',
}

export const FUND_TYPE_META: Record<FundType, StatusMeta> = {
  permanent: { label: 'Постоянный', tone: 'muted' },
  temporary: { label: 'Временный', tone: 'muted' },
  family: { label: 'Семейный', tone: 'muted' },
}

export const KEYGEN_STATUS_META: Record<KeygenStatus, StatusMeta> = {
  round1: { label: 'Раунд 1', tone: 'info' },
  round2: { label: 'Раунд 2', tone: 'info' },
  finalizing: { label: 'Финализация', tone: 'info' },
  registering_wallet: { label: 'Регистрация кошелька', tone: 'accent' },
  completed: { label: 'Ключ создан', tone: 'success' },
  failed: { label: 'Не удалась', tone: 'destructive' },
  expired: { label: 'Истекла', tone: 'muted' },
}

export const SIGNING_STATUS_META: Record<SigningStatus, StatusMeta> = {
  collecting_commitments: { label: 'Сбор commitments', tone: 'info' },
  preparing_package: { label: 'Подготовка пакета', tone: 'info' },
  collecting_shares: { label: 'Сбор подписей', tone: 'info' },
  broadcasting: { label: 'Отправка', tone: 'accent' },
  broadcast: { label: 'Отправлена', tone: 'success' },
  expired: { label: 'Истекла', tone: 'warning' },
  failed: { label: 'Не удалась', tone: 'destructive' },
}

export const ROLE_META: Record<Role, { label: string }> = {
  owner: { label: 'Владелец' },
  admin: { label: 'Админ' },
  member: { label: 'Участник' },
  restricted: { label: 'Ограниченный' },
}

export const VOTE_DECISION_META: Record<VoteDecision, { label: string; tone: Tone }> = {
  approve: { label: 'За', tone: 'success' },
  reject: { label: 'Против', tone: 'destructive' },
}

export type ProposalKind = components['schemas']['ProposalKind']
export type PotDirection = components['schemas']['PotDirection']

export const PROPOSAL_KIND_META: Record<ProposalKind, { label: string }> = {
  spend: { label: 'Расход' },
  pot_transfer: { label: 'Перевод в копилку' },
  loan: { label: 'Заём' },
  reimbursement: { label: 'Возмещение' },
  loan_writeoff: { label: 'Списание долга' },
  closing: { label: 'Выплата при закрытии' },
}

export const POT_DIRECTION_META: Record<PotDirection, { label: string }> = {
  to_pot: { label: 'В копилку' },
  from_pot: { label: 'Из копилки' },
}

export type PotStatus = components['schemas']['Pot']['status']
export type LoanStatus = components['schemas']['Loan']['status']
export type GuaranteeStatus = components['schemas']['LoanGuarantee']['status']

export const POT_STATUS_META: Record<PotStatus, StatusMeta> = {
  active: { label: 'Активна', tone: 'success' },
  closed: { label: 'Закрыта', tone: 'muted' },
}

export const LOAN_STATUS_META: Record<LoanStatus, StatusMeta> = {
  active: { label: 'Действует', tone: 'info' },
  repaid: { label: 'Возвращён', tone: 'success' },
  written_off: { label: 'Списан', tone: 'muted' },
}

export const GUARANTEE_STATUS_META: Record<GuaranteeStatus, StatusMeta> = {
  active: { label: 'Действует', tone: 'info' },
  released: { label: 'Снята', tone: 'success' },
  called: { label: 'Покрыла долг', tone: 'warning' },
}
