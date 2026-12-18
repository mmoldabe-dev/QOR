import { http, HttpResponse, delay, ws } from 'msw'
import type { AnyHandler, PathParams } from 'msw'
import type { components } from '../types.gen'
import type { Problem } from '../errors'
import { mockState, IDS } from './data'

/**
 * Моки OpenAPI v0. Данные живые в пределах вкладки: мутации меняют стейт
 * и рассылают WebSocket-события, как это делает настоящий api.
 * Криптографию не имитируем — opaque-байты случайные, только для прохождения типов.
 */

const BROADCAST_URL = '/api/v1/ws'
const fundWs = ws.link(BROADCAST_URL)

function problem(status: number, code: string, title: string, detail?: string): HttpResponse<Problem> {
  return HttpResponse.json(
    { type: 'about:blank', title, status, code, detail },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  )
}

function uuid(): string {
  return crypto.randomUUID()
}

function opaque(len = 48): string {
  const bytes = new Uint8Array(len)
  crypto.getRandomValues(bytes)
  return btoa(String.fromCharCode(...bytes))
}

function nowIso(): string {
  return new Date().toISOString()
}

function emit(type: string, fundId: string, data: Record<string, unknown>): void {
  try {
    fundWs.broadcast(JSON.stringify({ id: uuid(), type, fund_id: fundId, occurred_at: nowIso(), data }))
  } catch {
    // Нет подключённых клиентов — событие не теряется для REST-ответов.
  }
}

function requireIdempotency(request: Request): boolean {
  return request.headers.get('Idempotency-Key') !== null
}

function requireCsrf(request: Request): boolean {
  return request.headers.get('X-CSRF-Protection') === '1'
}

const csrfGuard = http.post('*', ({ request }) => {
  if (!requireCsrf(request)) return problem(403, 'csrf_failed', 'Forbidden')
  return undefined
})

/**
 * Гостевой демо-режим: GET открыт и отдаёт тестовые данные, мутации требуют сессии.
 * Это упрощённый стенд фронта; настоящий api решает по-своему (401 на всё без сессии).
 */
function guestGuardFor(methods: 'post' | 'patch') {
  return http[methods]('*', ({ request }) => {
    const url = new URL(request.url)
    if (url.pathname.startsWith('/api/v1/auth/')) return undefined
    if (!mockState.loggedIn) return problem(401, 'authentication_required', 'Unauthorized')
    return undefined
  })
}

const authPost = guestGuardFor('post')
const authPatch = guestGuardFor('patch')

function meMember() {
  return mockState.members.find((m) => m.user_id === mockState.me.id)
}

