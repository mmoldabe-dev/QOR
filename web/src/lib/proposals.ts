import type { components } from '../api/types.gen'
import { POT_DIRECTION_META, PROPOSAL_KIND_META } from './statuses'

type Proposal = components['schemas']['Proposal']
type SigningIntent = components['schemas']['SigningIntent']

export type ProposalOutput = { address: string; amountZat: string }

/** Виды заявок, которым после голосования нужна подпись FROST и отправка в сеть. */
const SIGNED_KINDS: ReadonlySet<Proposal['kind']> = new Set(['spend', 'loan', 'reimbursement', 'closing'])

export function kindNeedsSignature(kind: Proposal['kind']): boolean {
  return SIGNED_KINDS.has(kind)
}

/** Подпись вида заявки; перенос в копилку уточняется направлением. */
export function proposalKindLabel(proposal: Pick<Proposal, 'kind' | 'direction'>): string {
  if (proposal.kind === 'pot_transfer' && proposal.direction) return POT_DIRECTION_META[proposal.direction].label
  return PROPOSAL_KIND_META[proposal.kind].label
}

/** Выходы транзакции по заявке: несколько у closing, один адрес у остальных видов, пусто без внешнего перевода. */
export function proposalOutputs(proposal: Pick<Proposal, 'outputs' | 'recipient' | 'amount_zat'>): ProposalOutput[] {
  if (proposal.outputs && proposal.outputs.length > 0) {
    return proposal.outputs.map((o) => ({ address: o.address, amountZat: o.amount_zat }))
  }
  return proposal.recipient ? [{ address: proposal.recipient, amountZat: proposal.amount_zat }] : []
}

/** То же из намерения подписи сервера; используется только для сверки, подписываем заявку, а не пакет. */
export function intentOutputs(intent: Pick<SigningIntent, 'outputs' | 'recipient' | 'amount_zat'>): ProposalOutput[] {
  if (intent.outputs && intent.outputs.length > 0) {
    return intent.outputs.map((o) => ({ address: o.address, amountZat: o.amount_zat }))
  }
  return intent.recipient && intent.amount_zat ? [{ address: intent.recipient, amountZat: intent.amount_zat }] : []
}

/** Выходы совпадают по адресу и сумме независимо от порядка. */
export function outputsMatch(a: ProposalOutput[], b: ProposalOutput[]): boolean {
  const key = (o: ProposalOutput) => `${o.address}:${o.amountZat}`
  const left = a.map(key).sort()
  const right = b.map(key).sort()
  return left.length === right.length && left.every((k, i) => k === right[i])
}
