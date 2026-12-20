import { translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import QRCode from 'react-qr-code'
import { Alert, Skeleton } from '../components/ui/feedback'
import { depositAddressOptions, fundOptions, transactionsOptions } from '../api/queries'
import { errorText } from '../api/errors'
import { useCopyFeedback } from '../lib/use-copy'
import { Amount } from '../components/money/Amount'
import { formatDateShort } from '../lib/dates'
import { CopyGlyph, Collapse, ExitItem, SuccessCheck } from '../components/ui/motion'
import { Loadable } from '../components/ui/states'
import { DEPOSIT_BLOCKED_TEXT } from '../lib/statuses'
import { useExitingItems, useFreshKeys } from '../lib/motion/hooks'

/** Экран «Пополнить фонд» — QR, адрес и предупреждение тестнета. Разметка по макету. */
export function DepositPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/deposit' })
  const fundQuery = useQuery(fundOptions(fundId))
  const fund = fundQuery.data
  const blockedText = fund ? DEPOSIT_BLOCKED_TEXT[fund.status] : undefined
  const addressQuery = useQuery({ ...depositAddressOptions(fundId), enabled: fund?.status === 'active' })
  const txQuery = useQuery({ ...transactionsOptions(fundId), retry: false, enabled: fund !== undefined && fund.status !== 'keygen' })
  const { copied, copy } = useCopyFeedback()

  const pending = (txQuery.data?.items ?? []).filter((tx) => tx.status === 'pending' && tx.direction === 'incoming')
  const address = addressQuery.data?.address
  const fresh = useFreshKeys(pending.map((tx) => tx.txid), 'head', txQuery.isSuccess)
  const rows = useExitingItems(pending, (tx) => tx.txid)

  return (
    <div className="stagger">
      <div className="mb-6">
        <Link to="/funds/$fundId" params={{ fundId }} className="lnk mb-[14px]">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
            <path d="m15 6-6 6 6 6" />
          </svg>{translate("Назад")}</Link>
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">{translate("Пополнить фонд")}</h1>
        <p className="mut mt-1.5 text-[15px]">{translate("Отправьте ZEC на адрес фонда")}</p>
      </div>

      <div className="stagger no-enter flex flex-wrap items-start gap-6">
        <div className="card min-w-0 flex-[1_1_440px] p-[30px] text-center">
          <Loadable pending={fundQuery.isPending || addressQuery.isLoading} skeleton={<Skeleton className="mx-auto h-[252px] w-[252px]" />}>
            {() => (
              <>
              {blockedText && <Alert>{blockedText}</Alert>}
              {addressQuery.isError && <Alert variant="destructive">{errorText(addressQuery.error)}</Alert>}
              {address && (
                <>
                  <span className="inline-block rounded-[20px] border border-[#E3EAE4] bg-white p-4">
                    <QRCode value={address} size={220} bgColor="#ffffff" fgColor="#14231C" />
                  </span>
                  <p className="mut mt-[18px] text-[14px]">{translate("Адрес фонда (тестовая сеть)")}</p>
                  <div className="row mt-2 justify-center gap-2">
                    <div title={address} className="f mono flex max-w-[380px] items-center overflow-hidden text-ellipsis whitespace-nowrap !text-[14px] !font-semibold">{address}</div>
                    <button
                      type="button"
                      aria-label={translate("Скопировать адрес")}
                      onClick={() => void copy(address)}
                      className="btn btn-bo min-w-[48px] px-[14px]"
                    >
                      <CopyGlyph copied={copied} className="size-5" />
                    </button>
                  </div>
                  <Collapse open={copied}>
                    <p className="pt-2 text-[13px] text-[#13683A]" role="status">{translate("Адрес скопирован")}</p>
                  </Collapse>
                  <div
                    className="row mt-[22px] gap-2.5 rounded-[14px] border border-[#F6DFCF] bg-[#FFF6EF] p-[14px_16px] text-left text-[14px] leading-[1.5] text-[#5A3A12]"
                  >
                    <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="#B54708" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden className="flex-none">
                      <circle cx="12" cy="12" r="9" />
                      <path d="M12 11v5M12 8v.01" />
                    </svg>
                    <span>{translate("Отправляйте только тестовые ZEC. Монеты основной сети сюда отправлять нельзя, их не вернуть.")}</span>
                  </div>
                </>
              )}
              </>
            )}
          </Loadable>
        </div>

        <aside className="flex w-full min-w-[280px] flex-col gap-[18px] lg:w-[380px] lg:flex-none">
          <div className="card">
            <h2 className="text-[18px] font-extrabold">{translate("Ожидают подтверждения")}</h2>
            {pending.length === 0 && <p className="py-3 text-sm text-muted-foreground">{translate("Ожидающих переводов нет.")}</p>}
            {rows.map(({ item: tx, key, exiting }) => (
              <ExitItem key={key} exiting={exiting} className={fresh.has(tx.txid) ? 'enter flash' : undefined}>
              <div className="row sep py-[14px]">
                {fresh.has(tx.txid) && <SuccessCheck label={translate("Перевод получен")} />}
                <div className="min-w-0 flex-1">
                  <Amount zat={tx.amount_zat} className="block text-right text-base font-bold" />
                  <p className="mut mt-0.5 text-[13px]">
                    {formatDateShort(tx.detected_at)} · {tx.confirmations}{translate(" подтв.")}</p>
                </div>
                <span className="pill pill-soft">{translate("Ожидает")}</span>
              </div>
              </ExitItem>
            ))}
          </div>
          <div className="card">
            <h2 className="text-[18px] font-extrabold">{translate("Как это работает")}</h2>
            <p className="mut mt-2 text-[14px] leading-[1.55]">{translate("Перевод появится в балансе после подтверждений сети. Адрес привязан к вам — пополнение будет видно в истории как ваш взнос.")}</p>
            <p className="mut mt-2 text-[14px]">{translate("Фонд: ")}<b className="text-[#14231C]">{fundQuery.data?.name ?? '…'}</b>
            </p>
          </div>
        </aside>
      </div>
    </div>
  )
}
