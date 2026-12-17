import type { components } from './types.gen'

export type Problem = components['schemas']['Problem']

/** Ошибка API с машинным кодом из Problem Details (RFC 9457). */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly title: string
  readonly detail?: string

  constructor(problem: Problem, status: number) {
    super(problem.detail ?? problem.title)
    this.name = 'ApiError'
    this.status = status
    this.code = problem.code
    this.title = problem.title
    this.detail = problem.detail
  }
}

/** Тексты машинных кодов контракта для интерфейса. */
const CODE_MESSAGES: Record<string, string> = {
  invalid_request: 'Некорректный запрос',
  authentication_required: 'Нужно войти в систему',
  invalid_credentials: 'Неверный email или пароль',
  permission_denied: 'Недостаточно прав',
  csrf_failed: 'Запрос не прошёл проверку безопасности',
  not_found: 'Не найдено',
  email_in_use: 'Этот email уже зарегистрирован',
  fund_state_conflict: 'Состояние фонда не позволяет выполнить операцию',
  idempotency_key_reused: 'Операция уже выполнялась',
  membership_conflict: 'Роль или состояние приглашения не позволяют выполнить операцию',
  signer_roster_locked: 'Состав подписантов уже зафиксирован',
  keygen_round_closed: 'Раунд создания ключа уже закрыт',
  keygen_roster_changed: 'Состав участников церемонии изменился',
  keygen_result_conflict: 'Результат церемонии не совпадает у участников',
  wallet_not_ready: 'Кошелёк фонда ещё не готов',
  proposal_changed: 'Заявка изменилась, обновите данные',
  proposal_state_conflict: 'Действие для заявки сейчас недоступно',
  vote_already_cast: 'Вы уже проголосовали',
  signing_round_not_ready: 'Раунд подписи ещё не готов',
  signing_session_closed: 'Сессия подписи закрыта',
  invite_unavailable: 'Приглашение истекло или уже использовано',
  invalid_recipient: 'Некорректный адрес получателя',
  invalid_amount: 'Некорректная сумма',
  invalid_fee_limit: 'Некорректный лимит комиссии',
  invalid_keygen_roster: 'Некорректный состав церемонии',
  invalid_keygen_package: 'Некорректный пакет DKG',
  invalid_commitment: 'Commitment не прошёл проверку',
  invalid_signature_share: 'Частичная подпись не прошла проверку',
  service_unavailable: 'Сервис временно недоступен',
  internal_error: 'Внутренняя ошибка сервера',
  rate_limited: 'Слишком много запросов, попробуйте позже',
}

export function problemMessage(code: string, fallbackTitle?: string): string {
  return CODE_MESSAGES[code] ?? fallbackTitle ?? 'Что-то пошло не так'
}

/** Понятный текст ошибки для UI из чего угодно. */
export function errorText(error: unknown): string {
  if (error instanceof ApiError) return problemMessage(error.code, error.title)
  if (error instanceof Error) return error.message
  return 'Неизвестная ошибка'
}
