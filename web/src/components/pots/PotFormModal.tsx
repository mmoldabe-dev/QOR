import { translate } from '../../i18n/translate'
import { FormMoneyInput } from '../money/MoneyInput'
import { useMutation } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { errorText } from '../../api/errors'
import { freshIdempotencyKey } from '../../api/idempotency'
import { createPot, updatePot } from '../../api/mutations'
import { queryClient } from '../../app/query-client'
import { zatToZecInput } from '../../lib/money-forms'
import { buildPotBody, potFormSchema, type PotFormValues } from '../../lib/pots'
import type { components } from '../../api/types.gen'
import { Alert, Spinner } from '../ui/feedback'
import { Modal } from '../ui/modal'

type Pot = components['schemas']['Pot']

/** Создание копилки (без pot) или переименование/смена цели. */
export function PotFormModal({ fundId, pot, open, onClose, onSaved }: { fundId: string; pot?: Pot; open: boolean; onClose: () => void; onSaved?: (pot: Pot) => void }) {
  const form = useForm<PotFormValues>({
    resolver: zodResolver(potFormSchema),
    defaultValues: { name: pot?.name ?? '', goal: pot?.target_zat ? zatToZecInput(pot.target_zat) : '' },
  })
  const mutation = useMutation({
    mutationFn: (values: PotFormValues) => {
      const body = buildPotBody(values)
      return pot ? updatePot(pot.id, body) : createPot(fundId, body, freshIdempotencyKey())
    },
    onSuccess: async (saved) => {
      await Promise.all([queryClient.invalidateQueries({ queryKey: ['pots', fundId] }), queryClient.invalidateQueries({ queryKey: ['pot', saved.id] })])
      form.reset({ name: pot ? saved.name : '', goal: pot && saved.target_zat ? zatToZecInput(saved.target_zat) : '' })
      onSaved?.(saved)
      onClose()
    },
  })
  const errors = form.formState.errors

  return (
    <Modal open={open} onClose={onClose} title={pot ? translate("Изменить копилку") : translate("Новая копилка")}>
      <form onSubmit={(e) => void form.handleSubmit((v) => mutation.mutate(v))(e)} noValidate>
        <label className="l" htmlFor="pot-name">{translate("Название")}</label>
        <input id="pot-name" className="f" placeholder={translate("Отпуск")} autoFocus {...form.register('name')} />
        {errors.name && <p role="alert" className="shake mt-1 text-xs text-destructive">{errors.name.message}</p>}

        <label className="l mt-4" htmlFor="pot-goal">{translate("Цель (необязательно)")}</label>
        <FormMoneyInput id="pot-goal" control={form.control} name="goal" placeholder="0,00" />
        {errors.goal ? (
          <p role="alert" className="shake mt-1 text-xs text-destructive">{errors.goal.message}</p>
        ) : (
          <p className="mut mt-1.5 text-[13px]">{pot ? translate("Пустое поле оставляет цель без изменений.") : translate("По цели строится полоса прогресса.")}</p>
        )}

        {mutation.isError && (
          <div className="mt-4">
            <Alert variant="destructive">{errorText(mutation.error)}</Alert>
          </div>
        )}
        <div className="mt-6 flex flex-wrap justify-end gap-2.5">
          <button type="button" className="btn btn-bo" onClick={onClose}>{translate("Отмена")}</button>
          <button type="submit" className="btn btn-bg" disabled={mutation.isPending}>
            {mutation.isPending && <Spinner className="text-white" />}
            {pot ? translate("Сохранить") : translate("Создать")}
          </button>
        </div>
      </form>
    </Modal>
  )
}
