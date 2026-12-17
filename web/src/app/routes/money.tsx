import { createRoute } from '@tanstack/react-router'
import { ClosingPage } from '../../pages/ClosingPage'
import { ContributionsPage } from '../../pages/ContributionsPage'
import { LoanPage } from '../../pages/LoanPage'
import { LoansPage } from '../../pages/LoansPage'
import { PotPage } from '../../pages/PotPage'
import { PotsPage } from '../../pages/PotsPage'
import { ProposalsPage } from '../../pages/ProposalsPage'
import { shellRoute } from './root'

/** Денежные разделы фонда: заявки, копилки, займы, вклады, закрытие. */
function fundPage<const P extends string>(path: P, Page: () => React.JSX.Element) {
  return createRoute({
    getParentRoute: () => shellRoute,
    path,
    component: Page,
  })
}

export const moneyRoutes = [
  fundPage('/funds/$fundId/proposals', ProposalsPage),
  fundPage('/funds/$fundId/pots', PotsPage),
  fundPage('/funds/$fundId/pots/$potId', PotPage),
  fundPage('/funds/$fundId/loans', LoansPage),
  fundPage('/funds/$fundId/loans/$loanId', LoanPage),
  fundPage('/funds/$fundId/contributions', ContributionsPage),
  fundPage('/funds/$fundId/closing', ClosingPage),
]
