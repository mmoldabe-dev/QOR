import { dateLocale, translate } from '../../i18n/translate'
import { useInfiniteQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, MessageCircle } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { errorText, ApiError } from '../../api/errors'
import { freshIdempotencyKey } from '../../api/idempotency'
import { postChatMessage } from '../../api/mutations'
import { chatInfiniteOptions, flattenPages } from '../../api/queries'
import { queryClient } from '../../app/query-client'
import { Alert, Skeleton, Spinner } from '../ui/feedback'
import { Avatar } from '../../lib/avatars'
import {
  bodyLength,
  claimedTwins,
  CHAT_RATE_LIMIT,
  dayLabel,
  groupByDate,
  MAX_CHAT_LENGTH,
  mergeMessages,
  normalizeBody,
  prependMessage,
  rateLimitResetAt,
  type ChatItem,
  type PendingMessage,
} from '../../lib/chat'
import { chatUnread } from '../../lib/chat-unread'
import { useFundMembers, type FundMembers } from '../../lib/members'
import { cn } from '../../lib/utils'
import { useFreshKeys } from '../../lib/motion/hooks'

const STICK_THRESHOLD_PX = 96
const GROUP_GAP_MS = 5 * 60_000

const timeFormat = new Intl.DateTimeFormat(dateLocale, { hour: '2-digit', minute: '2-digit' })

function itemAuthor(item: ChatItem): string {
  return item.pending ? item.authorMemberId : item.author_member_id
}
function itemTime(item: ChatItem): string {
  return item.pending ? item.createdAt : item.created_at
}

function Bubble({ item, mine, showAuthor, fresh, directory }: { item: ChatItem; mine: boolean; showAuthor: boolean; fresh: boolean; directory: FundMembers }) {
  const name = directory.nameOf(itemAuthor(item))
  return (
    <div className={cn('flex items-start gap-2', mine ? 'justify-end' : 'justify-start', showAuthor ? 'mt-4' : 'mt-1', fresh && 'enter')} data-testid="chat-message">
      {!mine && (showAuthor ? <Avatar name={name} size="sm" className="size-8 shrink-0 text-[11px]" /> : <span className="size-8 flex-none" aria-hidden />)}
      <div
        className={cn(
          'min-w-0 max-w-[84%] rounded-[16px] px-3 py-2 text-[14px] leading-[1.5] transition-opacity duration-200 xl:max-w-[72%]',
          mine
            ? 'rounded-br-[5px] bg-[#D9EFE1] text-[#153729]'
            : cn('border border-[#E4EBE5] bg-white text-[#14231C]', showAuthor && 'rounded-tl-[5px]'),
          item.pending && 'opacity-60',
        )}
      >
        {!mine && showAuthor && <div className="mb-0.5 text-[12px] font-extrabold text-[#13683A] [overflow-wrap:anywhere]">{name}</div>}
        <p className="whitespace-pre-wrap break-words [overflow-wrap:anywhere]">{item.body}</p>
        <div className="tabular mt-0.5 text-right text-[10px] font-semibold text-[#52655A]">
          {item.pending ? translate("Отправляется…") : timeFormat.format(new Date(itemTime(item)))}
        </div>
      </div>
    </div>
  )
}

/**
 * Переписка фонда: история вглубь, живые сообщения, отправка с откатом при ошибке.
 * Занимает оставшееся место под шапкой чата.
 */
