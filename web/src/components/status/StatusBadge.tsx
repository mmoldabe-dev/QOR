import { useChanged } from '../../lib/motion/hooks'
import { ToneBadge } from '../ui/badge'
import {
  FUND_STATUS_META,
  FUND_TYPE_META,
  KEYGEN_STATUS_META,
  PROPOSAL_STATUS_META,
  SIGNING_STATUS_META,
  type FundStatus,
  type FundType,
  type GuaranteeStatus,
  type LoanStatus,
  type PotStatus,
  GUARANTEE_STATUS_META,
  LOAN_STATUS_META,
  POT_STATUS_META,
  type KeygenStatus,
  type ProposalStatus,
  type SigningStatus,
  type Tone,
} from '../../lib/statuses'

type MetaMap = Record<string, { label: string; tone: Tone }>

function StatusBadge({ meta, status }: { meta: MetaMap; status: string }) {
  const current = meta[status] ?? { label: status, tone: 'muted' as const }
  // Смена статуса вживую: новый бейдж проявляется поверх, а не мигает
  const changes = useChanged(status)
  return (
    <ToneBadge key={changes} tone={current.tone} className={changes > 0 ? 'swap-in' : undefined}>
      {current.label}
    </ToneBadge>
  )
}

export function ProposalStatusBadge({ status }: { status: ProposalStatus }) {
  return <StatusBadge meta={PROPOSAL_STATUS_META} status={status} />
}

export function FundStatusBadge({ status }: { status: FundStatus }) {
  return <StatusBadge meta={FUND_STATUS_META} status={status} />
}

export function FundTypeBadge({ type }: { type: FundType }) {
  return <StatusBadge meta={FUND_TYPE_META} status={type} />
}

export function KeygenStatusBadge({ status }: { status: KeygenStatus }) {
  return <StatusBadge meta={KEYGEN_STATUS_META} status={status} />
}

export function SigningStatusBadge({ status }: { status: SigningStatus }) {
  return <StatusBadge meta={SIGNING_STATUS_META} status={status} />
}

export function PotStatusBadge({ status }: { status: PotStatus }) {
  return <StatusBadge meta={POT_STATUS_META} status={status} />
}

export function LoanStatusBadge({ status }: { status: LoanStatus }) {
  return <StatusBadge meta={LOAN_STATUS_META} status={status} />
}

export function GuaranteeStatusBadge({ status }: { status: GuaranteeStatus }) {
  return <StatusBadge meta={GUARANTEE_STATUS_META} status={status} />
}
