import { translate } from '../i18n/translate'
import type { components } from '../api/types.gen'

/**
 * Статический демо-набор для гостя на /demo: фонд «Поездка в Бурабай» на тестовых данных.
 * Он же питает моки MSW (VITE_ENABLE_MSW=1), чтобы витрина и моки не расходились.
 */

type Fund = components['schemas']['Fund']
type Member = components['schemas']['Member']
type Balance = components['schemas']['Balance']
type ChainTransaction = components['schemas']['ChainTransaction']
type Proposal = components['schemas']['Proposal']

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


export function demoFund(): Fund {
  return {
    id: IDS.fund,
    name: translate("Поездка в Бурабай"),
    type: 'temporary',
    status: 'active',
    threshold: 2,
    my_role: 'owner',
    created_at: '2026-12-15T09:00:00Z',
    ends_at: '2027-01-31T00:00:00Z',
    keygen_session_id: IDS.keygenSession,
  }
}

export function demoMembers(): Member[] {
  return [
    { id: IDS.memberMe, user_id: IDS.userMe, name: translate("Мадияр"), role: 'owner', is_signer: true, joined_at: '2026-12-15T09:00:00Z' },
    { id: IDS.memberAzamat, user_id: IDS.userAzamat, name: translate("Азамат"), role: 'admin', is_signer: true, joined_at: '2026-12-15T09:05:00Z' },
    { id: IDS.memberAbay, user_id: IDS.userAbay, name: translate("Абай"), role: 'member', is_signer: true, joined_at: '2026-12-15T09:10:00Z' },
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
    purpose: translate("Аренда квартиры"),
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
    purpose: translate("Продукты на неделю"),
    expires_at: '2026-12-17T09:00:00Z',
    created_at: '2026-12-15T10:00:00Z',
    votes: { approvals: 2, rejections: 0, eligible: 3, threshold: 2 },
    // txid совпадает с исходящей транзакцией в списке, не с пополнением
    txid: 'cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc',
  }
}


export function demoProposals(): Proposal[] {
  return [proposalVoting(), proposalConfirmed()]
}

export function demoBalance(): Balance {
  return {
    available_zat: '2500000000',
    pots_zat: '500000000',
    outgoing_hold_zat: '150000000',
    guarantee_hold_zat: '0',
    pending_incoming_zat: '50000000',
  }
}

export function demoTransactions(): ChainTransaction[] {
  return [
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
  ]
}
