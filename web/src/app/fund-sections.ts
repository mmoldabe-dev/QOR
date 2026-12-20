import { translate } from '../i18n/translate'
import { ArrowDownToLine, BarChart3, CalendarClock, CalendarDays, ClipboardList, Clock3, HandCoins, LayoutDashboard, PiggyBank, Receipt, Scale, Users, type LucideIcon } from 'lucide-react'
import type { components } from '../api/types.gen'

type Fund = components['schemas']['Fund']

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
  | '/funds/$fundId/analytics'
  | '/funds/$fundId/history'

type SectionBase = {
  key: string
  label: string
  icon: LucideIcon
}

export type FundSection = SectionBase & { to: FundSectionPath }

/**
 * Упорядоченный реестр разделов фонда: по нему строится навигация на каждом экране фонда
 * (components/layout/FundSectionNav). Новый раздел добавляется записью сюда и маршрутом в router.
 */
export const FUND_SECTIONS: readonly FundSection[] = [
  { key: 'overview', label: translate("Обзор"), icon: LayoutDashboard, to: '/funds/$fundId' },
  { key: 'proposals', label: translate("Заявки"), icon: ClipboardList, to: '/funds/$fundId/proposals' },
  { key: 'pots', label: translate("Копилки"), icon: PiggyBank, to: '/funds/$fundId/pots' },
  { key: 'loans', label: translate("Займы"), icon: HandCoins, to: '/funds/$fundId/loans' },
  { key: 'contributions', label: translate("Вклады"), icon: Scale, to: '/funds/$fundId/contributions' },
  { key: 'splits', label: translate("Долги"), icon: Receipt, to: '/funds/$fundId/splits' },
  { key: 'closing', label: translate("Закрытие"), icon: CalendarClock, to: '/funds/$fundId/closing' },
  { key: 'calendar', label: translate("Календарь"), icon: CalendarDays, to: '/funds/$fundId/calendar' },
  { key: 'analytics', label: translate("Аналитика"), icon: BarChart3, to: '/funds/$fundId/analytics' },
  { key: 'members', label: translate("Участники"), icon: Users, to: '/funds/$fundId/members' },
  { key: 'deposit', label: translate("Пополнить"), icon: ArrowDownToLine, to: '/funds/$fundId/deposit' },
  { key: 'history', label: translate("История"), icon: Clock3, to: '/funds/$fundId/history' },
]

/** Разделы, доступные в этом контексте. До создания ключа денежные разделы недоступны. */
export function visibleFundSections(fund: Fund): readonly FundSection[] {
  return fund.status === 'keygen'
    ? FUND_SECTIONS.filter((section) => section.key === 'overview' || section.key === 'members')
    : FUND_SECTIONS
}