export function ChatPanel({ fundId }: { fundId: string }) {
  const directory = useFundMembers(fundId)
  const query = useInfiniteQuery(chatInfiniteOptions(fundId))
  const [pending, setPending] = useState<PendingMessage[]>([])
  const [draft, setDraft] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [blockedUntil, setBlockedUntil] = useState<number | null>(null)
  const [now, setNow] = useState(() => Date.now())
  const [unseen, setUnseen] = useState(0)
  // Ключ пузыря переживает отправку: tempId остаётся за подтверждённым сообщением, оно не пересоздаётся и не мигает
  const [aliases, setAliases] = useState<ReadonlyMap<string, string>>(new Map())

  const scrollRef = useRef<HTMLDivElement>(null)
  const stuckRef = useRef(true)
  const prevHeightRef = useRef<number | null>(null)
  const lastKeyRef = useRef<string | null>(null)
  const textareaRef = useRef<HTMLTextAreaElement>(null)

  const meId = directory.me?.id
  const messages = flattenPages(query.data)
  const items = useMemo(() => mergeMessages(messages, pending, meId), [messages, pending, meId])
  const twins = claimedTwins(messages, pending, meId)
  if ([...twins].some(([id, temp]) => aliases.get(id) !== temp)) setAliases(new Map([...aliases, ...twins]))
  const itemKey = (item: ChatItem): string => (item.pending ? item.tempId : (aliases.get(item.id) ?? item.id))
  const fresh = useFreshKeys(items.map(itemKey), 'tail', query.isSuccess)
  const groups = useMemo(() => groupByDate(items, itemTime), [items])

  // Открытый чат прочитан: бейдж на вкладке не копится
  useEffect(() => {
    chatUnread.setActive(fundId)
    return () => chatUnread.setActive(null)
  }, [fundId])

  const scrollToBottom = useCallback((smooth: boolean) => {
    const el = scrollRef.current
    if (!el) return
    el.scrollTo({ top: el.scrollHeight, behavior: smooth ? 'smooth' : 'auto' })
    stuckRef.current = true
    setUnseen(0)
  }, [])

  useEffect(() => {
    const el = scrollRef.current
    if (!el) return
    const observer = new ResizeObserver(() => {
      if (stuckRef.current) scrollToBottom(false)
    })
    observer.observe(el)
    return () => observer.disconnect()
  }, [scrollToBottom])

  // Подгруженная старая страница не должна сдвигать то, что читает пользователь
  useLayoutEffect(() => {
    const el = scrollRef.current
    if (!el || prevHeightRef.current === null) return
    el.scrollTop += el.scrollHeight - prevHeightRef.current
    prevHeightRef.current = null
  }, [messages.length])

  // Новое сообщение внизу: уходим к нему, если читатель у низа или написал сам; иначе показываем кнопку
  const lastItem = items[items.length - 1]
  const lastKey = lastItem ? itemKey(lastItem) : null
  useLayoutEffect(() => {
    if (lastKey === null) return
    const first = lastKeyRef.current === null
    const previous = lastKeyRef.current
    lastKeyRef.current = lastKey
    if (previous === lastKey) return
    const mine = lastItem !== undefined && itemAuthor(lastItem) === meId
    if (first || stuckRef.current || mine) scrollToBottom(!first)
    else setUnseen((n) => n + 1)
    // lastItem и meId входят в lastKey по смыслу: новый ключ означает новое последнее сообщение
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lastKey])

  const loadOlder = useCallback(() => {
    const el = scrollRef.current
    if (!el || !query.hasNextPage || query.isFetchingNextPage) return
    prevHeightRef.current = el.scrollHeight
    void query.fetchNextPage().then((result) => {
      if (result.isError) prevHeightRef.current = null
    })
  }, [query])

  const topRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const target = topRef.current
    const root = scrollRef.current
    if (!target || !root) return
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) loadOlder()
    }, { root, rootMargin: '120px 0px 0px 0px' })
    observer.observe(target)
    return () => observer.disconnect()
  }, [loadOlder, query.isSuccess])

  // Обратный отсчёт при rate_limited
  useEffect(() => {
    if (blockedUntil === null) return
    const timer = setInterval(() => {
      const t = Date.now()
      setNow(t)
      if (t >= blockedUntil) setBlockedUntil(null)
    }, 500)
    return () => clearInterval(timer)
  }, [blockedUntil])
  const secondsLeft = blockedUntil === null ? 0 : Math.max(0, Math.ceil((blockedUntil - now) / 1000))

  const length = bodyLength(draft)
  const overLimit = length > MAX_CHAT_LENGTH
  const canSend = length > 0 && !overLimit && secondsLeft === 0

  const resizeTextarea = () => {
    const el = textareaRef.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${Math.min(el.scrollHeight, 140)}px`
  }
  useLayoutEffect(resizeTextarea, [draft])

  const send = () => {
    const body = normalizeBody(draft)
    if (!canSend || directory.me === undefined) return
    const tempId = crypto.randomUUID()
    setPending((list) => [...list, { tempId, body, createdAt: new Date().toISOString() }])
    setDraft('')
    setError(null)
    void postChatMessage(fundId, body, freshIdempotencyKey())
      .then((message) => {
        queryClient.setQueryData(chatInfiniteOptions(fundId).queryKey, (data) => prependMessage(data, message))
        setAliases((map) => new Map(map).set(message.id, tempId))
        setPending((list) => list.filter((p) => p.tempId !== tempId))
      })
      .catch((e: unknown) => {
        // Откат: сообщение исчезает из ленты, текст возвращается в поле
        setPending((list) => list.filter((p) => p.tempId !== tempId))
        setDraft((current) => (current === '' ? body : current))
        setError(errorText(e))
        if (e instanceof ApiError && e.code === 'rate_limited') {
          const own = messages.filter((m) => m.author_member_id === meId).map((m) => m.created_at)
          const t = Date.now()
          setNow(t)
          setBlockedUntil(rateLimitResetAt(own, t))
        }
      })
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault()
      send()
    }
  }

  const loading = query.isPending || directory.isPending
  const failure = query.isError ? query.error : directory.isError ? directory.error : null

  return (
    <section className="flex min-h-0 flex-1 flex-col" aria-label={translate("Сообщения чата")}>
      {failure !== null && (
        <Alert variant="destructive" className="m-4 w-auto">
          {errorText(failure)}{' '}
          <button type="button" className="lnk" onClick={() => void (query.isError ? query.refetch() : directory.refetch())}>{translate("Повторить")}</button>
        </Alert>
      )}
      <div className="relative flex min-h-0 flex-1">
        <div
          ref={scrollRef}
          onScroll={(e) => {
            const el = e.currentTarget
            const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < STICK_THRESHOLD_PX
            stuckRef.current = nearBottom
            if (nearBottom) setUnseen(0)
          }}
          className="min-w-0 flex-1 overflow-y-auto overscroll-contain bg-[#F3F7F3] bg-[radial-gradient(#DCE7DE_1px,transparent_1px)] bg-[size:18px_18px] px-3 py-3 sm:px-5"
          data-testid="chat-scroll"
        >
          <div className="mx-auto flex min-h-full max-w-[820px] flex-col">
            <div ref={topRef} className="h-px shrink-0" aria-hidden />
            {loading && (
              <div className="space-y-3 pt-4">
                <Skeleton className="h-12 w-2/3" />
                <Skeleton className="ml-auto h-12 w-1/2" />
                <Skeleton className="h-12 w-3/5" />
              </div>
            )}
            {query.isFetchingNextPage && (
              <div className="flex justify-center py-2">
                <Spinner />
              </div>
            )}
            {query.hasNextPage && !query.isFetchingNextPage && (
              <div className="flex justify-center py-2">
                <button type="button" className="lnk" onClick={loadOlder}>{translate("Показать более ранние")}</button>
              </div>
            )}
            {!loading && failure === null && items.length === 0 && (
              <div className="grid flex-1 place-items-center py-4 text-center">
                <div className="max-w-[280px] rounded-[20px] border border-[#E1EAE3] bg-white px-5 py-4">
                  <span className="mx-auto mb-2 grid size-11 place-items-center rounded-[14px] bg-[#E7F4EB] text-[#0F6B45]">
                    <MessageCircle className="size-5" aria-hidden />
                  </span>
                  <p className="text-[15px] font-extrabold">{translate("Пока нет сообщений")}</p>
                  <p className="mut mt-1 text-[13px]">{translate("Напишите первое сообщение участникам фонда.")}</p>
                </div>
              </div>
            )}
            {items.length > 0 && <div className="mt-auto" aria-hidden />}
            {query.isSuccess && !query.hasNextPage && items.length > 0 && (
              <p className="mut py-2 text-center text-[12px]">{translate("Это начало переписки")}</p>
            )}
            {groups.map((group) => (
              <div key={group.key}>
                <div className="sticky top-0 z-[1] my-2 flex justify-center">
                  <span className="rounded-full border border-[#DCE8DF] bg-[#EDF4EE] px-3 py-1 text-[11px] font-extrabold text-[#425E4D]">
                    {dayLabel(group.date)}
                  </span>
                </div>
                {group.items.map((item, i) => {
                  const prev = group.items[i - 1]
                  const author = itemAuthor(item)
                  const showAuthor =
                    prev === undefined || itemAuthor(prev) !== author || Date.parse(itemTime(item)) - Date.parse(itemTime(prev)) > GROUP_GAP_MS
                  return <Bubble key={itemKey(item)} item={item} mine={author === meId} showAuthor={showAuthor} fresh={fresh.has(itemKey(item))} directory={directory} />
                })}
              </div>
            ))}
          </div>
        </div>

        {unseen > 0 && (
          <button
            type="button"
            onClick={() => scrollToBottom(true)}
            className="btn btn-bg pop-in absolute bottom-3 left-1/2 z-[2] -translate-x-1/2 !min-h-[38px] !px-4 !text-[13px] shadow-lg"
          >
            <ArrowDown className="size-4" strokeWidth={2} />{translate("Новые сообщения: ")}{unseen}
          </button>
        )}
      </div>

      <div className="shrink-0 border-t border-[#E1EAE3] bg-white px-3 pb-2 pt-2 sm:px-5 sm:pb-3 sm:pt-3">
        <div className="mx-auto max-w-[820px]">
          {error && (
            <Alert variant="destructive" className="mb-2">
              {secondsLeft > 0 ? translate("Не больше {0} сообщений в минуту. Писать снова можно через {1} с.", CHAT_RATE_LIMIT, secondsLeft) : error}
            </Alert>
          )}
          {!error && secondsLeft > 0 && (
            <p role="status" className="mb-2 text-[13px] font-bold text-[#B54708]">{translate("Не больше ")}{CHAT_RATE_LIMIT}{translate(" сообщений в минуту. Писать снова можно через ")}{secondsLeft}{translate(" с.")}</p>
          )}
          <div className={cn(
            'flex items-end gap-1.5 rounded-[15px] border bg-[#F7FAF7] p-1 focus-within:ring-2',
            overLimit ? 'border-destructive focus-within:ring-destructive/20' : 'border-[#DCE8DF] focus-within:border-[#8CB59B] focus-within:ring-[#DDEFE3]',
          )}>
            <label htmlFor="chat-draft" className="sr-only">{translate("Сообщение")}</label>
            <textarea
              id="chat-draft"
              ref={textareaRef}
              rows={1}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={onKeyDown}
              placeholder={translate("Напишите сообщение…")}
              title={translate("Enter — отправить, Shift+Enter — новая строка")}
              aria-describedby="chat-composer-note chat-counter"
              aria-invalid={overLimit}
              className="min-h-11 min-w-0 flex-1 resize-none bg-transparent px-2.5 py-[11px] text-[16px] leading-[22px] !outline-none placeholder:text-[#5C7163]"
            />
            <button
              type="button"
              onClick={send}
              disabled={!canSend}
              aria-label={translate("Отправить сообщение")}
              className="btn btn-bg !size-11 shrink-0 !rounded-[11px] !p-0 disabled:bg-[#E1EBE3] disabled:text-[#52655A] disabled:opacity-100"
            >
              <ArrowUp className="size-5" strokeWidth={2.2} aria-hidden />
            </button>
          </div>
          <div className="mt-1.5 flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 text-[11px] text-[#52655A]">
            <p id="chat-composer-note">{translate("Сообщения нельзя изменить или удалить.")}<span className="sr-only">{translate(" Enter — отправить, Shift+Enter — новая строка.")}</span>
            </p>
            <div id="chat-counter" className={cn('tabular ml-auto shrink-0', overLimit && 'font-bold text-destructive')} data-testid="chat-counter">
              {length} / {MAX_CHAT_LENGTH}
            </div>
          </div>
        </div>
      </div>
    </section>
  )
}
