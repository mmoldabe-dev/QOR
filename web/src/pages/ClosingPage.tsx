import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { Link, useParams } from '@tanstack/react-router'
import { AlertTriangle, Check, CheckCircle2, Lock } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { ApiError, errorText, isNotFound } from '../api/errors'
import { freshIdempotencyKey } from '../api/idempotency'
import { createClosingPayout, setPayoutAddress, startFundClosing } from '../api/mutations'
import { closingOptions, flattenPages, loansInfiniteOptions, payoutAddressOptions, potsInfiniteOptions, proposalsInfiniteOptions } from '../api/queries'
import { queryClient } from '../app/query-client'
import { PageHeader } from '../components/layout/PageHeader'
import { Amount } from '../components/money/Amount'
import { FundStatusBadge, ProposalStatusBadge } from '../components/status/StatusBadge'
import { Alert, Skeleton, Spinner } from '../components/ui/feedback'
import { Modal } from '../components/ui/modal'
import { DetailSkeleton, EmptyState, ErrorState, Loadable, Note } from '../components/ui/states'
import { DurationSelect, Field } from '../components/proposal/form-parts'
import { Avatar } from '../lib/avatars'
import { BLOCKER_META, buildClosingPayoutBody, closingPayoutFormSchema, closingStage, payoutAddressFormSchema, payoutTotals, type BlockerTarget, type ClosingPayoutFormValues } from '../lib/closing'
import { formatDateTime } from '../lib/dates'
import { zatToZecInput } from '../lib/money-forms'
import { useFundContext } from '../lib/use-fund-context'
import { cn } from '../lib/utils'
import type { components } from '../api/types.gen'
import { Pulse } from '../components/ui/motion'

type FundClosing = components['schemas']['FundClosing']

const STAGES = ['Фонд работает', 'Закрывается', 'Закрыт'] as const

function BlockerLink({ fundId, target, label }: { fundId: string; target: BlockerTarget; label?: string }) {
  if (!target || !label) return null
  const cls = 'lnk mt-1.5 !text-[13px]'
  if (target === 'loans') return <Link to="/funds/$fundId/loans" params={{ fundId }} className={cls}>{label}</Link>
  if (target === 'pots') return <Link to="/funds/$fundId/pots" params={{ fundId }} className={cls}>{label}</Link>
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
      <h2 className="text-xl font-extrabold">Мой адрес выплаты</h2>
      <p className="mut mt-1.5 text-[14px] leading-[1.55]">Сюда придёт ваша доля при закрытии фонда. Адрес тестовой сети Zcash; его можно менять, пока выплата не пошла на голосование.</p>
      {query.isPending && <Skeleton className="mt-4 h-12" />}
      {query.isError && !notSet && <div className="mt-4"><ErrorState error={query.error} onRetry={() => void query.refetch()} /></div>}
      {notSet && <div className="mt-4"><Alert>Адрес выплаты ещё не задан: без него вы не получите долю.</Alert></div>}
      {query.data && (
        <div className="mt-4 flex items-center gap-2 rounded-[14px] bg-[#F4F7F4] px-4 py-3">
          <Check className="size-5 flex-none text-[#13804A]" strokeWidth={2.4} />
          <span className="mono min-w-0 break-all text-[13px]" data-testid="payout-address">{query.data.address}</span>
        </div>
      )}
      {locked ? (
        <div className="mt-4"><Note>Фонд закрыт: адрес изменить нельзя.</Note></div>
      ) : (
        !query.isPending && (query.isSuccess || notSet) && (
          <form onSubmit={(e) => void form.handleSubmit((v) => mutation.mutate(v))(e)} noValidate className="mt-4">
            <label className="l" htmlFor="payout-input">{query.data ? 'Новый адрес' : 'Адрес'}</label>
            <div className="flex flex-wrap gap-2.5">
              <input id="payout-input" className="f mono min-w-0 flex-[1_1_240px] !text-[13px]" placeholder="utest1…" autoComplete="off" {...form.register('address')} />
              <button type="submit" className="btn btn-bg" disabled={mutation.isPending}>
                {mutation.isPending && <Spinner className="text-white" />}
                Сохранить
              </button>
            </div>
            {form.formState.errors.address && <p role="alert" className="shake mt-1 text-xs text-destructive">{form.formState.errors.address.message}</p>}
            {mutation.isError && <div className="mt-3"><Alert variant="destructive">{serverInvalid ? 'Некорректный адрес Zcash testnet' : errorText(mutation.error)}</Alert></div>}
          </form>
        )
      )}
    </section>
  )
}

