import { clearKeygenProgress } from './keygen-state'
import { clearPendingShares } from './pending-share'
import { clearUnlockedKeys } from './vault'

export function clearSigningSession(): void {
  clearUnlockedKeys()
  clearKeygenProgress()
  clearPendingShares()
}
