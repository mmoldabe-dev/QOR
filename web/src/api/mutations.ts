import type { components } from './types.gen'
import { api, unwrap } from './client'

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
