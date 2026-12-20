import { translate } from '../../i18n/translate'
import { useMutation, useQuery } from '@tanstack/react-query'
import { ScrollText, ShieldCheck, ShieldX } from 'lucide-react'
import { fundOptions, verifyAudit, type AuditVerification } from '../../api/queries'
import { errorText } from '../../api/errors'
import { cn } from '../../lib/utils'
import { Swap } from '../ui/motion'

/**
 * Проверка целостности журнала действий (GET /funds/{id}/audit/verify), карточка «Журнал в порядке» из макета.
 * Сервер пересчитывает цепочку хешей: подделка записей видна сразу. Доступно владельцу и администраторам.
 */
export function AuditCard({ fundId }: { fundId: string }) {
  const fundQuery = useQuery(fundOptions(fundId))
  const mutation = useMutation<AuditVerification, Error>({ mutationFn: () => verifyAudit(fundId) })
  const result = mutation.data
  const role = fundQuery.data?.my_role
  const canVerify = role === 'owner' || role === 'admin'
  const broken = result !== undefined && !result.valid

  return (
    <section className={cn('card transition-colors duration-300', broken ? 'border-[#F3C5BC] bg-[#FFF3F0]' : 'border-[#CDE6D5] bg-[#F0F9F3]')}>
      <div className="row gap-3">
        <Swap value={broken ? 'broken' : result ? 'ok' : 'idle'} className="ic text-white" style={{ background: broken ? '#A5200F' : '#13804A' }}>
          {broken ? <ShieldX className="size-6" strokeWidth={1.8} aria-hidden /> : result ? <ShieldCheck className="size-6" strokeWidth={1.8} aria-hidden /> : <ScrollText className="size-6" strokeWidth={1.8} aria-hidden />}
        </Swap>
        <div>
          <h2 className="text-[17px] font-extrabold">{broken ? translate("Журнал нарушен") : result ? translate("Журнал в порядке") : translate("Журнал действий")}</h2>
          <p className="mut mt-0.5 text-[13px]">{result ? translate("Проверено только что") : translate("Проверка ещё не запускалась")}</p>
        </div>
      </div>
      {result && (
        <div className="row enter mt-[18px] justify-between text-[15px]">
          <span className="mut">{broken ? translate("Первая нарушенная запись") : translate("Записей в цепочке")}</span>
          <b>{broken ? `№ ${result.broken_seq ?? '—'}` : result.entries}</b>
        </div>
      )}
      <p className="mut mt-3 text-[13px] leading-[1.55]">{translate("Каждая запись связана с предыдущей хешем. Если кто-то изменит или удалит запись, проверка покажет номер первой нарушенной.")}</p>
      <button type="button" className="btn btn-bo mt-4 min-h-[46px] w-full" onClick={() => mutation.mutate()} disabled={mutation.isPending || !canVerify}>
        <ShieldCheck className="size-[18px]" strokeWidth={1.8} aria-hidden />
        {mutation.isPending ? translate("Проверяем…") : result ? translate("Проверить заново") : translate("Проверить")}
      </button>
      {mutation.isError && (
        <p role="alert" className="shake mt-2.5 text-[13px] font-medium text-destructive">
          {errorText(mutation.error)}
        </p>
      )}
      <p className="mut mt-2.5 text-xs">{translate("Доступно владельцу и администраторам")}</p>
    </section>
  )
}
