import { dateLocale, translate } from '../../i18n/translate'
import { Area, AreaChart, Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { usePrefersReducedMotion } from '../../lib/motion/hooks'
import { zatToKzt } from '../../lib/fiat'
import { useKztRate } from '../../lib/use-kzt-rate'
import { formatZec } from '../../lib/money'
import { Amount } from '../money/Amount'
import type { ChartRow } from '../../lib/analytics'

const GRID = '#E3EAE4'
const AXIS = '#5B6B62'
const GREEN = '#13804A'
const ORANGE = '#C26A3D'
const PURPLE = '#7A6BC4'

const compactKzt = new Intl.NumberFormat(dateLocale, { notation: 'compact', maximumFractionDigits: 1 })

function useMoneyTick(): (value: number) => string {
  const rate = useKztRate()
  return (value) => {
    const zat = BigInt(Math.round(value))
    return rate ? `${compactKzt.format(zatToKzt(zat, rate))} ₸` : formatZec(zat, { trimTrailingZeros: true })
  }
}

type TipEntry = { payload: ChartRow }

function ChartTooltip({ active, payload, keys }: { active?: boolean; payload?: TipEntry[]; keys: ReadonlyArray<{ field: 'inflowZat' | 'outflowZat' | 'feesZat' | 'balanceZat'; label: string; color: string }> }) {
  const row = payload?.[0]?.payload
  if (!active || !row) return null
  return (
    <div className="rounded-xl border border-[#E3EAE4] bg-white px-3 py-2 text-[13px] shadow-lg">
      <div className="mb-1 font-extrabold">{row.label}</div>
      {keys.map((k) => (
        <div key={k.field} className="flex items-center justify-between gap-4">
          <span className="flex items-center gap-1.5 text-[#5B6B62]">
            <span className="size-2.5 rounded-full" style={{ background: k.color }} />
            {k.label}
          </span>
          <b className="text-right"><Amount zat={row[k.field]} className="block !text-[13px]" /></b>
        </div>
      ))}
    </div>
  )
}

/** Рисование графиков при показе и смене данных; при «уменьшить движение» сразу готовый график. */
function useDraw(): { isAnimationActive: boolean; animationDuration: number; animationEasing: 'ease-out' } {
  return { isAnimationActive: !usePrefersReducedMotion(), animationDuration: 650, animationEasing: 'ease-out' }
}

const margin = { top: 8, right: 8, bottom: 0, left: 0 }
const axisProps = { tick: { fill: AXIS, fontSize: 12 }, tickLine: false, axisLine: false } as const

export function BalanceChart({ rows }: { rows: ChartRow[] }) {
  const draw = useDraw()
  const tick = useMoneyTick()
  return (
    <ResponsiveContainer width="100%" height={260}>
      <AreaChart data={rows} margin={margin}>
        <defs>
          <linearGradient id="balance-fill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={GREEN} stopOpacity={0.28} />
            <stop offset="100%" stopColor={GREEN} stopOpacity={0.02} />
          </linearGradient>
        </defs>
        <CartesianGrid stroke={GRID} vertical={false} />
        <XAxis dataKey="label" {...axisProps} minTickGap={24} />
        <YAxis {...axisProps} width={76} tickFormatter={tick} />
        <Tooltip content={<ChartTooltip keys={[{ field: 'balanceZat', label: translate("Остаток"), color: GREEN }]} />} />
        <Area type="monotone" dataKey="balance" stroke={GREEN} strokeWidth={2.5} fill="url(#balance-fill)" {...draw} />
      </AreaChart>
    </ResponsiveContainer>
  )
}

export function FlowChart({ rows }: { rows: ChartRow[] }) {
  const draw = useDraw()
  const tick = useMoneyTick()
  return (
    <ResponsiveContainer width="100%" height={260}>
      <BarChart data={rows} margin={margin} barCategoryGap="8%" barGap={1}>
        <CartesianGrid stroke={GRID} vertical={false} />
        <XAxis dataKey="label" {...axisProps} minTickGap={24} />
        <YAxis {...axisProps} width={76} tickFormatter={tick} />
        <Tooltip
          cursor={{ fill: '#F1F5F2' }}
          content={
            <ChartTooltip
              keys={[
                { field: 'inflowZat', label: translate("Поступления"), color: GREEN },
                { field: 'outflowZat', label: translate("Расходы"), color: ORANGE },
              ]}
            />
          }
        />
        <Legend iconType="circle" wrapperStyle={{ fontSize: 13 }} />
        <Bar dataKey="inflow" name={translate("Поступления")} fill={GREEN} radius={[3, 3, 0, 0]} {...draw} />
        <Bar dataKey="outflow" name={translate("Расходы")} fill={ORANGE} radius={[3, 3, 0, 0]} {...draw} />
      </BarChart>
    </ResponsiveContainer>
  )
}

export function FeesChart({ rows }: { rows: ChartRow[] }) {
  const draw = useDraw()
  const tick = useMoneyTick()
  return (
    <ResponsiveContainer width="100%" height={200}>
      <BarChart data={rows} margin={margin} barCategoryGap="12%">
        <CartesianGrid stroke={GRID} vertical={false} />
        <XAxis dataKey="label" {...axisProps} minTickGap={24} />
        <YAxis {...axisProps} width={76} tickFormatter={tick} />
        <Tooltip cursor={{ fill: '#F1F5F2' }} content={<ChartTooltip keys={[{ field: 'feesZat', label: translate("Комиссии"), color: PURPLE }]} />} />
        <Bar dataKey="fees" name={translate("Комиссии")} fill={PURPLE} radius={[3, 3, 0, 0]} {...draw} />
      </BarChart>
    </ResponsiveContainer>
  )
}
