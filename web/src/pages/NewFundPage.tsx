import { translate } from '../i18n/translate'
import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Alert, Spinner } from '../components/ui/feedback'
import { Pulse } from '../components/ui/motion'
import { createFund } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { createFundFormSchema, localToIso } from '../lib/form-schemas'
import type { components } from '../api/types.gen'
import { cn } from '../lib/utils'

type FundType = components['schemas']['FundType']

const FUND_TYPES: { value: FundType; title: string; hint: string }[] = [
  { value: 'permanent', title: translate("Постоянный"), hint: translate("Без даты окончания") },
  { value: 'temporary', title: translate("Временный"), hint: translate("Закрывается в указанный день") },
  { value: 'family', title: translate("Семейный"), hint: translate("Для родных и близких") },
]

/** Экран «Новый фонд» — разметка по макету: тип-карточки, степпер порога, aside «Что будет дальше». */
export function NewFundPage() {
  const navigate = useNavigate()
  const form = useForm({
    resolver: zodResolver(createFundFormSchema),
    defaultValues: { name: '', type: 'permanent' as FundType, threshold: 2, endsAt: '' },
  })
  const type = form.watch('type')

  const mutation = useMutation({
    mutationFn: (values: { name: string; type: FundType; threshold: number; endsAt: string }) =>
      createFund(
        {
          name: values.name,
          type: values.type,
          threshold: values.threshold,
          ends_at: values.type === 'temporary' ? localToIso(values.endsAt ?? '') : undefined,
        },
        freshIdempotencyKey(),
      ),
    onSuccess: async (fund) => {
      await queryClient.invalidateQueries({ queryKey: ['funds'] })
      void navigate({ to: '/funds/$fundId', params: { fundId: fund.id } })
    },
  })

  const setThreshold = (delta: number) => {
    const current = Number(form.getValues('threshold')) || 2
    form.setValue('threshold', Math.max(2, current + delta))
  }

  return (
    <div className="stagger">
      <div className="mb-6">
        <Link to="/funds" className="lnk mb-[14px]">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
            <path d="m15 6-6 6 6 6" />
          </svg>{translate("Фонды")}</Link>
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">{translate("Новый фонд")}</h1>
        <p className="mut mt-1.5 text-[15px]">{translate("Название, тип и порог подписей")}</p>
      </div>

      <div className="stagger no-enter flex flex-wrap items-start gap-6">
        <form
          onSubmit={form.handleSubmit((values) => mutation.mutate(values as { name: string; type: FundType; threshold: number; endsAt: string }))}
          className="card min-w-0 flex-[1_1_440px] !p-[30px]"
        >
          <h2 className="text-xl font-extrabold">{translate("Параметры")}</h2>

          <div className="mt-5">
            <label className="l" htmlFor="name">{translate("Название")}</label>
            <input id="name" className="f" placeholder={translate("Бурабай")} {...form.register('name')} />
            {form.formState.errors.name && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.name.message}</p>}
          </div>

          <div className="mt-5">
            <span className="l">{translate("Тип фонда")}</span>
            <div className="flex flex-wrap gap-2.5">
              {FUND_TYPES.map((option) => {
                const selected = type === option.value
                return (
                  <button
                    key={option.value}
                    type="button"
                    onClick={() => form.setValue('type', option.value)}
                    className={cn(
                      'flex min-w-0 flex-[1_1_150px] flex-col justify-start rounded-2xl p-[14px_16px] text-left transition-[background-color,border-color,scale] duration-150 active:scale-[0.99]',
                      selected ? 'border-2 border-[#13804A] bg-[#F0F9F3]' : 'border border-[#CFD9D2] bg-white',
                    )}
                  >
                    <div className="row gap-2.5 text-[15px] font-extrabold">
                      <span
                        className={cn(
                          'grid size-6 place-items-center rounded-full border-2 transition-colors duration-150',
                          selected ? 'border-[#13804A]' : 'border-[#A9B8AE]',
                        )}
                      >
                        <span className={cn('size-2.5 rounded-full bg-[#13804A] transition-transform duration-150', selected ? 'scale-100' : 'scale-0')} />
                      </span>
                      {option.title}
                    </div>
                    <p className="mut mt-1.5 text-[13px] leading-[1.4]">{option.hint}</p>
                  </button>
                )
              })}
            </div>
          </div>

          <div className="mt-5">
            <span className="l">{translate("Порог подписей")}</span>
            <div className="row gap-3">
              <button
                type="button"
                aria-label={translate("Меньше")}
                onClick={() => setThreshold(-1)}
                className="grid size-[50px] place-items-center rounded-[14px] border border-[#CFD9D2] bg-white transition-transform duration-150 active:scale-95"
              >
                <b className="mt-[-2px] text-[22px]">−</b>
              </button>
              <span className="grid h-[50px] min-w-[66px] place-items-center rounded-[14px] border border-[#BFE0CB] bg-[#F0F9F3] px-3 text-[22px] font-extrabold">
                <Pulse value={Number(form.watch('threshold'))}>{Number(form.watch('threshold'))}</Pulse>
              </span>
              <button
                type="button"
                aria-label={translate("Больше")}
                onClick={() => setThreshold(1)}
                className="grid size-[50px] place-items-center rounded-[14px] border border-[#CFD9D2] bg-white transition-transform duration-150 active:scale-95"
              >
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                  <path d="M12 5v14M5 12h14" />
                </svg>
              </button>
            </div>
            <p className="mut mt-2 text-[13px]">{translate("Минимум 2. Столько подписей нужно для каждого платежа.")}</p>
            {form.formState.errors.threshold && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.threshold.message}</p>}
          </div>

          <div className={cn('mt-5 transition-opacity duration-200', type !== 'temporary' && 'opacity-60')}>
            <label className="l" htmlFor="endsAt">{translate("Дата окончания")}</label>
            <input
              id="endsAt"
              type={type === 'temporary' ? 'datetime-local' : 'text'}
              className="f"
              disabled={type !== 'temporary'}
              placeholder={translate("Только для временного фонда")}
              {...form.register('endsAt')}
            />
            {form.formState.errors.endsAt && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.endsAt.message}</p>}
          </div>

          {mutation.isError && (
            <div className="mt-4">
              <Alert variant="destructive">{errorText(mutation.error)}</Alert>
            </div>
          )}
          <div className="mt-7 flex flex-wrap gap-3">
            <button type="submit" className="btn btn-bg min-h-[50px] min-w-[200px]" disabled={mutation.isPending}>
              {mutation.isPending && <Spinner />}{translate("Создать фонд")}</button>
            <Link to="/funds" className="btn btn-bo min-h-[50px]">{translate("Отмена")}</Link>
          </div>
        </form>

        <aside className="flex w-full min-w-[260px] flex-col gap-[18px] lg:w-[340px] lg:flex-none">
          <div className="card" style={{ background: '#F0F9F3', borderColor: '#CDE6D5' }}>
            <div className="row gap-2.5 text-[17px] font-extrabold text-[#0F5C3A]">
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
                <path d="m9 12 2 2 4-4" />
              </svg>{translate("Что будет дальше")}</div>
            <ol className="mt-[14px] list-decimal pl-5 text-[14px] leading-[1.7] text-[#35463C]">
              <li>{translate("Фонд создан, вы владелец")}</li>
              <li>{translate("Приглашаете участников по ссылке")}</li>
              <li>{translate("Вместе проходите создание ключа")}</li>
              <li>{translate("Фонд становится активным")}</li>
            </ol>
          </div>
          <div className="card">
            <div className="row gap-2.5 text-[17px] font-extrabold">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <circle cx="12" cy="12" r="9" />
                <path d="M12 11v5M12 8v.01" />
              </svg>{translate("Пример")}</div>
            <p className="mut mt-2.5 text-[14px] leading-[1.55]">{translate("Порог 3 при пяти участниках: любой платёж требует трёх подписей, и двое не смогут потратить деньги без ведома остальных.")}</p>
          </div>
        </aside>
      </div>
    </div>
  )
}
