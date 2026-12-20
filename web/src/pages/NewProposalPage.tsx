import { translate } from '../i18n/translate'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { BackLabel, PageHeader } from '../components/layout/PageHeader'
import { LoanForm, PotTransferForm, ReimbursementForm, SpendForm, WriteoffForm } from '../components/proposal/MoneyProposalForms'
import { ErrorState, ListSkeleton, Note } from '../components/ui/states'
import { NEW_PROPOSAL_KINDS, NEW_PROPOSAL_KIND_LABEL, type NewProposalKind } from '../lib/proposal-forms'
import { useFundContext } from '../lib/use-fund-context'
import { cn } from '../lib/utils'

/** Экран «Отправить»: новая заявка любого вида, кроме выплаты при закрытии (её создаёт экран закрытия). */
export function NewProposalPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/proposals/new' })
  const search = useSearch({ from: '/shell/funds/$fundId/proposals/new' })
  const navigate = useNavigate()
  const { fund, fundQuery, canTransact, role } = useFundContext(fundId)
  const kind: NewProposalKind = search.kind ?? 'spend'

  const selectKind = (next: NewProposalKind) =>
    void navigate({ to: '/funds/$fundId/proposals/new', params: { fundId }, search: { kind: next }, replace: true })

  return (
    <div className="stagger">
      <PageHeader
        back={
          <Link to="/funds/$fundId/proposals" params={{ fundId }} className="lnk">
            <BackLabel />
          </Link>
        }
        title={translate("Отправить")}
        subtitle={translate("Создайте заявку, остальные участники проголосуют")}
      />

      {fundQuery.isPending && <ListSkeleton rows={2} className="h-40" />}
      {fundQuery.isError && <ErrorState error={fundQuery.error} onRetry={() => void fundQuery.refetch()} />}
      {fund && !canTransact && (
        <Note tone="warn">
          {fund.status !== 'active'
            ? translate("Фонд не активен: новые заявки не принимаются.")
            : role === 'restricted'
              ? translate("Ограниченные участники могут пополнять фонд и писать в чат, но не создавать заявки.")
              : translate("Создавать заявки сейчас нельзя.")}
        </Note>
      )}
      {fund && canTransact && (
        <>
          <div role="tablist" aria-label={translate("Вид заявки")} className="-mx-4 mb-5 flex gap-2 overflow-x-auto px-4 pb-1 md:mx-0 md:flex-wrap md:px-0">
            {NEW_PROPOSAL_KINDS.map((k) => (
              <button
                key={k}
                type="button"
                role="tab"
                aria-selected={kind === k}
                onClick={() => selectKind(k)}
                className={cn('chip', kind === k && 'chip-on')}
              >
                {NEW_PROPOSAL_KIND_LABEL[k]}
              </button>
            ))}
          </div>
          {kind === 'spend' && <SpendForm key={search.sourcePotId ?? 'spend'} fundId={fundId} initialPotId={search.sourcePotId} />}
          {kind === 'pot_transfer' && <PotTransferForm fundId={fundId} initialPotId={search.potId} initialDirection={search.direction} />}
          {kind === 'loan' && <LoanForm fundId={fundId} />}
          {kind === 'reimbursement' && <ReimbursementForm fundId={fundId} />}
          {kind === 'loan_writeoff' && <WriteoffForm key={search.loanId ?? 'writeoff'} fundId={fundId} initialLoanId={search.loanId} />}
        </>
      )}
    </div>
  )
}
