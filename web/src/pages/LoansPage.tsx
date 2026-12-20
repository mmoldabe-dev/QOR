import { translate } from '../i18n/translate'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ChevronRight, HandCoins, Plus } from 'lucide-react'
import { useState } from 'react'
import { flattenPages, loansInfiniteOptions } from '../api/queries'
import { PageHeader } from '../components/layout/PageHeader'
import { Amount } from '../components/money/Amount'
import { ProgressBar } from '../components/money/ProgressBar'
import { LoanStatusBadge } from '../components/status/StatusBadge'
import { Spinner } from '../components/ui/feedback'
import { EmptyState, ErrorState, ListSkeleton, Loadable } from '../components/ui/states'
import { useFreshKeys } from '../lib/motion/hooks'
import { Avatar } from '../lib/avatars'
import { formatDateShort } from '../lib/dates'
import { isOverdue } from '../lib/loans'
import { formatBps, shareBps } from '../lib/money-forms'
import { sumZat } from '../lib/money'
import { useFundContext } from '../lib/use-fund-context'
import { cn } from '../lib/utils'

const FILTERS = [
  { key: 'active', label: translate("Действующие") },
  { key: 'all', label: translate("Все") },
] as const

/** Займы фонда: прогресс возврата и срок. Заём появляется, когда заявка на заём подтверждена сетью. */
export function LoansPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/loans' })
  const { canTransact, nameOf } = useFundContext(fundId)
  const query = useInfiniteQuery(loansInfiniteOptions(fundId))
  const [filter, setFilter] = useState<(typeof FILTERS)[number]['key']>('active')
  const all = flattenPages(query.data)
  const fresh = useFreshKeys(all.map((l) => l.id), 'head', query.isSuccess)
  const loans = filter === 'active' ? all.filter((l) => l.status === 'active') : all
  const outstanding = sumZat(all.filter((l) => l.status === 'active').map((l) => l.outstanding_zat))

  return (
    <div className="stagger">
      <PageHeader
        title={translate("Займы")}
        subtitle={translate("Деньги фонда, выданные участникам, и их возврат")}
        actions={
          canTransact && (
            <Link to="/funds/$fundId/proposals/new" params={{ fundId }} search={{ kind: 'loan' }} className="btn btn-bg">
              <Plus className="size-5" strokeWidth={2.2} />{translate("Предложить заём")}</Link>
          )
        }
      />
      {all.length > 0 && (
        <p className="mut mb-4 text-sm">{translate("Невозвращено по действующим займам: ")}<Amount fiat="inline" zat={outstanding} className="font-extrabold text-[#14231C]" />
        </p>
      )}
      <div role="group" aria-label={translate("Фильтр займов")} className="mb-4 flex gap-2">
        {FILTERS.map((f) => (
          <button key={f.key} type="button" aria-pressed={filter === f.key} onClick={() => setFilter(f.key)} className={cn('chip', filter === f.key && 'chip-on')}>
            {f.label}
          </button>
        ))}
      </div>

      <Loadable pending={query.isPending} skeleton={<ListSkeleton rows={2} className="h-32" />} className="no-enter">
        {() => (
          <>
          {query.isError && <ErrorState error={query.error} onRetry={() => void query.refetch()} />}
          {query.isSuccess && loans.length === 0 && (
            <EmptyState
              icon={<HandCoins className="size-6" strokeWidth={1.8} />}
              title={filter === 'active' && all.length > 0 ? translate("Действующих займов нет") : translate("Займов пока нет")}
              text={translate("Заём выдаётся по заявке: участники голосуют, подписывают перевод, и после подтверждения сетью заём появляется здесь.")}
            />
          )}
          <div className="stagger grid gap-4 md:grid-cols-2">
            {loans.map((loan) => {
              const overdue = isOverdue(loan)
              return (
                <Link key={loan.id} to="/funds/$fundId/loans/$loanId" params={{ fundId, loanId: loan.id }} className={cn('card lift block hover:border-[#BFD3C6]', fresh.has(loan.id) && 'flash')}>
                  <div className="row">
                    <Avatar name={nameOf(loan.borrower_member_id)} size="md" />
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-base font-extrabold">{nameOf(loan.borrower_member_id)}</div>
                      <div className="mut text-[13px]">
                        {loan.due_at ? translate("вернуть до {0}", formatDateShort(loan.due_at)) : translate("срок не задан")}
                        {overdue && <span className="ml-1.5 font-bold text-[#A5200F]">{translate("· просрочен")}</span>}
                      </div>
                    </div>
                    <LoanStatusBadge status={loan.status} />
                    <ChevronRight className="size-5 flex-none text-[#5B6B62]" strokeWidth={1.8} />
                  </div>
                  <div className="mt-4 flex flex-wrap items-baseline justify-between gap-2">
                    <Amount zat={loan.outstanding_zat} animate className="text-[22px] font-extrabold" />
                    <span className="mut text-[13px]">{translate("из ")}<Amount fiat="inline" zat={loan.principal_zat} size="sm" />
                    </span>
                  </div>
                  <ProgressBar className="mt-2" part={loan.repaid_zat} total={loan.principal_zat} label={translate("Возвращено {0}", formatBps(shareBps(loan.repaid_zat, loan.principal_zat)))} tone={overdue ? 'amber' : 'green'} />
                  <p className="mut mt-2 text-[13px]">{translate("Возвращено ")}{formatBps(shareBps(loan.repaid_zat, loan.principal_zat))}</p>
                </Link>
              )
            })}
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
