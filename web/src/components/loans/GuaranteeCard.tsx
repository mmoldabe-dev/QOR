import { translate } from '../../i18n/translate'
import { FormMoneyInput } from '../money/MoneyInput'
import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { Lock } from 'lucide-react'
import { errorText } from '../../api/errors'
import { freshIdempotencyKey } from '../../api/idempotency'
import { createLoanGuarantee } from '../../api/mutations'
import { contributionsOptions, flattenPages, loanGuaranteesInfiniteOptions } from '../../api/queries'
import { queryClient } from '../../app/query-client'
import { formatDateTime } from '../../lib/dates'
import { guaranteeFormSchema, guaranteeRoom, type GuaranteeFormValues } from '../../lib/loans'
import { zatToZecInput } from '../../lib/money-forms'
import { parseZecToZat } from '../../lib/money'
import type { components } from '../../api/types.gen'
import { Amount } from '../money/Amount'
import { GuaranteeStatusBadge } from '../status/StatusBadge'
import { Alert, Spinner } from '../ui/feedback'
import { EmptyState, ErrorState, ListSkeleton, Note } from '../ui/states'
import { cn } from '../../lib/utils'
import { useFreshKeys } from '../../lib/motion/hooks'

type Loan = components['schemas']['Loan']

/** Гарантии по займу: список, форма «Дать гарантию» и объяснение блокировки денег. */
export function GuaranteeCard({ loan, fundId, myMemberId, canGuarantee, nameOf }: { loan: Loan; fundId: string; myMemberId?: string; canGuarantee: boolean; nameOf: (id: string) => string }) {
  const query = useInfiniteQuery(loanGuaranteesInfiniteOptions(loan.id))
  const contributions = useQuery({ ...contributionsOptions(fundId), enabled: canGuarantee })
  const guarantees = flattenPages(query.data)
  const fresh = useFreshKeys(guarantees.map((g) => g.id), 'head', query.isSuccess)
  const myEquity = contributions.data?.items.find((c) => c.member_id === myMemberId)?.net_zat
  const room = guaranteeRoom(loan.outstanding_zat, guarantees)
  const form = useForm<GuaranteeFormValues>({ resolver: zodResolver(guaranteeFormSchema), defaultValues: { amount: '' } })
  const mutation = useMutation({
    mutationFn: () => {
      const amount = parseZecToZat(form.getValues('amount'))
      if (amount === null) throw new Error(translate("Некорректная сумма"))
      return createLoanGuarantee(loan.id, { amount_zat: amount.toString() }, freshIdempotencyKey())
    },
    onSuccess: async () => {
      form.reset({ amount: '' })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['loanGuarantees', loan.id] }),
        queryClient.invalidateQueries({ queryKey: ['balance', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['contributions', fundId] }),
      ])
    },
  })
  const isBorrower = myMemberId === loan.borrower_member_id
  const active = loan.status === 'active'

  return (
    <section className="card">
      <h2 className="text-xl font-extrabold">{translate("Гарантии")}</h2>
      <div className="mt-3 flex gap-3 rounded-[16px] border border-[#CDE6D5] bg-[#F0F9F3] px-4 py-3 text-[14px] leading-[1.55] text-[#35463C]">
        <Lock className="mt-0.5 size-[18px] flex-none text-[#13683A]" strokeWidth={1.8} />
        <span>{translate("Поручитель блокирует часть своих денег внутри фонда. Они остаются в фонде, но не участвуют в выплате при закрытии. Когда заём возвращён, залог снимается; если долг списан, залог идёт на покрытие потери.")}</span>
      </div>

      {query.isPending && <div className="mt-3"><ListSkeleton rows={1} className="h-12" /></div>}
      {query.isError && <div className="mt-3"><ErrorState error={query.error} onRetry={() => void query.refetch()} /></div>}
      {query.isSuccess && guarantees.length === 0 && <div className="mt-3"><EmptyState title={translate("Гарантий нет")} text={translate("Участники могут поручиться за заём своим вкладом.")} /></div>}
      <div className="stagger-fade mt-2">
        {guarantees.map((g) => (
          <div key={g.id} className={cn('row sep flex-wrap py-3', fresh.has(g.id) && 'flash')}>
            <div className="min-w-0 flex-[1_1_160px]">
              <div className="font-bold">{nameOf(g.guarantor_member_id)}</div>
              <div className="mut text-[13px]">{formatDateTime(g.created_at)}</div>
            </div>
            <div className="text-right">
              <Amount zat={g.amount_zat} className="font-extrabold" />
              {BigInt(g.covered_zat) > 0n && <div className="mut text-[13px]">{translate("покрыто ")}<Amount fiat="inline" zat={g.covered_zat} size="sm" /></div>}
            </div>
            <GuaranteeStatusBadge status={g.status} />
          </div>
        ))}
      </div>
      {query.hasNextPage && (
        <button type="button" className="btn btn-bo mt-3" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>{translate("Показать ещё")}</button>
      )}

      {active && (
        <div className="sep mt-4 pt-4">
          <h3 className="text-base font-extrabold">{translate("Дать гарантию")}</h3>
          {isBorrower ? (
            <div className="mt-3"><Note>{translate("Заёмщик не может поручиться за свой заём.")}</Note></div>
          ) : !canGuarantee ? (
            <div className="mt-3"><Note>{translate("Гарантию могут дать участники активного фонда, кроме ограниченных.")}</Note></div>
          ) : (
            <form onSubmit={(e) => void form.handleSubmit(() => mutation.mutate())(e)} noValidate className="mt-3">
              <div className="row justify-between">
                <label className="l !mb-0" htmlFor="guarantee-amount">{translate("Сумма гарантии")}</label>
                <button type="button" className="lnk !text-[13px]" onClick={() => form.setValue('amount', zatToZecInput(room), { shouldValidate: true })}>{translate("Весь остаток под гарантии")}</button>
              </div>
              <FormMoneyInput id="guarantee-amount" control={form.control} name="amount" className="mt-1.5" placeholder="0,00" />
              {form.formState.errors.amount ? (
                <p role="alert" className="shake mt-1 text-xs text-destructive">{form.formState.errors.amount.message}</p>
              ) : (
                <p className="mut mt-1.5 text-[13px]">{translate("Свободно под гарантии: ")}<Amount fiat="inline" zat={room} size="sm" />
                  {myEquity !== undefined && (
                    <>
                      {' '}{translate("· ваш чистый вклад: ")}<Amount fiat="inline" zat={myEquity} size="sm" />
                    </>
                  )}
                </p>
              )}
              {mutation.isError && (
                <div className="mt-4">
                  <Alert variant="destructive">{errorText(mutation.error)}</Alert>
                </div>
              )}
              <button type="submit" className="btn btn-bg mt-4 w-full sm:w-auto" disabled={mutation.isPending}>
                {mutation.isPending && <Spinner className="text-white" />}{translate("Дать гарантию")}</button>
            </form>
          )}
        </div>
      )}
    </section>
  )
}
