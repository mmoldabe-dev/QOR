import { translate } from '../i18n/translate'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ClipboardList, Plus } from 'lucide-react'
import { useState } from 'react'
import { flattenPages, proposalsInfiniteOptions } from '../api/queries'
import { PageHeader } from '../components/layout/PageHeader'
import { Amount } from '../components/money/Amount'
import { ProposalStatusBadge } from '../components/status/StatusBadge'
import { EmptyState, ErrorState, ListSkeleton, Loadable } from '../components/ui/states'
import { Pulse } from '../components/ui/motion'
import { useFreshKeys } from '../lib/motion/hooks'
import { Spinner } from '../components/ui/feedback'
import { formatDateTime } from '../lib/dates'
import { isOpenProposal } from '../lib/pots'
import { proposalKindLabel } from '../lib/proposals'
import { useFundContext } from '../lib/use-fund-context'
import { cn } from '../lib/utils'

const FILTERS = [
  { key: 'all', label: translate("Все") },
  { key: 'voting', label: translate("На голосовании") },
  { key: 'open', label: translate("В работе") },
  { key: 'done', label: translate("Завершённые") },
] as const
type FilterKey = (typeof FILTERS)[number]['key']

/** Список заявок фонда всех видов. */
export function ProposalsPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/proposals' })
  const { canTransact, nameOf } = useFundContext(fundId)
  const query = useInfiniteQuery(proposalsInfiniteOptions(fundId))
  const [filter, setFilter] = useState<FilterKey>('all')
  const all = flattenPages(query.data)
  const fresh = useFreshKeys(all.map((p) => p.id), 'head', query.isSuccess)
  const items = all.filter((p) => {
    if (filter === 'voting') return p.status === 'voting'
    if (filter === 'open') return isOpenProposal(p)
    if (filter === 'done') return !isOpenProposal(p)
    return true
  })

  return (
    <div className="stagger">
      <PageHeader
        title={translate("Заявки")}
        subtitle={translate("Любое движение денег начинается с заявки и решения участников")}
        actions={
          canTransact && (
            <Link to="/funds/$fundId/proposals/new" params={{ fundId }} className="btn btn-bg">
              <Plus className="size-5" strokeWidth={2.2} />{translate("Новая заявка")}</Link>
          )
        }
      />
      <div role="group" aria-label={translate("Фильтр заявок")} className="-mx-4 mb-4 flex gap-2 overflow-x-auto px-4 md:mx-0 md:px-0">
        {FILTERS.map((f) => (
          <button key={f.key} type="button" aria-pressed={filter === f.key} onClick={() => setFilter(f.key)} className={cn('chip', filter === f.key && 'chip-on')}>
            {f.label}
          </button>
        ))}
      </div>

      <Loadable pending={query.isPending} skeleton={<ListSkeleton />} className="no-enter">
        {() => (
          <>
            {query.isError && <ErrorState error={query.error} onRetry={() => void query.refetch()} />}
            {query.isSuccess && items.length === 0 && (
              <EmptyState icon={<ClipboardList className="size-6" strokeWidth={1.8} />} title={translate("Заявок нет")} text={translate("Расход, перенос в копилку, заём или возмещение появятся здесь, как только кто-то их создаст.")} />
            )}
            <div className="stagger space-y-3">
              {items.map((p) => (
                <Link key={p.id} to="/funds/$fundId/proposals/$proposalId" params={{ fundId, proposalId: p.id }} className={cn('card lift row flex-wrap hover:border-[#BFD3C6]', fresh.has(p.id) && 'flash')}>
                  <div className="min-w-0 flex-[1_1_220px]">
                    <div className="truncate text-base font-bold">{p.purpose}</div>
                    <div className="mut mt-[3px] text-[14px]">
                      {proposalKindLabel(p)} · {nameOf(p.author_member_id)} · {formatDateTime(p.created_at)}
                    </div>
                  </div>
                  <Amount zat={p.amount_zat} className="shrink-0 text-[17px] font-extrabold" />
                  <span className="flex items-center gap-2">
                    <ProposalStatusBadge status={p.status} />
                    {p.status === 'voting' && (
                      <span className="pill-soft pill !h-[26px] !text-[12px]">
                        <Pulse value={p.votes.approvals}>{p.votes.approvals}</Pulse>/{p.votes.threshold}
                      </span>
                    )}
                  </span>
                </Link>
              ))}
            </div>
            {query.hasNextPage && (
              <div className="mt-4 text-center">
                <button type="button" className="btn btn-bo" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
                  {query.isFetchingNextPage && <Spinner />}{translate("Показать ещё")}</button>
              </div>
            )}
          </>
        )}
      </Loadable>
    </div>
  )
}
