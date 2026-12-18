import { cva, type VariantProps } from 'class-variance-authority'
import type { ComponentProps } from 'react'
import { cn } from '../../lib/utils'
import type { Tone } from '../../lib/statuses'

const badgeVariants = cva(
  'inline-flex h-[26px] items-center gap-1 rounded-full border px-3 text-xs font-bold whitespace-nowrap',
  {
    variants: {
      tone: {
        neutral: 'border-transparent bg-[#ECEFEC] text-[#3A4A41]',
        muted: 'border-transparent bg-[#ECEFEC] text-[#3A4A41]',
        info: 'border-transparent bg-[#E4EAF8] text-[#2F56A5]',
        success: 'border-transparent bg-[#DDF3E4] text-[#13683A]',
        warning: 'border-transparent bg-[#FDEBD0] text-[#8A4B05]',
        destructive: 'border-transparent bg-[#FDE0DA] text-[#A5200F]',
        accent: 'border-transparent bg-[#DDF3E4] text-[#13683A]',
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
