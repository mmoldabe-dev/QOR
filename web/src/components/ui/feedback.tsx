import { translate } from '../../i18n/translate'
import type { ComponentProps } from 'react'
import { Loader2 } from 'lucide-react'
import { cn } from '../../lib/utils'

export function Alert({ className, variant = 'default', ...props }: ComponentProps<'div'> & { variant?: 'default' | 'destructive' }) {
  return (
    <div
      role="alert"
      className={cn(
        'w-full rounded-[14px] border px-4 py-3 text-[14px] leading-[1.5] [&>svg]:size-4 [&>svg]:shrink-0',
        variant === 'destructive' ? 'shake border-[#F2C9C2] bg-[#FFF3F1] text-[#A5200F]' : 'border-[#CDE6D5] bg-[#F0F9F3] text-[#35463C]',
        className,
      )}
      {...props}
    />
  )
}

/** Заглушка с бликом; размеры и скругление задаются классами. */
export function Skeleton({ className, ...props }: ComponentProps<'div'>) {
  return <div aria-hidden className={cn('skeleton', className)} {...props} />
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cn('spinner-in size-4 animate-spin text-muted-foreground', className)} aria-label={translate("Загрузка")} />
}
