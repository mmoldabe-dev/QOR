import { useCountUp } from '../../lib/motion/hooks'
import { formatZatAmount, formatZec } from '../../lib/money'
import { cn } from '../../lib/utils'

export interface AmountProps {
  /** Строка zatoshi из контракта или bigint. Никогда не number. */
  zat: bigint | string
  /** Показать единицу «ZEC» */
  withUnit?: boolean
  /** Крупный размер для главного баланса */
  size?: 'sm' | 'md' | 'lg' | 'xl'
  /** Плавно докручивать число при смене значения; первый показ без анимации */
  animate?: boolean
  className?: string
}

const sizeClass = {
  sm: 'text-xs',
  md: 'text-sm',
  lg: 'text-[36px] font-extrabold tracking-[-0.02em]',
  xl: 'text-4xl font-extrabold tracking-[-0.02em] md:text-[56px]',
} as const

/** Текст суммы: форматирование строго из zatoshi. */
const zatText = (zat: bigint | string, withUnit: boolean): string =>
  withUnit ? formatZatAmount(zat, { trimTrailingZeros: true }) : formatZec(zat, { trimTrailingZeros: true })

/** Число, которое докручивается до нового значения; итог ровно из zatoshi цели. */
function CountUpText({ zat, withUnit = true }: { zat: bigint | string; withUnit?: boolean }) {
  const display = useCountUp(BigInt(zat))
  return <>{zatText(display, withUnit)}</>
}

/** Компонент суммы: форматирование строго из zatoshi, tabular-nums. */
export function Amount({ zat, withUnit = true, size = 'md', animate = false, className }: AmountProps) {
  return <span className={cn('tabular', sizeClass[size], className)}>{animate ? <CountUpText zat={zat} withUnit={withUnit} /> : zatText(zat, withUnit)}</span>
}
