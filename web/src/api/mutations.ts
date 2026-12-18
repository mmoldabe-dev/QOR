import type { components } from './types.gen'
import { api, unwrap, unwrapEmpty } from './client'

type User = components['schemas']['User']
type Fund = components['schemas']['Fund']
type Member = components['schemas']['Member']
type Invite = components['schemas']['Invite']
type AcceptedInvite = components['schemas']['AcceptedInvite']
type KeygenSession = components['schemas']['KeygenSession']
type Proposal = components['schemas']['Proposal']
type SigningSession = components['schemas']['SigningSession']
type LoginRequest = components['schemas']['LoginRequest']
type RegisterRequest = components['schemas']['RegisterRequest']
type CreateFundRequest = components['schemas']['CreateFundRequest']
type UpdateFundRequest = components['schemas']['UpdateFundRequest']
type CreateInviteRequest = components['schemas']['CreateInviteRequest']
type UpdateMemberRequest = components['schemas']['UpdateMemberRequest']
type StartKeygenRequest = components['schemas']['StartKeygenRequest']
type KeygenRound1Request = components['schemas']['KeygenRound1Request']
type KeygenRound2Request = components['schemas']['KeygenRound2Request']
type KeygenFinalizeRequest = components['schemas']['KeygenFinalizeRequest']
type CreateProposalRequest = components['schemas']['CreateProposalRequest']
type UpdateProposalRequest = components['schemas']['UpdateProposalRequest']
type CastVoteRequest = components['schemas']['CastVoteRequest']
type SigningCommitmentRequest = components['schemas']['SigningCommitmentRequest']
type SignatureShareRequest = components['schemas']['SignatureShareRequest']
type Pot = components['schemas']['Pot']
type CreatePotRequest = components['schemas']['CreatePotRequest']
type UpdatePotRequest = components['schemas']['UpdatePotRequest']
type LoanRepayment = components['schemas']['LoanRepayment']
type LoanRepaymentRequest = components['schemas']['LoanRepaymentRequest']
type LoanGuarantee = components['schemas']['LoanGuarantee']
type CreateGuaranteeRequest = components['schemas']['CreateGuaranteeRequest']
type Split = components['schemas']['Split']
type CreateSplitRequest = components['schemas']['CreateSplitRequest']
type DebtSettlement = components['schemas']['DebtSettlement']
type DebtSettlementRequest = components['schemas']['DebtSettlementRequest']
type CalendarEvent = components['schemas']['CalendarEvent']
type CreateCalendarEventRequest = components['schemas']['CreateCalendarEventRequest']
type ChatMessage = components['schemas']['ChatMessage']
type FundClosing = components['schemas']['FundClosing']
type CreateClosingPayoutRequest = components['schemas']['CreateClosingPayoutRequest']
type PayoutAddress = components['schemas']['PayoutAddress']
type PotDirection = components['schemas']['PotDirection']

/**
 * Требование контракта: на изменяющих запросах X-CSRF-Protection: 1,
 * где деньги или голоса — ещё и Idempotency-Key.
 */
const CSRF_HEADER = { 'X-CSRF-Protection': '1' } as const

function withKey(idempotencyKey: string) {
  return { 'X-CSRF-Protection': '1', 'Idempotency-Key': idempotencyKey } as const
}

// ——— Auth ———

export async function login(body: LoginRequest): Promise<User> {
  return unwrap(await api.POST('/auth/login', { params: { header: CSRF_HEADER }, body }), 'login')
}

export async function register(body: RegisterRequest): Promise<User> {
  return unwrap(await api.POST('/auth/register', { params: { header: CSRF_HEADER }, body }), 'register')
}

export async function logout(): Promise<void> {
  await api.POST('/auth/logout', { params: { header: CSRF_HEADER } })
}

// ——— Funds и membership ———

export async function createFund(body: CreateFundRequest, idempotencyKey: string): Promise<Fund> {
  return unwrap(await api.POST('/funds', { params: { header: withKey(idempotencyKey) }, body }), 'create fund')
}

export async function updateFund(fundId: string, body: UpdateFundRequest): Promise<Fund> {
  return unwrap(
    await api.PATCH('/funds/{fund_id}', { params: { path: { fund_id: fundId }, header: CSRF_HEADER }, body }),
    'update fund',
  )
}

export async function createInvite(fundId: string, body: CreateInviteRequest, idempotencyKey: string): Promise<Invite> {
  return unwrap(
    await api.POST('/funds/{fund_id}/invites', { params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) }, body }),
    'create invite',
  )
}

export async function acceptInvite(token: string, idempotencyKey: string): Promise<AcceptedInvite> {
  return unwrap(await api.POST('/invites/accept', { params: { header: withKey(idempotencyKey) }, body: { token } }), 'accept invite')
}

export async function updateMemberRole(fundId: string, memberId: string, body: UpdateMemberRequest): Promise<Member> {
  return unwrap(
    await api.PATCH('/funds/{fund_id}/members/{member_id}', {
      params: { path: { fund_id: fundId, member_id: memberId }, header: CSRF_HEADER },
      body,
    }),
    'update member',
  )
}

