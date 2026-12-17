import { Link } from '@tanstack/react-router'
import { BellRing, X } from 'lucide-react'
import { toastStore, useToasts } from '../../lib/toasts'

/** Стопка всплывающих уведомлений поверх оболочки; над таб-баром на мобильных. */
export function Toaster() {
  const toasts = useToasts()
  return (
    <div
      role="status"
      aria-live="polite"
      className="pointer-events-none fixed inset-x-3 bottom-24 z-50 flex flex-col items-end gap-2 md:inset-x-auto md:bottom-6 md:right-6"
    >
      {toasts.map((toast) => (
        <div
          key={toast.id}
          data-testid="toast"
          className="pointer-events-auto flex w-full items-start gap-3 rounded-[18px] border border-[#CDE6D5] bg-white p-4 shadow-[0_16px_40px_-16px_rgba(15,60,40,0.4)] md:w-[360px]"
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
          <button type="button" aria-label="Закрыть уведомление" onClick={() => toastStore.dismiss(toast.id)} className="-mr-1 -mt-1 grid size-8 flex-none place-items-center rounded-full text-[#5B6B62] hover:bg-[#F1F5F2]">
            <X className="size-4" strokeWidth={1.8} />
          </button>
        </div>
      ))}
    </div>
  )
}
