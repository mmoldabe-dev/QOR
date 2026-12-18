import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { Eraser } from 'lucide-react'
import { isNotFound } from '../api/errors'
import { loanOptions } from '../api/queries'
import { BackLabel, PageHeader } from '../components/layout/PageHeader'
import { GuaranteeCard } from '../components/loans/GuaranteeCard'
import { RepaymentCard } from '../components/loans/RepaymentCard'
import { Amount } from '../components/money/Amount'
import { ProgressBar } from '../components/money/ProgressBar'
import { LoanStatusBadge } from '../components/status/StatusBadge'
import { DetailSkeleton, ErrorState, Loadable, Note } from '../components/ui/states'
import { EntityNotFound } from '../components/ui/not-found'
import { formatDateTime } from '../lib/dates'
import { isOverdue } from '../lib/loans'
import { formatBps, shareBps } from '../lib/money-forms'
import { useFundContext } from '../lib/use-fund-context'

function Stat({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="min-w-[130px] flex-1 rounded-[16px] bg-[#F4F7F4] px-4 py-3">
      <p className="mut text-[13px] font-semibold">{label}</p>
      <div className="mt-0.5 text-[20px] font-extrabold">{children}</div>
    </div>
  )
}

/** Заём: основная сумма, возвращено, остаток, возвраты, гарантии и предложение списания. */
export function LoanPage() {
  const { fundId, loanId } = useParams({ from: '/shell/funds/$fundId/loans/$loanId' })
  const { isManager, myMember, canTransact, nameOf } = useFundContext(fundId)
  const loanQuery = useQuery(loanOptions(loanId))

  const back = (
    <Link to="/funds/$fundId/loans" params={{ fundId }} className="lnk">
      <BackLabel>Займы</BackLabel>
    </Link>
  )
  return (
    <Loadable pending={loanQuery.isPending} skeleton={<DetailSkeleton blocks={[208, 160, 112]} />}>
      {() => {
        if (loanQuery.isSuccess && loanQuery.data.fund_id !== fundId) return <EntityNotFound fundId={fundId} title="Заём не найден" />
        if (isNotFound(loanQuery.error)) return <EntityNotFound fundId={fundId} title="Заём не найден" />
        if (!loanQuery.isSuccess) return <ErrorState error={loanQuery.error} onRetry={() => void loanQuery.refetch()} />
        const loan = loanQuery.data
        const isBorrower = myMember?.id === loan.borrower_member_id
        const active = loan.status === 'active'
        const overdue = isOverdue(loan)
        const progress = formatBps(shareBps(loan.repaid_zat, loan.principal_zat))

        return (
          <div className="stagger space-y-6">
            <PageHeader
              back={back}
              title={`Заём: ${nameOf(loan.borrower_member_id)}`}
              badges={<LoanStatusBadge status={loan.status} />}
              subtitle={`Выдан ${formatDateTime(loan.created_at)}`}
              actions={
                active && canTransact && (
                  <Link to="/funds/$fundId/proposals/new" params={{ fundId }} search={{ kind: 'loan_writeoff', loanId }} className="btn btn-bo">
                    <Eraser className="size-[18px]" strokeWidth={1.8} />
                    Предложить списание долга
                  </Link>
                )
              }
            />

            <section className="card !p-[26px_28px]">
              <div className="flex flex-wrap gap-3">
                <Stat label="Выдано">
                  <Amount zat={loan.principal_zat} className="text-[20px] font-extrabold" />
                </Stat>
                <Stat label="Возвращено">
                  <Amount zat={loan.repaid_zat} animate className="text-[20px] font-extrabold text-[#13804A]" />
                </Stat>
                <Stat label="Остаток долга">
                  <Amount zat={loan.outstanding_zat} animate className="text-[20px] font-extrabold" />
                </Stat>
              </div>
              <ProgressBar className="mt-5" part={loan.repaid_zat} total={loan.principal_zat} label={`Возвращено ${progress}`} tone={overdue ? 'amber' : 'green'} />
              <div className="mut mt-2 flex flex-wrap justify-between gap-2 text-[13px]">
                <span>Возвращено {progress}</span>
                <span className={overdue ? 'font-bold text-[#A5200F]' : undefined}>
                  {loan.due_at ? `Вернуть до ${formatDateTime(loan.due_at)}${overdue ? ' · просрочен' : ''}` : 'Срок возврата не задан'}
                </span>
              </div>
              <p className="mt-4 text-[14px]">
                <Link to="/funds/$fundId/proposals/$proposalId" params={{ fundId, proposalId: loan.proposal_id }} className="lnk">
                  Заявка на этот заём
                </Link>
              </p>
            </section>

            {loan.status === 'written_off' && <Note>Долг списан по решению участников; потерю покрыли гарантии в порядке выдачи.</Note>}
            {loan.status === 'repaid' && <Note>Заём полностью возвращён, гарантии сняты.</Note>}

            <RepaymentCard loan={loan} fundId={fundId} canRecord={(isManager || isBorrower) && canTransact} isBorrower={isBorrower} />
            <GuaranteeCard loan={loan} fundId={fundId} myMemberId={myMember?.id} canGuarantee={canTransact} nameOf={nameOf} />
          </div>
        )
      }}
    </Loadable>
  )
}
