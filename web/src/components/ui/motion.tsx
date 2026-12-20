import { translate } from '../../i18n/translate'
import { Check, Copy } from 'lucide-react'
import { createElement, useRef, type ComponentProps, type ReactNode } from 'react'
import { useChanged, useInView } from '../../lib/motion/hooks'
import { staggerStyle } from '../../lib/motion/style'
import { cn } from '../../lib/utils'

type RevealTag = 'div' | 'section' | 'article' | 'li' | 'aside' | 'ul' | 'header' | 'p' | 'span'

export type RevealProps = Omit<ComponentProps<'div'>, 'ref'> & {
  as?: RevealTag
  /** Место в каскаде родителя; 0 — без задержки. */
  index?: number
  /** Только растворение, без сдвига (текст внутри уже сдвигаемого блока). */
  fade?: boolean
}

/** Блок, который при появлении плавно выезжает; список блоков — передавайте index. */
export function Reveal({ as = 'div', index = 0, fade = false, className, style, ...props }: RevealProps) {
  return createElement(as, { ...props, className: cn(fade ? 'enter-fade' : 'enter', className), style: staggerStyle(index, style) })
}

/** Блок, который появляется, когда прокрутка доходит до него (лендинг). */
export function ScrollReveal({ as = 'div', index = 0, className, style, ...props }: Omit<RevealProps, 'fade'>) {
  const ref = useRef<HTMLDivElement>(null)
  const visible = useInView(ref)
  const Tag = as as 'div'
  return <Tag {...props} ref={ref} className={cn(visible ? 'reveal-in' : 'reveal-pending', className)} style={staggerStyle(index, style)} />
}

/** Элемент списка, который при удалении сворачивается на месте (useExitingItems). */
export function ExitItem({ exiting, className, children }: { exiting: boolean; className?: string; children: ReactNode }) {
  return (
    <div className={cn('presence', className)} data-exiting={exiting}>
      <div className="presence-inner">{children}</div>
    </div>
  )
}

/** Раскрывающийся блок: высота плавно меняется через grid-template-rows, скрытое содержимое недоступно. */
export function Collapse({ open, className, children }: { open: boolean; className?: string; children: ReactNode }) {
  return (
    <div className={cn('collapse', className)} data-open={open} inert={!open}>
      <div className="collapse-inner">{children}</div>
    </div>
  )
}

/** Тонкая полоса «обновляется» вдоль верхней кромки блока с position: relative. */
export function FetchBar({ active }: { active: boolean }) {
  return <span className="fetch-bar" data-active={active} aria-hidden />
}

/** Значение, которое коротко «вздрагивает» при изменении (счёт голосов); на первом показе спокойно. */
export function Pulse({ value, className, children }: { value: unknown; className?: string; children: ReactNode }) {
  const changes = useChanged(value)
  return (
    <span key={changes} className={cn('inline-block', changes > 0 && 'pulse-once', className)}>
      {children}
    </span>
  )
}

/** Элемент, который при смене значения (например, статуса) проявляется заново, а не мигает; первый показ без анимации. */
export function Swap({ as = 'span', value, className, ...props }: Omit<RevealProps, 'fade' | 'index'> & { value: unknown }) {
  const changes = useChanged(value)
  return createElement(as, { ...props, key: changes, className: cn(changes > 0 && 'swap-in', className) })
}

/** Галочка «готово»: круг появляется, штрих дорисовывается. */
export function SuccessCheck({ className, label = translate("Готово") }: { className?: string; label?: string }) {
  return (
    <span role="img" aria-label={label} className={cn('check-pop inline-grid size-5 place-items-center rounded-full bg-[#13804A] text-white', className)}>
      <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <path className="check-path" d="m5 12.5 4.5 4.5L19 7.5" />
      </svg>
    </span>
  )
}

/** Иконка кнопки «Копировать»: после копирования копия сменяется галочкой. */
export function CopyGlyph({ copied, className }: { copied: boolean; className?: string }) {
  const Icon = copied ? Check : Copy
  return <Icon key={String(copied)} className={cn('pop-in', className)} aria-hidden />
}
