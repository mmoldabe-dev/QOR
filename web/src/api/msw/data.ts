import type { components } from '../types.gen'

type User = components['schemas']['User']
type Fund = components['schemas']['Fund']
type Member = components['schemas']['Member']
type Balance = components['schemas']['Balance']
type ChainTransaction = components['schemas']['ChainTransaction']
type Proposal = components['schemas']['Proposal']
type KeygenSession = components['schemas']['KeygenSession']

/** Детерминированные uuid для стабильного демо. */
export const IDS = {
  userMe: '11111111-1111-4111-8111-111111111111',
  userAzamat: '11111111-1111-4111-8111-222222222222',
  userAbay: '11111111-1111-4111-8111-333333333333',
  fund: '22222222-2222-4222-8222-111111111111',
  memberMe: '33333333-3333-4333-8333-111111111111',
  memberAzamat: '33333333-3333-4333-8333-222222222222',
  memberAbay: '33333333-3333-4333-8333-333333333333',
  proposalVoting: '44444444-4444-4444-8444-111111111111',
  proposalConfirmed: '44444444-4444-4444-8444-222222222222',
  keygenSession: '55555555-5555-4555-8555-111111111111',
  signingSession: '66666666-6666-4666-8666-111111111111',
} as const

export const DEMO_TXID = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
export const DEMO_ADDRESS = 'tmQorDemoFundAddress1234567890abcdefgh'

export interface MockState {
  loggedIn: boolean
  me: User
  users: User[]
  funds: Fund[]
  members: Member[]
  invites: { id: string; fund_id: string; role: 'member' | 'restricted'; token: string; expires_at: string }[]
  balance: Record<string, Balance>
  addresses: Record<string, string>
  transactions: ChainTransaction[]
  proposals: Proposal[]
  keygenSessions: KeygenSession[]
  signingSessions: Record<
    string,
    components['schemas']['SigningSession'] & { receivedCommitments: number; receivedShares: number }
  >
}

function fund(): Fund {
  return {
    id: IDS.fund,
    name: 'Поездка в Бурабай',
    type: 'temporary',
    status: 'active',
    threshold: 2,
    my_role: 'owner',
    created_at: '2026-12-15T09:00:00Z',
    ends_at: '2027-01-31T00:00:00Z',
    keygen_session_id: IDS.keygenSession,
  }
}

function members(): Member[] {
  return [
    { id: IDS.memberMe, user_id: IDS.userMe, name: 'Мадияр', role: 'owner', is_signer: true, joined_at: '2026-12-15T09:00:00Z' },
    { id: IDS.memberAzamat, user_id: IDS.userAzamat, name: 'Азамат', role: 'admin', is_signer: true, joined_at: '2026-12-15T09:05:00Z' },
    { id: IDS.memberAbay, user_id: IDS.userAbay, name: 'Абай', role: 'member', is_signer: true, joined_at: '2026-12-15T09:10:00Z' },
  ]
}

function proposalVoting(): Proposal {
  return {
    id: IDS.proposalVoting,
    fund_id: IDS.fund,
    author_member_id: IDS.memberAzamat,
    kind: 'spend',
    version: 1,
    status: 'voting',
    amount_zat: '10000000',
    max_fee_zat: '15000',
    recipient: 'utest1qorDemoRecipientAddressForPrism',
    purpose: 'Аренда квартиры',
    expires_at: '2026-12-24T09:00:00Z',
    created_at: '2026-12-16T09:00:00Z',
    votes: { approvals: 1, rejections: 0, eligible: 3, threshold: 2 },
  }
}

function proposalConfirmed(): Proposal {
  return {
    id: IDS.proposalConfirmed,
    fund_id: IDS.fund,
    author_member_id: IDS.memberMe,
    kind: 'spend',
    version: 1,
    status: 'confirmed',
    amount_zat: '50000000',
    max_fee_zat: '15000',
    recipient: 'utest1qorDemoRecipientAddressForPrism',
    purpose: 'Продукты на неделю',
    expires_at: '2026-12-17T09:00:00Z',
    created_at: '2026-12-15T10:00:00Z',
    votes: { approvals: 2, rejections: 0, eligible: 3, threshold: 2 },
    // txid совпадает с исходящей транзакцией в списке, не с пополнением
    txid: 'cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc',
  }
}

export function initialMockState(): MockState {
  return {
    loggedIn: false,
    me: { id: IDS.userMe, email: 'madiyar@example.test', name: 'Мадияр' },
    users: [],
    funds: [fund()],
    members: members(),
    invites: [],
    balance: {
      [IDS.fund]: {
        available_zat: '2500000000',
        pots_zat: '500000000',
        outgoing_hold_zat: '150000000',
        guarantee_hold_zat: '0',
        pending_incoming_zat: '50000000',
      },
    },
    addresses: { [IDS.fund]: DEMO_ADDRESS },
    transactions: [
      {
        txid: DEMO_TXID,
        direction: 'incoming',
        amount_zat: '3000000000',
        my_deposit_zat: '1000000000',
        confirmations: 8,
        status: 'confirmed',
        detected_at: '2026-12-15T10:00:00Z',
      },
      {
        txid: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
        direction: 'incoming',
        amount_zat: '50000000',
        confirmations: 1,
        status: 'pending',
        detected_at: '2026-12-16T08:00:00Z',
      },
      {
        txid: 'cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc',
        direction: 'outgoing',
        amount_zat: '50000000',
        fee_zat: '15000',
        confirmations: 5,
        status: 'confirmed',
        detected_at: '2026-12-15T11:30:00Z',
      },
    ],
    proposals: [proposalVoting(), proposalConfirmed()],
    keygenSessions: [
      {
        id: IDS.keygenSession,
        fund_id: IDS.fund,
        status: 'completed',
        threshold: 2,
        participants: [
          { member_id: IDS.memberMe, identifier: 'bWVtYmVyLTE=' },
          { member_id: IDS.memberAzamat, identifier: 'bWVtYmVyLTI=' },
          { member_id: IDS.memberAbay, identifier: 'bWVtYmVyLTM=' },
        ],
        expires_at: '2026-12-16T09:00:00Z',
        my_received_packages: [],
        my_round1_submitted: true,
        my_round2_submitted: true,
        my_finalized: true,
      },
    ],
    signingSessions: {},
  }
}

/** Один-единственный мок-стейт на вкладку: живёт, пока жива страница. */
export const mockState = initialMockState()
