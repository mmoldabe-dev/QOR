import { formatZatAmount, formatZec } from '../../lib/money'
import { cn } from '../../lib/utils'

export interface AmountProps {
  /** Строка zatoshi из контракта или bigint. Никогда не number. */
  zat: bigint | string
  /** Показать единицу «ZEC» */
  withUnit?: boolean
  /** Крупный размер для главного баланса */
  size?: 'sm' | 'md' | 'lg' | 'xl'
  className?: string
}

const sizeClass = {
  sm: 'text-xs',
  md: 'text-sm',
  lg: 'text-3xl font-semibold tracking-tight',
  xl: 'text-4xl font-bold tracking-tight md:text-5xl',
} as const

/** Компонент суммы: форматирование строго из zatoshi, tabular-nums. */
export function Amount({ zat, withUnit = true, size = 'md', className }: AmountProps) {
  const text = withUnit
    ? formatZatAmount(zat, { trimTrailingZeros: true })
    : formatZec(zat, { trimTrailingZeros: true })
  return <span className={cn('tabular', sizeClass[size], className)}>{text}</span>
}
