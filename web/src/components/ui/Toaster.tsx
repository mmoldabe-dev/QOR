import { translate } from '../../i18n/translate'
import { Link } from '@tanstack/react-router'
import { BellRing, X } from 'lucide-react'
import { useExitingItems } from '../../lib/motion/hooks'
import { toastStore, useToasts } from '../../lib/toasts'
import { cn } from '../../lib/utils'

/** Стопка всплывающих уведомлений поверх оболочки; над таб-баром на мобильных. */
export function Toaster() {
  const toasts = useExitingItems(useToasts(), (toast) => String(toast.id))
  return (
    <div
      role="status"
      aria-live="polite"
      className="pointer-events-none fixed inset-x-3 bottom-24 z-50 flex flex-col items-end md:inset-x-auto md:bottom-6 md:right-6"
    >
      {toasts.map(({ item: toast, key, exiting }) => (
        // Отступ внутри обёртки, чтобы он сворачивался вместе с уведомлением
        <div key={key} className={cn('presence w-full md:w-[360px]', !exiting && 'presence-in')} data-exiting={exiting}>
          <div className="presence-inner">
            <div
              data-testid="toast"
              className={cn(
                'pointer-events-auto mt-2 flex w-full items-start gap-3 rounded-[18px] border border-[#CDE6D5] bg-white p-4 shadow-[0_16px_40px_-16px_rgba(15,60,40,0.4)]',
                exiting && 'toast-out',
              )}
            >
              <span className="ic !size-10 bg-[#DDF3E4] text-[#13683A]">
                <BellRing className="size-5" strokeWidth={1.8} />
              </span>
              <div className="min-w-0 flex-1">
                <div className="text-[15px] font-extrabold leading-[1.3]">{toast.title}</div>
                {toast.body && <div className="mut mt-0.5 text-[13px]">{toast.body}</div>}
                {toast.link && (
                  <Link to={toast.link.to} params={toast.link.params} className="lnk mt-1.5 !text-[13px]" onClick={() => toastStore.dismiss(toast.id)}>
                    {toast.link.label}
                  </Link>
                )}
              </div>
              <button type="button" aria-label={translate("Закрыть уведомление")} onClick={() => toastStore.dismiss(toast.id)} className="-mr-1 -mt-1 grid size-8 flex-none place-items-center rounded-full text-[#5B6B62] transition-colors duration-150 hover:bg-[#F1F5F2]">
                <X className="size-4" strokeWidth={1.8} />
              </button>
            </div>
          </div>
        </div>
      ))}
    </div>
  )
}
