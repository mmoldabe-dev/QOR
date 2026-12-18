import type { components } from '../types.gen'
import {
  DEMO_ADDRESS,
  IDS,
  demoBalance,
  demoFund,
  demoMembers,
  demoProposals,
  demoTransactions,
} from '../../demo/dataset'

export { IDS }

type User = components['schemas']['User']
type Fund = components['schemas']['Fund']
type Member = components['schemas']['Member']
type Balance = components['schemas']['Balance']
type ChainTransaction = components['schemas']['ChainTransaction']
type Proposal = components['schemas']['Proposal']
type KeygenSession = components['schemas']['KeygenSession']

export interface MockState {
  loggedIn: boolean
  me: User
  accounts: Map<string, { user: User; password: string }>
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

export function initialMockState(): MockState {
  const demoUser = { id: IDS.userMe, email: 'madiyar@example.test', name: 'Мадияр' }
  return {
    loggedIn: false,
    me: demoUser,
    accounts: new Map([[demoUser.email, { user: demoUser, password: 'example-password' }]]),
    funds: [demoFund()],
    members: demoMembers(),
    invites: [],
    balance: { [IDS.fund]: demoBalance() },
    addresses: { [IDS.fund]: DEMO_ADDRESS },
    transactions: demoTransactions(),
    proposals: demoProposals(),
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
