import { translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { ArrowUpRight, Check, ChevronDown, MessageCircle } from 'lucide-react'
import { useRef, useState } from 'react'
import { fundsOptions } from '../api/queries'
import { ChatPanel } from '../components/chat/ChatPanel'
import { ChatTitle } from '../components/chat/ChatTitle'
import { Alert, Skeleton } from '../components/ui/feedback'
import { Avatar } from '../lib/avatars'
import { useChatUnreadByFund } from '../lib/chat-unread'
import { pickChatFundId, readLastFundId, rememberFundId } from '../lib/last-fund'
import { primaryFund } from '../lib/primary-fund'
import { cn } from '../lib/utils'

export function ChatPage() {
  const { fund: requested } = useSearch({ from: '/shell/chat' })
  const navigate = useNavigate()
  const funds = useQuery(fundsOptions)
  const unread = useChatUnreadByFund()
  const [showFunds, setShowFunds] = useState(false)
  const fundsToggle = useRef<HTMLButtonElement>(null)
  const items = funds.data?.items ?? []
  const fundId = pickChatFundId(items, requested, readLastFundId(), primaryFund(items)?.id)
  const activeFund = items.find((fund) => fund.id === fundId)

  const closeFunds = () => {
    setShowFunds(false)
    fundsToggle.current?.focus()
  }

  const select = (id: string) => {
    if (showFunds) closeFunds()
    rememberFundId(id)
    if (id !== fundId) void navigate({ to: '/chat', search: { fund: id }, replace: true })
  }

  return (
    <div
      className="mx-auto flex h-[max(420px,calc(100dvh-141px-max(8px,env(safe-area-inset-bottom))))] max-w-[1160px] flex-col gap-3 md:h-[max(460px,calc(100dvh-56px))] md:gap-5"
      onKeyDown={(event) => { if (showFunds && event.key === 'Escape') closeFunds() }}
    >
      <div className="flex min-h-11 shrink-0 items-center justify-between gap-3">
        <h1 className="text-[26px] font-extrabold tracking-[-0.03em] md:text-[32px]">{translate("Чат")}</h1>
        {items.length > 1 && (
          <button
            ref={fundsToggle}
            type="button"
            aria-expanded={showFunds}
            aria-controls="chat-funds"
            onClick={() => setShowFunds((open) => !open)}
            className="btn btn-bo !gap-1.5 !px-3 !text-[13px] text-[#0F6B45] lg:hidden"
          >{translate("Сменить фонд")}<ChevronDown className={cn('size-4 transition-transform motion-reduce:transition-none', showFunds && 'rotate-180')} aria-hidden />
          </button>
        )}
      </div>
      {funds.isPending && <Skeleton className="min-h-0 flex-1 rounded-[24px]" />}
      {funds.isError && <Alert variant="destructive">{translate("Не удалось загрузить фонды. Обновите страницу.")}</Alert>}
      {funds.isSuccess && !activeFund && (
        <div className="card grid min-h-[260px] place-items-center text-center">
          <div>
            <span className="mx-auto mb-3 grid size-12 place-items-center rounded-2xl bg-[#E7F4EB] text-[#0F6B45]">
              <MessageCircle className="size-6" aria-hidden />
            </span>
            <p className="text-base font-extrabold">{translate("У вас пока нет чатов")}</p>
            <p className="mut mt-1 text-sm">{translate("Создайте фонд или примите приглашение, чтобы начать переписку.")}</p>
            <Link to="/funds/new" className="btn btn-bg mt-4">{translate("Создать фонд")}</Link>
          </div>
        </div>
      )}
      {activeFund && (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-[22px] border border-[#DCE8DF] bg-white shadow-[0_8px_32px_-24px_#164B32] lg:grid lg:grid-cols-[clamp(210px,22vw,270px)_minmax(0,1fr)]">
          <nav
            id="chat-funds"
            aria-label={translate("Чаты фондов")}
            className={cn(
              'max-h-44 shrink-0 overflow-y-auto overscroll-contain border-b border-[#E1EAE3] bg-[#FAFCFA] p-2 lg:max-h-none lg:border-b-0 lg:border-r lg:p-3',
              showFunds && items.length > 1 ? 'block' : 'hidden lg:block',
            )}
          >
            <p className="hidden px-3 pb-3 pt-2 text-[13px] font-extrabold text-[#52655A] lg:block">{translate("Фонды")}</p>
            <ul className="space-y-1">
              {items.map((fund) => {
                const selected = fund.id === activeFund.id
                const count = unread.get(fund.id) ?? 0
                return (
                  <li key={fund.id}>
                    <button
                      type="button"
                      aria-pressed={selected}
                      onClick={() => select(fund.id)}
                      className={cn(
                        'flex w-full min-w-0 items-center gap-2.5 rounded-[14px] border px-2.5 py-2.5 text-left outline-offset-[-2px] transition-colors',
                        selected ? 'border-[#BFDCC8] bg-[#E7F4EB] text-[#12583A]' : 'border-transparent text-[#243A2E] hover:bg-[#EDF3EE]',
                      )}
                    >
                      <Avatar name={fund.name} size="sm" className="shrink-0 rounded-[11px]" />
                      <span className="line-clamp-2 min-w-0 flex-1 text-[14px] font-extrabold leading-snug [overflow-wrap:anywhere]" title={fund.name}>
                        {fund.name}
                      </span>
                      {count > 0 && (
                        <span className="shrink-0 rounded-full bg-[#0F6B45] px-1.5 py-0.5 text-[11px] font-extrabold text-white" aria-label={translate("Непрочитанных: {0}", count)}>
                          {count > 99 ? '99+' : count}
                        </span>
                      )}
                      {selected && <Check className="size-4 shrink-0" aria-hidden />}
                    </button>
                  </li>
                )
              })}
            </ul>
          </nav>

          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            <header className="flex shrink-0 items-center gap-2 border-b border-[#E1EAE3] px-3 py-3 sm:px-5">
              <ChatTitle name={activeFund.name} />
              <Link
                to="/funds/$fundId"
                params={{ fundId: activeFund.id }}
                title={translate("Открыть фонд")}
                aria-label={translate("Открыть фонд")}
                className="btn btn-bo shrink-0 !gap-1.5 !px-3 !text-[13px] text-[#24513A]"
              >
                <span className="hidden sm:inline">{translate("Открыть фонд")}</span>
                <ArrowUpRight className="size-[17px]" aria-hidden />
              </Link>
            </header>
            <ChatPanel key={activeFund.id} fundId={activeFund.id} />
          </div>
        </div>
      )}
    </div>
  )
}