// ——— Keygen ———

export async function startKeygen(fundId: string, body: StartKeygenRequest, idempotencyKey: string): Promise<KeygenSession> {
  return unwrap(
    await api.POST('/funds/{fund_id}/keygen', { params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) }, body }),
    'start keygen',
  )
}

export async function keygenRound1(sessionId: string, body: KeygenRound1Request, idempotencyKey: string): Promise<KeygenSession> {
  return unwrap(
    await api.POST('/keygen/{keygen_session_id}/round1', {
      params: { path: { keygen_session_id: sessionId }, header: withKey(idempotencyKey) },
      body,
    }),
    'keygen round1',
  )
}

export async function keygenRound2(sessionId: string, body: KeygenRound2Request, idempotencyKey: string): Promise<KeygenSession> {
  return unwrap(
    await api.POST('/keygen/{keygen_session_id}/round2', {
      params: { path: { keygen_session_id: sessionId }, header: withKey(idempotencyKey) },
      body,
    }),
    'keygen round2',
  )
}

export async function keygenFinalize(sessionId: string, body: KeygenFinalizeRequest, idempotencyKey: string): Promise<KeygenSession> {
  return unwrap(
    await api.POST('/keygen/{keygen_session_id}/finalize', {
      params: { path: { keygen_session_id: sessionId }, header: withKey(idempotencyKey) },
      body,
    }),
    'keygen finalize',
  )
}

// ——— Proposals ———

export async function createProposal(fundId: string, body: CreateProposalRequest, idempotencyKey: string): Promise<Proposal> {
  return unwrap(
    await api.POST('/funds/{fund_id}/proposals', {
      params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) },
      body,
    }),
    'create proposal',
  )
}

export async function updateProposal(proposalId: string, body: UpdateProposalRequest): Promise<Proposal> {
  return unwrap(
    await api.PATCH('/proposals/{proposal_id}', { params: { path: { proposal_id: proposalId }, header: CSRF_HEADER }, body }),
    'update proposal',
  )
}

export async function cancelProposal(proposalId: string, version: number, idempotencyKey: string): Promise<Proposal> {
  return unwrap(
    await api.POST('/proposals/{proposal_id}/cancel', {
      params: { path: { proposal_id: proposalId }, header: withKey(idempotencyKey) },
      body: { version },
    }),
    'cancel proposal',
  )
}

export async function castVote(proposalId: string, body: CastVoteRequest, idempotencyKey: string): Promise<Proposal> {
  return unwrap(
    await api.POST('/proposals/{proposal_id}/votes', {
      params: { path: { proposal_id: proposalId }, header: withKey(idempotencyKey) },
      body,
    }),
    'cast vote',
  )
}

// ——— Signing ———

export async function submitCommitment(sessionId: string, body: SigningCommitmentRequest, idempotencyKey: string): Promise<SigningSession> {
  return unwrap(
    await api.POST('/signing/{signing_session_id}/commitments', {
      params: { path: { signing_session_id: sessionId }, header: withKey(idempotencyKey) },
      body,
    }),
    'submit commitment',
  )
}

export async function submitSignatureShare(sessionId: string, body: SignatureShareRequest, idempotencyKey: string): Promise<SigningSession> {
  return unwrap(
    await api.POST('/signing/{signing_session_id}/shares', {
      params: { path: { signing_session_id: sessionId }, header: withKey(idempotencyKey) },
      body,
    }),
    'submit share',
  )
}

/** Поля, общие для заявок любого вида. */
type ProposalBase = Pick<CreateProposalRequest, 'amount_zat' | 'purpose' | 'expires_at'>

export type SpendProposalInput = ProposalBase & {
  max_fee_zat: string
  recipient: string
  /** Резерв из копилки вместо свободного остатка. */
  source_pot_id?: string
}
export type PotTransferProposalInput = ProposalBase & { pot_id: string; direction: PotDirection }
export type LoanProposalInput = ProposalBase & {
  max_fee_zat: string
  recipient: string
  borrower_member_id: string
  /** Срок возврата займа. */
  due_at?: string
}
export type ReimbursementProposalInput = ProposalBase & {
  max_fee_zat: string
  recipient: string
  /** По умолчанию автор; получателем может быть только автор. */
  payee_member_id?: string
}
export type LoanWriteoffProposalInput = ProposalBase & { loan_id: string }

/** Расход: комиссия и адрес обязательны. */
export function createSpendProposal(fundId: string, input: SpendProposalInput, idempotencyKey: string): Promise<Proposal> {
  return createProposal(fundId, { kind: 'spend', ...input }, idempotencyKey)
}

/** Перенос в копилку или из неё: голосование порога, без подписи и комиссии. */
export function createPotTransferProposal(fundId: string, input: PotTransferProposalInput, idempotencyKey: string): Promise<Proposal> {
  return createProposal(fundId, { kind: 'pot_transfer', ...input }, idempotencyKey)
}

