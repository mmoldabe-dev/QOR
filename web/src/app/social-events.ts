import { translate } from '../i18n/translate'
import { meOptions, membersOptions } from '../api/queries'
import { chatUnread } from '../lib/chat-unread'
import { formatDateTime } from '../lib/dates'
import { toastStore } from '../lib/toasts'
import type { FundEvent } from '../lib/ws/events'
import { queryClient } from './query-client'

/** Мой member id в фонде из кэша: по нему отличаем свои сообщения от чужих. */
function myMemberId(fundId: string): string | undefined {
  const me = queryClient.getQueryData(meOptions.queryKey)
  return queryClient.getQueryData(membersOptions(fundId).queryKey)?.items.find((m) => m.user_id === me?.id)?.id
}

/**
 * Реакция на социальные события сверх инвалидации кэша: чужое сообщение копит бейдж чата,
 * напоминание всплывает уведомлением. Возвращает false для событий, которые не должны попасть
 * в ленту уведомлений: чат слишком многословен, о нём говорит бейдж на вкладке.
 */
export function handleSocialEvent(event: FundEvent): boolean {
  if (event.type === 'chat.message') {
    if (event.data['author_member_id'] !== myMemberId(event.fund_id)) chatUnread.record(event.fund_id)
    return false
  }
  if (event.type === 'reminder.due') {
    const title = typeof event.data['title'] === 'string' ? event.data['title'] : translate("Событие календаря")
    const startsAt = typeof event.data['starts_at'] === 'string' ? formatDateTime(event.data['starts_at']) : null
    toastStore.push({
      title: translate("Напоминание: {0}", title),
      body: startsAt ? translate("Начало: {0}", startsAt) : undefined,
      link: { to: '/funds/$fundId/calendar', params: { fundId: event.fund_id }, label: translate("Открыть календарь") },
    })
  }
  return true
}

/** Выход из аккаунта: чужие бейджи и всплывашки не переживают сессию. */
export function resetSocialState(): void {
  chatUnread.reset()
  toastStore.clear()
}
