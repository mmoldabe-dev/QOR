import { dateLocale, translate } from '../i18n/translate'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { CirclePlus, ShoppingCart, X } from 'lucide-react'
import { useState } from 'react'
import { errorText } from '../api/errors'
import { flattenPages, membersOptions, proposalsOptions, transactionsInfiniteOptions } from '../api/queries'
import { AuditCard } from '../components/audit/AuditCard'
import { Alert, Skeleton } from '../components/ui/feedback'
import { Amount } from '../components/money/Amount'
import { cn } from '../lib/utils'
import { Swap } from '../components/ui/motion'
import { Loadable } from '../components/ui/states'
import { useFreshKeys } from '../lib/motion/hooks'
import type { components } from '../api/types.gen'

type ChainTransaction = components['schemas']['ChainTransaction']
type Proposal = components['schemas']['Proposal']

const FILTERS = [
  { id: 'all', label: translate("Все") },
  { id: 'incoming', label: translate("Пополнения") },
  { id: 'outgoing', label: translate("Расходы") },
  { id: 'pending', label: translate("Ожидают") },
] as const
type Filter = (typeof FILTERS)[number]['id']

type Tone = 'paid' | 'income' | 'voting' | 'pending' | 'rejected'

/** Строка истории: проводка в сети или заявка, ещё не дошедшая до сети. */
type Entry = {
  key: string
  at: string
  title: string
  who?: string
  incoming: boolean
  amountZat: string
  tone: Tone
  label: string
  detail?: string
}

const TONES: Record<Tone, { icon: { background: string; color: string }; pill: string }> = {
  paid: { icon: { background: '#E9F0EE', color: '#3A5A50' }, pill: 'bg-[#DDF3E4] text-[#13683A]' },
  income: { icon: { background: '#DDF3E4', color: '#13683A' }, pill: 'bg-[#DDF3E4] text-[#13683A]' },
  voting: { icon: { background: '#FDE6D2', color: '#B54708' }, pill: 'bg-[#FDEBD0] text-[#8A4B05]' },
  pending: { icon: { background: '#FDE6D2', color: '#B54708' }, pill: 'bg-[#FDEBD0] text-[#8A4B05]' },
  rejected: { icon: { background: '#FDE0DA', color: '#A5200F' }, pill: 'bg-[#FDE0DA] text-[#A5200F]' },
}

function dayLabel(iso: string): string {
  const date = new Date(iso)
  const today = new Date()
  if (date.toDateString() === today.toDateString()) return translate("Сегодня")
  if (date.toDateString() === new Date(today.getTime() - 86_400_000).toDateString()) return translate("Вчера")
  return date.toLocaleDateString(dateLocale, { day: 'numeric', month: 'long' })
}

function txEntry(tx: ChainTransaction, proposal: Proposal | undefined, nameOf: (id: string) => string): Entry {
  const incoming = tx.direction === 'incoming'
  const tone: Tone = tx.status === 'pending' ? 'pending' : tx.status === 'failed' ? 'rejected' : incoming ? 'income' : 'paid'
  const label = tx.status === 'pending' ? translate("Ожидает") : tx.status === 'failed' ? translate("Ошибка") : incoming ? translate("Пополнение") : translate("Оплачено")
  return {
    key: tx.txid,
    at: proposal?.created_at ?? tx.detected_at,
    title: proposal ? proposal.purpose : incoming ? translate("Пополнение фонда") : translate("Расход фонда"),
    who: proposal ? nameOf(proposal.author_member_id) : undefined,
    incoming,
    amountZat: tx.amount_zat,
    tone,
    label,
    detail: proposal ? undefined : translate("{0} подтв.", tx.confirmations),
  }
}

function proposalEntry(p: Proposal, nameOf: (id: string) => string): Entry {
  const rejected = p.status !== 'voting'
  return {
    key: `proposal-${p.id}`,
    at: p.created_at,
    title: p.purpose,
    who: nameOf(p.author_member_id),
    incoming: false,
    amountZat: p.amount_zat,
    tone: rejected ? 'rejected' : 'voting',
    label: rejected ? translate("Отклонено") : translate("Голосование"),
  }
}

