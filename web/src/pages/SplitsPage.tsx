import { translate } from '../i18n/translate'
import { useParams } from '@tanstack/react-router'
import { PageHeader } from '../components/layout/PageHeader'
import { errorText } from '../api/errors'
import { DebtsExplainer } from '../components/splits/DebtsExplainer'
import { DebtsCard } from '../components/splits/DebtsCard'
import { SplitForm } from '../components/splits/SplitForm'
import { SplitsList } from '../components/splits/SplitsList'
import { Alert, Skeleton } from '../components/ui/feedback'
import { Loadable } from '../components/ui/states'
import { canWriteFinance, useFundMembers } from '../lib/members'

/** Экран «Расходы и долги»: разделить расход, увидеть сальдо и записать расчёт. */
export function SplitsPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/splits' })
  const directory = useFundMembers(fundId)
  const canWrite = canWriteFinance(directory.me?.role)

  return (
    <div className="stagger">
      <PageHeader title={translate("Расходы и долги")} subtitle={translate("Поделите общий расход между участниками и сверяйтесь по долгам")} />

      {directory.isError && (
        <Alert variant="destructive" className="mb-4">
          {errorText(directory.error)}{' '}
          <button type="button" className="lnk" onClick={directory.refetch}>{translate("Повторить")}</button>
        </Alert>
      )}

      <DebtsExplainer />

      <div className="stagger no-enter grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_380px]">
        <div className="lg:col-start-2 lg:row-span-2 lg:row-start-1">
          <Loadable pending={directory.isPending} skeleton={<Skeleton className="h-72 rounded-[20px]" />}>
            {() => <DebtsCard fundId={fundId} directory={directory} />}
          </Loadable>
        </div>
        <div className="lg:col-start-1">
          <Loadable pending={directory.isPending} skeleton={<Skeleton className="h-96 rounded-[20px]" />}>
            {() =>
              canWrite ? (
                <SplitForm fundId={fundId} directory={directory} />
              ) : (
                <div className="card !p-[24px_28px]">
                  <h2 className="text-xl font-extrabold">{translate("Разделить расход")}</h2>
                  <p className="mut mt-2 text-[14px] leading-[1.5]">{translate("Ограниченный участник не создаёт разделённые расходы. Вы видите расходы и долги фонда, а записать их может участник, админ или владелец.")}</p>
                </div>
              )
            }
          </Loadable>
        </div>
        <div className="lg:col-start-1">
          <SplitsList fundId={fundId} directory={directory} />
        </div>
      </div>
    </div>
  )
}
