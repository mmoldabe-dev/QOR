import { infiniteQueryOptions, queryOptions, type InfiniteData } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './types.gen'

/**
 * Ключи запросов. Первый элемент это префикс, по которому WebSocket-события
 * инвалидируют кэш (lib/ws/events.ts), вторым почти везде идёт fundId или id сущности.
 *
 *   ['me']                                    сессия
 *   ['funds']                                 список фондов
 *   ['fund', fundId]                          карточка фонда
 *   ['members', fundId]                       участники (первая страница, до 100)
 *   ['balance', fundId]                       баланс
 *   ['depositAddress', fundId]                адрес пополнения
 *   ['transactions', fundId, cursor|null]     страница транзакций; ['transactions', fundId, 'all'] бесконечная
 *   ['proposals', fundId]                     заявки (первая страница); ['proposals', fundId, 'all'] бесконечная
 *   ['proposal', proposalId]                  заявка
 *   ['keygen', sessionId]                     сессия DKG
 *   ['signing', sessionId]                    сессия подписи
 *   ['signingPackage', sessionId]             пакет подписи
 *   ['pots', fundId]                          копилки (бесконечная); ['pot', potId] копилка
 *   ['loans', fundId]                         займы (бесконечная); ['loan', loanId] заём
 *   ['loanRepayments', loanId]                возвраты по займу (бесконечная)
 *   ['loanGuarantees', loanId]                гарантии по займу (бесконечная)
 *   ['splits', fundId]                        разделённые расходы (бесконечная)
 *   ['debts', fundId]                         сальдо и минимальные переводы
 *   ['calendar', fundId, from, to]            календарь за диапазон
 *   ['chat', fundId]                          сообщения чата (бесконечная)
 *   ['analytics', fundId, from, to, bucket]   аналитика
 *   ['contributions', fundId]                 чистые вклады участников
 *   ['closing', fundId]                       состояние закрытия и расчёт выплат
 *   ['payoutAddress', fundId]                 свой адрес выплаты (404 пока не задан)
 *   ['rate', 'zec-kzt']                       курс для отображения и ввода сумм в тенге
 *
 * Постраничные списки идут курсором (cursor/limit). Бесконечные выборки читаются
 * через useInfiniteQuery, элементы собирает flattenPages.
 */

const PAGE_LIMIT = 20
const WIDE_LIMIT = 100

type CursorPage<T> = { items: T[]; next_cursor?: string }

/** Бесконечная выборка по курсору: страницы подгружаются fetchNextPage. */
function cursorList<T>(queryKey: readonly unknown[], fetchPage: (cursor: string | undefined) => Promise<CursorPage<T>>) {
  return infiniteQueryOptions({
    queryKey,
    queryFn: ({ pageParam }) => fetchPage(pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor,
  })
}

/** Элементы всех загруженных страниц подряд. */
export function flattenPages<T>(data: InfiniteData<CursorPage<T>> | undefined): T[] {
  return data?.pages.flatMap((page) => page.items) ?? []
}

export type CalendarEntry = components['schemas']['CalendarEntry']
export type AnalyticsBucket = components['schemas']['Analytics']['bucket']

export async function fetchCurrentUser(signal?: AbortSignal) {
  return unwrap(await api.GET('/me', { signal }), 'GET /me')
}

export const meOptions = queryOptions({
  queryKey: ['me'],
  queryFn: ({ signal }) => fetchCurrentUser(signal),
  // 401 у гостя ожидаем: повтор только шумит
  retry: false,
})

/** Курс для отображения и конвертации ввода. Сохранённые суммы остаются в zatoshi. */
export const zecKztRateOptions = queryOptions({
  queryKey: ['rate', 'zec-kzt'],
  queryFn: async () => unwrap(await api.GET('/rates/zec-kzt'), 'GET /rates/zec-kzt'),
  staleTime: 5 * 60_000,
  gcTime: 30 * 60_000,
  retry: false,
  refetchOnWindowFocus: false,
})

export const fundsOptions = queryOptions({
  queryKey: ['funds'],
  queryFn: async () => unwrap(await api.GET('/funds', { params: { query: { limit: WIDE_LIMIT } } }), 'GET /funds'),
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
      unwrap(
        await api.GET('/funds/{fund_id}/members', { params: { path: { fund_id: fundId }, query: { limit: WIDE_LIMIT } } }),
        'GET members',
      ),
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
        await api.GET('/funds/{fund_id}/transactions', { params: { path: { fund_id: fundId }, query: { cursor, limit: PAGE_LIMIT } } }),
        'GET transactions',
      ),
  })

export const transactionsInfiniteOptions = (fundId: string) =>
  cursorList(['transactions', fundId, 'all'], async (cursor) =>
    unwrap(
      await api.GET('/funds/{fund_id}/transactions', { params: { path: { fund_id: fundId }, query: { cursor, limit: PAGE_LIMIT } } }),
      'GET transactions',
    ),
  )

export const proposalsOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['proposals', fundId],
    queryFn: async () =>
      unwrap(await api.GET('/funds/{fund_id}/proposals', { params: { path: { fund_id: fundId }, query: { limit: 50 } } }), 'GET proposals'),
  })

