import { translate } from '../i18n/translate'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { BarChart3, Table2 } from 'lucide-react'
import { lazy, Suspense, useMemo, useState, type ReactNode } from 'react'
import { analyticsOptions, type AnalyticsBucket } from '../api/queries'
import { PageHeader } from '../components/layout/PageHeader'
import { errorText } from '../api/errors'
import { Amount } from '../components/money/Amount'
import { BarFill } from '../components/money/ProgressBar'
import { FetchBar } from '../components/ui/motion'
import { Loadable } from '../components/ui/states'
import { Alert, Skeleton } from '../components/ui/feedback'
import { Avatar } from '../lib/avatars'
import { BUCKETS, isEmptySeries, PRESETS, resolveRange, sharePercent, summarize, toChartRows, type ChartRow, type RangePreset } from '../lib/analytics'
import { dayKey } from '../lib/calendar'
import { useFundMembers } from '../lib/members'
import { parseZatString } from '../lib/money'
import { cn } from '../lib/utils'

// Recharts тяжёлый: график грузится отдельным чанком, когда он нужен
const BalanceChart = lazy(() => import('../components/analytics/Charts').then((m) => ({ default: m.BalanceChart })))
const FlowChart = lazy(() => import('../components/analytics/Charts').then((m) => ({ default: m.FlowChart })))
const FeesChart = lazy(() => import('../components/analytics/Charts').then((m) => ({ default: m.FeesChart })))

function shortAddress(address: string): string {
  return address.length <= 22 ? address : `${address.slice(0, 12)}…${address.slice(-8)}`
}

function Tile({ label, zat, tone }: { label: string; zat: bigint | null; tone: string }) {
  return (
    <div className="card !p-[18px_20px]">
      <div className="row gap-2 text-[13px] font-bold text-[#5B6B62]">
        <span className={cn('size-2.5 rounded-full', tone)} aria-hidden />
        {label}
      </div>
      <div className="mt-2 text-[22px] font-extrabold leading-tight tracking-[-0.01em]" data-testid={`tile-${label}`}>
        {zat === null ? '—' : <Amount zat={zat} animate className="!text-[22px] !font-extrabold" />}
      </div>
    </div>
  )
}

type Column = { key: keyof ChartRow; label: string }

