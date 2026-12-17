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
  lg: 'text-[36px] font-extrabold tracking-[-0.02em]',
  xl: 'text-4xl font-extrabold tracking-[-0.02em] md:text-[56px]',
} as const

/** Компонент суммы: форматирование строго из zatoshi, tabular-nums. */
export function Amount({ zat, withUnit = true, size = 'md', className }: AmountProps) {
  const text = withUnit
    ? formatZatAmount(zat, { trimTrailingZeros: true })
    : formatZec(zat, { trimTrailingZeros: true })
  return <span className={cn('tabular', sizeClass[size], className)}>{text}</span>
}
