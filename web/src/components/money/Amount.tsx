import { formatKztPrimary } from '../../lib/fiat'
import { useCountUp } from '../../lib/motion/hooks'
import { useKztRate } from '../../lib/use-kzt-rate'
import { formatZatAmount, formatZec } from '../../lib/money'
import { cn } from '../../lib/utils'

export interface AmountProps {
  /** Строка zatoshi из контракта или bigint. */
  zat: bigint | string
  withUnit?: boolean
  size?: 'sm' | 'md' | 'lg' | 'xl'
  animate?: boolean
  /** ZEC второй строкой или рядом с тенге. «none» показывает только ZEC. */
  fiat?: 'below' | 'inline' | 'none'
  fractional?: boolean
  prefix?: '+'
  className?: string
}

const sizeClass = {
  sm: 'text-xs',
  md: 'text-sm',
  lg: 'text-[36px] font-extrabold tracking-[-0.02em]',
  xl: 'text-4xl font-extrabold tracking-[-0.02em] md:text-[56px]',
} as const

function AmountText({ zat, withUnit = true, size = 'md', fiat = 'below', fractional, prefix, className }: AmountProps) {
  const exchangeRate = useKztRate()
  const rate = fiat === 'none' ? undefined : exchangeRate
  const zec = withUnit ? formatZatAmount(zat, { trimTrailingZeros: true }) : formatZec(zat, { trimTrailingZeros: true })
  const big = size === 'lg' || size === 'xl'
  const kzt = rate && formatKztPrimary(zat, rate, fractional)
  const signedKzt = prefix && kzt?.startsWith('≈ ') ? kzt.replace('≈ ', '≈ +') : kzt

  return (
    <span className={cn('tabular whitespace-nowrap', sizeClass[size], className)}>
      {rate ? <span data-testid="fiat">{signedKzt}</span> : <>{prefix}{zec}</>}
      {rate && (
        <span className={cn(
          'tabular font-medium opacity-75',
          fiat === 'inline' ? 'ml-1.5 text-[0.85em]' : 'block leading-tight',
          fiat === 'below' && (big ? 'mt-0.5 text-[15px] font-semibold' : 'text-[12px]'),
        )}>
          {prefix}{zec}
        </span>
      )}
    </span>
  )
}

function AnimatedAmount(props: AmountProps) {
  const zat = useCountUp(BigInt(props.zat))
  return <AmountText {...props} zat={zat} />
}

export function Amount({ animate, ...props }: AmountProps) {
  return animate ? <AnimatedAmount {...props} /> : <AmountText {...props} />
}
