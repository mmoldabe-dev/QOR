import { translate } from '../../i18n/translate'
import { ShieldAlert } from 'lucide-react'
import { cn } from '../../lib/utils'

/**
 * Простыми словами, что такое доля ключа и чем грозит потеря пароля.
 * `full` — при создании ключа, `short` — рядом с разблокировкой и в профиле.
 */
export function KeyShareWarning({ variant = 'short', className }: { variant?: 'full' | 'short'; className?: string }) {
  return (
    <aside
      role="note"
      aria-label={translate("О безопасности доли ключа")}
      className={cn('rounded-[16px] border border-[#F6DFCF] bg-[#FFF6EF] text-[#5A3A12]', variant === 'full' ? 'p-4' : 'px-3.5 py-3', className)}
      data-testid="key-share-warning"
    >
      <div className={cn('flex items-center gap-2 font-extrabold text-[#8A4B05]', variant === 'full' ? 'text-[16px]' : 'text-[14px]')}>
        <ShieldAlert className="size-5 flex-none" strokeWidth={1.8} aria-hidden />
        {variant === 'full' ? translate("Прочитайте, это важно") : translate("Сохраните комплект восстановления")}
      </div>
      {variant === 'full' ? (
        <ul className="mt-2 list-disc space-y-1.5 pl-5 text-[14px] leading-[1.55]">
          <li>
            <b>{translate("Доля — это только часть ключа.")}</b>{translate(" Одна доля не позволяет тратить деньги фонда: для платежа нужны подписи нескольких участников.")}</li>
          <li>
            <b>{translate("Забыли пароль доли?")}</b>{translate(" Сохранённый комплект восстановления открывает долю с помощью отдельного файла и кода. Создайте его в профиле, пока доля разблокирована.")}</li>
          <li>{translate("Фонд остаётся в безопасности, пока нужное число других участников (порог подписи) сохраняют свои доли.")}</li>
          <li>{translate("Если слишком много участников потеряют доли и порог не собрать, ")}<b>{translate("деньги фонда будут заблокированы навсегда.")}</b>
          </li>
          <li>{translate("Поэтому запишите пароль в надёжном месте и сохраните бэкап-файл: он зашифрован тем же паролем и без него бесполезен.")}</li>
        </ul>
      ) : (
        <p className="mt-1 text-[13px] leading-[1.5]">{translate("Доля — только часть ключа, одна она деньги не тратит. Если забудете пароль, заранее сохранённый файл и код помогут вернуть долю. Фонд остаётся в безопасности, пока остальные участники в пороге хранят свои доли; если потеряют слишком многие, деньги заблокируются навсегда.")}</p>
      )}
    </aside>
  )
}
