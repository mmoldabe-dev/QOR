import { translate } from '../i18n/translate'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ChevronRight, PiggyBank, Plus } from 'lucide-react'
import { useState } from 'react'
import { flattenPages, potsInfiniteOptions } from '../api/queries'
import { PageHeader } from '../components/layout/PageHeader'
import { Amount } from '../components/money/Amount'
import { ProgressBar } from '../components/money/ProgressBar'
import { PotFormModal } from '../components/pots/PotFormModal'
import { PotStatusBadge } from '../components/status/StatusBadge'
import { Spinner } from '../components/ui/feedback'
import { EmptyState, ErrorState, ListSkeleton, Loadable, Note } from '../components/ui/states'
import { cn } from '../lib/utils'
import { useFreshKeys } from '../lib/motion/hooks'
import { formatBps, shareBps } from '../lib/money-forms'
import { sumZat } from '../lib/money'
import { useFundContext } from '../lib/use-fund-context'
import type { components } from '../api/types.gen'

type Pot = components['schemas']['Pot']

function PotCard({ fundId, pot, fresh }: { fundId: string; pot: Pot; fresh: boolean }) {
  const closed = pot.status === 'closed'
  return (
    <Link to="/funds/$fundId/pots/$potId" params={{ fundId, potId: pot.id }} className={cn('card lift block hover:border-[#BFD3C6]', fresh && 'flash')}>
      <div className="row">
        <div className="ic" style={{ background: closed ? '#ECEFEC' : '#DDF3E4', color: closed ? '#5B6B62' : '#13683A' }}>
          <PiggyBank className="size-6" strokeWidth={1.8} />
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate text-base font-extrabold">{pot.name}</span>
            <PotStatusBadge status={pot.status} />
          </div>
          <Amount zat={pot.balance_zat} animate className="mt-0.5 block text-[22px] font-extrabold" />
        </div>
        <ChevronRight className="size-5 flex-none text-[#5B6B62]" strokeWidth={1.8} />
      </div>
      {pot.target_zat ? (
        <div className="mt-4">
          <ProgressBar part={pot.balance_zat} total={pot.target_zat} label={translate("Накоплено {0} цели", formatBps(shareBps(pot.balance_zat, pot.target_zat)))} tone={closed ? 'gray' : 'green'} />
          <div className="mut mt-2 flex flex-wrap justify-between gap-x-3 text-[13px]">
            <span>{translate("Цель ")}<Amount fiat="inline" zat={pot.target_zat} size="sm" />
            </span>
            <b className="text-[#14231C]">{formatBps(shareBps(pot.balance_zat, pot.target_zat))}</b>
          </div>
        </div>
      ) : (
        <p className="mut mt-3 text-[13px]">{translate("Цель не задана")}</p>
      )}
    </Link>
  )
}

/** Копилки фонда: резервы внутри общего баланса со своей целью. */
export function PotsPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/pots' })
  const { fund, isManager, fundActive } = useFundContext(fundId)
  const query = useInfiniteQuery(potsInfiniteOptions(fundId))
  const [creating, setCreating] = useState(false)
  const pots = flattenPages(query.data)
  const fresh = useFreshKeys(pots.map((p) => p.id), 'head', query.isSuccess)
  const active = pots.filter((p) => p.status === 'active')
  const closedPots = pots.filter((p) => p.status === 'closed')
  const canCreate = isManager && fundActive

  return (
    <div className="stagger">
      <PageHeader
        title={translate("Копилки")}
        subtitle={translate("Деньги внутри фонда, отложенные на отдельную цель")}
        actions={
          canCreate && (
            <button type="button" className="btn btn-bg" onClick={() => setCreating(true)}>
              <Plus className="size-5" strokeWidth={2.2} />{translate("Создать копилку")}</button>
          )
        }
      />
      {fund && !canCreate && (
        <div className="mb-4">
          <Note>{!fundActive ? translate("Фонд не активен: новые копилки не создаются.") : translate("Создавать копилки могут владелец и администраторы. Переносить деньги предлагают все участники заявкой.")}</Note>
        </div>
      )}

      <Loadable pending={query.isPending} skeleton={<ListSkeleton rows={2} className="h-32" />} className="no-enter">
        {() => (
          <>
          {query.isError && <ErrorState error={query.error} onRetry={() => void query.refetch()} />}
          {query.isSuccess && pots.length === 0 && (
            <EmptyState
              icon={<PiggyBank className="size-6" strokeWidth={1.8} />}
              title={translate("Копилок пока нет")}
              text={translate("Копилка резервирует часть денег фонда под цель, например отпуск. Перенос денег в копилку и обратно решают голосованием.")}
              action={
                canCreate && (
                  <button type="button" className="btn btn-bg" onClick={() => setCreating(true)}>{translate("Создать копилку")}</button>
                )
              }
            />
          )}
          {pots.length > 0 && (
            <>
              <p className="mut mb-3 text-sm">{translate("Всего в активных копилках: ")}<Amount fiat="inline" zat={sumZat(active.map((p) => p.balance_zat))} size="md" className="font-extrabold text-[#14231C]" />
              </p>
              <div className="stagger grid gap-4 md:grid-cols-2">
                {active.map((p) => (
                  <PotCard key={p.id} fundId={fundId} pot={p} fresh={fresh.has(p.id)} />
                ))}
              </div>
              {closedPots.length > 0 && (
                <>
                  <h2 className="mb-3 mt-8 text-base font-extrabold text-[#5B6B62]">{translate("Закрытые")}</h2>
                  <div className="stagger grid gap-4 md:grid-cols-2">
                    {closedPots.map((p) => (
                      <PotCard key={p.id} fundId={fundId} pot={p} fresh={fresh.has(p.id)} />
                    ))}
                  </div>
                </>
              )}
            </>
          )}
          {query.hasNextPage && (
            <div className="mt-4 text-center">
              <button type="button" className="btn btn-bo" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
                {query.isFetchingNextPage && <Spinner />}{translate("Показать ещё")}</button>
            </div>
          )}
          </>
        )}
      </Loadable>
      <PotFormModal fundId={fundId} open={creating} onClose={() => setCreating(false)} />
    </div>
  )
}
