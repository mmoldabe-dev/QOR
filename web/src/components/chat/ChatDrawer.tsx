import { translate } from '../../i18n/translate'
import { Link } from '@tanstack/react-router'
import { Maximize2, MessageCircle, X } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { useChatUnread } from '../../lib/chat-unread'
import { useDelayedUnmount } from '../../lib/motion/hooks'
import { Pulse } from '../ui/motion'
import { ChatPanel } from './ChatPanel'
import { ChatTitle } from './ChatTitle'

export function ChatDrawer({ fundId, fundName }: { fundId: string; fundName: string }) {
  const [open, setOpen] = useState(false)
  const unread = useChatUnread(fundId)
  const { mounted, closing } = useDelayedUnmount(open, 220)
  const titleId = useId()
  const panelRef = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const panel = panelRef.current
    if (!panel) return
    if (open && !panel.open) panel.showModal()
    if (!mounted && panel.open) panel.close()
  }, [open, mounted])

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-haspopup="dialog"
        aria-label={unread > 0 ? translate("Чат фонда, непрочитанных: {0}", unread) : translate("Чат фонда")}
        className="btn btn-bg fixed bottom-24 right-4 z-20 !min-h-12 gap-2 !rounded-full !bg-[#0F6B45] !px-4 shadow-[0_8px_20px_-6px_rgba(15,100,60,0.6)] md:bottom-6 md:right-6"
      >
        <MessageCircle className="size-5" strokeWidth={1.8} aria-hidden />
        <span className="max-md:sr-only">{translate("Чат")}</span>
        {unread > 0 && (
          <Pulse value={unread} className="rounded-full bg-white px-[7px] py-[2px] text-[11px] font-bold leading-none text-[#0F6B45]">
            {unread > 99 ? '99+' : unread}
          </Pulse>
        )}
      </button>
      <dialog
        ref={panelRef}
        aria-labelledby={titleId}
        onCancel={(event) => {
          event.preventDefault()
          setOpen(false)
        }}
        onClick={(event) => {
          if (event.target === event.currentTarget) setOpen(false)
        }}
        data-closing={closing}
        className="drawer-panel fixed inset-0 m-0 h-[100dvh] max-h-none w-full max-w-none overflow-hidden bg-white p-0 pb-[env(safe-area-inset-bottom)] text-[#14231C] shadow-[-16px_0_50px_-24px_#143F2B] backdrop:bg-[#14231C]/40 sm:inset-y-3 sm:left-auto sm:right-3 sm:h-auto sm:w-[430px] sm:rounded-[22px] sm:border sm:border-[#DCE8DF] sm:pb-0"
        style={mounted ? { animation: `${closing ? 'drawer-out' : 'drawer-in'} 220ms ease-out both` } : undefined}
      >
        {mounted && (
          <div className="flex h-full min-h-0 flex-col">
            <header className="flex shrink-0 items-center gap-1.5 border-b border-[#E1EAE3] px-3 py-3 sm:px-4">
              <ChatTitle name={fundName} id={titleId} />
              <Link
                to="/chat"
                search={{ fund: fundId }}
                aria-label={translate("На весь экран")}
                title={translate("На весь экран")}
                className="btn btn-bo !size-11 shrink-0 !p-0 text-[#24513A]"
                onClick={() => setOpen(false)}
              >
                <Maximize2 className="size-[17px]" aria-hidden />
              </Link>
              <button
                type="button"
                onClick={() => setOpen(false)}
                aria-label={translate("Закрыть чат")}
                className="grid size-11 shrink-0 place-items-center rounded-[14px] text-[#52655A] hover:bg-[#EDF4EE]"
              >
                <X className="size-5" strokeWidth={1.8} aria-hidden />
              </button>
            </header>
            <ChatPanel fundId={fundId} />
          </div>
        )}
      </dialog>
    </>
  )
}
