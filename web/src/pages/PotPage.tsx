import { translate } from '../i18n/translate'
import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { Pencil, ShoppingCart } from 'lucide-react'
import { useEffect, useState } from 'react'
import { errorText, isNotFound } from '../api/errors'
import { freshIdempotencyKey } from '../api/idempotency'
import { closePot } from '../api/mutations'
import { flattenPages, potOptions, proposalsInfiniteOptions } from '../api/queries'
import { queryClient } from '../app/query-client'
import { BackLabel, PageHeader } from '../components/layout/PageHeader'
import { Amount } from '../components/money/Amount'
import { ProgressBar } from '../components/money/ProgressBar'
import { PotFormModal } from '../components/pots/PotFormModal'
import { PotTransferForm } from '../components/proposal/MoneyProposalForms'
import { ProposalStatusBadge, PotStatusBadge } from '../components/status/StatusBadge'
import { Alert, Skeleton, Spinner } from '../components/ui/feedback'
import { Modal } from '../components/ui/modal'
import { DetailSkeleton, EmptyState, ErrorState, Loadable, Note } from '../components/ui/states'
import { EntityNotFound } from '../components/ui/not-found'
import { formatDateTime } from '../lib/dates'
import { formatBps, shareBps } from '../lib/money-forms'
import { potCloseBlocker, proposalsTouchingPot } from '../lib/pots'
import { proposalKindLabel } from '../lib/proposals'
import { useFundContext } from '../lib/use-fund-context'

