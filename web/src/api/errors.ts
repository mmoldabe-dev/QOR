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
  not_a_member: 'Вы не участник этого фонда',
  limit_exceeded: 'Превышен лимит',
  insufficient_funds: 'В фонде недостаточно свободных средств',
  deposit_not_confirmed: 'Пополнение ещё не подтверждено сетью',
  deposit_not_found: 'Пополнение не найдено на адресе заёмщика',
  deposit_already_attributed: 'Это пополнение уже засчитано',
  deposit_not_from_borrower: 'Пополнение пришло не на адрес заёмщика',
  pot_conflict: 'Состояние копилки не позволяет выполнить операцию',
  pot_not_empty: 'Копилка не пуста: сначала переведите деньги обратно в фонд',
  pot_closed: 'Копилка закрыта',
  loan_repaid: 'Заём уже возвращён',
  loan_not_active: 'Заём не действует',
  repayment_exceeds_outstanding: 'Возврат больше остатка долга по займу',
  guarantee_exceeds_equity: 'Поручительство больше вашего свободного вклада',
  guarantee_exceeds_outstanding: 'Поручительство больше остатка долга по займу',
  amount_exceeds_debt: 'Сумма больше текущего долга',
  invalid_split: 'Доли расхода не сходятся с суммой',
  calendar_limit: 'Достигнут лимит событий календаря',
  closing_not_allowed: 'Фонд сейчас нельзя закрыть или в нём доступны только операции закрытия',
  closing_blocked: 'Закрытию мешают незакрытые копилки, займы или гарантии',
  payout_address_missing: 'Не у всех участников указан адрес для выплаты',
  payout_in_progress: 'Выплата уже создана и выполняется',
  // Коды, которые бэкенд отдаёт фактически (в контракте у них другие имена или их нет)
  email_taken: 'Этот email уже зарегистрирован',
  unauthenticated: 'Нужно войти в систему',
  forbidden: 'Недостаточно прав',
  validation_failed: 'Данные не прошли проверку',
  csrf_rejected: 'Запрос не прошёл проверку безопасности',
  invite_expired: 'Приглашение истекло или уже использовано',
  fund_conflict: 'Состояние фонда не позволяет выполнить операцию',
  fee_exceeds_reserve: 'Комиссия больше зарезервированной суммы',
  commitment_already_submitted: 'Commitment уже отправлен',
  share_already_submitted: 'Ваша подпись уже отправлена',
  deposit_not_owned: 'Пополнение пришло не на ваш адрес',
  payout_address_not_set: 'Адрес выплаты ещё не задан',
  tx_outcome_mismatch: 'Исход транзакции не совпал с состоянием заявки',
  not_implemented: 'Функция пока недоступна',
}

/** Русский текст по статусу, когда код ошибки нам незнаком. */
function statusMessage(status: number): string {
  if (status === 401) return CODE_MESSAGES['authentication_required'] as string
  if (status === 403) return CODE_MESSAGES['permission_denied'] as string
  if (status === 404) return CODE_MESSAGES['not_found'] as string
  if (status === 410) return CODE_MESSAGES['invite_unavailable'] as string
  if (status === 409) return 'Действие сейчас недоступно: состояние изменилось'
  if (status === 422 || status === 400) return CODE_MESSAGES['invalid_request'] as string
  if (status === 429) return CODE_MESSAGES['rate_limited'] as string
  if (status >= 500) return CODE_MESSAGES['service_unavailable'] as string
  return 'Что-то пошло не так'
}

const NETWORK_MESSAGE = 'Нет связи с сервером. Проверьте соединение и повторите'

export function problemMessage(code: string, fallbackTitle?: string): string {
  return CODE_MESSAGES[code] ?? fallbackTitle ?? 'Что-то пошло не так'
}

/** Машинный код по HTTP-статусу, когда тело ответа не Problem Details (например, 502 от прокси). */
function codeForStatus(status: number): string {
  if (status === 401) return 'authentication_required'
  if (status === 403) return 'permission_denied'
  if (status === 404) return 'not_found'
  if (status === 429) return 'rate_limited'
  if (status >= 500) return 'service_unavailable'
  return 'invalid_request'
}

/** ApiError из любого тела ошибки: Problem Details или произвольный текст. */
export function toApiError(body: unknown, status: number): ApiError {
  if (typeof body === 'object' && body !== null && typeof (body as Problem).code === 'string') {
    return new ApiError(body as Problem, status)
  }
  const code = codeForStatus(status)
  return new ApiError({ type: 'about:blank', title: problemMessage(code), status, code }, status)
}

/** fetch без ответа: нет сети, сервер недоступен. */
function isNetworkError(error: unknown): boolean {
  return error instanceof TypeError
}

/** 404: ресурса нет или он недоступен (для адреса выплаты: ещё не задан). */
export function isNotFound(error: unknown): boolean {
  return error instanceof ApiError && error.status === 404
}

/** Понятный текст ошибки для UI из чего угодно. */
export function errorText(error: unknown): string {
  if (error instanceof ApiError) return CODE_MESSAGES[error.code] ?? statusMessage(error.status)
  if (isNetworkError(error)) return NETWORK_MESSAGE
  if (error instanceof Error) return error.message
  return 'Неизвестная ошибка'
}
