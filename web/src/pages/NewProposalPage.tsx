import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Alert, Spinner } from '../components/ui/feedback'
import { balanceOptions, fundOptions, membersOptions } from '../api/queries'
import { createProposal } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { parseZecToZat, formatZec, formatRubApprox } from '../lib/money'
import { proposalFormSchema } from '../lib/form-schemas'
import type { z } from 'zod'

type ProposalFormOutput = z.output<typeof proposalFormSchema>

const DURATIONS = [
  { label: '24 часа', hours: 24 },
  { label: '3 дня', hours: 72 },
  { label: '7 дней', hours: 168 },
] as const

const FEE_DEFAULT_ZAT = 10_000n // 0,0001 ZEC — как в макете «Комиссия (максимум)»

/** Экран «Отправить» — новая заявка на расход, разметка по макету. */
export function NewProposalPage() {
  const { fundId } = useParams({ from: '/funds/$fundId/proposals/new' })
  const navigate = useNavigate()
  const balanceQuery = useQuery(balanceOptions(fundId))
  const available = balanceQuery.data?.available_zat ?? '0'
  const fundQuery = useQuery(fundOptions(fundId))
  const membersQuery = useQuery(membersOptions(fundId))
  const signerCount = (membersQuery.data?.items ?? []).filter((m) => m.role !== 'restricted').length

  const form = useForm({
    resolver: zodResolver(proposalFormSchema),
    defaultValues: {
      amount: '',
      maxFee: '0.0001',
      recipient: '',
      purpose: '',
    },
  })
  const [durationHours, setDurationHours] = useState(24)
  const amount = form.watch('amount')
  const amountZat = parseZecToZat(amount || '0')
  const reserved = (amountZat ?? 0n) + FEE_DEFAULT_ZAT

  const mutation = useMutation({
    mutationFn: (values: ProposalFormOutput) =>
      createProposal(
        fundId,
        {
          kind: 'spend',
          amount_zat: parseZecToZat(values.amount)!.toString(),
          max_fee_zat: FEE_DEFAULT_ZAT.toString(),
          recipient: values.recipient,
          purpose: values.purpose,
          expires_at: new Date(Date.now() + durationHours * 3600 * 1000).toISOString(),
        },
        freshIdempotencyKey(),
      ),
    onSuccess: async (proposal) => {
      await queryClient.invalidateQueries({ queryKey: ['proposals', fundId] })
      void navigate({ to: '/funds/$fundId/proposals/$proposalId', params: { fundId, proposalId: proposal.id } })
    },
  })

  const fillAllBalance = () => {
    form.setValue('amount', formatZec(available, { trimTrailingZeros: true }).replaceAll('\u202F', ''))
  }

  return (
    <div>
      <div className="mb-6">
        <Link to="/funds/$fundId" params={{ fundId }} className="lnk mb-[14px]">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
            <path d="m15 6-6 6 6 6" />
          </svg>
          Назад
        </Link>
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">Отправить</h1>
        <p className="mut mt-1.5 text-[15px]">Создайте заявку, остальные участники проголосуют</p>
      </div>

      <div className="flex flex-wrap items-start gap-6">
        <form
          onSubmit={form.handleSubmit((values) => mutation.mutate(values))}
          className="card min-w-0 flex-[1_1_440px] !p-[30px]"
        >
          <h2 className="text-xl font-extrabold">Новая заявка на расход</h2>

          <div className="mt-5">
            <label className="l" htmlFor="recipient">
              Адрес получателя
            </label>
            <input id="recipient" className="f mono !text-[13px]" placeholder="utest1…" {...form.register('recipient')} />
            {form.formState.errors.recipient && <p className="mt-1 text-xs text-destructive">{form.formState.errors.recipient.message}</p>}
          </div>

          <div className="mt-5">
            <div className="row justify-between">
              <label className="l !mb-0" htmlFor="amount">
                Сумма, ZEC
              </label>
              <button type="button" onClick={fillAllBalance} className="lnk !text-[13px]">
                Весь баланс
              </button>
            </div>
            <input
              id="amount"
              className="f mt-1.5 !h-14 !text-[22px] font-extrabold"
              inputMode="decimal"
              placeholder="0,00"
              {...form.register('amount')}
            />
            {amountZat !== null && amountZat > 0n ? (
              <p className="mut mt-1.5 text-[13px]">{formatRubApprox(amountZat)}</p>
            ) : (
              (form.formState.errors.amount && <p className="mt-1 text-xs text-destructive">{form.formState.errors.amount.message}</p>)
            )}
          </div>

          <div className="mt-5">
            <label className="l" htmlFor="purpose">
              Комментарий
            </label>
            <input id="purpose" className="f" placeholder="Проживание (гостевой дом)" {...form.register('purpose')} />
            {form.formState.errors.purpose && <p className="mt-1 text-xs text-destructive">{form.formState.errors.purpose.message}</p>}
          </div>

          <div className="mt-5">
            <label className="l" htmlFor="duration">
              Голосование открыто
            </label>
            <select
              id="duration"
              className="f appearance-none"
              value={durationHours}
              onChange={(e) => setDurationHours(Number(e.target.value))}
            >
              {DURATIONS.map((d) => (
                <option key={d.hours} value={d.hours}>
                  {d.label}
                </option>
              ))}
            </select>
          </div>

          {mutation.isError && (
            <div className="mt-4">
              <Alert variant="destructive">{errorText(mutation.error)}</Alert>
            </div>
          )}
          <button type="submit" className="btn btn-bg mt-7 w-full !min-h-[52px] !text-base" disabled={mutation.isPending}>
            {mutation.isPending && <Spinner />}
            Создать заявку
          </button>
        </form>

        <aside className="flex w-full min-w-[280px] flex-col gap-[18px] lg:w-[360px] lg:flex-none">
          <div className="card">
            <h2 className="text-[18px] font-extrabold">Итог</h2>
            <div className="row sep justify-between py-3 text-[15px]">
              <span className="mut">Доступно</span>
              <b>{formatZec(available, { trimTrailingZeros: true })} ZEC</b>
            </div>
            <div className="row sep justify-between py-3 text-[15px]">
              <span className="mut">Сумма</span>
              <b>{formatZec(amountZat ?? 0n, { trimTrailingZeros: true })} ZEC</b>
            </div>
            <div className="row sep justify-between py-3 text-[15px]">
              <span className="mut">Комиссия (максимум)</span>
              <b>{formatZec(FEE_DEFAULT_ZAT, { trimTrailingZeros: true })} ZEC</b>
            </div>
            <div className="row justify-between pt-[14px] text-[18px] font-extrabold">
              <span>Будет зарезервировано</span>
              <span>{formatZec(reserved, { trimTrailingZeros: false })} ZEC</span>
            </div>
          </div>
          <div className="card" style={{ background: '#F0F9F3', borderColor: '#CDE6D5' }}>
            <div className="row gap-2.5 text-[16px] font-extrabold text-[#0F5C3A]">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <circle cx="9" cy="8" r="3.5" />
                <path d="M2 20c0-3.6 3-6 7-6s7 2.4 7 6M16 4.5a3.5 3.5 0 0 1 0 7M18 14c2.4.6 4 2.4 4 5" />
              </svg>
              {fundQuery.data ? `Нужно ${fundQuery.data.threshold} из ${signerCount} подписей` : 'Подписи участников'}
            </div>
            <p className="mt-2 text-[14px] leading-[1.55] text-[#35463C]">
              Сумма заморозится в фонде до решения. Если заявку отклонят или срок истечёт,
              деньги вернутся на доступный баланс.
            </p>
          </div>
        </aside>
      </div>
    </div>
  )
}
