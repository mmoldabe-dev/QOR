import { useQuery } from '@tanstack/react-query'
import { Link, useRouterState } from '@tanstack/react-router'
import { visibleFundSections, type FundSection } from '../../app/fund-sections'
import { fundOptions } from '../../api/queries'
import { cn } from '../../lib/utils'
import { useChatUnread } from '../../lib/chat-unread'

const FUND_PATH = /^\/funds\/([^/]+)(?:\/|$)/

function isActive(section: FundSection, fundId: string, pathname: string): boolean {
  if ('global' in section) return pathname === section.to
  const base = `/funds/${fundId}`
  const target = section.to.replace('$fundId', fundId)
  return target === base ? pathname === base : pathname === target || pathname.startsWith(`${target}/`)
}

/** Навигация по разделам фонда: на каждом экране /funds/<id>/…; на мобильных прокручивается по горизонтали. */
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
    <nav aria-label="Разделы фонда" className="-mx-4 mb-5 overflow-x-auto px-4 md:mx-0 md:px-0">
      <ul className="flex w-max min-w-full list-none gap-1.5 rounded-[18px] border border-[#E3EAE4] bg-white p-1.5 md:w-full md:flex-wrap">
        {sections.map((section) => {
          const Icon = section.icon
          const active = isActive(section, fundId, pathname)
          const className = cn(
            'flex min-h-[40px] items-center gap-2 whitespace-nowrap rounded-[13px] px-3.5 text-sm font-bold transition-colors',
            active ? 'bg-accent text-[#13683A]' : 'text-[#3A4A41] hover:bg-[#F1F5F2]',
          )
          const content = (
            <>
              <Icon className="size-[18px]" strokeWidth={1.8} />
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
              {'global' in section ? (
                <Link to={section.to} className={className} aria-current={active ? 'page' : undefined}>
                  {content}
                </Link>
              ) : (
                <Link to={section.to} params={{ fundId }} className={className} aria-current={active ? 'page' : undefined}>
                  {content}
                </Link>
              )}
            </li>
          )
        })}
      </ul>
    </nav>
  )
}