function HistoryRow({ entry, fresh }: { entry: Entry; fresh: boolean }) {
  const tone = TONES[entry.tone]
  const Icon = entry.tone === 'rejected' ? X : entry.incoming ? CirclePlus : ShoppingCart
  return (
    <div className={cn('row sep flex-wrap py-[14px]', fresh && 'flash')}>
      <div className="ic" style={tone.icon}>
        <Icon className="size-6" strokeWidth={1.8} aria-hidden />
      </div>
      <div className="min-w-0 flex-[1_1_200px]">
        <div className="truncate text-base font-bold">{entry.title}</div>
        <div className="mut mt-[3px] text-[14px]">
          {[entry.who, new Date(entry.at).toLocaleTimeString(dateLocale, { hour: '2-digit', minute: '2-digit' }), entry.detail].filter(Boolean).join(' · ')}
        </div>
      </div>
      <div className="flex-none text-right">
        <Amount
          zat={entry.incoming ? entry.amountZat : -BigInt(entry.amountZat)}
          prefix={entry.incoming ? '+' : undefined}
          className={cn('block text-[17px] font-extrabold', entry.incoming ? 'text-[#13804A]' : 'text-[#14231C]')}
        />
      </div>
      <Swap value={entry.label} className={cn('pill min-w-[120px] justify-center', tone.pill)}>
        {entry.label}
      </Swap>
    </div>
  )
}

/** Экран «История» — фильтры-чипсы и группировка по дням, разметка по макету. */
export function HistoryPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/history' })
  const [filter, setFilter] = useState<Filter>('all')
  const txQuery = useInfiniteQuery(transactionsInfiniteOptions(fundId))
  const proposalsQuery = useQuery(proposalsOptions(fundId))
  const membersQuery = useQuery(membersOptions(fundId))
  const nameOf = (id: string): string => membersQuery.data?.items.find((m) => m.id === id)?.name ?? translate("Участник")

  const proposals = proposalsQuery.data?.items ?? []
  const txids = new Set(flattenPages(txQuery.data).map((tx) => tx.txid))
  const entries: Entry[] = [
    ...flattenPages(txQuery.data).map((tx) =>
      txEntry(
        tx,
        proposals.find((p) => p.txid === tx.txid),
        nameOf,
      ),
    ),
    ...proposals.filter((p) => (p.status === 'voting' || p.status === 'rejected') && !(p.txid && txids.has(p.txid))).map((p) => proposalEntry(p, nameOf)),
  ].sort((a, b) => b.at.localeCompare(a.at))

  const items = entries.filter((e) => {
    if (filter === 'incoming') return e.incoming
    if (filter === 'outgoing') return !e.incoming && e.tone !== 'voting' && e.tone !== 'pending'
    if (filter === 'pending') return e.tone === 'voting' || e.tone === 'pending'
    return true
  })

  // Группировка по дням в порядке следования списка
  const groups: { label: string; rows: Entry[] }[] = []
  for (const entry of items) {
    const label = dayLabel(entry.at)
    const last = groups.at(-1)
    if (last && last.label === label) last.rows.push(entry)
    else groups.push({ label, rows: [entry] })
  }
  const loading = txQuery.isPending || proposalsQuery.isPending
  const fresh = useFreshKeys(entries.map((e) => e.key), 'head', !loading)

  return (
    <div className="stagger">
      <div className="mb-6">
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">{translate("История")}</h1>
        <p className="mut mt-1.5 text-[15px]">{translate("Все пополнения и расходы фонда")}</p>
      </div>

      <div className="stagger no-enter flex flex-wrap items-start gap-6">
        <div className="card min-w-0 flex-[1_1_560px] !p-[24px_28px_12px]">
          <div role="group" aria-label={translate("Фильтр операций")} className="flex flex-wrap gap-2">
            {FILTERS.map((f) => (
              <button key={f.id} type="button" aria-pressed={filter === f.id} onClick={() => setFilter(f.id)} className={cn('chip', filter === f.id && 'chip-on')}>
                {f.label}
              </button>
            ))}
          </div>
          <Loadable pending={loading} skeleton={<Skeleton className="mt-5 h-40" />}>
            {() => (
              <>
              {txQuery.isError && <Alert variant="destructive" className="mt-5">{errorText(txQuery.error)}</Alert>}
              {items.length === 0 && !loading && <p className="py-4 text-sm text-muted-foreground">{translate("Операций в этом фильтре нет.")}</p>}
              {groups.map((group) => (
                <div key={group.label} className="stagger-fade">
                  <h2 className="mut mb-0.5 mt-[22px] text-[13px] font-bold uppercase tracking-[0.04em]">{group.label}</h2>
                  {group.rows.map((entry) => (
                    <HistoryRow key={entry.key} entry={entry} fresh={fresh.has(entry.key)} />
                  ))}
                </div>
              ))}
              </>
            )}
          </Loadable>
          {txQuery.hasNextPage && (
            <button type="button" className="btn btn-bo my-4" onClick={() => void txQuery.fetchNextPage()} disabled={txQuery.isFetchingNextPage}>{translate("Показать ещё")}</button>
          )}
        </div>
        <aside className="w-full min-w-[280px] flex-[0_1_340px]">
          <AuditCard fundId={fundId} />
        </aside>
      </div>
    </div>
  )
}
