import { translate } from '../../i18n/translate'
import { X } from 'lucide-react'
import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { useDelayedUnmount } from '../../lib/motion/hooks'

/**
 * Модальное окно на нативном <dialog>: фокус и Esc обрабатывает браузер.
 * Закрытие анимировано: окно остаётся в DOM, пока играет уход, и только потом закрывается по-настоящему.
 */
export function Modal({ open, onClose, title, children }: { open: boolean; onClose: () => void; title: string; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  const { mounted, closing } = useDelayedUnmount(open)
  // Пока окно закрывается, остаётся содержимое последнего показа: иначе оно «схлопывается» раньше самого окна
  const [shown, setShown] = useState(children)
  if (open && shown !== children) setShown(children)

  useEffect(() => {
    const dialog = ref.current
    if (!dialog) return
    if (open && !dialog.open) dialog.showModal()
    if (!open && !mounted && dialog.open) dialog.close()
  }, [open, mounted])

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      data-closing={closing}
      // Esc не закрывает сам: закрытие идёт через onClose, чтобы сыграла анимация ухода
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      // Закрытие самим браузером (кнопка с method=dialog); наше собственное закрытие уже отражено в open
      onClose={() => {
        if (open) onClose()
      }}
      onClick={(e) => {
        if (e.target === ref.current) onClose()
      }}
      className="modal m-auto w-[min(520px,calc(100vw-24px))] rounded-[24px] border border-[#E3EAE4] bg-white p-0 text-[#14231C] shadow-[0_24px_60px_-20px_rgba(15,40,28,0.45)] backdrop:bg-[#14231C]/45"
    >
      {mounted && (
        <div className="p-6 md:p-7">
          <div className="flex items-start justify-between gap-4">
            <h2 id={titleId} className="text-xl font-extrabold">
              {title}
            </h2>
            <button type="button" onClick={onClose} aria-label={translate("Закрыть")} className="-mr-2 -mt-1 grid size-9 place-items-center rounded-full text-[#5B6B62] transition-colors duration-150 hover:bg-[#F1F5F2]">
              <X className="size-5" strokeWidth={1.8} />
            </button>
          </div>
          <div className="mt-4">{shown}</div>
        </div>
      )}
    </dialog>
  )
}
