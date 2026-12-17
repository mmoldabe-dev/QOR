import { ArrowDownToLine, BarChart3, CalendarClock, CalendarDays, ClipboardList, Clock3, HandCoins, LayoutDashboard, MessageCircle, PiggyBank, Receipt, Scale, Users, type LucideIcon } from 'lucide-react'
import type { components } from '../api/types.gen'

type Fund = components['schemas']['Fund']
type Role = components['schemas']['Role']

export type FundSectionContext = { fund: Fund; role: Role; isTemporary: boolean }

/** Маршруты раздела внутри фонда: параметр один, $fundId. */
export type FundSectionPath =
  | '/funds/$fundId'
  | '/funds/$fundId/proposals'
  | '/funds/$fundId/pots'
  | '/funds/$fundId/loans'
  | '/funds/$fundId/contributions'
  | '/funds/$fundId/closing'
  | '/funds/$fundId/members'
  | '/funds/$fundId/deposit'
  | '/funds/$fundId/splits'
  | '/funds/$fundId/calendar'
  | '/funds/$fundId/chat'
  | '/funds/$fundId/analytics'

type SectionBase = {
  key: string
  label: string
  icon: LucideIcon
  show?: (ctx: FundSectionContext) => boolean
}

export type FundSection = SectionBase & ({ to: FundSectionPath } | { to: '/history'; global: true })

/**
 * Упорядоченный реестр разделов фонда: по нему строится навигация на каждом экране фонда
 * (components/layout/FundSectionNav). Новый раздел добавляется записью сюда и маршрутом в router.
 */
export const FUND_SECTIONS: readonly FundSection[] = [
  { key: 'overview', label: 'Обзор', icon: LayoutDashboard, to: '/funds/$fundId' },
  { key: 'proposals', label: 'Заявки', icon: ClipboardList, to: '/funds/$fundId/proposals' },
  { key: 'pots', label: 'Копилки', icon: PiggyBank, to: '/funds/$fundId/pots' },
  { key: 'loans', label: 'Займы', icon: HandCoins, to: '/funds/$fundId/loans' },
  { key: 'contributions', label: 'Вклады', icon: Scale, to: '/funds/$fundId/contributions' },
  { key: 'splits', label: 'Долги', icon: Receipt, to: '/funds/$fundId/splits' },
  { key: 'closing', label: 'Закрытие', icon: CalendarClock, to: '/funds/$fundId/closing', show: (ctx) => ctx.isTemporary },
  { key: 'calendar', label: 'Календарь', icon: CalendarDays, to: '/funds/$fundId/calendar' },
  { key: 'chat', label: 'Чат', icon: MessageCircle, to: '/funds/$fundId/chat' },
  { key: 'analytics', label: 'Аналитика', icon: BarChart3, to: '/funds/$fundId/analytics' },
  { key: 'members', label: 'Участники', icon: Users, to: '/funds/$fundId/members' },
  { key: 'deposit', label: 'Пополнить', icon: ArrowDownToLine, to: '/funds/$fundId/deposit' },
  { key: 'history', label: 'История', icon: Clock3, to: '/history', global: true },
]

/** Разделы, доступные в этом контексте. До создания ключа денежные разделы недоступны. */
export function visibleFundSections(ctx: FundSectionContext): FundSection[] {
  const keygenOnly = new Set(['overview', 'members'])
  return FUND_SECTIONS.filter((s) => (ctx.fund.status === 'keygen' ? keygenOnly.has(s.key) : true) && (s.show?.(ctx) ?? true))
}