/** Что проверить перед началом закрытия: копилки и займы. Сервер проверяет то же и вернёт closing_blocked. */
function PreflightCard({ fundId }: { fundId: string }) {
  const pots = useInfiniteQuery(potsInfiniteOptions(fundId))
  const loans = useInfiniteQuery(loansInfiniteOptions(fundId))
  const openPots = flattenPages(pots.data).filter((p) => p.status === 'active').length
  const openLoans = flattenPages(loans.data).filter((l) => l.status === 'active').length
  if (!pots.isSuccess || !loans.isSuccess) return null
  const items: { ok: boolean; title: string; target: BlockerTarget; text: string; linkLabel?: string }[] = [
    { ok: openPots === 0, title: openPots === 0 ? 'Копилки закрыты' : `Открытых копилок: ${openPots}`, target: 'pots', text: BLOCKER_META.pots_not_empty.text, linkLabel: BLOCKER_META.pots_not_empty.linkLabel },
    { ok: openLoans === 0, title: openLoans === 0 ? 'Займов с остатком нет' : `Действующих займов: ${openLoans}`, target: 'loans', text: BLOCKER_META.loans_outstanding.text, linkLabel: BLOCKER_META.loans_outstanding.linkLabel },
  ]
  return (
    <section className="card">
      <h2 className="text-xl font-extrabold">Перед закрытием</h2>
      <ul className="mt-3 list-none space-y-3 p-0">
        {items.map((item) => (
          <li key={item.title} className="flex gap-3">
            {item.ok ? <CheckCircle2 className="mt-0.5 size-5 flex-none text-[#13804A]" strokeWidth={1.8} /> : <AlertTriangle className="mt-0.5 size-5 flex-none text-[#B54708]" strokeWidth={1.8} />}
            <div>
              <p className="font-bold">{item.title}</p>
              {!item.ok && (
                <>
                  <p className="mut text-[14px]">{item.text}</p>
                  <BlockerLink fundId={fundId} target={item.target} label={item.linkLabel} />
                </>
              )}
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}

function PayoutPreview({ fundId, closing, isOwner }: { fundId: string; closing: FundClosing; isOwner: boolean }) {
  const { nameOf, myMember } = useFundContext(fundId)
  const proposals = useInfiniteQuery(proposalsInfiniteOptions(fundId))
  const payoutProposal = flattenPages(proposals.data).find((p) => p.kind === 'closing' && p.status !== 'cancelled' && p.status !== 'rejected' && p.status !== 'expired' && p.status !== 'failed')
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

  return (
    <>
      {blocked && (
        <section className="card enter" style={{ background: '#FFF6EF', borderColor: '#F6DFCF' }}>
          <h2 className="text-xl font-extrabold">Что мешает выплате</h2>
          <ul className="mt-3 list-none space-y-3 p-0">
            {closing.blockers.map((code) => {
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
      )}

      <section className="card !p-0">
        <div className="px-5 pb-3 pt-5 md:px-6">
          <h2 className="text-xl font-extrabold">Расчёт выплат</h2>
          <p className="mut mt-1 text-[14px]">
            Пул <Amount zat={closing.pool_zat} className="font-extrabold text-[#14231C]" /> (свободный остаток минус комиссия до <Amount zat={closing.max_fee_zat} size="md" />) делится пропорционально чистым вкладам.
          </p>
        </div>
        {closing.payouts.length === 0 ? (
          <div className="px-5 pb-5"><EmptyState title="Выплачивать нечего" text="Свободный остаток не больше комиссии выплаты." /></div>
        ) : (
          <>
            <div className="hidden overflow-x-auto md:block">
              <table className="w-full min-w-[640px] border-collapse text-left text-[14px]">
                <thead>
                  <tr className="text-[13px] text-[#5B6B62]">
                    <th scope="col" className="px-6 py-3 font-bold">Участник</th>
                    <th scope="col" className="px-3 py-3 text-right font-bold">Чистый вклад</th>
                    <th scope="col" className="px-3 py-3 text-right font-bold">К выплате</th>
                    <th scope="col" className="px-6 py-3 font-bold">Адрес</th>
                  </tr>
                </thead>
                <tbody className="stagger-fade">
                  {closing.payouts.map((p) => (
                    <tr key={p.member_id} className="border-t border-[#EAF0EB]">
                      <th scope="row" className="px-6 py-3 font-bold">
                        <span className="flex items-center gap-3"><Avatar name={nameOf(p.member_id)} size="sm" />{nameOf(p.member_id)}{p.member_id === myMember?.id && <span className="mut text-[12px] font-semibold">вы</span>}</span>
                      </th>
                      <td className="px-3 py-3 text-right"><Amount zat={p.net_zat} /></td>
                      <td className="px-3 py-3 text-right font-extrabold"><Amount zat={p.payout_zat} /></td>
                      <td className="px-6 py-3">
                        {p.address ? <span className="mono break-all text-[12px]">{p.address}</span> : BigInt(p.payout_zat) > 0n ? <span className="pill pill-warn">адрес не задан</span> : <span className="mut">не требуется</span>}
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
                  <p className="mut mt-1 text-[13px]">Чистый вклад <Amount zat={p.net_zat} size="sm" /></p>
                  <p className="mt-1 break-all text-[12px]">{p.address ? <span className="mono">{p.address}</span> : BigInt(p.payout_zat) > 0n ? <span className="pill pill-warn">адрес не задан</span> : null}</p>
                </div>
              ))}
            </div>
            <div className="sep row flex-wrap justify-between px-5 py-4 text-[14px] md:px-6">
              <span className="mut">Получателей: {recipients}</span>
              <span>Всего к выплате: <Amount zat={total} className="font-extrabold" /></span>
            </div>
          </>
        )}
      </section>

      {payoutProposal ? (
        <section className="card">
          <h2 className="text-xl font-extrabold">Заявка на выплату</h2>
          <div className="row mt-3 flex-wrap">
            <ProposalStatusBadge status={payoutProposal.status} />
            <span className="mut text-[14px]">Голоса <Pulse value={payoutProposal.votes.approvals}>{payoutProposal.votes.approvals}</Pulse> из {payoutProposal.votes.threshold}</span>
            <Link to="/funds/$fundId/proposals/$proposalId" params={{ fundId, proposalId: payoutProposal.id }} className="btn btn-bg ml-auto">Открыть заявку</Link>
          </div>
          <p className="mut mt-3 text-[14px]">Участники голосуют и подписывают общий перевод. После подтверждения сетью фонд станет закрытым.</p>
        </section>
      ) : isOwner ? (
        <section className="card">
          <h2 className="text-xl font-extrabold">Создать заявку на выплату</h2>
          <p className="mut mt-1.5 text-[14px] leading-[1.55]">Одна транзакция с выходами по всем участникам с положительной долей. Дальше обычное голосование порога и подпись.</p>
          {blocked && <div className="mt-3"><Note tone="warn">Сначала устраните препятствия выше: сервер не создаст заявку.</Note></div>}
          <form onSubmit={(e) => void form.handleSubmit(() => createMutation.mutate())(e)} noValidate>
            <Field id="closing-fee" label="Лимит комиссии, ZEC" error={form.formState.errors.maxFee?.message} hint="Предложено сервером. Если изменить, сервер пересчитает доли под новую комиссию.">
              <input id="closing-fee" className="f" inputMode="decimal" {...form.register('maxFee')} />
            </Field>
            <DurationSelect id="closing-hours" registration={form.register('hours')} />
            {createMutation.isError && <div className="mt-4"><Alert variant="destructive">{errorText(createMutation.error)}</Alert></div>}
            <button type="submit" className="btn btn-bg mt-5" disabled={createMutation.isPending || blocked}>
              {createMutation.isPending && <Spinner className="text-white" />}
              Создать заявку на выплату
            </button>
          </form>
        </section>
      ) : (
        <Note>Заявку на выплату создаёт владелец фонда. Когда она появится, здесь будет ссылка на голосование.</Note>
      )}
    </>
  )
}

/** Закрытие временного фонда: состояние, препятствия, адрес выплаты, расчёт и заявка на выплату. */
export function ClosingPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/closing' })
  const { fund, fundQuery, role } = useFundContext(fundId)
  const isOwner = role === 'owner'
  const status = fund?.status
  const closingQuery = useQuery({ ...closingOptions(fundId), enabled: status === 'closing', retry: false })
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
  if (fund.type !== 'temporary') {
    return (
      <div>
        <PageHeader title="Закрытие фонда" />
        <Note>Закрытие с выплатой долей доступно только временным фондам. «{fund.name}» работает без срока.</Note>
      </div>
    )
  }

  return (
    <div className="stagger space-y-6">
      <PageHeader
        title="Закрытие фонда"
        badges={<FundStatusBadge status={fund.status} />}
        subtitle={fund.ends_at ? `Срок фонда: до ${formatDateTime(fund.ends_at)}` : 'Срок фонда не задан'}
      />

      <section className="card !p-[22px_26px]">
        <Stages stage={closingStage(fund.status)} />
        {fund.status === 'active' && (
          <p className="mut mt-4 text-[14px] leading-[1.55]">
            Закрытие переводит фонд в режим выплаты: открытые заявки на голосовании отменяются, новые не принимаются. Затем владелец создаёт заявку на выплату, участники голосуют и подписывают, и каждый получает долю по чистому вкладу. {fund.ends_at && 'Когда наступит срок фонда, закрытие начнётся автоматически.'}
          </p>
        )}
      </section>

      {fund.status === 'closed' && (
        <div role="status" className="row rounded-[20px] border border-[#CDE6D5] bg-[#F0F9F3] px-5 py-4 text-[#0F5C3A]">
          <Lock className="size-6 flex-none" strokeWidth={1.8} />
          <div>
            <p className="text-[17px] font-extrabold">Фонд закрыт</p>
            <p className="text-[14px]">Деньги выплачены участникам. Фонд доступен только для чтения: заявки, пополнения и переводы отключены.</p>
          </div>
        </div>
      )}

      {fund.status === 'active' && (
        <>
          <PreflightCard fundId={fundId} />
          <section className="card">
            <h2 className="text-xl font-extrabold">Начать закрытие</h2>
            {isOwner ? (
              <>
                <p className="mut mt-1.5 text-[14px]">Доступно владельцу. Действие нельзя отменить.</p>
                <button type="button" className="btn btn-danger mt-4" onClick={() => setConfirming(true)}>Начать закрытие</button>
              </>
            ) : (
              <p className="mut mt-1.5 text-[14px]">Начать закрытие может только владелец фонда.</p>
            )}
          </section>
        </>
      )}

      {fund.status === 'closing' && (
        <>
          <Loadable pending={closingQuery.isPending} skeleton={<Skeleton className="h-48 rounded-[20px]" />}>
            {() => (
              <>
                {closingQuery.isError && <ErrorState error={closingQuery.error} onRetry={() => void closingQuery.refetch()} />}
                {closingQuery.data && <PayoutPreview fundId={fundId} closing={closingQuery.data} isOwner={isOwner} />}
              </>
            )}
          </Loadable>
        </>
      )}

      {(fund.status === 'active' || fund.status === 'closing' || fund.status === 'closed') && <PayoutAddressCard fundId={fundId} locked={fund.status === 'closed'} />}

      <Modal open={confirming} onClose={() => setConfirming(false)} title="Начать закрытие фонда?">
        <ul className="list-disc space-y-1.5 pl-5 text-[15px] leading-[1.55]">
          <li>Заявки на голосовании будут отменены, новые не принимаются.</li>
          <li>Копилки должны быть пусты и закрыты, займы возвращены или списаны.</li>
          <li>Дальше фонд распределяется по чистым вкладам: потребуется голосование и подпись.</li>
        </ul>
        {startMutation.isError && <div className="mt-4"><Alert variant="destructive">{errorText(startMutation.error)}</Alert></div>}
        <div className="mt-6 flex flex-wrap justify-end gap-2.5">
          <button type="button" className="btn btn-bo" onClick={() => setConfirming(false)}>Отмена</button>
          <button type="button" className="btn btn-danger" disabled={startMutation.isPending} onClick={() => startMutation.mutate()}>
            {startMutation.isPending && <Spinner className="text-white" />}
            Начать закрытие
          </button>
        </div>
      </Modal>
    </div>
  )
}