export const proposalsInfiniteOptions = (fundId: string) =>
  cursorList(['proposals', fundId, 'all'], async (cursor) =>
    unwrap(
      await api.GET('/funds/{fund_id}/proposals', { params: { path: { fund_id: fundId }, query: { cursor, limit: PAGE_LIMIT } } }),
      'GET proposals',
    ),
  )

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

// ——— Копилки ———

export const potsInfiniteOptions = (fundId: string) =>
  cursorList(['pots', fundId], async (cursor) =>
    unwrap(
      await api.GET('/funds/{fund_id}/pots', { params: { path: { fund_id: fundId }, query: { cursor, limit: PAGE_LIMIT } } }),
      'GET pots',
    ),
  )

export const potOptions = (potId: string) =>
  queryOptions({
    queryKey: ['pot', potId],
    queryFn: async () => unwrap(await api.GET('/pots/{pot_id}', { params: { path: { pot_id: potId } } }), 'GET pot'),
  })

// ——— Займы и гарантии ———

export const loansInfiniteOptions = (fundId: string) =>
  cursorList(['loans', fundId], async (cursor) =>
    unwrap(
      await api.GET('/funds/{fund_id}/loans', { params: { path: { fund_id: fundId }, query: { cursor, limit: PAGE_LIMIT } } }),
      'GET loans',
    ),
  )

export const loanOptions = (loanId: string) =>
  queryOptions({
    queryKey: ['loan', loanId],
    queryFn: async () => unwrap(await api.GET('/loans/{loan_id}', { params: { path: { loan_id: loanId } } }), 'GET loan'),
  })

export const loanRepaymentsInfiniteOptions = (loanId: string) =>
  cursorList(['loanRepayments', loanId], async (cursor) =>
    unwrap(
      await api.GET('/loans/{loan_id}/repayments', { params: { path: { loan_id: loanId }, query: { cursor, limit: PAGE_LIMIT } } }),
      'GET loan repayments',
    ),
  )

export const loanGuaranteesInfiniteOptions = (loanId: string) =>
  cursorList(['loanGuarantees', loanId], async (cursor) =>
    unwrap(
      await api.GET('/loans/{loan_id}/guarantees', { params: { path: { loan_id: loanId }, query: { cursor, limit: PAGE_LIMIT } } }),
      'GET loan guarantees',
    ),
  )

// ——— Разделение расходов и долги ———

export const splitsInfiniteOptions = (fundId: string) =>
  cursorList(['splits', fundId], async (cursor) =>
    unwrap(
      await api.GET('/funds/{fund_id}/splits', { params: { path: { fund_id: fundId }, query: { cursor, limit: PAGE_LIMIT } } }),
      'GET splits',
    ),
  )

export const debtsOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['debts', fundId],
    queryFn: async () => unwrap(await api.GET('/funds/{fund_id}/debts', { params: { path: { fund_id: fundId } } }), 'GET debts'),
  })

// ——— Календарь, чат, аналитика, вклады ———

/** Диапазон не больше 366 дней; from/to в RFC 3339. */
export const calendarOptions = (fundId: string, from: string, to: string) =>
  queryOptions({
    queryKey: ['calendar', fundId, from, to],
    queryFn: async () =>
      unwrap(
        await api.GET('/funds/{fund_id}/calendar', { params: { path: { fund_id: fundId }, query: { from, to } } }),
        'GET calendar',
      ),
  })

/** Сообщения от новых к старым: страницы подгружаются вглубь истории. */
export const chatInfiniteOptions = (fundId: string) =>
  cursorList(['chat', fundId], async (cursor) =>
    unwrap(
      await api.GET('/funds/{fund_id}/chat/messages', { params: { path: { fund_id: fundId }, query: { cursor, limit: PAGE_LIMIT } } }),
      'GET chat messages',
    ),
  )

/** Диапазон не больше 366 дней; bucket по умолчанию day. */
export const analyticsOptions = (fundId: string, from: string, to: string, bucket: AnalyticsBucket = 'day') =>
  queryOptions({
    queryKey: ['analytics', fundId, from, to, bucket],
    queryFn: async () =>
      unwrap(
        await api.GET('/funds/{fund_id}/analytics', { params: { path: { fund_id: fundId }, query: { from, to, bucket } } }),
        'GET analytics',
      ),
  })

export const contributionsOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['contributions', fundId],
    queryFn: async () =>
      unwrap(await api.GET('/funds/{fund_id}/contributions', { params: { path: { fund_id: fundId } } }), 'GET contributions'),
  })

// ——— Закрытие фонда ———

/** Расчёт выплат; бэкенд отдаёт только для фонда в closing. */
export const closingOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['closing', fundId],
    queryFn: async () => unwrap(await api.GET('/funds/{fund_id}/closing', { params: { path: { fund_id: fundId } } }), 'GET closing'),
  })

/** Свой адрес выплаты: пока не задан, бэкенд отвечает 404 payout_address_not_set (isNotFound из errors.ts). */
export const payoutAddressOptions = (fundId: string) =>
  queryOptions({
    queryKey: ['payoutAddress', fundId],
    queryFn: async () =>
      unwrap(await api.GET('/funds/{fund_id}/payout-address', { params: { path: { fund_id: fundId } } }), 'GET payout address'),
    retry: false,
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