const handlers = [
  fundWs.addEventListener('connection', () => {
    // Просто принимаем соединение; события уходят через emit().
  }),
  csrfGuard,
  authPost,
  authPatch,

  http.post('/api/v1/auth/register', async ({ request }) => {
    await delay(150)
    const body = (await request.json()) as { email?: string; password?: string; name?: string }
    const email = body.email?.trim().toLowerCase()
    const name = body.name?.trim()
    if (!email || !body.password || body.password.length < 12 || !name) {
      return problem(400, 'invalid_request', 'Bad Request')
    }
    if (mockState.accounts.has(email)) {
      return problem(409, 'email_taken', 'Conflict')
    }
    const user = { id: uuid(), email, name }
    mockState.accounts.set(email, { user, password: body.password })
    mockState.me = user
    mockState.loggedIn = true
    return HttpResponse.json(user, { status: 201 })
  }),

  http.post('/api/v1/auth/login', async ({ request }) => {
    await delay(150)
    const body = (await request.json()) as { email?: string; password?: string }
    const email = body.email?.trim().toLowerCase()
    if (!email || !body.password) return problem(400, 'invalid_request', 'Bad Request')
    const account = mockState.accounts.get(email)
    if (!account || account.password !== body.password) return problem(401, 'invalid_credentials', 'Unauthorized')
    mockState.me = account.user
    mockState.loggedIn = true
    return HttpResponse.json(mockState.me)
  }),

  http.post('/api/v1/auth/logout', () => {
    mockState.loggedIn = false
    return new HttpResponse(null, { status: 204 })
  }),

  http.get('/api/v1/me', () =>
    mockState.loggedIn ? HttpResponse.json(mockState.me) : problem(401, 'authentication_required', 'Unauthorized'),
  ),

  http.get('/api/v1/funds', () => HttpResponse.json({ items: mockState.funds, next_cursor: undefined })),

  http.post('/api/v1/funds', async ({ request }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    await delay(200)
    const body = (await request.json()) as { name?: string; threshold?: number; type?: string; ends_at?: string }
    if (!body.name || !body.threshold || body.threshold < 2) return problem(400, 'invalid_request', 'Bad Request')
    const newFund: components['schemas']['Fund'] = {
      id: uuid(),
      name: body.name,
      type: body.type === 'temporary' ? 'temporary' : body.type === 'family' ? 'family' : 'permanent',
      status: 'keygen',
      threshold: body.threshold,
      my_role: 'owner',
      created_at: nowIso(),
      ends_at: body.ends_at,
    }
    mockState.funds.unshift(newFund)
    return HttpResponse.json(newFund, { status: 201 })
  }),

  http.get('/api/v1/funds/:fund_id', ({ params }: { params: PathParams<'fund_id'> }) => {
    const f = mockState.funds.find((f) => f.id === params['fund_id'])
    return f ? HttpResponse.json(f) : problem(404, 'not_found', 'Not Found')
  }),

  http.patch('/api/v1/funds/:fund_id', async ({ request, params }: { request: Request; params: PathParams<'fund_id'> }) => {
    const f = mockState.funds.find((f) => f.id === params['fund_id'])
    if (!f) return problem(404, 'not_found', 'Not Found')
    const body = (await request.json()) as { name?: string; ends_at?: string }
    if (body.name) f.name = body.name
    if (body.ends_at) f.ends_at = body.ends_at
    return HttpResponse.json(f)
  }),

  http.post('/api/v1/funds/:fund_id/invites', async ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const fundId = String(params['fund_id'])
    const body = (await request.json()) as { role?: 'member' | 'restricted' }
    const invite = {
      id: uuid(),
      fund_id: fundId,
      role: body.role ?? 'member',
      token: opaque(32).replace(/[^A-Za-z0-9_-]/g, 'A'),
      expires_at: new Date(Date.now() + 7 * 24 * 3600 * 1000).toISOString(),
    }
    mockState.invites.push(invite)
    return HttpResponse.json(invite, { status: 201 })
  }),

  http.post('/api/v1/invites/accept', async ({ request }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const body = (await request.json()) as { token?: string }
    const invite = mockState.invites.find((i) => i.token === body.token)
    if (!invite) return problem(410, 'invite_unavailable', 'Gone')
    const member = {
      id: uuid(),
      user_id: mockState.me.id,
      name: mockState.me.name,
      role: invite.role,
      is_signer: false,
      joined_at: nowIso(),
    }
    mockState.members.push(member)
    emit('member.joined', invite.fund_id, { member_id: member.id, user_id: member.user_id, name: member.name, role: member.role })
    return HttpResponse.json({ fund_id: invite.fund_id, member }, { status: 201 })
  }),

  http.get('/api/v1/funds/:fund_id/members', () =>
    HttpResponse.json({ items: mockState.members, next_cursor: undefined }),
  ),

  http.get('/api/v1/funds/:fund_id/audit/verify', () =>
    HttpResponse.json({ valid: true, entries: 12 }),
  ),

  http.patch('/api/v1/funds/:fund_id/members/:member_id', async ({ request, params }) => {
    const member = mockState.members.find((m) => m.id === params['member_id'])
    if (!member) return problem(404, 'not_found', 'Not Found')
    const body = (await request.json()) as { role?: string }
    if (body.role) member.role = body.role as typeof member.role
    return HttpResponse.json(member)
  }),

  http.post('/api/v1/funds/:fund_id/keygen', async ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const fundId = String(params['fund_id'])
    const body = (await request.json()) as { member_ids?: string[] }
    if (!body.member_ids || body.member_ids.length < 2) return problem(422, 'invalid_keygen_roster', 'Unprocessable Content')
    const session = {
      id: uuid(),
      fund_id: fundId,
      status: 'round1' as const,
      threshold: 2,
      participants: body.member_ids.map((memberId) => ({ member_id: memberId, identifier: opaque(16) })),
      expires_at: new Date(Date.now() + 30 * 60 * 1000).toISOString(),
      my_received_packages: [],
      my_round1_submitted: false,
      my_round2_submitted: false,
      my_finalized: false,
    }
    mockState.keygenSessions.push(session)
    return HttpResponse.json(session, { status: 201 })
  }),

  http.get('/api/v1/keygen/:keygen_session_id', ({ params }) => {
    const session = mockState.keygenSessions.find((s) => s.id === params['keygen_session_id'])
    return session ? HttpResponse.json(session) : problem(404, 'not_found', 'Not Found')
  }),

  http.post('/api/v1/keygen/:keygen_session_id/round1', ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const session = mockState.keygenSessions.find((s) => s.id === params['keygen_session_id'])
    if (!session) return problem(404, 'not_found', 'Not Found')
    session.my_round1_submitted = true
    // Демо: остальные участники досылают свои пакеты сами
    session.participants.forEach((p) => {
      p.transport_public_key = opaque(32)
      p.round1_package = opaque(64)
    })
    session.status = 'round2'
    emit('keygen.round_ready', session.fund_id, { keygen_session_id: session.id, round: 2 })
    return HttpResponse.json(session)
  }),

  http.post('/api/v1/keygen/:keygen_session_id/round2', ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const session = mockState.keygenSessions.find((s) => s.id === params['keygen_session_id'])
    if (!session) return problem(404, 'not_found', 'Not Found')
    session.my_round2_submitted = true
    session.status = 'finalizing'
    return HttpResponse.json(session)
  }),

  http.post('/api/v1/keygen/:keygen_session_id/finalize', ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const session = mockState.keygenSessions.find((s) => s.id === params['keygen_session_id'])
    if (!session) return problem(404, 'not_found', 'Not Found')
    session.my_finalized = true
    session.status = 'completed'
    const fund = mockState.funds.find((f) => f.id === session.fund_id)
    if (fund) fund.status = 'active'
    // Кошелёк готов: адрес и нулевой баланс появляются после церемонии
    mockState.addresses[session.fund_id] = 'utest1q' + opaque(12).toLowerCase().replace(/[^a-z0-9]/g, 'p')
    mockState.balance[session.fund_id] = {
      available_zat: '0',
      pots_zat: '0',
      outgoing_hold_zat: '0',
      guarantee_hold_zat: '0',
      pending_incoming_zat: '0',
    }
    emit('keygen.completed', session.fund_id, { keygen_session_id: session.id })
    return HttpResponse.json(session)
  }),

  http.get('/api/v1/rates/zec-kzt', () => HttpResponse.json({ rate: '20000', source: 'fallback', updated_at: '2026-01-01T00:00:00Z' })),

  http.get('/api/v1/funds/:fund_id/balance', ({ params }) => {
    const fundId = String(params['fund_id'])
    const balance = mockState.balance[fundId] ?? {
      available_zat: '0',
      pots_zat: '0',
      outgoing_hold_zat: '0',
      guarantee_hold_zat: '0',
      pending_incoming_zat: '0',
    }
    return HttpResponse.json(balance)
  }),

  http.get('/api/v1/funds/:fund_id/deposit-address', ({ params }) => {
    const fundId = String(params['fund_id'])
    const address = mockState.addresses[fundId]
    if (!address) return problem(409, 'wallet_not_ready', 'Conflict')
    return HttpResponse.json({ network: 'testnet', address })
  }),

  http.get('/api/v1/funds/:fund_id/transactions', () =>
    HttpResponse.json({ items: mockState.transactions, next_cursor: undefined }),
  ),

  http.get('/api/v1/funds/:fund_id/proposals', ({ params }) => {
    const fundId = String(params['fund_id'])
    return HttpResponse.json({
      items: mockState.proposals.filter((p) => p.fund_id === fundId),
      next_cursor: undefined,
    })
  }),

  http.post('/api/v1/funds/:fund_id/proposals', async ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const fundId = String(params['fund_id'])
    const me = meMember()
    if (!me) return problem(403, 'permission_denied', 'Forbidden')
    const body = (await request.json()) as Record<string, string>
    if (!body.amount_zat || !body.recipient || !body.purpose || !body.expires_at) {
      return problem(400, 'invalid_request', 'Bad Request')
    }
    const proposal = {
      id: uuid(),
      fund_id: fundId,
      author_member_id: me.id,
      kind: 'spend' as const,
      version: 1,
      status: 'voting' as const,
      amount_zat: body.amount_zat,
      max_fee_zat: body.max_fee_zat ?? '15000',
      recipient: body.recipient,
      purpose: body.purpose,
      expires_at: body.expires_at,
      created_at: nowIso(),
      votes: { approvals: 0, rejections: 0, eligible: mockState.members.length, threshold: 2 },
    }
    mockState.proposals.unshift(proposal)
    emit('proposal.created', fundId, {
      proposal_id: proposal.id,
      version: 1,
      amount_zat: proposal.amount_zat,
      purpose: proposal.purpose,
      author_member_id: me.id,
    })
    return HttpResponse.json(proposal, { status: 201 })
  }),

  http.get('/api/v1/proposals/:proposal_id', ({ params }) => {
    const proposal = mockState.proposals.find((p) => p.id === params['proposal_id'])
    return proposal ? HttpResponse.json(proposal) : problem(404, 'not_found', 'Not Found')
  }),

  http.patch('/api/v1/proposals/:proposal_id', async ({ request, params }) => {
    const proposal = mockState.proposals.find((p) => p.id === params['proposal_id'])
    if (!proposal) return problem(404, 'not_found', 'Not Found')
    if (proposal.status !== 'voting') return problem(409, 'proposal_state_conflict', 'Conflict')
    const body = (await request.json()) as Record<string, string | number>
    if (body.version !== proposal.version) return problem(409, 'proposal_changed', 'Conflict')
    proposal.version += 1
    if (typeof body.amount_zat === 'string') proposal.amount_zat = body.amount_zat
    if (typeof body.recipient === 'string') proposal.recipient = body.recipient
    if (typeof body.purpose === 'string') proposal.purpose = body.purpose
    proposal.votes = { ...proposal.votes, approvals: 0, rejections: 0, my_decision: undefined }
    emit('proposal.updated', proposal.fund_id, {
      proposal_id: proposal.id,
      version: proposal.version,
      amount_zat: proposal.amount_zat,
      purpose: proposal.purpose,
    })
    return HttpResponse.json(proposal)
  }),

  http.post('/api/v1/proposals/:proposal_id/cancel', async ({ request, params }) => {
    const proposal = mockState.proposals.find((p) => p.id === params['proposal_id'])
    if (!proposal) return problem(404, 'not_found', 'Not Found')
    if (proposal.status !== 'voting') return problem(409, 'proposal_state_conflict', 'Conflict')
    const body = (await request.json()) as { version?: number }
    if (body.version !== proposal.version) return problem(409, 'proposal_changed', 'Conflict')
    proposal.status = 'cancelled'
    emit('proposal.cancelled', proposal.fund_id, { proposal_id: proposal.id, amount_zat: proposal.amount_zat, purpose: proposal.purpose })
    return HttpResponse.json(proposal)
  }),

  http.post('/api/v1/proposals/:proposal_id/votes', async ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const proposal = mockState.proposals.find((p) => p.id === params['proposal_id'])
    if (!proposal) return problem(404, 'not_found', 'Not Found')
    if (proposal.status !== 'voting') return problem(409, 'proposal_state_conflict', 'Conflict')
    const me = meMember()
    if (!me) return problem(403, 'permission_denied', 'Forbidden')
    const body = (await request.json()) as { decision?: string; commitment?: string; proposal_version?: number }
    if (body.proposal_version !== proposal.version) return problem(409, 'proposal_changed', 'Conflict')
    if (body.decision === 'approve' && !body.commitment) return problem(422, 'invalid_commitment', 'Unprocessable Content')

    if (body.decision === 'approve') {
      proposal.votes.approvals += 1
      proposal.votes.my_decision = 'approve'
    } else {
      proposal.votes.rejections += 1
      proposal.votes.my_decision = 'reject'
    }
    emit('vote.cast', proposal.fund_id, {
      proposal_id: proposal.id,
      member_id: me.id,
      decision: body.decision === 'approve' ? 'approve' : 'reject',
      proposal_version: proposal.version,
    })

    if (proposal.votes.rejections > 0 && proposal.votes.approvals + (proposal.votes.eligible - proposal.votes.approvals - proposal.votes.rejections) < proposal.votes.threshold) {
      proposal.status = 'rejected'
      emit('proposal.rejected', proposal.fund_id, { proposal_id: proposal.id, amount_zat: proposal.amount_zat, purpose: proposal.purpose })
    } else if (proposal.votes.approvals >= proposal.votes.threshold) {
      proposal.status = 'approved'
      proposal.signing_session_id = IDS.signingSession
      emit('proposal.approved', proposal.fund_id, { proposal_id: proposal.id, amount_zat: proposal.amount_zat, purpose: proposal.purpose })
      // api создаёт сессию подписи; пакет появится после сбора commitments
      mockState.signingSessions[proposal.id] = {
        id: IDS.signingSession,
        proposal_id: proposal.id,
        proposal_version: proposal.version,
        status: 'collecting_commitments',
        signer_member_ids: [me.id, ...mockState.members.filter((m) => m.is_signer && m.id !== me.id).map((m) => m.id)].slice(0, 2),
        deadline: new Date(Date.now() + 10 * 60 * 1000).toISOString(),
        intent: {
          network: 'testnet' as const,
          recipient: proposal.recipient,
          amount_zat: proposal.amount_zat,
          max_fee_zat: proposal.max_fee_zat ?? '15000',
        },
        my_commitment_submitted: false,
        my_share_submitted: false,
        receivedCommitments: 0,
        receivedShares: 0,
      }
    }
    return HttpResponse.json(proposal)
  }),

  http.get('/api/v1/signing/:signing_session_id', ({ params }) => {
    const session = Object.values(mockState.signingSessions).find((s) => s.id === params['signing_session_id'])
    return session ? HttpResponse.json(session) : problem(404, 'not_found', 'Not Found')
  }),

  http.post('/api/v1/signing/:signing_session_id/commitments', async ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const session = Object.values(mockState.signingSessions).find((s) => s.id === params['signing_session_id'])
    if (!session) return problem(404, 'not_found', 'Not Found')
    const body = (await request.json()) as { commitment?: string }
    if (!body.commitment) return problem(422, 'invalid_commitment', 'Unprocessable Content')
    session.my_commitment_submitted = true
    // Демо: остальные подписанты досылают commitments сами.
    session.receivedCommitments = session.signer_member_ids.length
    if (session.receivedCommitments >= session.signer_member_ids.length) {
      session.status = 'collecting_shares'
      const proposal = mockState.proposals.find((p) => p.id === session.proposal_id)
      emit('signing.package_ready', proposal?.fund_id ?? '', {
        signing_session_id: session.id,
        proposal_id: session.proposal_id,
        deadline: session.deadline,
      })
    }
    return HttpResponse.json(session)
  }),

  http.get('/api/v1/signing/:signing_session_id/package', ({ params }) => {
    const session = Object.values(mockState.signingSessions).find((s) => s.id === params['signing_session_id'])
    if (!session) return problem(404, 'not_found', 'Not Found')
    if (session.status === 'collecting_commitments') return problem(409, 'signing_round_not_ready', 'Conflict')
    const proposal = mockState.proposals.find((p) => p.id === session.proposal_id)
    return HttpResponse.json({
      session_id: session.id,
      proposal_id: session.proposal_id,
      proposal_version: session.proposal_version,
      deadline: session.deadline,
      intent: session.intent,
      fee_zat: proposal?.max_fee_zat ?? '15000',
      verification_payload: opaque(96),
      package: opaque(256),
    })
  }),

  http.post('/api/v1/signing/:signing_session_id/shares', async ({ request, params }) => {
    if (!requireIdempotency(request)) return problem(400, 'invalid_request', 'Bad Request', 'Нужен Idempotency-Key')
    const session = Object.values(mockState.signingSessions).find((s) => s.id === params['signing_session_id'])
    if (!session) return problem(404, 'not_found', 'Not Found')
    const body = (await request.json()) as { signature_share?: string }
    if (!body.signature_share) return problem(422, 'invalid_signature_share', 'Unprocessable Content')
    session.my_share_submitted = true
    // Демо: остальные подписанты досылают частичные подписи сами.
    session.receivedShares = session.signer_member_ids.length
    const proposal = mockState.proposals.find((p) => p.id === session.proposal_id)
    if (session.receivedShares >= session.signer_member_ids.length && proposal) {
      session.status = 'broadcast'
      proposal.status = 'broadcast'
      proposal.txid = opaque(32).toLowerCase().replace(/[^0-9a-f]/g, '0').padEnd(64, '0').slice(0, 64)
      emit('tx.broadcast', proposal.fund_id, { proposal_id: proposal.id, txid: proposal.txid, amount_zat: proposal.amount_zat })
      setTimeout(() => {
        proposal.status = 'confirmed'
        mockState.transactions.unshift({
          txid: proposal.txid!,
          direction: 'outgoing',
          amount_zat: proposal.amount_zat,
          fee_zat: proposal.max_fee_zat,
          confirmations: 3,
          status: 'confirmed',
          detected_at: nowIso(),
        })
        emit('tx.confirmed', proposal.fund_id, { proposal_id: proposal.id, txid: proposal.txid!, amount_zat: proposal.amount_zat })
      }, 4000)
    }
    return HttpResponse.json(session)
  }),
] satisfies AnyHandler[]

export const mswHandlers = handlers