/** Копилка: баланс и цель, перенос денег заявкой, расход из копилки, закрытие. */
export function PotPage() {
  const { fundId, potId } = useParams({ from: '/shell/funds/$fundId/pots/$potId' })
  const { isManager, fundActive, canTransact } = useFundContext(fundId)
  const potQuery = useQuery(potOptions(potId))
  const proposalsQuery = useInfiniteQuery(proposalsInfiniteOptions(fundId))
  const [editing, setEditing] = useState(false)
  const [confirmClose, setConfirmClose] = useState(false)

  // Закрытие зависит от всех открытых заявок: догружаем историю целиком, список короткий
  useEffect(() => {
    if (proposalsQuery.hasNextPage && !proposalsQuery.isFetchingNextPage) void proposalsQuery.fetchNextPage()
  }, [proposalsQuery])

  const closeMutation = useMutation({
    mutationFn: () => closePot(potId, freshIdempotencyKey()),
    onSuccess: async () => {
      setConfirmClose(false)
      await Promise.all([queryClient.invalidateQueries({ queryKey: ['pot', potId] }), queryClient.invalidateQueries({ queryKey: ['pots', fundId] })])
    },
  })

  const back = (
    <Link to="/funds/$fundId/pots" params={{ fundId }} className="lnk">
      <BackLabel>{translate("Копилки")}</BackLabel>
    </Link>
  )
  return (
    <Loadable pending={potQuery.isPending} skeleton={<DetailSkeleton blocks={[176, 224, 96]} />}>
      {() => {
        if (potQuery.isSuccess && potQuery.data.fund_id !== fundId) return <EntityNotFound fundId={fundId} title={translate("Копилка не найдена")} />
        if (isNotFound(potQuery.error)) return <EntityNotFound fundId={fundId} title={translate("Копилка не найдена")} />
        if (!potQuery.isSuccess) return <ErrorState error={potQuery.error} onRetry={() => void potQuery.refetch()} />
        const pot = potQuery.data
        const closed = pot.status === 'closed'
        const touching = proposalsTouchingPot(flattenPages(proposalsQuery.data), potId)
        const closeBlocker = potCloseBlocker(pot, touching)
        const canManage = isManager && fundActive && !closed
        const canMove = canTransact && !closed

        return (
          <div className="stagger space-y-6">
            <PageHeader
              back={back}
              title={pot.name}
              badges={<PotStatusBadge status={pot.status} />}
              subtitle={translate("Создана {0}", formatDateTime(pot.created_at))}
              actions={
                <>
                  {canMove && (
                    <Link to="/funds/$fundId/proposals/new" params={{ fundId }} search={{ kind: 'spend', sourcePotId: potId }} className="btn btn-bg">
                      <ShoppingCart className="size-[18px]" strokeWidth={1.8} />{translate("Потратить из копилки")}</Link>
                  )}
                  {canManage && (
                    <button type="button" className="btn btn-bo" onClick={() => setEditing(true)}>
                      <Pencil className="size-[18px]" strokeWidth={1.8} />{translate("Изменить")}</button>
                  )}
                </>
              }
            />

            <section className="card !p-[26px_28px]">
              <div className="flex flex-wrap items-end justify-between gap-4">
                <div>
                  <p className="mut text-[14px] font-semibold">{translate("Баланс копилки")}</p>
                  <Amount zat={pot.balance_zat} animate className="mt-1 block text-[34px] font-extrabold leading-none tracking-[-0.02em]" />
                </div>
                {pot.target_zat && (
                  <div className="text-right">
                    <p className="mut text-[14px] font-semibold">{translate("Цель")}</p>
                    <Amount zat={pot.target_zat} className="mt-1 block text-[20px] font-extrabold" />
                  </div>
                )}
              </div>
              {pot.target_zat ? (
                <div className="mt-5">
                  <ProgressBar part={pot.balance_zat} total={pot.target_zat} label={translate("Накоплено {0} цели", formatBps(shareBps(pot.balance_zat, pot.target_zat)))} tone={closed ? 'gray' : 'green'} />
                  <p className="mut mt-2 text-[13px]">{translate("Накоплено ")}{formatBps(shareBps(pot.balance_zat, pot.target_zat))}{translate(" цели")}</p>
                </div>
              ) : (
                <p className="mut mt-4 text-[13px]">{translate("Цель не задана: задайте её в «Изменить», чтобы видеть прогресс.")}</p>
              )}
            </section>

            {closed ? (
              <Note>{translate("Копилка закрыта и не принимает деньги.")}</Note>
            ) : canMove ? (
              <div>
                <h2 className="mb-3 text-xl font-extrabold">{translate("Перенести деньги")}</h2>
                <PotTransferForm fundId={fundId} fixedPotId={potId} />
              </div>
            ) : (
              <Note tone="warn">{!fundActive ? translate("Фонд не активен: переносы недоступны.") : translate("Ограниченные участники не создают заявки на перенос.")}</Note>
            )}

            <section>
              <h2 className="mb-3 text-xl font-extrabold">{translate("Заявки по копилке")}</h2>
              {proposalsQuery.isPending && <Skeleton className="h-20" />}
              {proposalsQuery.isError && <ErrorState error={proposalsQuery.error} onRetry={() => void proposalsQuery.refetch()} />}
              {proposalsQuery.isSuccess && touching.length === 0 && <EmptyState title={translate("Заявок по этой копилке нет")} text={translate("Переносы и расходы из копилки появятся здесь.")} />}
              <div className="stagger space-y-3">
                {touching.map((p) => (
                  <Link key={p.id} to="/funds/$fundId/proposals/$proposalId" params={{ fundId, proposalId: p.id }} className="card lift row flex-wrap hover:border-[#BFD3C6]">
                    <div className="min-w-0 flex-[1_1_200px]">
                      <div className="truncate font-bold">{p.purpose}</div>
                      <div className="mut mt-[3px] text-[14px]">
                        {proposalKindLabel(p)} · {formatDateTime(p.created_at)}
                      </div>
                    </div>
                    <Amount zat={p.amount_zat} className="font-extrabold" />
                    <ProposalStatusBadge status={p.status} />
                  </Link>
                ))}
              </div>
            </section>

            {canManage && (
              <section className="card">
                <h2 className="text-base font-extrabold">{translate("Закрыть копилку")}</h2>
                <p className="mut mt-1.5 text-[14px] leading-[1.55]">{translate("Закрыть можно только пустую копилку без открытых заявок. Закрытая копилка не принимает деньги.")}</p>
                {closeBlocker && <p className="mt-2 text-[14px] font-semibold text-[#B54708]">{closeBlocker}</p>}
                <button type="button" className="btn btn-bo mt-4" disabled={closeBlocker !== null} onClick={() => setConfirmClose(true)}>{translate("Закрыть копилку")}</button>
              </section>
            )}

            <PotFormModal fundId={fundId} pot={pot} open={editing} onClose={() => setEditing(false)} />
            <Modal open={confirmClose} onClose={() => setConfirmClose(false)} title={translate("Закрыть копилку?")}>
              <p className="text-[15px] leading-[1.55]">{translate("Копилка «")}{pot.name}{translate("» перестанет принимать деньги. Отменить закрытие нельзя.")}</p>
              {closeMutation.isError && (
                <div className="mt-4">
                  <Alert variant="destructive">{errorText(closeMutation.error)}</Alert>
                </div>
              )}
              <div className="mt-6 flex flex-wrap justify-end gap-2.5">
                <button type="button" className="btn btn-bo" onClick={() => setConfirmClose(false)}>{translate("Отмена")}</button>
                <button type="button" className="btn btn-danger" disabled={closeMutation.isPending} onClick={() => closeMutation.mutate()}>
                  {closeMutation.isPending && <Spinner className="text-white" />}{translate("Закрыть")}</button>
              </div>
            </Modal>
          </div>
        )
      }}
    </Loadable>
  )
}
