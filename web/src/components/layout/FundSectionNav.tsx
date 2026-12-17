import { useQuery } from '@tanstack/react-query'
import { Link, useRouterState } from '@tanstack/react-router'
import { visibleFundSections, type FundSection } from '../../app/fund-sections'
import { fundOptions } from '../../api/queries'
import { cn } from '../../lib/utils'
import { useChatUnread } from '../../lib/chat-unread'
import { FundHeader } from '../fund/FundHeader'

const FUND_PATH = /^\/funds\/([^/]+)(?:\/|$)/

function isActive(section: FundSection, fundId: string, pathname: string): boolean {
  const base = `/funds/${fundId}`
  const target = section.to.replace('$fundId', fundId)
  return target === base ? pathname === base : pathname === target || pathname.startsWith(`${target}/`)
}

/** Шапка фонда и навигация по его разделам: на каждом экране /funds/<id>/…; на узких экранах вкладки прокручиваются. */
export function FundSectionNav() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const fundId = FUND_PATH.exec(pathname)?.[1]
  const enabled = fundId !== undefined && fundId !== 'new'
  const fundQuery = useQuery({ ...fundOptions(fundId ?? ''), enabled })
  const unreadChat = useChatUnread(fundId ?? '')
  if (!enabled || !fundQuery.data) return null
  const fund = fundQuery.data
  const sections = visibleFundSections({ fund, role: fund.my_role, isTemporary: fund.type === 'temporary' })

  return (
    <>
      <FundHeader fundId={fund.id} />
      <nav aria-label="Разделы фонда" className="-mx-4 mb-6 overflow-x-auto px-4 pb-1 md:mx-0 md:px-0">
        <ul className="flex w-max min-w-full list-none gap-1.5 md:w-full md:flex-wrap">
          {sections.map((section) => {
            const Icon = section.icon
            const active = isActive(section, fundId, pathname)
            const className = cn(
              'flex h-10 items-center gap-1.5 whitespace-nowrap rounded-full border px-3 text-sm font-bold outline-offset-2 transition-colors focus-visible:outline-2 focus-visible:outline-ring',
              active ? 'border-[#14231C] bg-[#14231C] text-white' : 'border-[#CFD9D2] bg-white text-[#14231C] hover:bg-[#F1F5F2]',
            )
            const content = (
              <>
                <Icon className="size-4" strokeWidth={1.8} aria-hidden />
                {section.label}
                {section.key === 'chat' && unreadChat > 0 && (
                  <span className="rounded-full bg-[#FFE1DC] px-[7px] py-[2px] text-[11px] font-bold leading-none text-[#A5200F]" aria-label={`Непрочитанных сообщений: ${unreadChat}`}>
                    {Math.min(unreadChat, 99)}
                  </span>
                )}
              </>
            )
            return (
              <li key={section.key}>
                <Link to={section.to} params={{ fundId }} className={className} aria-current={active ? 'page' : undefined}>
                  {content}
                </Link>
              </li>
            )
          })}
        </ul>
      </nav>
    </>
  )
}
