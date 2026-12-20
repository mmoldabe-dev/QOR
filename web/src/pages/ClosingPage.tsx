import { translate } from '../i18n/translate'
import { FormMoneyInput } from '../components/money/MoneyInput'
import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { Link, useParams } from '@tanstack/react-router'
import { AlertTriangle, Check, Lock } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { ApiError, errorText, isNotFound } from '../api/errors'
import { freshIdempotencyKey } from '../api/idempotency'
import { createClosingPayout, setPayoutAddress, startFundClosing } from '../api/mutations'
import { closingOptions, flattenPages, payoutAddressOptions, proposalsInfiniteOptions } from '../api/queries'
import { queryClient } from '../app/query-client'
import { PageHeader } from '../components/layout/PageHeader'
import { Amount } from '../components/money/Amount'
import { FundStatusBadge, ProposalStatusBadge } from '../components/status/StatusBadge'
import { Alert, Skeleton, Spinner } from '../components/ui/feedback'
import { Modal } from '../components/ui/modal'
import { DetailSkeleton, ErrorState, Loadable, Note } from '../components/ui/states'
import { DurationSelect, Field } from '../components/proposal/form-parts'
import { Avatar } from '../lib/avatars'
import { BLOCKER_META, buildClosingPayoutBody, closingPayoutFormSchema, closingStage, payoutAddressFormSchema, payoutTotals, type BlockerTarget, type ClosingBlocker, type ClosingPayoutFormValues } from '../lib/closing'
import { formatDateTime } from '../lib/dates'
import { zatToZecInput } from '../lib/money-forms'
import { isOpenProposal } from '../lib/pots'
import { useFundContext } from '../lib/use-fund-context'
import { cn } from '../lib/utils'
import type { components } from '../api/types.gen'
import { Pulse } from '../components/ui/motion'

type FundClosing = components['schemas']['FundClosing']

const STAGES = [translate("Фонд работает"), translate("Закрывается"), translate("Закрыт")] as const

function BlockerLink({ fundId, target, label }: { fundId: string; target: BlockerTarget; label?: string }) {
  if (!target || !label) return null
  const cls = 'lnk mt-1.5 !text-[13px]'
  if (target === 'loans') return <Link to="/funds/$fundId/loans" params={{ fundId }} className={cls}>{label}</Link>
  if (target === 'pots') return <Link to="/funds/$fundId/pots" params={{ fundId }} className={cls}>{label}</Link>
  if (target === 'contributions') return <Link to="/funds/$fundId/contributions" params={{ fundId }} className={cls}>{label}</Link>
  if (target === 'proposals') return <Link to="/funds/$fundId/proposals" params={{ fundId }} className={cls}>{label}</Link>
  return (
    <a href="#payout-address" className={cls}>
      {label}
    </a>
  )
}

function Stages({ stage }: { stage: number }) {
  return (
    <ol className="grid list-none grid-cols-3 gap-2.5 p-0">
      {STAGES.map((label, index) => (
        <li key={label}>
          <div className="h-1.5 rounded-full transition-[background-color,opacity] duration-300 ease-out" style={{ background: index <= stage ? '#13804A' : '#D5DED7', opacity: index === stage && stage < 2 ? 0.55 : 1 }} />
          <div className={cn('mt-2 text-[13px] font-bold', index <= stage ? 'text-[#14231C]' : 'text-[#5B6B62]')}>{label}</div>
        </li>
      ))}
    </ol>
  )
}

