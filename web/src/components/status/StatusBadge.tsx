import { ToneBadge } from '../ui/badge'
import {
  FUND_STATUS_META,
  FUND_TYPE_META,
  KEYGEN_STATUS_META,
  PROPOSAL_STATUS_META,
  SIGNING_STATUS_META,
  type FundStatus,
  type FundType,
  type KeygenStatus,
  type ProposalStatus,
  type SigningStatus,
} from '../../lib/statuses'

type MetaMap = Record<string, { label: string; tone: import('../../lib/statuses').Tone }>

function StatusBadge({ meta, status }: { meta: MetaMap; status: string }) {
  const current = meta[status] ?? { label: status, tone: 'neutral' as const }
  return <ToneBadge tone={current.tone}>{current.label}</ToneBadge>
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
