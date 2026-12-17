import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ChevronDown } from 'lucide-react'
import { fundOptions, membersOptions } from '../../api/queries'
import { formatDateShort } from '../../lib/dates'
import { pluralMembers } from '../../lib/plural'
import { FundAvatar } from './FundAvatar'

const TYPE_SUBTITLE = { permanent: 'Общий фонд', temporary: 'Временный фонд', family: 'Семейный фонд' } as const
const STATUS_SUBTITLE = { keygen: 'Ожидает создания ключа', closing: 'Фонд закрывается', closed: 'Фонд закрыт' } as const

/** Шапка фонда из макетов: аватар, название со стрелкой (к списку фондов), подпись. */
export function FundHeader({ fundId, heading = 'h2' }: { fundId: string; heading?: 'h1' | 'h2' }) {
  const fundQuery = useQuery(fundOptions(fundId))
  const membersQuery = useQuery(membersOptions(fundId))
  const fund = fundQuery.data
  if (!fund) return <div aria-hidden className="mb-3.5 h-[76px] md:mb-6 md:h-[72px]" />
  const count = membersQuery.data?.items.length
  const subtitle =
    fund.status !== 'active'
      ? STATUS_SUBTITLE[fund.status]
      : `${TYPE_SUBTITLE[fund.type]}${fund.ends_at ? ` · до ${formatDateShort(fund.ends_at).replace('.', '')}` : ''} · ${count ?? '…'} ${pluralMembers(count ?? 0)}`
  const Heading = heading
  return (
    <header className="mb-3.5 md:mb-6">
      <Link
        to="/funds"
        aria-label={`${fund.name}: к списку фондов`}
        className="flex items-center gap-3.5 rounded-[22px] outline-offset-4 focus-visible:outline-2 focus-visible:outline-ring md:gap-4"
      >
        <FundAvatar type={fund.type} className="size-[76px] rounded-[22px] md:size-[72px] md:rounded-[20px]" />
        <div className="min-w-0 flex-1 md:flex-initial">
          <div className="flex items-center gap-2">
            <Heading className="min-w-0 truncate text-2xl font-extrabold leading-tight tracking-[-0.02em] md:text-[30px]">{fund.name}</Heading>
            <ChevronDown className="size-6 flex-none text-[#3A4A41] max-md:hidden" strokeWidth={1.8} aria-hidden />
          </div>
          <p className="mut mt-0.5 text-sm md:mt-1 md:text-[15px]">{subtitle}</p>
        </div>
        <ChevronDown className="-rotate-90 size-6 flex-none text-[#3A4A41] md:hidden" strokeWidth={1.8} aria-hidden />
      </Link>
    </header>
  )
}
