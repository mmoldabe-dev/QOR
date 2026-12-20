import { translate } from '../../i18n/translate'
import { FormMoneyInput } from '../money/MoneyInput'
import { useInfiniteQuery, useMutation } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useState } from 'react'
import { ExternalLink } from 'lucide-react'
import { ApiError, errorText } from '../../api/errors'
import { freshIdempotencyKey } from '../../api/idempotency'
import { recordLoanRepayment } from '../../api/mutations'
import { flattenPages, loanRepaymentsInfiniteOptions, transactionsInfiniteOptions } from '../../api/queries'
import { queryClient } from '../../app/query-client'
import { explorerTxUrl, formatDateTime, shortTxid } from '../../lib/dates'
import { attributableDeposits, buildRepaymentBody, minZat, repaymentFormSchema, type AttributableDeposit, type RepaymentFormValues } from '../../lib/loans'
import { zatToZecInput } from '../../lib/money-forms'
import { cn } from '../../lib/utils'
import type { components } from '../../api/types.gen'
import { Amount } from '../money/Amount'
import { Alert, Spinner } from '../ui/feedback'
import { EmptyState, ErrorState, ListSkeleton, Note } from '../ui/states'
import { useFreshKeys } from '../../lib/motion/hooks'

type Loan = components['schemas']['Loan']

const REPAYMENT_ERROR_HINTS: Record<string, string> = {
  deposit_already_attributed: translate("Эта сумма пополнения уже засчитана: в возвраты этого или другого займа. Выберите другое пополнение или уменьшите сумму."),
  deposit_not_from_borrower: translate("Пополнение пришло не на адрес заёмщика. Заёмщик должен пополнить фонд со своего адреса пополнения."),
  deposit_not_found: translate("Пополнение с таким txid и номером выхода не найдено на адресе заёмщика."),
  deposit_not_confirmed: translate("Пополнение ещё не подтверждено сетью. Повторите после подтверждения."),
}

function RepaymentError({ error }: { error: unknown }) {
  const code = error instanceof ApiError ? error.code : ''
  return (
    <div className="mt-4">
      <Alert variant="destructive">
        {errorText(error)}
        {REPAYMENT_ERROR_HINTS[code] && <span className="mt-1 block">{REPAYMENT_ERROR_HINTS[code]}</span>}
      </Alert>
    </div>
  )
}

/** Форма «Засчитать возврат»: выбор своего пополнения заёмщика или ручной ввод txid. */
function RepaymentForm({ loan, fundId, repayments, isBorrower }: { loan: Loan; fundId: string; repayments: components['schemas']['LoanRepayment'][]; isBorrower: boolean }) {
  const txQuery = useInfiniteQuery(transactionsInfiniteOptions(fundId))
  const deposits = attributableDeposits(flattenPages(txQuery.data), repayments).filter((d) => d.remainingZat > 0n)
  const ownDeposits = isBorrower ? deposits : []
  const [manual, setManual] = useState(false)
  const outstanding = BigInt(loan.outstanding_zat)
  const form = useForm<RepaymentFormValues>({ resolver: zodResolver(repaymentFormSchema), defaultValues: { txid: '', outputIndex: '0', amount: '' } })
  const errors = form.formState.errors
  const txid = form.watch('txid')
  const showManual = manual || ownDeposits.length === 0

  const mutation = useMutation({
    mutationFn: () => recordLoanRepayment(loan.id, buildRepaymentBody(form.getValues()), freshIdempotencyKey()),
    onSuccess: async () => {
      form.reset({ txid: '', outputIndex: '0', amount: '' })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['loan', loan.id] }),
        queryClient.invalidateQueries({ queryKey: ['loanRepayments', loan.id] }),
        queryClient.invalidateQueries({ queryKey: ['loans', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['balance', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['contributions', fundId] }),
      ])
    },
  })

  const pick = (d: AttributableDeposit) => {
    form.setValue('txid', d.txid, { shouldValidate: true })
    form.setValue('outputIndex', '0')
    form.setValue('amount', zatToZecInput(minZat(d.remainingZat, outstanding)), { shouldValidate: true })
  }

  return (
    <form onSubmit={(e) => void form.handleSubmit(() => mutation.mutate())(e)} noValidate className="mt-4">
      <p className="mut text-[14px] leading-[1.55]">{translate("Заёмщик возвращает долг пополнением фонда со своего адреса пополнения. Здесь это пополнение засчитывается в погашение: деньги уже в свободном остатке, меняется только учёт займа.")}</p>

      {txQuery.isPending && isBorrower && <div className="mt-3"><ListSkeleton rows={1} className="h-14" /></div>}
      {ownDeposits.length > 0 && (
        <fieldset className="mt-4">
          <legend className="l">{translate("Подтверждённые пополнения заёмщика")}</legend>
          <div className="space-y-2">
            {ownDeposits.map((d) => (
              <button
                key={d.txid}
                type="button"
                role="radio"
                aria-checked={txid === d.txid && !manual}
                onClick={() => {
                  setManual(false)
                  pick(d)
                }}
                className={cn('flex w-full flex-wrap items-center gap-x-3 gap-y-1 rounded-[14px] border px-4 py-3 text-left transition-colors', txid === d.txid && !manual ? 'border-[#13804A] bg-[#F0F9F3]' : 'border-[#CFD9D2] bg-white hover:bg-[#F7FAF8]')}
              >
                <span className="mono text-[13px]">{shortTxid(d.txid)}</span>
                <span className="mut text-[13px]">{formatDateTime(d.detectedAt)}</span>
                <span className="ml-auto text-[14px]">{translate("доступно ")}<Amount fiat="inline" zat={d.remainingZat} size="md" className="font-extrabold" />
                  {d.usedZat > 0n && <span className="mut">{translate(" из ")}<Amount zat={d.depositZat} fiat="inline" /></span>}
                </span>
              </button>
            ))}
          </div>
        </fieldset>
      )}
      {txQuery.isSuccess && isBorrower && ownDeposits.length === 0 && (
        <p className="mut mt-3 text-[13px]">{translate("Подтверждённых пополнений на вашем адресе без зачёта нет. Пополните фонд со своего адреса или введите txid вручную.")}</p>
      )}
      {!isBorrower && <p className="mut mt-3 text-[13px]">{translate("Пополнения заёмщика видит только он сам. Попросите его прислать txid или введите его ниже.")}</p>}
      {ownDeposits.length > 0 && (
        <button type="button" className="lnk mt-3 !text-[13px]" onClick={() => setManual((m) => !m)}>
          {manual ? translate("Выбрать из списка") : translate("Указать txid вручную")}
        </button>
      )}

      {showManual && (
        <div className="mt-4 grid gap-4 sm:grid-cols-[1fr_120px]">
          <div>
            <label className="l" htmlFor="repay-txid">{translate("Txid пополнения")}</label>
            <input id="repay-txid" className="f mono !text-[13px]" autoComplete="off" {...form.register('txid')} />
            {errors.txid && <p role="alert" className="shake mt-1 text-xs text-destructive">{errors.txid.message}</p>}
          </div>
          <div>
            <label className="l" htmlFor="repay-index">{translate("Выход")}</label>
            <input id="repay-index" className="f" inputMode="numeric" {...form.register('outputIndex')} />
            {errors.outputIndex && <p role="alert" className="shake mt-1 text-xs text-destructive">{errors.outputIndex.message}</p>}
          </div>
        </div>
      )}

      <div className="mt-4">
        <div className="row justify-between">
          <label className="l !mb-0" htmlFor="repay-amount">{translate("Сумма возврата")}</label>
          <button type="button" className="lnk !text-[13px]" onClick={() => form.setValue('amount', zatToZecInput(outstanding), { shouldValidate: true })}>{translate("Весь остаток")}</button>
        </div>
        <FormMoneyInput id="repay-amount" control={form.control} name="amount" className="mt-1.5" placeholder="0,00" />
        {errors.amount ? <p role="alert" className="shake mt-1 text-xs text-destructive">{errors.amount.message}</p> : <p className="mut mt-1.5 text-[13px]">{translate("Не больше остатка долга: ")}<Amount zat={loan.outstanding_zat} size="sm" /></p>}
      </div>

      {mutation.isError && <RepaymentError error={mutation.error} />}
      <button type="submit" className="btn btn-bg mt-5 w-full sm:w-auto" disabled={mutation.isPending}>
        {mutation.isPending && <Spinner className="text-white" />}{translate("Засчитать возврат")}</button>
    </form>
  )
}

