import { useMutation } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { createCalendarEvent } from '../../api/mutations'
import { freshIdempotencyKey } from '../../api/idempotency'
import { errorText } from '../../api/errors'
import { queryClient } from '../../app/query-client'
import { localToIso } from '../../lib/form-schemas'
import { Alert, Spinner } from '../ui/feedback'

const schema = z
  .object({
    title: z.string().trim().min(1, 'Введите название').max(200, 'Не больше 200 символов'),
    startsAt: z.string().min(1, 'Укажите дату и время'),
    remindAt: z.string(),
    visibility: z.enum(['personal', 'fund']),
  })
  .superRefine((value, ctx) => {
    const start = localToIso(value.startsAt)
    if (!start) ctx.addIssue({ code: 'custom', path: ['startsAt'], message: 'Некорректная дата' })
    if (!value.remindAt) return
    const remind = localToIso(value.remindAt)
    if (!remind) ctx.addIssue({ code: 'custom', path: ['remindAt'], message: 'Некорректное время напоминания' })
    else if (Date.parse(remind) <= Date.now()) ctx.addIssue({ code: 'custom', path: ['remindAt'], message: 'Напоминание должно быть в будущем' })
    else if (start && Date.parse(remind) > Date.parse(start)) ctx.addIssue({ code: 'custom', path: ['remindAt'], message: 'Напоминание не позже самого события' })
  })

/** Форма нового события: личное видит только автор, событие фонда все (создают участник и выше). */
export function EventForm({
  fundId,
  initialStart,
  canCreateFundEvent,
  onClose,
}: {
  fundId: string
  initialStart: string
  canCreateFundEvent: boolean
  onClose: () => void
}) {
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { title: '', startsAt: initialStart, remindAt: '', visibility: canCreateFundEvent ? ('fund' as const) : ('personal' as const) },
  })
  const mutation = useMutation({
    mutationFn: (input: z.output<typeof schema>) =>
      createCalendarEvent(
        fundId,
        {
          title: input.title.trim(),
          starts_at: localToIso(input.startsAt)!,
          remind_at: input.remindAt ? localToIso(input.remindAt) : undefined,
          visibility: input.visibility,
        },
        freshIdempotencyKey(),
      ),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['calendar', fundId] })
      onClose()
    },
  })
  const errors = form.formState.errors

  return (
    <form noValidate onSubmit={form.handleSubmit((input) => mutation.mutate(input))}>
      <label className="l" htmlFor="event-title">
        Название
      </label>
      <input id="event-title" className="f" placeholder="Взнос за январь" autoComplete="off" autoFocus {...form.register('title')} />
      {errors.title && <p className="shake mt-1 text-xs text-destructive">{errors.title.message}</p>}

      <div className="mt-4 grid gap-4 sm:grid-cols-2">
        <div>
          <label className="l" htmlFor="event-start">
            Когда
          </label>
          <input id="event-start" type="datetime-local" className="f" {...form.register('startsAt')} />
          {errors.startsAt && <p className="shake mt-1 text-xs text-destructive">{errors.startsAt.message}</p>}
        </div>
        <div>
          <label className="l" htmlFor="event-remind">
            Напомнить (необязательно)
          </label>
          <input id="event-remind" type="datetime-local" className="f" {...form.register('remindAt')} />
          {errors.remindAt && <p className="shake mt-1 text-xs text-destructive">{errors.remindAt.message}</p>}
        </div>
      </div>

      <fieldset className="mt-4 border-0 p-0">
        <legend className="l">Кто видит</legend>
        <div className="grid gap-2 sm:grid-cols-2">
          <label className="flex cursor-pointer items-start gap-2.5 rounded-[14px] border border-[#CFD9D2] p-3 transition-colors duration-150 has-[:checked]:border-[#13804A] has-[:checked]:bg-[#F0F9F3] has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-60">
            <input type="radio" value="fund" disabled={!canCreateFundEvent} className="radio mt-0.5" {...form.register('visibility')} />
            <span>
              <span className="block text-[14px] font-bold">Весь фонд</span>
              <span className="mut block text-[12px]">Видят и получают напоминание все участники</span>
            </span>
          </label>
          <label className="flex cursor-pointer items-start gap-2.5 rounded-[14px] border border-[#CFD9D2] p-3 transition-colors duration-150 has-[:checked]:border-[#13804A] has-[:checked]:bg-[#F0F9F3]">
            <input type="radio" value="personal" className="radio mt-0.5" {...form.register('visibility')} />
            <span>
              <span className="block text-[14px] font-bold">Личное</span>
              <span className="mut block text-[12px]">Только вы, напоминание придёт вам</span>
            </span>
          </label>
        </div>
        {!canCreateFundEvent && <p className="mut mt-2 text-[12px]">Ограниченный участник создаёт только личные события.</p>}
      </fieldset>

      {mutation.isError && (
        <Alert variant="destructive" className="mt-4">
          {errorText(mutation.error)}
        </Alert>
      )}
      <div className="mt-6 flex flex-wrap justify-end gap-3">
        <button type="button" onClick={onClose} className="btn btn-bo">
          Отмена
        </button>
        <button type="submit" disabled={mutation.isPending} className="btn btn-bg">
          {mutation.isPending && <Spinner className="text-white" />}
          Добавить
        </button>
      </div>
    </form>
  )
}
