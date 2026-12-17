import { cn } from './utils'

const HUES = ['#C26A3D', '#7A6BC4', '#3E8E7E', '#D0617F', '#4A78C2', '#0F6B45', '#B54708']

function hueFor(name: string): string {
  let hash = 0
  for (let i = 0; i < name.length; i++) hash = (hash * 31 + name.charCodeAt(i)) % 997
  return HUES[hash % HUES.length] ?? '#3E8E7E'
}

export function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/).slice(0, 2)
  return parts.map((p) => (p[0] ?? '').toUpperCase()).join('') || '?'
}

/** Аватар с инициалами: цвет стабилен для имени, без внешних картинок. */
export function Avatar({ name, size = 'md', className }: { name: string; size?: 'sm' | 'md' | 'lg'; className?: string }) {
  const sizeClass = { sm: 'size-9 text-sm', md: 'size-11 text-[15px]', lg: 'size-12 text-base' }[size]
  return (
    <span
      aria-hidden
      className={cn('av', sizeClass, className)}
      style={{ backgroundColor: hueFor(name) }}
    >
      {initialsOf(name)}
    </span>
  )
}
