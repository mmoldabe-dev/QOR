import { translate } from '../i18n/translate'
import { useKztRate } from '../lib/use-kzt-rate'
import { useQuery } from '@tanstack/react-query'
import { BellRing, Clock3, PlusCircle, Receipt } from 'lucide-react'
import { useSyncExternalStore } from 'react'
import { eventFeed } from '../lib/ws/feed'
import { describeEvent } from '../lib/ws/events'
import { formatDateTime } from '../lib/dates'
import { fundsOptions } from '../api/queries'
import { ExitItem, Pulse } from '../components/ui/motion'
import { useExitingItems, useFreshKeys } from '../lib/motion/hooks'
import { cn } from '../lib/utils'

function useAllEvents() {
  return useSyncExternalStore(eventFeed.subscribe, eventFeed.getSnapshot, eventFeed.getSnapshot)
}

function iconFor(type: string) {
  if (type === 'deposit.confirmed' || type === 'deposit.detected')
    return { bg: '#DDF3E4', color: '#13683A', icon: <PlusCircle className="size-6" strokeWidth={1.8} /> }
  if (type === 'split.created' || type === 'debt.settled')
    return { bg: '#E4EAF8', color: '#2F56A5', icon: <Receipt className="size-6" strokeWidth={1.8} /> }
  if (type === 'reminder.due')
    return { bg: '#FDE6D2', color: '#B54708', icon: <BellRing className="size-6" strokeWidth={1.8} /> }
  return { bg: '#FDE6D2', color: '#B54708', icon: <Clock3 className="size-6" strokeWidth={1.8} /> }
}

/** Экран «Уведомления» — лента событий по макету: чипсы «Все/Непрочитанные», точки непрочитанного. */
export function NotificationsPage() {
  const rate = useKztRate()
  const events = useAllEvents()
  const funds = useQuery(fundsOptions).data?.items ?? []
  const fresh = useFreshKeys(events.map((e) => e.id), 'head')
  const rows = useExitingItems(events, (e) => e.id)

  return (
    <div className="stagger">
      <div className="mb-6">
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">{translate("Уведомления")}</h1>
        <p className="mut mt-1.5 text-[15px]">{translate("Что произошло в ваших фондах")}</p>
      </div>

      <div className="card enter-fade max-w-[860px] overflow-hidden !p-[12px_16px_4px]">
        <div className="row flex-wrap justify-between px-3 pb-3 pt-2">
          <div className="flex gap-2">
            <span className="inline-flex h-[38px] items-center rounded-full bg-[#14231C] px-4 text-[14px] font-bold text-white">{translate("Все")}</span>
            <span className="inline-flex h-[38px] items-center rounded-full border border-[#CFD9D2] bg-white px-4 text-[14px] font-bold text-[#14231C]">{translate("Непрочитанные · ")}<Pulse value={events.length}>{events.length}</Pulse>
            </span>
          </div>
          {events.length > 0 && (
            <button
              type="button"
              onClick={() => eventFeed.clear()}
              className="lnk"
            >{translate("Отметить всё прочитанным")}</button>
          )}
        </div>
        {events.length === 0 && (
          <p className="py-4 text-sm text-muted-foreground">{translate("Пока тихо. Голоса, пополнения и статусы транзакций появятся здесь в реальном времени.")}</p>
        )}
        {rows.map(({ item: event, key, exiting }) => {
          const icon = iconFor(event.type)
          return (
            <ExitItem key={key} exiting={exiting} className={cn(fresh.has(event.id) && 'enter')}>
            <div className={cn('row sep flex-wrap gap-[14px] rounded-xl bg-[#F7FBF8] p-4', fresh.has(event.id) && 'flash')}>
              <span className="size-2.5 flex-none rounded-full bg-[#D92D20]" role="img" aria-label={translate("Не прочитано")} />
              <div className="ic" style={{ background: icon.bg, color: icon.color }}>
                {icon.icon}
              </div>
              <div className="min-w-0 flex-[1_1_240px]">
                <div className="truncate text-base font-bold">{describeEvent(event, rate)}</div>
                <div className="mut mt-[3px] text-[14px]">
                  {funds.find((f) => f.id === event.fund_id)?.name ?? 'QOR'}
                </div>
              </div>
              <span className="mut whitespace-nowrap text-[13px]">{formatDateTime(event.occurred_at)}</span>
            </div>
            </ExitItem>
          )
        })}
      </div>
    </div>
  )
}
