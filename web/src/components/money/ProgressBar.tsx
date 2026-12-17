import { barWidth } from '../../lib/money-forms'
import { cn } from '../../lib/utils'

/** Полоса прогресса part/total; ширина считается целочисленно. */
export function ProgressBar({ part, total, label, className, tone = 'green' }: { part: bigint | string; total: bigint | string; label: string; className?: string; tone?: 'green' | 'amber' | 'gray' }) {
  const fill = { green: 'bg-[#13804A]', amber: 'bg-[#E08A2E]', gray: 'bg-[#9AA8A0]' }[tone]
  return (
    <div role="img" aria-label={label} className={cn('h-2.5 overflow-hidden rounded-full bg-[#E6ECE7]', className)}>
      <div className={cn('h-full rounded-full', fill)} style={{ width: barWidth(part, total) }} />
    </div>
  )
}
