import { X } from 'lucide-react'
import { useEffect, useId, useRef, type ReactNode } from 'react'

/** Модальное окно на нативном <dialog>: фокус и Esc обрабатывает браузер. */
export function Modal({ open, onClose, title, children }: { open: boolean; onClose: () => void; title: string; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()

  useEffect(() => {
    const dialog = ref.current
    if (!dialog) return
    if (open && !dialog.open) dialog.showModal()
    if (!open && dialog.open) dialog.close()
  }, [open])

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onClose={onClose}
      onClick={(e) => {
        if (e.target === ref.current) onClose()
      }}
      className="m-auto w-[min(520px,calc(100vw-24px))] rounded-[24px] border border-[#E3EAE4] bg-white p-0 text-[#14231C] shadow-[0_24px_60px_-20px_rgba(15,40,28,0.45)] backdrop:bg-[#14231C]/45"
    >
      {open && (
        <div className="p-6 md:p-7">
          <div className="flex items-start justify-between gap-4">
            <h2 id={titleId} className="text-xl font-extrabold">
              {title}
            </h2>
            <button type="button" onClick={onClose} aria-label="Закрыть" className="-mr-2 -mt-1 grid size-9 place-items-center rounded-full text-[#5B6B62] hover:bg-[#F1F5F2]">
              <X className="size-5" strokeWidth={1.8} />
            </button>
          </div>
          <div className="mt-4">{children}</div>
        </div>
      )}
    </dialog>
  )
}
