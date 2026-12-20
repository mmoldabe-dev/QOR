import { translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { Scale } from 'lucide-react'
import { contributionsOptions } from '../api/queries'
import { PageHeader } from '../components/layout/PageHeader'
import { Amount } from '../components/money/Amount'
import { ProgressBar } from '../components/money/ProgressBar'
import { EmptyState, ErrorState, ListSkeleton, Loadable, Note } from '../components/ui/states'
import { Avatar } from '../lib/avatars'
import { equityRows } from '../lib/contributions'
import { formatBps } from '../lib/money-forms'
import { useFundContext } from '../lib/use-fund-context'

const COLUMNS = [
  { key: 'deposits_zat', label: translate("Пополнил") },
  { key: 'borrowed_zat', label: translate("Занял") },
  { key: 'cover_received_zat', label: translate("Покрыли за него") },
  { key: 'cover_paid_zat', label: translate("Покрыл как гарант") },
] as const

/** Чистые вклады участников: по ним делится остаток фонда при закрытии. */
export function ContributionsPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/contributions' })
  const { nameOf, myMember } = useFundContext(fundId)
  const query = useQuery(contributionsOptions(fundId))
  const { rows, total } = equityRows(query.data?.items ?? [])

  return (
    <div className="stagger">
      <PageHeader title={translate("Вклады участников")} subtitle={translate("Кто сколько вложил в общий фонд и на какую долю может рассчитывать")} />

      <Loadable pending={query.isPending} skeleton={<ListSkeleton rows={3} className="h-20" />} className="no-enter">
        {() => (
          <>
          {query.isError && <ErrorState error={query.error} onRetry={() => void query.refetch()} />}
          {query.isSuccess && rows.length === 0 && <EmptyState icon={<Scale className="size-6" strokeWidth={1.8} />} title={translate("Вкладов пока нет")} text={translate("Они появятся после первого подтверждённого пополнения участником.")} />}

          {rows.length > 0 && (
            <div className="space-y-5 enter">
              <div className="card hidden overflow-x-auto !p-0 md:block">
                <table className="w-full min-w-[760px] border-collapse text-left text-[14px]">
                  <thead>
                    <tr className="text-[13px] text-[#5B6B62]">
                      <th scope="col" className="px-5 py-3.5 font-bold">{translate("Участник")}</th>
                      {COLUMNS.map((col) => (
                        <th key={col.key} scope="col" className="px-3 py-3.5 text-right font-bold">{col.label}</th>
                      ))}
                      <th scope="col" className="px-5 py-3.5 text-right font-bold">{translate("Чистый вклад")}</th>
                      <th scope="col" className="w-[190px] px-5 py-3.5 font-bold">{translate("Доля")}</th>
                    </tr>
                  </thead>
                  <tbody className="stagger-fade">
                    {rows.map(({ contribution: c, bps, clamped }) => (
                      <tr key={c.member_id} className="border-t border-[#EAF0EB]">
                        <th scope="row" className="px-5 py-3.5 font-bold">
                          <span className="flex items-center gap-3">
                            <Avatar name={nameOf(c.member_id)} size="sm" />
                            {nameOf(c.member_id)}
                            {c.member_id === myMember?.id && <span className="mut text-[12px] font-semibold">{translate("вы")}</span>}
                          </span>
                        </th>
                        {COLUMNS.map((col) => (
                          <td key={col.key} className="px-3 py-3.5 text-right">
                            <Amount zat={c[col.key]} />
                          </td>
                        ))}
                        <td className="px-5 py-3.5 text-right font-extrabold">
                          <Amount zat={c.net_zat} animate />
                          {clamped && <span className="mut block text-[11px] font-semibold">{translate("меньше нуля считается как 0")}</span>}
                        </td>
                        <td className="px-5 py-3.5">
                          <ProgressBar part={c.net_zat} total={total} label={translate("Доля {0}", formatBps(bps))} className="!h-2" />
                          <span className="mut mt-1 block text-[12px] font-bold">{formatBps(bps)}</span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              <div className="stagger space-y-3 md:hidden">
                {rows.map(({ contribution: c, bps, clamped }) => (
                  <section key={c.member_id} className="card">
                    <div className="row">
                      <Avatar name={nameOf(c.member_id)} size="md" />
                      <div className="min-w-0 flex-1 font-extrabold">{nameOf(c.member_id)}{c.member_id === myMember?.id && <span className="mut ml-1.5 text-[12px] font-semibold">{translate("вы")}</span>}</div>
                      <b className="text-[#13683A]">{formatBps(bps)}</b>
                    </div>
                    <ProgressBar className="mt-3" part={c.net_zat} total={total} label={translate("Доля {0}", formatBps(bps))} />
                    <dl className="mt-3 text-[14px]">
                      {COLUMNS.map((col) => (
                        <div key={col.key} className="row sep justify-between py-2">
                          <dt className="mut">{col.label}</dt>
                          <dd><Amount zat={c[col.key]} /></dd>
                        </div>
                      ))}
                      <div className="row sep justify-between py-2 font-extrabold">
                        <dt>{translate("Чистый вклад")}</dt>
                        <dd><Amount zat={c.net_zat} /></dd>
                      </div>
                    </dl>
                    {clamped && <p className="mut text-[12px]">{translate("Меньше нуля считается как 0.")}</p>}
                  </section>
                ))}
              </div>

              <Note>
                <b>{translate("Как считается чистый вклад.")}</b>{translate(" Пополнения участника, минус выданные ему займы, плюс то, что за него покрыли гаранты, минус то, что он покрыл как гарант. Если получилось меньше нуля, считается 0. Остаток фонда при закрытии делится между участниками пропорционально чистым вкладам. Сейчас в сумме вкладов: ")}<Amount zat={total} className="font-extrabold" />.
              </Note>
            </div>
          )}
          </>
        )}
      </Loadable>
    </div>
  )
}