function PayoutAddressCard({ fundId, locked }: { fundId: string; locked: boolean }) {
  const query = useQuery(payoutAddressOptions(fundId))
  const form = useForm<{ address: string }>({ resolver: zodResolver(payoutAddressFormSchema), defaultValues: { address: '' } })
  const mutation = useMutation({
    mutationFn: (v: { address: string }) => setPayoutAddress(fundId, v.address.trim()),
    onSuccess: async () => {
      form.reset({ address: '' })
      await Promise.all([queryClient.invalidateQueries({ queryKey: ['payoutAddress', fundId] }), queryClient.invalidateQueries({ queryKey: ['closing', fundId] })])
    },
  })
  const notSet = query.isError && isNotFound(query.error)
  const serverInvalid = mutation.error instanceof ApiError && mutation.error.code === 'invalid_recipient'

  return (
    <section id="payout-address" className="card scroll-mt-24">
      <h2 className="text-xl font-extrabold">{translate("Мой адрес выплаты")}</h2>
      <p className="mut mt-1.5 text-[14px] leading-[1.55]">{translate("Укажите адрес своего Zcash-кошелька в тестовой сети. Если вам положена выплата, ZEC поступят на этот адрес после подтверждения перевода. Изменить адрес можно до начала голосования по выплате.")}</p>
      {query.isPending && <Skeleton className="mt-4 h-12" />}
      {query.isError && !notSet && <div className="mt-4"><ErrorState error={query.error} onRetry={() => void query.refetch()} /></div>}
      {notSet && !locked && <div className="mt-4"><Alert>{translate("Если у вас есть чистый вклад, укажите адрес до создания заявки на выплату.")}</Alert></div>}
      {query.data && (
        <div className="mt-4 flex items-center gap-2 rounded-[14px] bg-[#F4F7F4] px-4 py-3">
          <Check className="size-5 flex-none text-[#13804A]" strokeWidth={2.4} />
          <span className="mono min-w-0 break-all text-[13px]" data-testid="payout-address">{query.data.address}</span>
        </div>
      )}
      {locked ? (
        <div className="mt-4"><Note>{translate("Фонд закрыт: адрес изменить нельзя.")}</Note></div>
      ) : (
        !query.isPending && (query.isSuccess || notSet) && (
          <form onSubmit={(e) => void form.handleSubmit((v) => mutation.mutate(v))(e)} noValidate className="mt-4">
            <label className="l" htmlFor="payout-input">{query.data ? translate("Новый адрес") : translate("Адрес")}</label>
            <div className="flex flex-wrap gap-2.5">
              <input id="payout-input" className="f mono min-w-0 flex-[1_1_240px] !text-[13px]" placeholder="utest1…" autoComplete="off" {...form.register('address')} />
              <button type="submit" className="btn btn-bg" disabled={mutation.isPending}>
                {mutation.isPending && <Spinner className="text-white" />}{translate("Сохранить")}</button>
            </div>
            {form.formState.errors.address && <p role="alert" className="shake mt-1 text-xs text-destructive">{form.formState.errors.address.message}</p>}
            {mutation.isError && <div className="mt-3"><Alert variant="destructive">{serverInvalid ? translate("Некорректный адрес Zcash testnet") : errorText(mutation.error)}</Alert></div>}
          </form>
        )
      )}
    </section>
  )
}

