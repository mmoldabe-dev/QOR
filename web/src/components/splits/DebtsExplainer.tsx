import { translate } from '../../i18n/translate'
import { Info } from 'lucide-react'

/**
 * Что такое «Расходы и долги»: это учёт между участниками, а не платежи. Показывается на экране всегда,
 * потому что именно здесь чаще всего ждут, что кнопка «Записать расчёт» куда-то переведёт деньги.
 */
export function DebtsExplainer() {
  return (
    <section className="card mb-6 !border-[#CFE3D5] !bg-[#F2F8F4] !p-[18px_22px]" aria-labelledby="debts-explainer-title">
      <h2 id="debts-explainer-title" className="flex items-center gap-2 text-[16px] font-extrabold">
        <Info className="size-5 text-[#13683A]" strokeWidth={1.8} aria-hidden />{translate("Как это работает")}</h2>
      <ul className="mt-2 list-disc space-y-1 pl-5 text-[14px] leading-[1.55] text-[#35463C]">
        <li>{translate("Это учёт, а не платежи: здесь видно, кто кому должен, когда расход оплатил один, а поделили на нескольких.")}</li>
        <li>{translate("«Записать расчёт» только отмечает, что долг вернули (наличными, переводом в банке или как договорились). Деньги фонда на блокчейне не двигаются, баланс фонда не меняется.")}</li>
        <li>{translate("Расчёт записывает тот, кому вернули деньги. Запись нельзя изменить или удалить.")}</li>
      </ul>
      <details className="mt-3 text-[14px] leading-[1.55]">
        <summary className="cursor-pointer font-bold text-[#0F6B45]">{translate("Пример")}</summary>
        <p className="mt-2 text-[#35463C]">{translate("Айдар оплатил для троих поездку на 30 000 ₸ и разделил расход поровну. Каждому выходит по 10 000 ₸, поэтому Мадина и Ерлан теперь должны Айдару по 10 000 ₸: в списке у них «Должен 10 000 ₸», у Айдара «Ему должны 20 000 ₸». Мадина отдаёт Айдару долг своим способом, и Айдар нажимает «Записать расчёт»: долг Мадины обнуляется, у Айдара остаётся «Ему должны 10 000 ₸» от Ерлана.")}</p>
      </details>
    </section>
  )
}
