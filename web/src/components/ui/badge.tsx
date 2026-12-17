import { cva, type VariantProps } from 'class-variance-authority'
import type { ComponentProps } from 'react'
import { cn } from '../../lib/utils'
import type { Tone } from '../../lib/statuses'

const badgeVariants = cva(
  'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium whitespace-nowrap',
  {
    variants: {
      tone: {
        neutral: 'border-transparent bg-muted text-muted-foreground',
        muted: 'border-transparent bg-muted text-muted-foreground',
        info: 'border-transparent bg-info/15 text-info',
        success: 'border-transparent bg-success/15 text-success',
        warning: 'border-transparent bg-warning/20 text-warning-foreground',
        destructive: 'border-transparent bg-destructive/12 text-destructive',
        accent: 'border-transparent bg-accent/18 text-accent-foreground',
        solid: 'border-transparent bg-primary text-primary-foreground',
      },
    },
    defaultVariants: { tone: 'neutral' },
  },
)

export type BadgeProps = ComponentProps<'span'> & VariantProps<typeof badgeVariants>

export function Badge({ className, tone, ...props }: BadgeProps) {
  return <span className={cn(badgeVariants({ tone }), className)} {...props} />
}

/** Бейдж тона из семантики статусов (statuses.ts). */
export function ToneBadge({ tone, ...props }: Omit<BadgeProps, 'tone'> & { tone: Tone }) {
  return <Badge tone={tone} {...props} />
}
