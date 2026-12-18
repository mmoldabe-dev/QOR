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
      aria-label="О безопасности доли ключа"
      className={cn('rounded-[16px] border border-[#F6DFCF] bg-[#FFF6EF] text-[#5A3A12]', variant === 'full' ? 'p-4' : 'px-3.5 py-3', className)}
      data-testid="key-share-warning"
    >
      <div className={cn('flex items-center gap-2 font-extrabold text-[#8A4B05]', variant === 'full' ? 'text-[16px]' : 'text-[14px]')}>
        <ShieldAlert className="size-5 flex-none" strokeWidth={1.8} aria-hidden />
        {variant === 'full' ? 'Прочитайте, это важно' : 'Пароль доли восстановить нельзя'}
      </div>
      {variant === 'full' ? (
        <ul className="mt-2 list-disc space-y-1.5 pl-5 text-[14px] leading-[1.55]">
          <li>
            <b>Доля — это только часть ключа.</b> Одна доля не позволяет тратить деньги фонда: для платежа нужны подписи нескольких участников.
          </li>
          <li>
            <b>Забыли пароль — потеряли свою долю.</b> Пароль нельзя сбросить, восстановления нет: ни у сервера, ни у других участников.
          </li>
          <li>Фонд остаётся в безопасности, пока нужное число других участников (порог подписи) сохраняют свои доли.</li>
          <li>
            Если слишком много участников потеряют доли и порог не собрать, <b>деньги фонда будут заблокированы навсегда.</b>
          </li>
          <li>Поэтому запишите пароль в надёжном месте и сохраните бэкап-файл: он зашифрован тем же паролем и без него бесполезен.</li>
        </ul>
      ) : (
        <p className="mt-1 text-[13px] leading-[1.5]">
          Доля — только часть ключа, одна она деньги не тратит. Забыв пароль, вы потеряете свою долю безвозвратно. Фонд остаётся в безопасности, пока остальные участники в пороге хранят свои доли; если потеряют слишком многие, деньги заблокируются навсегда.
        </p>
      )}
    </aside>
  )
}
