import { translate } from '../../i18n/translate'
import { ArrowDownLeft, ArrowUpRight } from 'lucide-react'
import type { components } from '../../api/types.gen'
import { Badge } from '../ui/badge'
import { Amount } from '../money/Amount'
import { explorerTxUrl, formatDateShort } from '../../lib/dates'
import { cn } from '../../lib/utils'

type ChainTransaction = components['schemas']['ChainTransaction']

function chip(tx: ChainTransaction): { label: string; tone: 'success' | 'warning' | 'destructive' | 'info' } | null {
  if (tx.direction === 'incoming') return tx.status === 'pending' ? { label: translate("Ожидает"), tone: 'warning' } : { label: translate("Пополнение"), tone: 'success' }
  switch (tx.status) {
    case 'confirmed':
      return { label: translate("Оплачено"), tone: 'success' }
    case 'pending':
      return { label: translate("Ожидает"), tone: 'warning' }
    case 'failed':
      return { label: translate("Ошибка"), tone: 'destructive' }
  }
}

/** Строка транзакции как в макете: иконка, название, дата, сумма со знаком, статус. */
export function TransactionRow({
  tx,
  title,
  subtitle,
  onOpen,
}: {
  tx: ChainTransaction
  title?: string
  subtitle?: string
  onOpen?: () => void
}) {
  const chipMeta = chip(tx)
  const incoming = tx.direction === 'incoming'
  const Icon = incoming ? ArrowDownLeft : ArrowUpRight
  const content = (
    <div className="flex items-center gap-3 py-2.5">
      <span
        className={cn(
          'grid size-9 shrink-0 place-items-center rounded-full',
          incoming ? 'bg-success/15 text-success' : 'bg-muted text-muted-foreground',
        )}
      >
        <Icon className="size-4" />
      </span>
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">{title ?? (incoming ? translate("Пополнение фонда") : translate("Расход фонда"))}</p>
        <p className="truncate text-xs text-muted-foreground">
          {subtitle ?? translate("{0} · {1} подтв.", formatDateShort(tx.detected_at), tx.confirmations)}
        </p>
      </div>
      <div className="text-right">
        <Amount
          zat={incoming ? tx.amount_zat : -BigInt(tx.amount_zat)}
          prefix={incoming ? '+' : undefined}
          className={cn('block font-semibold', incoming && 'text-success')}
        />
        {tx.fee_zat && tx.fee_zat !== '0' && !incoming && (
          <p className="text-[11px] tabular text-muted-foreground">{translate("комиссия ")}<Amount zat={tx.fee_zat} fiat="inline" size="sm" />
          </p>
        )}
      </div>
      {chipMeta && <Badge tone={chipMeta.tone}>{chipMeta.label}</Badge>}
    </div>
  )
  if (!onOpen) return content
  return (
    <button type="button" onClick={onOpen} className="block w-full text-left hover:opacity-80">
      {content}
    </button>
  )
}

export function txExplorerUrl(txid: string): string {
  return explorerTxUrl(txid)
}
