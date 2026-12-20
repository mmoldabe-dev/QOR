import { translate } from '../../i18n/translate'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Receipt } from 'lucide-react'
import { flattenPages, splitsInfiniteOptions } from '../../api/queries'
import { errorText } from '../../api/errors'
import { Avatar } from '../../lib/avatars'
import { formatDateTime } from '../../lib/dates'
import type { FundMembers } from '../../lib/members'
import { Amount } from '../money/Amount'
import { Alert, Skeleton, Spinner } from '../ui/feedback'
import { Loadable } from '../ui/states'
import { useFreshKeys } from '../../lib/motion/hooks'
import { cn } from '../../lib/utils'

/** Лента разделённых расходов от новых к старым с догрузкой. */
export function SplitsList({ fundId, directory }: { fundId: string; directory: FundMembers }) {
  const query = useInfiniteQuery(splitsInfiniteOptions(fundId))
  const splits = flattenPages(query.data)
  const { nameOf, me } = directory
  const fresh = useFreshKeys(splits.map((s) => s.id), 'head', query.isSuccess)

  return (
    <section className="card !p-[24px_28px_12px]" aria-labelledby="splits-title">
      <h2 id="splits-title" className="text-xl font-extrabold">{translate("Разделённые расходы")}</h2>
      <Loadable
        pending={query.isPending}
        skeleton={
          <div className="mt-4 space-y-3">
            <Skeleton className="h-20 rounded-[16px]" />
            <Skeleton className="h-20 rounded-[16px]" />
          </div>
        }
      >
        {() => (
          <>
          {query.isError && (
            <Alert variant="destructive" className="mt-4">
              {errorText(query.error)}{' '}
              <button type="button" className="lnk" onClick={() => void query.refetch()}>{translate("Повторить")}</button>
            </Alert>
          )}
          {query.isSuccess && splits.length === 0 && (
            <div className="grid place-items-center gap-2 py-10 text-center">
              <span className="ic bg-[#EEF2EF] text-[#5B6B62]">
                <Receipt className="size-6" strokeWidth={1.8} />
              </span>
              <p className="text-[15px] font-bold">{translate("Пока расходов нет")}</p>
              <p className="mut max-w-[320px] text-[14px]">{translate("Запишите общий расход выше: доли и долги появятся здесь и в блоке «Долги».")}</p>
            </div>
          )}
          <ul className="stagger-fade mt-2 list-none p-0">
            {splits.map((split) => (
              <li key={split.id} className={cn('sep py-4', fresh.has(split.id) && 'flash')} data-testid="split-item">
                <div className="row flex-wrap justify-between gap-x-4 gap-y-1">
                  <div className="min-w-0">
                    <div className="truncate text-base font-extrabold">{split.title}</div>
                    <div className="mut mt-0.5 text-[13px]">{translate("Заплатил(а) ")}{nameOf(split.paid_by_member_id)} · {formatDateTime(split.created_at)}
                    </div>
                  </div>
                  <Amount zat={split.total_zat} animate className="text-[17px] font-extrabold" />
                </div>
                <ul className="mt-3 flex list-none flex-wrap gap-2 p-0" aria-label={translate("Доли расхода «{0}»", split.title)}>
                  {split.shares.map((share) => (
                    <li
                      key={share.member_id}
                      className={`row gap-2 rounded-full border py-1 pl-1 pr-3 text-[13px] ${share.member_id === me?.id ? 'border-[#9FD3B3] bg-[#F0F9F3]' : 'border-[#E3EAE4] bg-white'}`}
                    >
                      <Avatar name={nameOf(share.member_id)} size="sm" className="!size-7 !text-[11px]" />
                      <span className="font-bold">{nameOf(share.member_id)}</span>
                      <Amount fiat="inline" zat={share.share_zat} className="text-[13px]" />
                    </li>
                  ))}
                </ul>
              </li>
            ))}
          </ul>
          </>
        )}
      </Loadable>
      {query.hasNextPage && (
        <div className="sep py-4 text-center">
          <button type="button" className="btn btn-bo" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
            {query.isFetchingNextPage && <Spinner />}{translate("Показать ещё")}</button>
        </div>
      )}
    </section>
  )
}
