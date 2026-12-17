import { useInfiniteQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { ArrowDown, Send } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { errorText, ApiError } from '../api/errors'
import { freshIdempotencyKey } from '../api/idempotency'
import { postChatMessage } from '../api/mutations'
import { chatInfiniteOptions, flattenPages } from '../api/queries'
import { queryClient } from '../app/query-client'
import { PageHeader } from '../components/layout/PageHeader'
import { Alert, Skeleton, Spinner } from '../components/ui/feedback'
import { Avatar } from '../lib/avatars'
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
} from '../lib/chat'
import { chatUnread } from '../lib/chat-unread'
import { useFundMembers, type FundMembers } from '../lib/members'
import { cn } from '../lib/utils'
import { useFreshKeys } from '../lib/motion/hooks'

const STICK_THRESHOLD_PX = 96
const GROUP_GAP_MS = 5 * 60_000

const timeFormat = new Intl.DateTimeFormat('ru-RU', { hour: '2-digit', minute: '2-digit' })

function itemAuthor(item: ChatItem): string {
  return item.pending ? item.authorMemberId : item.author_member_id
}
function itemTime(item: ChatItem): string {
  return item.pending ? item.createdAt : item.created_at
}

function Bubble({ item, mine, showAuthor, fresh, directory }: { item: ChatItem; mine: boolean; showAuthor: boolean; fresh: boolean; directory: FundMembers }) {
  const name = directory.nameOf(itemAuthor(item))
  return (
    <div className={cn('flex items-end gap-2', mine ? 'justify-end' : 'justify-start', showAuthor ? 'mt-3' : 'mt-1', fresh && 'enter')} data-testid="chat-message">
      {!mine && (showAuthor ? <Avatar name={name} size="sm" /> : <span className="size-9 flex-none" aria-hidden />)}
      <div
        className={cn(
          'max-w-[82%] rounded-[18px] px-3.5 py-2 text-[15px] leading-[1.45] transition-opacity duration-200 md:max-w-[70%]',
          mine ? 'rounded-br-md bg-[#13804A] text-white' : 'rounded-bl-md bg-[#F1F5F2] text-[#14231C]',
          item.pending && 'opacity-60',
        )}
      >
        {!mine && showAuthor && <div className="mb-0.5 text-[12px] font-extrabold text-[#13683A]">{name}</div>}
        <p className="whitespace-pre-wrap break-words [overflow-wrap:anywhere]">{item.body}</p>
        <div className={cn('mt-0.5 text-right text-[11px]', mine ? 'text-white/75' : 'text-[#5B6B62]')}>
          {item.pending ? 'Отправляется…' : timeFormat.format(new Date(itemTime(item)))}
        </div>
      </div>
    </div>
  )
}

/** Экран «Чат фонда»: история вглубь, живые сообщения, отправка с откатом при ошибке. */
export function ChatPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/chat' })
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
    <div className="stagger mx-auto max-w-[860px]">
      <PageHeader title="Чат фонда" subtitle="Сообщения видят все участники, включая ограниченных. Редактировать и удалять их нельзя" />

      <section className="card relative flex h-[calc(100dvh-27rem)] min-h-[340px] flex-col overflow-hidden !p-0 md:h-[calc(100dvh-18rem)] md:min-h-[380px]" aria-label="Сообщения чата">
        {failure !== null && (
          <Alert variant="destructive" className="m-4 w-auto">
            {errorText(failure)}{' '}
            <button type="button" className="lnk" onClick={() => void (query.isError ? query.refetch() : directory.refetch())}>
              Повторить
            </button>
          </Alert>
        )}
        <div
          ref={scrollRef}
          onScroll={(e) => {
            const el = e.currentTarget
            const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < STICK_THRESHOLD_PX
            stuckRef.current = nearBottom
            if (nearBottom) setUnseen(0)
          }}
          className="min-h-0 flex-1 overflow-y-auto px-4 pb-3 pt-2 md:px-6"
          data-testid="chat-scroll"
        >
          <div ref={topRef} className="h-px" aria-hidden />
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
              <button type="button" className="lnk" onClick={loadOlder}>
                Показать более ранние
              </button>
            </div>
          )}
          {query.isSuccess && !query.hasNextPage && items.length > 0 && <p className="mut py-2 text-center text-[12px]">Это начало переписки</p>}
          {query.isSuccess && items.length === 0 && (
            <div className="grid h-full place-items-center text-center">
              <div>
                <p className="text-[16px] font-extrabold">Здесь пока тихо</p>
                <p className="mut mt-1 text-[14px]">Напишите первое сообщение участникам фонда.</p>
              </div>
            </div>
          )}
          {groups.map((group) => (
            <div key={group.key}>
              <div className="sticky top-1 z-[1] my-3 flex justify-center">
                <span className="rounded-full bg-[#ECEFEC] px-3 py-1 text-[12px] font-bold text-[#3A4A41]">{dayLabel(group.date)}</span>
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

        {unseen > 0 && (
          <button
            type="button"
            onClick={() => scrollToBottom(true)}
            className="btn btn-bg pop-in absolute bottom-[132px] left-1/2 z-[2] -translate-x-1/2 !min-h-[38px] !px-4 !text-[13px] shadow-lg"
          >
            <ArrowDown className="size-4" strokeWidth={2} />
            Новые сообщения: {unseen}
          </button>
        )}

        <div className="border-t border-[#E3EAE4] bg-[#FBFCFB] p-3 md:p-4">
          {error && (
            <Alert variant="destructive" className="mb-2">
              {secondsLeft > 0 ? `Не больше ${CHAT_RATE_LIMIT} сообщений в минуту. Писать снова можно через ${secondsLeft} с.` : error}
            </Alert>
          )}
          {!error && secondsLeft > 0 && (
            <p role="status" className="mb-2 text-[13px] font-bold text-[#B54708]">
              Не больше {CHAT_RATE_LIMIT} сообщений в минуту. Писать снова можно через {secondsLeft} с.
            </p>
          )}
          <div className="flex items-end gap-2">
            <div className="min-w-0 flex-1">
              <label htmlFor="chat-draft" className="sr-only">
                Сообщение
              </label>
              <textarea
                id="chat-draft"
                ref={textareaRef}
                rows={1}
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                onKeyDown={onKeyDown}
                placeholder="Сообщение… Enter — отправить, Shift+Enter — новая строка"
                aria-invalid={overLimit}
                className={cn('f !min-h-[48px] resize-none !py-3 leading-[1.4]', overLimit && '!border-destructive')}
              />
              <div className={cn('mt-1 text-right text-[12px]', overLimit ? 'font-bold text-destructive' : 'text-[#5B6B62]')} data-testid="chat-counter">
                {length} / {MAX_CHAT_LENGTH}
              </div>
            </div>
            <button type="button" onClick={send} disabled={!canSend} aria-label="Отправить сообщение" className="btn btn-bg mb-[22px] !size-12 !min-h-0 !p-0">
              <Send className="size-5" strokeWidth={1.8} />
            </button>
          </div>
        </div>
      </section>
    </div>
  )
}
