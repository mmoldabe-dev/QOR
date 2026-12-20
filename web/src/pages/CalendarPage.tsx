import { dateLocale, translate } from '../i18n/translate'
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { BellRing, CalendarDays, ChevronLeft, ChevronRight, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { deleteCalendarEvent } from '../api/mutations'
import { calendarOptions, type CalendarEntry } from '../api/queries'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { EventForm } from '../components/calendar/EventDialog'
import { Alert, Skeleton, Spinner } from '../components/ui/feedback'
import { Modal } from '../components/ui/modal'
import { FetchBar } from '../components/ui/motion'
import { staggerStyle } from '../lib/motion/style'
import { EXIT_MS } from '../lib/motion/hooks'
import { PageHeader } from '../components/layout/PageHeader'
import {
  customEventId,
  type EntryTarget,
  dayKey,
  entryTarget,
  groupByDay,
  gridRange,
  monthGrid,
  monthTitle,
  parseDayKey,
  periodRange,
  SOURCE_META,
  toLocalInput,
  type CalendarSource,
} from '../lib/calendar'
import { dayLabel } from '../lib/chat'
import { formatDateTime } from '../lib/dates'
import { useFundMembers } from '../lib/members'
import { cn } from '../lib/utils'

const WEEKDAYS = [translate("Пн"), translate("Вт"), translate("Ср"), translate("Чт"), translate("Пт"), translate("Сб"), translate("Вс")]
const timeFormat = new Intl.DateTimeFormat(dateLocale, { hour: '2-digit', minute: '2-digit' })

type View = 'month' | 'period'

function defaultStart(day: Date | null): string {
  const base = day ?? new Date()
  const start = new Date(base.getFullYear(), base.getMonth(), base.getDate(), day ? 9 : base.getHours() + 1, 0)
  return toLocalInput(start)
}

function SourceChip({ source }: { source: CalendarSource }) {
  return <span className={cn('inline-flex h-6 items-center rounded-full px-2.5 text-[12px] font-bold', SOURCE_META[source].chip)}>{SOURCE_META[source].label}</span>
}

function EntryLink({ target, children }: { target: EntryTarget; children: ReactNode }) {
  const className = 'flex min-h-10 min-w-0 items-center hover:underline md:min-h-0'
  switch (target.to) {
    case '/funds/$fundId/proposals/$proposalId':
      return (
        <Link to={target.to} params={target.params} className={className}>
          {children}
        </Link>
      )
    case '/funds/$fundId/loans':
    case '/funds/$fundId':
      return (
        <Link to={target.to} params={target.params} className={className}>
          {children}
        </Link>
      )
  }
}

function AgendaRow({
  entry,
  fundId,
  canDelete,
  leaving,
  onDelete,
}: {
  entry: CalendarEntry
  fundId: string
  canDelete: boolean
  /** Событие удалено: строка сворачивается, пока данные не обновятся */
  leaving: boolean
  onDelete: (entry: CalendarEntry) => void
}) {
  const target = entryTarget(entry, fundId)
  const title = (
    <span className="block min-w-0 truncate text-[15px] font-bold" title={entry.title}>
      {entry.title}
    </span>
  )
  return (
    <li className="presence" data-exiting={leaving} data-testid="agenda-entry">
      <div className="presence-inner row sep flex-wrap gap-x-3 gap-y-1 py-3">
      <span className="tabular w-[52px] flex-none text-[14px] font-extrabold">{timeFormat.format(new Date(entry.starts_at))}</span>
      <SourceChip source={entry.source} />
      <div className="min-w-0 flex-[1_1_160px]">
        {target ? <EntryLink target={target}>{title}</EntryLink> : title}
        {entry.remind_at && (
          <span className="mut mt-0.5 flex items-center gap-1 text-[12px]">
            <BellRing className="size-3.5" strokeWidth={1.8} />{translate("Напомнит ")}{formatDateTime(entry.remind_at)}
          </span>
        )}
      </div>
      <span className={cn('pill !h-6 !text-[12px]', entry.visibility === 'personal' ? '!bg-[#EEF2EF] !text-[#3A4A41]' : '')}>
        {entry.visibility === 'personal' ? translate("Личное") : translate("Для фонда")}
      </span>
      {canDelete && (
        <button type="button" aria-label={translate("Удалить событие «{0}»", entry.title)} onClick={() => onDelete(entry)} className="grid size-10 flex-none place-items-center rounded-full text-[#5B6B62] transition-colors duration-150 hover:bg-[#FFE1DC] hover:text-[#A5200F]">
          <Trash2 className="size-[18px]" strokeWidth={1.8} />
        </button>
      )}
      </div>
    </li>
  )
}

/** Экран «Календарь»: месяц сеткой или произвольный период до 366 дней, список записей, события и напоминания. */
export function CalendarPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/calendar' })
  const directory = useFundMembers(fundId)
  const today = useMemo(() => new Date(), [])
  const [view, setView] = useState<View>('month')
  const [cursor, setCursor] = useState({ year: today.getFullYear(), month: today.getMonth() })
  const [fromKey, setFromKey] = useState(dayKey(today))
  const [toKey, setToKey] = useState(dayKey(new Date(today.getFullYear(), today.getMonth(), today.getDate() + 29)))
  const [pickedDay, setPickedDay] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<CalendarEntry | null>(null)
  const [leavingId, setLeavingId] = useState<string | null>(null)

  const weeks = useMemo(() => monthGrid(cursor.year, cursor.month), [cursor])
  const period = useMemo(() => periodRange(fromKey, toKey), [fromKey, toKey])
  const range = view === 'month' ? gridRange(weeks) : period.range
  const rangeFrom = range?.from.toISOString() ?? ''
  const rangeTo = range?.to.toISOString() ?? ''
  // Листание месяцев не опустошает календарь: прежние записи остаются, пока грузятся новые
  const query = useQuery({ ...calendarOptions(fundId, rangeFrom, rangeTo), enabled: range !== null, placeholderData: keepPreviousData })
  const entries = useMemo(() => query.data?.items ?? [], [query.data])
  const byDay = useMemo(() => groupByDay(entries), [entries])

  const role = directory.me?.role
  const canCreateFundEvent = role === 'owner' || role === 'admin' || role === 'member'
  const canManageFund = role === 'owner' || role === 'admin'
  // Автор события в записи не указан: свои личные удаляем всегда, события фонда пробуем у тех, кто может писать
  const canDelete = (entry: CalendarEntry): boolean =>
    entry.source === 'custom' && (entry.visibility === 'personal' || (entry.visibility === 'fund' && canCreateFundEvent))

  const removal = useMutation({
    mutationFn: (entry: CalendarEntry) => deleteCalendarEvent(customEventId(entry)!),
    onSuccess: async (_result, entry) => {
      setDeleting(null)
      // Строка сворачивается, и только потом обновляем данные
      setLeavingId(entry.id)
      await new Promise((resolve) => setTimeout(resolve, EXIT_MS))
      await queryClient.invalidateQueries({ queryKey: ['calendar', fundId] })
      setLeavingId(null)
    },
  })

  const visibleDays = useMemo(() => {
    const inView = [...byDay.entries()].filter(([key]) => {
      if (pickedDay !== null) return key === pickedDay
      if (view === 'month') return parseDayKey(key)?.getMonth() === cursor.month
      return true
    })
    return inView
  }, [byDay, pickedDay, view, cursor.month])

  const shiftMonth = (delta: number) => {
    setPickedDay(null)
    setCursor((c) => {
      const d = new Date(c.year, c.month + delta, 1)
      return { year: d.getFullYear(), month: d.getMonth() }
    })
  }
  const todayKey = dayKey(today)

  return (
    <div className="stagger">
      <PageHeader
        title={translate("Календарь")}
        subtitle={translate("Сроки голосований и займов, окончание фонда, ваши события и напоминания")}
        actions={
          <button type="button" onClick={() => setCreating(true)} className="btn btn-bg !min-h-[48px]" disabled={directory.me === undefined}>
            <Plus className="size-5" strokeWidth={2} />{translate("Добавить событие")}</button>
        }
      />

      <div className="card relative !p-[20px_24px]">
        <FetchBar active={query.isFetching && !query.isPending} />
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div role="radiogroup" aria-label={translate("Режим просмотра")} className="inline-flex gap-1 rounded-[14px] bg-[#F1F5F2] p-1">
            {(['month', 'period'] as const).map((v) => (
              <button
                key={v}
                type="button"
                role="radio"
                aria-checked={view === v}
                onClick={() => {
                  setView(v)
                  setPickedDay(null)
                }}
                className={cn('min-h-10 rounded-[10px] px-4 text-[13px] font-bold transition-[background-color,color,box-shadow] duration-200 md:min-h-[36px]', view === v ? 'bg-white text-[#13683A] shadow-sm' : 'text-[#3A4A41]')}
              >
                {v === 'month' ? translate("Месяц") : translate("Период")}
              </button>
            ))}
          </div>
          {view === 'month' ? (
            <div className="flex w-full items-center gap-2 sm:w-auto">
              <button type="button" aria-label={translate("Предыдущий месяц")} onClick={() => shiftMonth(-1)} className="btn btn-bo !min-h-[40px] !px-3">
                <ChevronLeft className="size-5" strokeWidth={1.8} />
              </button>
              <span className="min-w-0 flex-1 text-center text-[17px] font-extrabold sm:min-w-[150px] sm:flex-none" aria-live="polite">
                {monthTitle(cursor.year, cursor.month)}
              </span>
              <button type="button" aria-label={translate("Следующий месяц")} onClick={() => shiftMonth(1)} className="btn btn-bo !min-h-[40px] !px-3">
                <ChevronRight className="size-5" strokeWidth={1.8} />
              </button>
              <button
                type="button"
                className="btn btn-bo !min-h-[40px] !px-3.5 !text-[13px]"
                onClick={() => {
                  setPickedDay(null)
                  setCursor({ year: today.getFullYear(), month: today.getMonth() })
                }}
              >{translate("Сегодня")}</button>
            </div>
          ) : (
            <div className="flex flex-wrap items-end gap-3">
              <div>
                <label className="l" htmlFor="cal-from">{translate("С")}</label>
                <input id="cal-from" type="date" className="f !h-10 !w-[160px]" value={fromKey} onChange={(e) => setFromKey(e.target.value)} />
              </div>
              <div>
                <label className="l" htmlFor="cal-to">{translate("По")}</label>
                <input id="cal-to" type="date" className="f !h-10 !w-[160px]" value={toKey} onChange={(e) => setToKey(e.target.value)} />
              </div>
            </div>
          )}
        </div>
        {view === 'period' && period.error && <p className="shake mt-2 text-[13px] font-bold text-destructive">{period.error}</p>}

        <ul className="mut mt-4 flex list-none flex-wrap gap-x-4 gap-y-1.5 p-0 text-[12px]" aria-label={translate("Обозначения")}>
          {(Object.keys(SOURCE_META) as CalendarSource[]).map((s) => (
            <li key={s} className="flex items-center gap-1.5">
              <span className={cn('size-2.5 rounded-full', SOURCE_META[s].dot)} aria-hidden />
              {SOURCE_META[s].label}
            </li>
          ))}
        </ul>

        {view === 'month' && (
          <div className="mt-4" role="grid" aria-label={monthTitle(cursor.year, cursor.month)}>
            <div role="row" className="grid grid-cols-7 gap-1 pb-1 text-center text-[12px] font-bold text-[#5B6B62]">
              {WEEKDAYS.map((d) => (
                <div key={d} role="columnheader">
                  {d}
                </div>
              ))}
            </div>
            {weeks.map((week, weekIndex) => (
              <div key={week[0]!.key} role="row" className="enter-fade grid grid-cols-7 gap-1 pb-1" style={staggerStyle(weekIndex)}>
                {week.map((day) => {
                  const list = byDay.get(day.key) ?? []
                  const isToday = day.key === todayKey
                  const picked = pickedDay === day.key
                  return (
                    <button
                      key={day.key}
                      type="button"
                      role="gridcell"
                      aria-label={translate("{0} {1}, записей: {2}", day.date.getDate(), monthTitle(day.date.getFullYear(), day.date.getMonth()).split(' ')[0]!.toLowerCase(), list.length)}
                      aria-pressed={picked}
                      onClick={() => setPickedDay(picked ? null : day.key)}
                      data-testid={`day-${day.key}`}
                      className={cn(
                        'flex min-h-[56px] min-w-0 flex-col items-stretch gap-1 rounded-[12px] border p-1.5 text-left transition-[background-color,border-color,scale] duration-150 active:scale-[0.98] md:min-h-[92px]',
                        day.inMonth ? 'border-[#E3EAE4] bg-white hover:bg-[#F7FBF8]' : 'border-transparent bg-[#F7F9F7] text-[#8A978F]',
                        picked && 'border-[#13804A] bg-[#F0F9F3]',
                      )}
                    >
                      <span className={cn('grid size-6 place-items-center self-start rounded-full text-[13px] font-bold', isToday && 'bg-[#13804A] text-white')}>
                        {day.date.getDate()}
                      </span>
                      <span className="hidden min-w-0 flex-col gap-0.5 md:flex">
                        {list.slice(0, 2).map((entry) => (
                          <span key={entry.id} className={cn('truncate rounded-md px-1.5 py-0.5 text-[11px] font-bold', SOURCE_META[entry.source].chip)}>
                            {entry.title}
                          </span>
                        ))}
                        {list.length > 2 && <span className="mut px-1 text-[11px] font-bold">{translate("ещё ")}{list.length - 2}</span>}
                      </span>
                      <span className="flex flex-wrap gap-0.5 md:hidden" aria-hidden>
                        {list.slice(0, 4).map((entry) => (
                          <span key={entry.id} className={cn('size-1.5 rounded-full', SOURCE_META[entry.source].dot)} />
                        ))}
                      </span>
                    </button>
                  )
                })}
              </div>
            ))}
          </div>
        )}
      </div>

      <section className="card mt-5 !p-[22px_24px_12px]" aria-labelledby="agenda-title">
        <div className="row flex-wrap justify-between gap-2">
          <h2 id="agenda-title" className="text-xl font-extrabold">
            {pickedDay ? dayLabel(parseDayKey(pickedDay) ?? today) : view === 'month' ? translate("Записи: {0}", monthTitle(cursor.year, cursor.month)) : translate("Записи периода")}
          </h2>
          {pickedDay && (
            <button type="button" className="lnk" onClick={() => setPickedDay(null)}>{translate("Показать всё")}</button>
          )}
        </div>
        {query.isPending && range !== null && (
          <div className="mt-3 space-y-3">
            <Skeleton className="h-14" />
            <Skeleton className="h-14" />
          </div>
        )}
        {query.isError && (
          <Alert variant="destructive" className="mt-3">
            {errorText(query.error)}{' '}
            <button type="button" className="lnk" onClick={() => void query.refetch()}>{translate("Повторить")}</button>
          </Alert>
        )}
        {removal.isError && (
          <Alert variant="destructive" className="mt-3">
            {errorText(removal.error)}
          </Alert>
        )}
        {query.isSuccess && visibleDays.length === 0 && (
          <div className="grid place-items-center gap-2 py-10 text-center">
            <span className="ic bg-[#EEF2EF] text-[#5B6B62]">
              <CalendarDays className="size-6" strokeWidth={1.8} />
            </span>
            <p className="text-[15px] font-bold">{translate("В этом периоде записей нет")}</p>
            <p className="mut max-w-[340px] text-[14px]">{translate("Добавьте событие или напоминание. Сроки голосований и займов появятся здесь сами.")}</p>
          </div>
        )}
        {visibleDays.map(([key, list]) => (
          <div key={key} className={cn('mt-3 enter-fade', query.isPlaceholderData && 'is-stale')}>
            <h3 className="text-[13px] font-extrabold uppercase tracking-wide text-[#5B6B62]">{dayLabel(parseDayKey(key) ?? today, today)}</h3>
            <ul className="m-0 list-none p-0">
              {list.map((entry) => (
                <AgendaRow key={entry.id} entry={entry} fundId={fundId} canDelete={canDelete(entry)} leaving={entry.id === leavingId} onDelete={setDeleting} />
              ))}
            </ul>
          </div>
        ))}
        {query.isSuccess && !canManageFund && role !== undefined && (
          <p className="mut sep mt-2 py-3 text-[12px]">{translate("События фонда удаляет их автор, владелец или администратор.")}</p>
        )}
      </section>

      <Modal open={creating} onClose={() => setCreating(false)} title={translate("Новое событие")}>
        <p className="mut -mt-1 mb-4 text-[14px] leading-[1.5]">{translate("Напоминание придёт уведомлением в приложении в назначенное время.")}</p>
        <EventForm
          fundId={fundId}
          initialStart={defaultStart(pickedDay ? parseDayKey(pickedDay) : null)}
          canCreateFundEvent={canCreateFundEvent}
          onClose={() => setCreating(false)}
        />
      </Modal>

      <Modal open={deleting !== null} onClose={() => setDeleting(null)} title={translate("Удалить событие?")}>
        {deleting && <p className="mut -mt-1 mb-4 text-[14px] leading-[1.5]">«{deleting.title}{translate("» исчезнет из календаря.")}</p>}
        <div className="flex flex-wrap justify-end gap-3">
          <button type="button" onClick={() => setDeleting(null)} className="btn btn-bo">{translate("Отмена")}</button>
          <button type="button" disabled={removal.isPending} onClick={() => deleting && removal.mutate(deleting)} className="btn btn-danger">
            {removal.isPending && <Spinner className="text-white" />}{translate("Удалить")}</button>
        </div>
      </Modal>
    </div>
  )
}