function ClosingBlockers({ fundId, title, blockers }: { fundId: string; title: string; blockers: ClosingBlocker[] }) {
  if (blockers.length === 0) return null
  return (
    <section className="card enter border-[#F6DFCF] bg-[#FFF6EF]">
      <h2 className="text-xl font-extrabold">{title}</h2>
      <ul className="mt-3 list-none space-y-3 p-0">
        {blockers.map((code) => {
          const meta = BLOCKER_META[code]
          return (
            <li key={code} className="flex gap-3">
              <AlertTriangle className="mt-0.5 size-5 flex-none text-[#B54708]" strokeWidth={1.8} />
              <div>
                <p className="font-bold">{meta.title}</p>
                <p className="text-[14px] text-[#5A3A12]">{meta.text}</p>
                <BlockerLink fundId={fundId} target={meta.target} label={meta.linkLabel} />
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

function PayoutPreview({ fundId, closing, isOwner, finish, finishing, finishError }: {
  fundId: string
  closing: FundClosing
  isOwner: boolean
  finish: () => void
  finishing: boolean
  finishError: unknown
}) {
  const { nameOf, myMember } = useFundContext(fundId)
  const proposals = useInfiniteQuery(proposalsInfiniteOptions(fundId))
  const payouts = flattenPages(proposals.data).filter((proposal) => proposal.kind === 'closing')
  const payoutProposal = payouts.find(isOpenProposal)
  const lastConfirmed = payouts.find((proposal) => proposal.status === 'confirmed')
  const myPayout = lastConfirmed?.outputs?.find((output) => output.member_id === myMember?.id)
  const { recipients, total } = payoutTotals(closing.payouts)
  const form = useForm<ClosingPayoutFormValues>({
    resolver: zodResolver(closingPayoutFormSchema),
    defaultValues: { maxFee: zatToZecInput(closing.max_fee_zat), hours: '72' },
  })
  const createMutation = useMutation({
    mutationFn: () => createClosingPayout(fundId, buildClosingPayoutBody(form.getValues()), freshIdempotencyKey()),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['closing', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['proposals', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['balance', fundId] }),
      ])
    },
  })
  const blocked = closing.blockers.length > 0
  const nothingPayable = BigInt(closing.pool_zat) <= BigInt(closing.max_fee_zat)

  if (closing.status === 'closed') {
    return lastConfirmed ? (
      <section className="card">
        <h2 className="text-xl font-extrabold">{translate("Последняя выплата подтверждена")}</h2>
        {myPayout && <p className="mt-2 text-sm">{translate("Вам отправлено ")}<Amount zat={myPayout.amount_zat} fiat="inline" className="font-bold" /></p>}
        <Link to="/funds/$fundId/proposals/$proposalId" params={{ fundId, proposalId: lastConfirmed.id }} className="lnk mt-3">{translate("Посмотреть выплату")}</Link>
      </section>
    ) : null
  }

  return (
    <>
      <ClosingBlockers fundId={fundId} title={translate("Что мешает выплате")} blockers={closing.blockers} />

      <section className="card !p-0">
        <div className="px-5 pb-3 pt-5 md:px-6">
          <h2 className="text-xl font-extrabold">{translate("Расчёт выплат")}</h2>
          <p className="mut mt-1 text-[14px]">{translate("Пул ")}<Amount fiat="inline" zat={closing.pool_zat} className="font-extrabold text-[#14231C]" />{translate(" (свободный остаток минус комиссия до ")}<Amount fiat="inline" zat={closing.max_fee_zat} size="md" />{translate(") делится пропорционально чистым вкладам.")}</p>
        </div>
        {closing.payouts.length > 0 && (
          <>
            <div className="hidden overflow-x-auto md:block">
              <table className="w-full min-w-[640px] border-collapse text-left text-[14px]">
                <thead>
                  <tr className="text-[13px] text-[#5B6B62]">
                    <th scope="col" className="px-6 py-3 font-bold">{translate("Участник")}</th>
                    <th scope="col" className="px-3 py-3 text-right font-bold">{translate("Чистый вклад")}</th>
                    <th scope="col" className="px-3 py-3 text-right font-bold">{translate("К выплате")}</th>
                    <th scope="col" className="px-6 py-3 font-bold">{translate("Адрес")}</th>
                  </tr>
                </thead>
                <tbody className="stagger-fade">
                  {closing.payouts.map((p) => (
                    <tr key={p.member_id} className="border-t border-[#EAF0EB]">
                      <th scope="row" className="px-6 py-3 font-bold">
                        <span className="flex items-center gap-3"><Avatar name={nameOf(p.member_id)} size="sm" />{nameOf(p.member_id)}{p.member_id === myMember?.id && <span className="mut text-[12px] font-semibold">{translate("вы")}</span>}</span>
                      </th>
                      <td className="px-3 py-3 text-right"><Amount zat={p.net_zat} /></td>
                      <td className="px-3 py-3 text-right font-extrabold"><Amount zat={p.payout_zat} /></td>
                      <td className="px-6 py-3">
                        {p.address ? <span className="mono break-all text-[12px]">{p.address}</span> : BigInt(p.payout_zat) > 0n ? <span className="pill pill-warn">{translate("адрес не задан")}</span> : <span className="mut">{translate("не требуется")}</span>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="space-y-px px-5 pb-2 md:hidden">
              {closing.payouts.map((p) => (
                <div key={p.member_id} className="sep py-3">
                  <div className="row justify-between">
                    <span className="flex items-center gap-2.5 font-bold"><Avatar name={nameOf(p.member_id)} size="sm" />{nameOf(p.member_id)}</span>
                    <Amount zat={p.payout_zat} className="font-extrabold" />
                  </div>
                  <p className="mut mt-1 text-[13px]">{translate("Чистый вклад ")}<Amount fiat="inline" zat={p.net_zat} size="sm" /></p>
                  <p className="mt-1 break-all text-[12px]">{p.address ? <span className="mono">{p.address}</span> : BigInt(p.payout_zat) > 0n ? <span className="pill pill-warn">{translate("адрес не задан")}</span> : null}</p>
                </div>
              ))}
            </div>
            <div className="sep row flex-wrap justify-between px-5 py-4 text-[14px] md:px-6">
              <span className="mut">{translate("Получателей: ")}{recipients}</span>
              <span>{translate("Всего к выплате: ")}<Amount fiat="inline" zat={total} className="font-extrabold" /></span>
            </div>
          </>
        )}
      </section>

      {payoutProposal ? (
        <section className="card">
          <h2 className="text-xl font-extrabold">{translate("Заявка на выплату")}</h2>
          <div className="row mt-3 flex-wrap">
            <ProposalStatusBadge status={payoutProposal.status} />
            <span className="mut text-[14px]">{translate("Голоса ")}<Pulse value={payoutProposal.votes.approvals}>{payoutProposal.votes.approvals}</Pulse>{translate(" из ")}{payoutProposal.votes.threshold}</span>
            <Link to="/funds/$fundId/proposals/$proposalId" params={{ fundId, proposalId: payoutProposal.id }} className="btn btn-bg ml-auto">{translate("Открыть заявку")}</Link>
          </div>
          <p className="mut mt-3 text-[14px]">{translate("Участники голосуют и подписывают общий перевод. Фонд закроется после подтверждения выплат и завершения остальных операций.")}</p>
        </section>
      ) : !blocked && nothingPayable ? (
        <section className="card">
          <h2 className="text-xl font-extrabold">{translate("Нет остатка для выплаты")}</h2>
          <p className="mut mt-1.5 text-sm">{translate("Закрытие завершится, когда подтвердятся ожидаемые пополнения и закончатся текущие операции.")}</p>
          {finishError != null && <div className="mt-3"><Alert variant="destructive">{errorText(finishError)}</Alert></div>}
          {isOwner && (
            <button type="button" className="btn btn-bo mt-4" onClick={finish} disabled={finishing}>
              {finishing && <Spinner />}{translate("Проверить и завершить закрытие")}</button>
          )}
        </section>
      ) : isOwner ? (
        <section className="card">
          <h2 className="text-xl font-extrabold">{translate("Создать заявку на выплату")}</h2>
          <p className="mut mt-1.5 text-[14px] leading-[1.55]">{translate("После одобрения и подписания ZEC отправятся на кошельки участников с положительной долей.")}</p>
          {blocked && <div className="mt-3"><Note tone="warn">{translate("Сначала устраните препятствия выше: сервер не создаст заявку.")}</Note></div>}
          <form onSubmit={(e) => void form.handleSubmit(() => createMutation.mutate())(e)} noValidate>
            <Field id="closing-fee" label={translate("Лимит комиссии")} error={form.formState.errors.maxFee?.message} hint={translate("Предложено сервером. Если изменить, сервер пересчитает доли под новую комиссию.")}>
              <FormMoneyInput id="closing-fee" control={form.control} name="maxFee" />
            </Field>
            <DurationSelect id="closing-hours" registration={form.register('hours')} />
            {createMutation.isError && <div className="mt-4"><Alert variant="destructive">{errorText(createMutation.error)}</Alert></div>}
            <button type="submit" className="btn btn-bg mt-5" disabled={createMutation.isPending || blocked}>
              {createMutation.isPending && <Spinner className="text-white" />}{translate("Создать заявку на выплату")}</button>
          </form>
        </section>
      ) : (
        <Note>{translate("Заявку на выплату создаёт владелец фонда. Когда она появится, здесь будет ссылка на голосование.")}</Note>
      )}
    </>
  )
}

/** Закрытие фонда и выплаты по чистым вкладам. */
export function ClosingPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/closing' })
  const { fund, fundQuery, role } = useFundContext(fundId)
  const isOwner = role === 'owner'
  const status = fund?.status
  const closingQuery = useQuery({ ...closingOptions(fundId), enabled: status !== undefined && status !== 'keygen', retry: false })
  const [confirming, setConfirming] = useState(false)
  const startMutation = useMutation({
    mutationFn: () => startFundClosing(fundId, freshIdempotencyKey()),
    onSuccess: async () => {
      setConfirming(false)
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['fund', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['funds'] }),
        queryClient.invalidateQueries({ queryKey: ['closing', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['proposals', fundId] }),
      ])
    },
  })

  if (fundQuery.isPending) return <DetailSkeleton blocks={[96, 224, 160]} />
  if (fundQuery.isError || !fund) return <ErrorState error={fundQuery.error} onRetry={() => void fundQuery.refetch()} />
  return (
    <div className="stagger space-y-6">
      <PageHeader
        title={translate("Закрытие фонда")}
        badges={<FundStatusBadge status={fund.status} />}
        subtitle={fund.ends_at ? translate("Срок фонда: до {0}", formatDateTime(fund.ends_at)) : translate("Выплата остатка участникам")}
      />

      <section className="card !p-[22px_26px]">
        <Stages stage={closingStage(fund.status)} />
        {fund.status === 'active' && (
          <p className="mut mt-4 text-[14px] leading-[1.55]">{translate("При закрытии заявки на голосовании отменяются. Владелец создаёт заявку на выплату, а подписанты одобряют и подписывают перевод. Участники с положительным чистым вкладом получают свою часть остатка. ")}{fund.ends_at && translate("Когда наступит срок фонда, закрытие начнётся автоматически.")}
          </p>
        )}
      </section>

      {fund.status === 'closed' && (
        <div role="status" className="row rounded-[20px] border border-[#CDE6D5] bg-[#F0F9F3] px-5 py-4 text-[#0F5C3A]">
          <Lock className="size-6 flex-none" strokeWidth={1.8} />
          <div>
            <p className="text-[17px] font-extrabold">{translate("Фонд закрыт")}</p>
            <p className="text-[14px]">{translate("Расчёт по фонду завершён. История фонда и заявок доступна для просмотра.")}</p>
          </div>
        </div>
      )}

      {fund.status === 'active' && (
        <>
          {closingQuery.isError && <ErrorState error={closingQuery.error} onRetry={() => void closingQuery.refetch()} />}
          {closingQuery.data && <ClosingBlockers fundId={fundId} title={translate("Что мешает закрытию фонда")} blockers={closingQuery.data.blockers} />}
          <section className="card">
            <h2 className="text-xl font-extrabold">{translate("Начать закрытие")}</h2>
            {isOwner ? (
              <>
                <p className="mut mt-1.5 text-[14px]">{translate("Доступно владельцу. Действие нельзя отменить.")}</p>
                <button type="button" className="btn btn-danger mt-4" disabled={!closingQuery.data || closingQuery.data.blockers.length > 0} onClick={() => setConfirming(true)}>{translate("Начать закрытие")}</button>
              </>
            ) : (
              <p className="mut mt-1.5 text-[14px]">{translate("Начать закрытие может только владелец фонда.")}</p>
            )}
          </section>
        </>
      )}

      {(fund.status === 'closing' || fund.status === 'closed') && (
        <>
          <Loadable pending={closingQuery.isPending} skeleton={<Skeleton className="h-48 rounded-[20px]" />}>
            {() => (
              <>
                {closingQuery.isError && <ErrorState error={closingQuery.error} onRetry={() => void closingQuery.refetch()} />}
                {closingQuery.data && (
                  <PayoutPreview
                    fundId={fundId}
                    closing={closingQuery.data}
                    isOwner={isOwner}
                    finish={() => startMutation.mutate()}
                    finishing={startMutation.isPending}
                    finishError={startMutation.error}
                  />
                )}
              </>
            )}
          </Loadable>
        </>
      )}

      {(fund.status === 'active' || fund.status === 'closing' || fund.status === 'closed') && <PayoutAddressCard fundId={fundId} locked={fund.status === 'closed'} />}

      <Modal open={confirming} onClose={() => setConfirming(false)} title={translate("Начать закрытие фонда?")}>
        <ul className="list-disc space-y-1.5 pl-5 text-[15px] leading-[1.55]">
          <li>{translate("Заявки на голосовании будут отменены, новые не принимаются.")}</li>
          <li>{translate("Копилки должны быть пусты и закрыты, займы возвращены или списаны.")}</li>
          <li>{translate("Остаток уйдёт на Zcash-кошельки участников с положительными чистыми вкладами после голосования и подписи.")}</li>
        </ul>
        {startMutation.isError && <div className="mt-4"><Alert variant="destructive">{errorText(startMutation.error)}</Alert></div>}
        <div className="mt-6 flex flex-wrap justify-end gap-2.5">
          <button type="button" className="btn btn-bo" onClick={() => setConfirming(false)}>{translate("Отмена")}</button>
          <button type="button" className="btn btn-danger" disabled={startMutation.isPending} onClick={() => startMutation.mutate()}>
            {startMutation.isPending && <Spinner className="text-white" />}{translate("Начать закрытие")}</button>
        </div>
      </Modal>
    </div>
  )
}