/** Возвраты по займу: список и (для owner/admin/заёмщика) форма зачёта. */
export function RepaymentCard({ loan, fundId, canRecord, isBorrower }: { loan: Loan; fundId: string; canRecord: boolean; isBorrower: boolean }) {
  const query = useInfiniteQuery(loanRepaymentsInfiniteOptions(loan.id))
  const repayments = flattenPages(query.data)
  const fresh = useFreshKeys(repayments.map((r) => r.id), 'head', query.isSuccess)
  return (
    <section className="card">
      <h2 className="text-xl font-extrabold">{translate("Возвраты")}</h2>
      {query.isPending && <div className="mt-3"><ListSkeleton rows={2} className="h-12" /></div>}
      {query.isError && <div className="mt-3"><ErrorState error={query.error} onRetry={() => void query.refetch()} /></div>}
      {query.isSuccess && repayments.length === 0 && <div className="mt-3"><EmptyState title={translate("Возвратов пока нет")} text={translate("Когда заёмщик вернёт деньги, их можно засчитать ниже.")} /></div>}
      <div className="stagger-fade mt-2">
        {repayments.map((r) => (
          <div key={r.id} className={cn('row sep flex-wrap py-3', fresh.has(r.id) && 'flash')}>
            <div className="min-w-0 flex-[1_1_180px]">
              <Amount zat={r.amount_zat} className="font-extrabold" />
              <div className="mut text-[13px]">{formatDateTime(r.created_at)}</div>
            </div>
            <a href={explorerTxUrl(r.txid)} target="_blank" rel="noreferrer" className="mono text-[12px] text-[#5B6B62] hover:text-[#13683A]">
              {shortTxid(r.txid)}:{r.output_index}
              <ExternalLink className="ml-1 inline size-3" />
            </a>
          </div>
        ))}
      </div>
      {query.hasNextPage && (
        <button type="button" className="btn btn-bo mt-3" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
          {query.isFetchingNextPage && <Spinner />}{translate("Показать ещё")}</button>
      )}
      {loan.status === 'active' && (
        <div className="sep mt-4 pt-4">
          <h3 className="text-base font-extrabold">{translate("Засчитать возврат")}</h3>
          {canRecord ? (
            <RepaymentForm loan={loan} fundId={fundId} repayments={repayments} isBorrower={isBorrower} />
          ) : (
            <div className="mt-3">
              <Note>{translate("Засчитывать возвраты могут владелец, администраторы и сам заёмщик.")}</Note>
            </div>
          )}
        </div>
      )}
    </section>
  )
}
