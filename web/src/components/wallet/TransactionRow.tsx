import { ArrowDownLeft, ArrowUpRight } from 'lucide-react'
import type { components } from '../../api/types.gen'
import { Badge } from '../ui/badge'
import { Amount } from '../money/Amount'
import { explorerTxUrl, formatDateShort } from '../../lib/dates'
import { cn } from '../../lib/utils'

type ChainTransaction = components['schemas']['ChainTransaction']

function chip(tx: ChainTransaction): { label: string; tone: 'success' | 'warning' | 'destructive' | 'info' } | null {
  if (tx.direction === 'incoming') return tx.status === 'pending' ? { label: 'Ожидает', tone: 'warning' } : { label: 'Пополнение', tone: 'success' }
  switch (tx.status) {
    case 'confirmed':
      return { label: 'Оплачено', tone: 'success' }
    case 'pending':
      return { label: 'Ожидает', tone: 'warning' }
    case 'failed':
      return { label: 'Ошибка', tone: 'destructive' }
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
        <p className="truncate text-sm font-medium">{title ?? (incoming ? 'Пополнение фонда' : 'Расход фонда')}</p>
        <p className="truncate text-xs text-muted-foreground">
          {subtitle ?? `${formatDateShort(tx.detected_at)} · ${tx.confirmations} подтв.`}
        </p>
      </div>
      <div className="text-right">
        <p className={cn('text-sm font-semibold tabular', incoming && 'text-success')}>
          {incoming ? '+' : '\u2212'}
          <Amount zat={tx.amount_zat} withUnit={false} className="ml-0.5" />
          <span className="ml-1 text-xs font-normal text-muted-foreground">ZEC</span>
        </p>
        {tx.fee_zat && tx.fee_zat !== '0' && !incoming && (
          <p className="text-[11px] tabular text-muted-foreground">
            комиссия <Amount zat={tx.fee_zat} withUnit={false} />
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
