import { cn } from './utils'

const HUES = [142, 152, 168, 96, 180, 210, 30, 260]

function hueFor(name: string): number {
  let hash = 0
  for (let i = 0; i < name.length; i++) hash = (hash * 31 + name.charCodeAt(i)) % 997
  return HUES[hash % HUES.length] ?? 142
}

export function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/).slice(0, 2)
  return parts.map((p) => (p[0] ?? '').toUpperCase()).join('') || '?'
}

/** Аватар с инициалами: цвет стабилен для имени, без внешних картинок. */
export function Avatar({ name, size = 'md', className }: { name: string; size?: 'sm' | 'md' | 'lg'; className?: string }) {
  const hue = hueFor(name)
  const sizeClass = { sm: 'size-7 text-[10px]', md: 'size-9 text-xs', lg: 'size-12 text-sm' }[size]
  return (
    <span
      aria-hidden
      className={cn(
        'inline-flex shrink-0 items-center justify-center rounded-full font-semibold text-white ring-2 ring-white',
        sizeClass,
        className,
      )}
      style={{ backgroundColor: `hsl(${hue} 45% 42%)` }}
    >
      {initialsOf(name)}
    </span>
  )
}
