import type { CSSProperties } from 'react'
import { staggerDelay } from './pure'

/** Задержка появления i-го элемента каскада; при «уменьшить движение» css обнуляет её. */
export function staggerStyle(index: number, style?: CSSProperties): CSSProperties {
  return { ...style, animationDelay: `${staggerDelay(index)}ms` }
}
