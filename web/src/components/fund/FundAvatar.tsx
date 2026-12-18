import { House, Users } from 'lucide-react'
import { cn } from '../../lib/utils'

type FundType = 'permanent' | 'temporary' | 'family'

/** Аватар фонда по макету: горы на небе (постоянный), дом на меди (семейный), люди на индиго (временный). */
export function FundAvatar({ type = 'permanent', className }: { type?: FundType; className?: string }) {
  if (type !== 'permanent') {
    return (
      <span
        aria-hidden
        className={cn('grid flex-none place-items-center text-white', className)}
        style={{
          background: type === 'family' ? 'linear-gradient(135deg,#B26A3C,#E0A06A)' : 'linear-gradient(135deg,#5B6FC4,#8FA0E6)',
        }}
      >
        {type === 'family' ? <House className="size-[46%]" strokeWidth={1.8} /> : <Users className="size-[46%]" strokeWidth={1.8} />}
      </span>
    )
  }
  return (
    <span aria-hidden className={cn('relative flex-none overflow-hidden bg-gradient-to-b from-[#9CC8E6] from-0% via-[#DCEBF4] via-55% to-white', className)}>
      <svg viewBox="0 0 72 72" width="100%" height="100%" className="absolute inset-0">
        <polygon points="0,72 22,30 34,44 48,22 72,60 72,72" fill="#4F7F9A" />
        <polygon points="22,30 15,42 22,38 28,44" fill="#fff" />
        <polygon points="48,22 40,36 48,32 54,38" fill="#fff" />
        <polygon points="0,72 0,58 14,50 30,72" fill="#2E6B4F" />
        <polygon points="30,72 50,56 72,66 72,72" fill="#2E6B4F" />
      </svg>
    </span>
  )
}
