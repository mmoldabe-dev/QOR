import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ShoppingCart, TrainFront, Users } from 'lucide-react'
import type { ComponentType } from 'react'
import { errorText } from '../api/errors'
import { flattenPages, fundsOptions, proposalsOptions, transactionsInfiniteOptions } from '../api/queries'
import { Alert, Skeleton } from '../components/ui/feedback'
import { formatDateShort } from '../lib/dates'
import { formatRubApprox, formatZec } from '../lib/money'
import { cn } from '../lib/utils'
import type { components } from '../api/types.gen'

type ChainTransaction = components['schemas']['ChainTransaction']

const FILTERS = ['Все', 'Пополнения', 'Расходы', 'Ожидают'] as const
type Filter = (typeof FILTERS)[number]

const EXPENSE_ICONS: ComponentType<{ className?: string; strokeWidth?: number }>[] = [ShoppingCart, TrainFront, Users]

function dayLabel(iso: string): string {
  const date = new Date(iso)
  const today = new Date()
  const isToday = date.toDateString() === today.toDateString()
  const yesterday = new Date(today.getTime() - 86_400_000)
  if (isToday) return 'Сегодня'
  if (date.toDateString() === yesterday.toDateString()) return 'Вчера'
  return formatDateShort(iso)
}

function HistoryRow({ tx, title }: { tx: ChainTransaction; title?: string }) {
  const incoming = tx.direction === 'incoming'
  const Icon = incoming ? PlusCircleIcon : EXPENSE_ICONS[0] ?? ShoppingCart
  const chip =
    tx.status === 'pending'
      ? { label: 'Ожидает', cls: 'pill-soft' }
      : tx.status === 'failed'
        ? { label: 'Ошибка', cls: 'pill-warn' }
        : incoming
          ? { label: 'Пополнение', cls: 'pill' }
          : { label: 'Оплачено', cls: 'pill' }
  return (
    <div className="row sep flex-wrap py-[14px]">
      <div className="ic" style={incoming ? { background: '#DDF3E4', color: '#13683A' } : { background: '#FDE6D2', color: '#B54708' }}>
        <Icon className="size-6" strokeWidth={1.8} />
      </div>
      <div className="min-w-0 flex-[1_1_200px]">
        <div className="truncate text-base font-bold">{title ?? (incoming ? 'Пополнение фонда' : 'Расход фонда')}</div>
        <div className="mut mt-[3px] text-[14px]">
          {formatDateShort(tx.detected_at)} · {tx.confirmations} подтв.
        </div>
      </div>
      <div className="flex-none text-right">
        <div className={cn('text-[17px] font-extrabold', incoming ? 'text-[#13804A]' : 'text-[#14231C]')}>
          {incoming ? '+' : '\u2212'}
          {formatZec(tx.amount_zat, { trimTrailingZeros: true })} ZEC
        </div>
        <div className="mut mt-0.5 text-[13px]">{formatRubApprox(tx.amount_zat)}</div>
      </div>
      <span className={cn('pill min-w-[120px] justify-center', chip.cls)}>{chip.label}</span>
    </div>
  )
}

function PlusCircleIcon(props: { className?: string; strokeWidth?: number }) {
  return (
    <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden className={props.className}>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 8v8M8 12h8" />
    </svg>
  )
}

/** Экран «История» — фильтры-чипсы и группировка по дням, разметка по макету. */
export function HistoryPage() {
  const [filter, setFilter] = useState<Filter>('Все')
  const [selectedFundId, setSelectedFundId] = useState<string | null>(null)
  const fundsQuery = useQuery(fundsOptions)
  const funds = fundsQuery.data?.items ?? []
  const fund = funds.find((f) => f.id === selectedFundId) ?? funds[0]
  const txQuery = useInfiniteQuery({ ...transactionsInfiniteOptions(fund?.id ?? ''), enabled: fund !== undefined })
  const proposalsQuery = useQuery({ ...proposalsOptions(fund?.id ?? ''), enabled: fund !== undefined })

  const items = flattenPages(txQuery.data).filter((tx) => {
    if (filter === 'Пополнения') return tx.direction === 'incoming'
    if (filter === 'Расходы') return tx.direction === 'outgoing' && tx.status !== 'pending'
    if (filter === 'Ожидают') return tx.status === 'pending'
    return true
  })

  // Группировка по дням в порядке следования списка
  const groups: { label: string; rows: ChainTransaction[] }[] = []
  for (const tx of items) {
    const label = dayLabel(tx.detected_at)
    const last = groups.at(-1)
    if (last && last.label === label) last.rows.push(tx)
    else groups.push({ label, rows: [tx] })
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">История</h1>
        <p className="mut mt-1.5 text-[15px]">Все пополнения и расходы фонда</p>
        {funds.length > 1 && (
          <select
            aria-label="Фонд"
            className="f mt-3 max-w-[320px] appearance-none"
            value={fund?.id ?? ''}
            onChange={(e) => setSelectedFundId(e.target.value)}
          >
            {funds.map((f) => (
              <option key={f.id} value={f.id}>
                {f.name}
              </option>
            ))}
          </select>
        )}
      </div>

      <div className="flex flex-wrap items-start gap-6">
        <div className="card min-w-0 flex-[1_1_560px] !p-[24px_28px_12px]">
          <div className="flex flex-wrap gap-2">
            {FILTERS.map((f) => (
              <button
                key={f}
                type="button"
                onClick={() => setFilter(f)}
                className={cn(
                  'inline-flex h-[38px] items-center rounded-full px-4 text-[14px] font-bold',
                  filter === f ? 'bg-[#14231C] text-white' : 'border border-[#CFD9D2] bg-white text-[#14231C]',
                )}
              >
                {f}
              </button>
            ))}
          </div>
          {txQuery.isPending && <Skeleton className="mt-5 h-40" />}
          {txQuery.isError && <Alert variant="destructive" className="mt-5">{errorText(txQuery.error)}</Alert>}
          {items.length === 0 && !txQuery.isPending && (
            <p className="py-4 text-sm text-muted-foreground">Операций в этом фильтре нет.</p>
          )}
          {groups.map((group) => (
            <div key={group.label}>
              <div className="mut mb-0.5 mt-[22px] text-[13px] font-bold uppercase tracking-[0.04em]">{group.label}</div>
              {group.rows.map((tx) => (
                <HistoryRow key={tx.txid} tx={tx} title={proposalsQuery.data?.items.find((p) => p.txid === tx.txid)?.purpose} />
              ))}
            </div>
          ))}
          {txQuery.hasNextPage && (
            <button type="button" className="btn btn-bo my-4" onClick={() => void txQuery.fetchNextPage()} disabled={txQuery.isFetchingNextPage}>
              Показать ещё
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