/** Заём участнику: после подтверждения сетью создаётся заём. */
export function createLoanProposal(fundId: string, input: LoanProposalInput, idempotencyKey: string): Promise<Proposal> {
  return createProposal(fundId, { kind: 'loan', ...input }, idempotencyKey)
}

/** Возмещение автору заявки: получатель только автор. */
export function createReimbursementProposal(fundId: string, input: ReimbursementProposalInput, idempotencyKey: string): Promise<Proposal> {
  return createProposal(fundId, { kind: 'reimbursement', ...input }, idempotencyKey)
}

/** Списание остатка долга по займу: голосование порога без подписи. */
export function createLoanWriteoffProposal(fundId: string, input: LoanWriteoffProposalInput, idempotencyKey: string): Promise<Proposal> {
  return createProposal(fundId, { kind: 'loan_writeoff', ...input }, idempotencyKey)
}

// ——— Копилки ———

export async function createPot(fundId: string, body: CreatePotRequest, idempotencyKey: string): Promise<Pot> {
  return unwrap(
    await api.POST('/funds/{fund_id}/pots', { params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) }, body }),
    'create pot',
  )
}

export async function updatePot(potId: string, body: UpdatePotRequest): Promise<Pot> {
  return unwrap(await api.PATCH('/pots/{pot_id}', { params: { path: { pot_id: potId }, header: CSRF_HEADER }, body }), 'update pot')
}

/** Закрывает пустую копилку (иначе 409 pot_not_empty). */
export async function closePot(potId: string, idempotencyKey: string): Promise<Pot> {
  return unwrap(
    await api.POST('/pots/{pot_id}/close', { params: { path: { pot_id: potId }, header: withKey(idempotencyKey) }, body: {} }),
    'close pot',
  )
}

// ——— Займы и гарантии ———

export async function recordLoanRepayment(loanId: string, body: LoanRepaymentRequest, idempotencyKey: string): Promise<LoanRepayment> {
  return unwrap(
    await api.POST('/loans/{loan_id}/repayments', { params: { path: { loan_id: loanId }, header: withKey(idempotencyKey) }, body }),
    'record loan repayment',
  )
}

export async function createLoanGuarantee(loanId: string, body: CreateGuaranteeRequest, idempotencyKey: string): Promise<LoanGuarantee> {
  return unwrap(
    await api.POST('/loans/{loan_id}/guarantees', { params: { path: { loan_id: loanId }, header: withKey(idempotencyKey) }, body }),
    'create guarantee',
  )
}

// ——— Разделение расходов и долги ———

export async function createSplit(fundId: string, body: CreateSplitRequest, idempotencyKey: string): Promise<Split> {
  return unwrap(
    await api.POST('/funds/{fund_id}/splits', { params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) }, body }),
    'create split',
  )
}

export async function recordDebtSettlement(fundId: string, body: DebtSettlementRequest, idempotencyKey: string): Promise<DebtSettlement> {
  return unwrap(
    await api.POST('/funds/{fund_id}/debts/settlements', {
      params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) },
      body,
    }),
    'record debt settlement',
  )
}

// ——— Календарь и чат ———

export async function createCalendarEvent(fundId: string, body: CreateCalendarEventRequest, idempotencyKey: string): Promise<CalendarEvent> {
  return unwrap(
    await api.POST('/funds/{fund_id}/calendar/events', {
      params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) },
      body,
    }),
    'create calendar event',
  )
}

export async function deleteCalendarEvent(eventId: string): Promise<void> {
  unwrapEmpty(await api.DELETE('/calendar/events/{event_id}', { params: { path: { event_id: eventId }, header: CSRF_HEADER } }))
}

export async function postChatMessage(fundId: string, body: string, idempotencyKey: string): Promise<ChatMessage> {
  return unwrap(
    await api.POST('/funds/{fund_id}/chat/messages', {
      params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) },
      body: { body },
    }),
    'post chat message',
  )
}

// ——— Закрытие фонда ———

/** Владелец может начать закрытие фонда любого типа. Повтор для closing безопасен. */
export async function startFundClosing(fundId: string, idempotencyKey: string): Promise<FundClosing> {
  return unwrap(
    await api.POST('/funds/{fund_id}/close', { params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) }, body: {} }),
    'start fund closing',
  )
}

/** Владелец создаёт заявку kind=closing: один перевод с выходами по участникам. */
export async function createClosingPayout(fundId: string, body: CreateClosingPayoutRequest, idempotencyKey: string): Promise<Proposal> {
  return unwrap(
    await api.POST('/funds/{fund_id}/closing/payout', {
      params: { path: { fund_id: fundId }, header: withKey(idempotencyKey) },
      body,
    }),
    'create closing payout',
  )
}

export async function setPayoutAddress(fundId: string, address: string): Promise<PayoutAddress> {
  return unwrap(
    await api.PUT('/funds/{fund_id}/payout-address', { params: { path: { fund_id: fundId }, header: CSRF_HEADER }, body: { address } }),
    'set payout address',
  )
}
