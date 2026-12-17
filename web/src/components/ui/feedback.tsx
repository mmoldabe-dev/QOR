import type { ComponentProps } from 'react'
import { Loader2 } from 'lucide-react'
import { cn } from '../../lib/utils'

export function Alert({ className, variant = 'default', ...props }: ComponentProps<'div'> & { variant?: 'default' | 'destructive' }) {
  return (
    <div
      role="alert"
      className={cn(
        'w-full rounded-lg border px-3 py-2.5 text-sm [&>svg]:size-4 [&>svg]:shrink-0',
        variant === 'destructive' ? 'border-destructive/30 bg-destructive/8 text-destructive' : 'bg-muted text-foreground',
        className,
      )}
      {...props}
    />
  )
}

export function Skeleton({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('animate-pulse rounded-lg bg-muted', className)} {...props} />
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cn('size-4 animate-spin text-muted-foreground', className)} aria-label="Загрузка" />
}
