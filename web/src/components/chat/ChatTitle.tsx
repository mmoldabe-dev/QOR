import { translate } from '../../i18n/translate'
import { Avatar } from '../../lib/avatars'

export function ChatTitle({ name, id }: { name: string; id?: string }) {
  return (
    <div className="flex min-w-0 flex-1 items-center gap-2.5 sm:gap-3">
      <Avatar name={name} size="md" className="shrink-0 rounded-[14px] max-sm:size-9" />
      <div className="min-w-0">
        <h2 id={id} className="truncate text-[16px] font-extrabold leading-tight sm:text-[18px]" title={name}>{name}</h2>
        <p className="mt-0.5 text-[11px] leading-snug text-[#52655A] sm:text-[12px]">{translate("Сообщения видят все участники фонда")}</p>
      </div>
    </div>
  )
}
