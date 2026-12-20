import { language, translate } from '../i18n/translate'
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
  invalid_request: translate("Некорректный запрос"),
  authentication_required: translate("Нужно войти в систему"),
  invalid_credentials: translate("Неверный email или пароль"),
  permission_denied: translate("Недостаточно прав"),
  csrf_failed: translate("Запрос не прошёл проверку безопасности"),
  not_found: translate("Не найдено"),
  email_in_use: translate("Этот email уже зарегистрирован"),
  fund_state_conflict: translate("Состояние фонда не позволяет выполнить операцию"),
  idempotency_key_reused: translate("Операция уже выполнялась"),
  membership_conflict: translate("Роль или состояние приглашения не позволяют выполнить операцию"),
  signer_roster_locked: translate("Состав подписантов уже зафиксирован"),
  keygen_round_closed: translate("Раунд создания ключа уже закрыт"),
  keygen_roster_changed: translate("Состав участников церемонии изменился"),
  keygen_result_conflict: translate("Результат церемонии не совпадает у участников"),
  wallet_not_ready: translate("Кошелёк фонда ещё не готов"),
  proposal_changed: translate("Заявка изменилась, обновите данные"),
  proposal_state_conflict: translate("Действие для заявки сейчас недоступно"),
  vote_already_cast: translate("Вы уже проголосовали"),
  signing_round_not_ready: translate("Раунд подписи ещё не готов"),
  signing_session_closed: translate("Сессия подписи закрыта"),
  invite_unavailable: translate("Приглашение истекло или уже использовано"),
  invalid_recipient: translate("Некорректный адрес получателя"),
  invalid_amount: translate("Некорректная сумма"),
  invalid_fee_limit: translate("Некорректный лимит комиссии"),
  invalid_keygen_roster: translate("Некорректный состав церемонии"),
  invalid_keygen_package: translate("Некорректный пакет DKG"),
  invalid_commitment: translate("Commitment не прошёл проверку"),
  invalid_signature_share: translate("Частичная подпись не прошла проверку"),
  service_unavailable: translate("Сервис временно недоступен"),
  internal_error: translate("Внутренняя ошибка сервера"),
  rate_limited: translate("Слишком много запросов, попробуйте позже"),
  not_a_member: translate("Вы не участник этого фонда"),
  limit_exceeded: translate("Превышен лимит"),
  insufficient_funds: translate("В фонде недостаточно свободных средств"),
  deposit_not_confirmed: translate("Пополнение ещё не подтверждено сетью"),
  deposit_not_found: translate("Пополнение не найдено на адресе заёмщика"),
  deposit_already_attributed: translate("Это пополнение уже засчитано"),
  deposit_not_from_borrower: translate("Пополнение пришло не на адрес заёмщика"),
  pot_conflict: translate("Состояние копилки не позволяет выполнить операцию"),
  pot_not_empty: translate("Копилка не пуста: сначала переведите деньги обратно в фонд"),
  pot_closed: translate("Копилка закрыта"),
  loan_repaid: translate("Заём уже возвращён"),
  loan_not_active: translate("Заём не действует"),
  repayment_exceeds_outstanding: translate("Возврат больше остатка долга по займу"),
  guarantee_exceeds_equity: translate("Поручительство больше вашего свободного вклада"),
  guarantee_exceeds_outstanding: translate("Поручительство больше остатка долга по займу"),
  amount_exceeds_debt: translate("Сумма больше текущего долга"),
  invalid_split: translate("Доли расхода не сходятся с суммой"),
  calendar_limit: translate("Достигнут лимит событий календаря"),
  closing_not_allowed: translate("Фонд сейчас нельзя закрыть или в нём доступны только операции закрытия"),
  closing_blocked: translate("Закрытию мешают незакрытые копилки, займы или гарантии"),
  payout_address_missing: translate("Не у всех участников указан адрес для выплаты"),
  payout_in_progress: translate("Выплата уже создана и выполняется"),
  // Коды, которые бэкенд отдаёт фактически (в контракте у них другие имена или их нет)
  email_taken: translate("Этот email уже зарегистрирован"),
  unauthenticated: translate("Нужно войти в систему"),
  forbidden: translate("Недостаточно прав"),
  validation_failed: translate("Данные не прошли проверку"),
  csrf_rejected: translate("Запрос не прошёл проверку безопасности"),
  invite_expired: translate("Приглашение истекло или уже использовано"),
  fund_conflict: translate("Состояние фонда не позволяет выполнить операцию"),
  fee_exceeds_reserve: translate("Комиссия больше зарезервированной суммы"),
  commitment_already_submitted: translate("Commitment уже отправлен"),
  share_already_submitted: translate("Ваша подпись уже отправлена"),
  deposit_not_owned: translate("Пополнение пришло не на ваш адрес"),
  payout_address_not_set: translate("Адрес выплаты ещё не задан"),
  tx_outcome_mismatch: translate("Исход транзакции не совпал с состоянием заявки"),
  not_implemented: translate("Функция пока недоступна"),
}

/** Русский текст по статусу, когда код ошибки нам незнаком. */
function statusMessage(status: number): string {
  if (status === 401) return CODE_MESSAGES['authentication_required'] as string
  if (status === 403) return CODE_MESSAGES['permission_denied'] as string
  if (status === 404) return CODE_MESSAGES['not_found'] as string
  if (status === 410) return CODE_MESSAGES['invite_unavailable'] as string
  if (status === 409) return translate("Действие сейчас недоступно: состояние изменилось")
  if (status === 422 || status === 400) return CODE_MESSAGES['invalid_request'] as string
  if (status === 429) return CODE_MESSAGES['rate_limited'] as string
  if (status >= 500) return CODE_MESSAGES['service_unavailable'] as string
  return translate("Что-то пошло не так")
}

const NETWORK_MESSAGE = translate("Нет связи с сервером. Проверьте соединение и повторите")

export function problemMessage(code: string, fallbackTitle?: string): string {
  return CODE_MESSAGES[code] ?? fallbackTitle ?? translate("Что-то пошло не так")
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
  if (language === 'en' && error instanceof Error && error.name === 'SignerError' && 'code' in error) {
    switch (error.code) {
      case 'invalid_input': return 'The signing data is incomplete or invalid.'
      case 'invalid_keygen_package': return 'A key setup package failed verification. Restart key setup.'
      case 'transaction_mismatch': return 'The transaction does not match the approved request. No signature was created.'
      case 'package_mismatch': return 'The signing package does not match this fund or signing session.'
      default: return 'The signer could not complete this operation.'
    }
  }
  if (error instanceof Error) return error.message
  return translate("Неизвестная ошибка")
}
