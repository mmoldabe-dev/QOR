import { shareBps } from '../../lib/money-forms'
import { cn } from '../../lib/utils'

const FILL = { green: 'bg-[#13804A]', amber: 'bg-[#E08A2E]', gray: 'bg-[#9AA8A0]' } as const

/** Заливка полосы: при появлении растёт слева, при смене значения плавно догоняет (clip-path, без перекладки). */
export function BarFill({ percent, tone = 'green', className }: { percent: number; tone?: keyof typeof FILL; className?: string }) {
  const rest = Math.min(100, Math.max(0, 100 - percent))
  return <div className={cn('bar-fill h-full w-full', FILL[tone], className)} style={{ ['--bar-rest' as string]: `${rest}%` }} />
}

/** Полоса прогресса part/total; доля считается целочисленно. */
export function ProgressBar({ part, total, label, className, tone = 'green' }: { part: bigint | string; total: bigint | string; label: string; className?: string; tone?: keyof typeof FILL }) {
  return (
    <div role="img" aria-label={label} className={cn('h-2.5 overflow-hidden rounded-full bg-[#E6ECE7]', className)}>
      <BarFill percent={shareBps(part, total) / 100} tone={tone} />
    </div>
  )
}
