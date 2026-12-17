import type { ReactNode } from 'react'
import { errorText } from '../../api/errors'
import { Skeleton } from './feedback'

/** Ошибка загрузки с повтором. */
export function ErrorState({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  return (
    <div role="alert" className="card flex flex-wrap items-center gap-3 border-[#F2C9C2] bg-[#FFF3F1] text-[#A5200F]">
      <span className="min-w-0 flex-1 text-sm font-semibold">{errorText(error)}</span>
      {onRetry && (
        <button type="button" onClick={onRetry} className="btn btn-bo !min-h-[38px] !px-4 !text-[14px]">
          Повторить
        </button>
      )}
    </div>
  )
}

/** Пустой список: подсказка и (необязательно) действие. */
export function EmptyState({ icon, title, text, action }: { icon?: ReactNode; title: string; text?: string; action?: ReactNode }) {
  return (
    <div className="card flex flex-col items-center gap-2 px-6 py-10 text-center">
      {icon && <span className="grid size-12 place-items-center rounded-full bg-accent text-[#13683A]">{icon}</span>}
      <p className="text-base font-extrabold">{title}</p>
      {text && <p className="mut max-w-md text-sm leading-relaxed">{text}</p>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  )
}

/** Заглушка списка карточек на время загрузки. */
export function ListSkeleton({ rows = 3, className = 'h-24' }: { rows?: number; className?: string }) {
  return (
    <div className="space-y-3" aria-busy="true" aria-label="Загрузка">
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className={className} />
      ))}
    </div>
  )
}

/** Сообщение «только для чтения» с причиной. */
export function Note({ children, tone = 'info' }: { children: ReactNode; tone?: 'info' | 'warn' }) {
  const cls = tone === 'warn' ? 'border-[#F6DFCF] bg-[#FFF6EF] text-[#5A3A12]' : 'border-[#CDE6D5] bg-[#F0F9F3] text-[#35463C]'
  return <div className={`rounded-[16px] border px-4 py-3 text-[14px] leading-[1.55] ${cls}`}>{children}</div>
}
