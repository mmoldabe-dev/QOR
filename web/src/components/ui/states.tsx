import { translate } from '../../i18n/translate'
import type { ReactNode } from 'react'
import { errorText } from '../../api/errors'
import { useDelayedUnmount } from '../../lib/motion/hooks'
import { cn } from '../../lib/utils'
import { Skeleton } from './feedback'

/** Ошибка загрузки с повтором. */
export function ErrorState({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  return (
    <div role="alert" className="card enter flex flex-wrap items-center gap-3 border-[#F2C9C2] bg-[#FFF3F1] text-[#A5200F]">
      <span className="min-w-0 flex-1 text-sm font-semibold">{errorText(error)}</span>
      {onRetry && (
        <button type="button" onClick={onRetry} className="btn btn-bo !min-h-[38px] !px-4 !text-[14px]">{translate("Повторить")}</button>
      )}
    </div>
  )
}

/** Пустой список: подсказка и (необязательно) действие. */
export function EmptyState({ icon, title, text, action }: { icon?: ReactNode; title: string; text?: string; action?: ReactNode }) {
  return (
    <div className="card enter flex flex-col items-center gap-2 px-6 py-10 text-center">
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
    <div className="space-y-3" aria-busy="true" aria-label={translate("Загрузка")}>
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className={cn('rounded-[20px]', className)} />
      ))}
    </div>
  )
}

/** Скелетон экрана-карточки: заголовок и два блока; по высоте близок к настоящему содержимому. */
export function DetailSkeleton({ blocks = [192, 128] }: { blocks?: number[] }) {
  return (
    <div className="space-y-6" aria-busy="true" aria-label={translate("Загрузка")}>
      <div>
        <Skeleton className="h-8 w-56 max-w-full" />
        <Skeleton className="mt-3 h-4 w-80 max-w-full" />
      </div>
      {blocks.map((height, i) => (
        <Skeleton key={i} className="rounded-[20px]" style={{ height }} />
      ))}
    </div>
  )
}

/**
 * Скелетон → содержимое без скачка: пока данных нет, показан скелетон; когда они пришли, содержимое
 * сразу занимает место, а скелетон поверх него растворяется и только потом убирается.
 * Содержимое передаётся функцией, чтобы не вычислять его без данных.
 */
export function Loadable({ pending, skeleton, className, children }: { pending: boolean; skeleton: ReactNode; className?: string; children: () => ReactNode }) {
  const { mounted } = useDelayedUnmount(pending)
  return (
    <div className={cn('relative', className)}>
      {!pending && children()}
      {mounted && (
        <div aria-hidden={!pending || undefined} className={cn(!pending && 'skeleton-out absolute inset-x-0 top-0 z-[1]')}>
          {skeleton}
        </div>
      )}
    </div>
  )
}

/** Сообщение «только для чтения» с причиной. */
export function Note({ children, tone = 'info' }: { children: ReactNode; tone?: 'info' | 'warn' }) {
  const cls = tone === 'warn' ? 'border-[#F6DFCF] bg-[#FFF6EF] text-[#5A3A12]' : 'border-[#CDE6D5] bg-[#F0F9F3] text-[#35463C]'
  return <div className={`rounded-[16px] border px-4 py-3 text-[14px] leading-[1.55] ${cls}`}>{children}</div>
}