/** График с переключателем на таблицу: текстовая альтернатива для скринридеров и точных чисел. */
function ChartCard({ title, subtitle, rows, columns, children }: { title: string; subtitle: string; rows: ChartRow[]; columns: Column[]; children: ReactNode }) {
  const [asTable, setAsTable] = useState(false)
  return (
    <section className="card !p-[22px_24px]" aria-label={title}>
      <div className="row flex-wrap justify-between gap-2">
        <div>
          <h2 className="text-[18px] font-extrabold">{title}</h2>
          <p className="mut mt-0.5 text-[13px]">{subtitle}</p>
        </div>
        <button type="button" aria-pressed={asTable} onClick={() => setAsTable((v) => !v)} className="btn btn-bo !min-h-10 !px-3 !text-[13px]">
          {asTable ? <BarChart3 className="size-4" strokeWidth={1.8} /> : <Table2 className="size-4" strokeWidth={1.8} />}
          {asTable ? translate("График") : translate("Таблица")}
        </button>
      </div>
      <div key={String(asTable)} className="enter-fade mt-3">
        {asTable ? (
          <div className="max-h-[300px] overflow-auto">
            <table className="w-full min-w-[360px] border-collapse text-[13px]">
              <caption className="sr-only">{title}</caption>
              <thead>
                <tr className="text-left text-[#5B6B62]">
                  <th scope="col" className="py-2 pr-3 font-bold">{translate("Период")}</th>
                  {columns.map((c) => (
                    <th key={c.key} scope="col" className="py-2 pl-3 text-right font-bold">
                      {c.label}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={row.start} className="border-t border-[#EAF0EB]">
                    <th scope="row" className="py-2 pr-3 text-left font-medium">
                      {row.label}
                    </th>
                    {columns.map((c) => (
                      <td key={c.key} className="tabular py-2 pl-3 text-right">
                        <Amount zat={row[c.key] as string} className="block !text-[1em]" />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <Suspense fallback={<Skeleton className="h-[260px]" />}>{children}</Suspense>
        )}
      </div>
    </section>
  )
}

/** Экран «Аналитика»: движение денег, остаток, взносы и получатели за выбранный период. */
export function AnalyticsPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/analytics' })
  const directory = useFundMembers(fundId)
  const [preset, setPreset] = useState<RangePreset>('30d')
  const [bucket, setBucket] = useState<AnalyticsBucket>('day')
  const [custom, setCustom] = useState(() => {
    const now = new Date()
    return { from: dayKey(new Date(now.getFullYear(), now.getMonth(), 1)), to: dayKey(now) }
  })
  // Границы суток, не мгновение: ключ запроса не дрожит от каждой перерисовки
  const today = useMemo(() => new Date(), [])
  const { range, error: rangeError } = useMemo(() => resolveRange(preset, custom, today), [preset, custom, today])

  const query = useQuery({
    ...analyticsOptions(fundId, range?.from.toISOString() ?? '', range?.to.toISOString() ?? '', bucket),
    enabled: range !== null,
    placeholderData: keepPreviousData,
  })
  const data = query.data
  const rows = useMemo(() => (data ? toChartRows(data.series, data.bucket) : []), [data])
  const totals = useMemo(() => (data ? summarize(data.series) : null), [data])
  const depositTotal = useMemo(() => (data ? data.by_member.reduce((acc, m) => acc + parseZatString(m.deposits_zat), 0n) : 0n), [data])
  const empty = data ? isEmptySeries(data.series) : false

  return (
    <div className="stagger">
      <PageHeader title={translate("Аналитика")} subtitle={translate("Поступления, расходы, комиссии и остаток фонда по периодам")} />

      <div className="card relative !p-[18px_22px]">
        <FetchBar active={query.isFetching && !query.isPending} />
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div role="radiogroup" aria-label={translate("Период")} className="flex flex-wrap gap-2">
            {PRESETS.map((p) => (
              <button
                key={p.id}
                type="button"
                role="radio"
                aria-checked={preset === p.id}
                onClick={() => {
                  setPreset(p.id)
                  setBucket(p.bucket)
                }}
                className={cn('chip', preset === p.id && 'chip-on')}
              >
                {p.label}
              </button>
            ))}
          </div>
          <div>
            <label className="l" htmlFor="analytics-bucket">{translate("Группировка")}</label>
            <select id="analytics-bucket" className="f appearance-none !h-10 !w-[170px]" value={bucket} onChange={(e) => setBucket(e.target.value as AnalyticsBucket)}>
              {BUCKETS.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.label}
                </option>
              ))}
            </select>
          </div>
        </div>
        {preset === 'custom' && (
          <div className="mt-4 flex flex-wrap items-end gap-3">
            <div>
              <label className="l" htmlFor="analytics-from">{translate("С")}</label>
              <input id="analytics-from" type="date" className="f !h-10 !w-[160px]" value={custom.from} onChange={(e) => setCustom((c) => ({ ...c, from: e.target.value }))} />
            </div>
            <div>
              <label className="l" htmlFor="analytics-to">{translate("По")}</label>
              <input id="analytics-to" type="date" className="f !h-10 !w-[160px]" value={custom.to} onChange={(e) => setCustom((c) => ({ ...c, to: e.target.value }))} />
            </div>
          </div>
        )}
        {rangeError && <p className="shake mt-3 text-[13px] font-bold text-destructive">{rangeError}</p>}
      </div>

      {query.isError && (
        <Alert variant="destructive" className="mt-5">
          {errorText(query.error)}{' '}
          <button type="button" className="lnk" onClick={() => void query.refetch()}>{translate("Повторить")}</button>
        </Alert>
      )}

      <Loadable
        pending={query.isPending && range !== null}
        className="no-enter"
        skeleton={
          <div className="mt-5 space-y-5">
            <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
              {[0, 1, 2, 3].map((i) => (
                <Skeleton key={i} className="h-[92px] rounded-[20px]" />
              ))}
            </div>
            <Skeleton className="h-[340px] rounded-[20px]" />
          </div>
        }
      >
        {() => data && totals && (
        <div className={cn('stagger stale-fade mt-5 space-y-5', query.isPlaceholderData && 'is-stale')}>
          <div className="stagger grid grid-cols-2 gap-4 lg:grid-cols-4">
            <Tile label={translate("Поступления")} zat={totals.inflow} tone="bg-[#13804A]" />
            <Tile label={translate("Расходы")} zat={totals.outflow} tone="bg-[#C26A3D]" />
            <Tile label={translate("Комиссии")} zat={totals.fees} tone="bg-[#7A6BC4]" />
            <Tile label={translate("Остаток на конец периода")} zat={totals.endBalance} tone="bg-[#14231C]" />
          </div>

          {empty ? (
            <div className="card grid place-items-center gap-2 py-12 text-center">
              <span className="ic bg-[#EEF2EF] text-[#5B6B62]">
                <BarChart3 className="size-6" strokeWidth={1.8} />
              </span>
              <p className="text-[16px] font-extrabold">{translate("За выбранный период движений нет")}</p>
              <p className="mut max-w-[360px] text-[14px]">{translate("Пополнения и расходы появятся здесь после подтверждения сетью. Попробуйте другой период.")}</p>
            </div>
          ) : (
            <>
              <ChartCard title={translate("Остаток фонда")} subtitle={translate("На конец каждого периода")} rows={rows} columns={[{ key: 'balanceZat', label: translate("Остаток") }]}>
                <BalanceChart rows={rows} />
              </ChartCard>
              <ChartCard
                title={translate("Поступления и расходы")}
                subtitle={translate("Подтверждённые операции по периодам")}
                rows={rows}
                columns={[
                  { key: 'inflowZat', label: translate("Поступления") },
                  { key: 'outflowZat', label: translate("Расходы") },
                ]}
              >
                <FlowChart rows={rows} />
              </ChartCard>
              <ChartCard title={translate("Комиссии сети")} subtitle={translate("Сколько ушло на комиссии")} rows={rows} columns={[{ key: 'feesZat', label: translate("Комиссии") }]}>
                <FeesChart rows={rows} />
              </ChartCard>
            </>
          )}

          <div className="stagger grid items-start gap-5 lg:grid-cols-2">
            <section className="card !p-[22px_24px]" aria-labelledby="by-member-title">
              <h2 id="by-member-title" className="text-[18px] font-extrabold">{translate("Взносы по участникам")}</h2>
              {data.by_member.length === 0 ? (
                <p className="mut mt-3 text-[14px]">{translate("В этом периоде взносов не было.")}</p>
              ) : (
                <ul className="stagger-fade mt-3 list-none p-0">
                  {data.by_member.map((m) => {
                    const percent = sharePercent(parseZatString(m.deposits_zat), depositTotal)
                    return (
                      <li key={m.member_id} className="sep py-3" data-testid="by-member">
                        <div className="row gap-3">
                          <Avatar name={directory.nameOf(m.member_id)} size="sm" />
                          <span className="min-w-0 flex-1 truncate text-[15px] font-bold">{directory.nameOf(m.member_id)}</span>
                          <Amount zat={m.deposits_zat} className="text-[14px] font-extrabold" />
                        </div>
                        <div className="mt-2 h-2 overflow-hidden rounded-full bg-[#ECEFEC]" role="img" aria-label={translate("Доля взносов: {0}%", percent)}>
                          <BarFill percent={percent} />
                        </div>
                      </li>
                    )
                  })}
                </ul>
              )}
            </section>

            <section className="card !p-[22px_24px]" aria-labelledby="recipients-title">
              <h2 id="recipients-title" className="text-[18px] font-extrabold">{translate("Крупнейшие получатели")}</h2>
              {data.top_recipients.length === 0 ? (
                <p className="mut mt-3 text-[14px]">{translate("Расходов в этом периоде не было.")}</p>
              ) : (
                <ol className="stagger-fade mt-3 list-none p-0">
                  {data.top_recipients.map((r, i) => (
                    <li key={r.recipient} className="row sep gap-3 py-3" data-testid="top-recipient">
                      <span className="grid size-8 flex-none place-items-center rounded-full bg-[#EEF2EF] text-[13px] font-extrabold">{i + 1}</span>
                      <div className="min-w-0 flex-1">
                        <div className="mono truncate text-[13px]" title={r.recipient}>
                          {shortAddress(r.recipient)}
                        </div>
                        <div className="mut text-[12px]">{translate("Переводов: ")}{r.count}</div>
                      </div>
                      <Amount zat={r.total_zat} className="text-[14px] font-extrabold" />
                    </li>
                  ))}
                </ol>
              )}
            </section>
          </div>
        </div>
        )}
      </Loadable>
    </div>
  )
}
