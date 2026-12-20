import { translate } from '../i18n/translate'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { membersOptions, meOptions } from '../api/queries'
import { createInvite, updateMemberRole } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { Avatar } from '../lib/avatars'
import { Alert, Skeleton } from '../components/ui/feedback'
import { ChevronDown } from 'lucide-react'
import type { components } from '../api/types.gen'
import { Collapse, CopyGlyph, ExitItem, Swap } from '../components/ui/motion'
import { Loadable, Note } from '../components/ui/states'
import { useExitingItems, useFreshKeys } from '../lib/motion/hooks'
import { cn } from '../lib/utils'

type Member = components['schemas']['Member']
type Role = components['schemas']['Role']

const ROLE_PILL: Record<Role, { label: string; cls: string }> = {
  owner: { label: translate("Владелец"), cls: 'bg-accent text-[#13683A]' },
  admin: { label: translate("Администратор"), cls: 'bg-[#E4EAF8] text-[#2F56A5]' },
  member: { label: translate("Участник"), cls: 'bg-[#ECEFEC] text-[#3A4A41]' },
  restricted: { label: translate("Ограниченный"), cls: 'bg-[#FDEBD0] text-[#8A4B05]' },
}

function MemberRow({
  fundId,
  member,
  isMe,
  canEdit,
  fresh,
}: {
  fundId: string
  member: Member
  isMe: boolean
  canEdit: boolean
  fresh: boolean
}) {
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const mutation = useMutation({
    mutationFn: (role: Role) =>
      updateMemberRole(fundId, member.id, { role: role as 'admin' | 'member' | 'restricted' }),
    onSuccess: async () => {
      setError(null)
      await queryClient.invalidateQueries({ queryKey: ['members', fundId] })
    },
    onError: (e) => setError(errorText(e)),
  })

  return (
    <div className={cn('row sep flex-wrap py-4', fresh && 'flash')}>
      <Avatar name={member.name} size="md" className="!h-12 !w-12 !text-base" />
      <div className="min-w-0 flex-[1_1_180px]">
        <div className="text-base font-bold">
          {member.name}
          {isMe && translate(" (вы)")}
        </div>
        {member.is_signer && (
          <div className="mut mt-[3px] flex items-center gap-1.5 text-[14px]">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <circle cx="8" cy="15" r="4" />
              <path d="m11 12 9-9M16 7l3 3M14 9l2 2" />
            </svg>{translate("Подписант")}</div>
        )}
        {!member.is_signer && <div className="mut mt-[3px] text-[14px]">{translate("Только просмотр и заявки")}</div>}
      </div>
      <Swap value={member.role} className={`pill ${ROLE_PILL[member.role].cls}`}>
        {ROLE_PILL[member.role].label}
      </Swap>
      {canEdit && !isMe && member.role !== 'owner' && !editing && (
        <button type="button" onClick={() => setEditing(true)} className="btn btn-bo !min-h-10 !px-[14px] !text-[14px]">{translate("Изменить")}<ChevronDown className="size-4" strokeWidth={1.8} aria-hidden />
        </button>
      )}
      {editing && (
        <select
          className="f !h-10 !w-auto"
          defaultValue={member.role === 'owner' ? 'admin' : member.role}
          onBlur={() => setEditing(false)}
          autoFocus
          onChange={(e) => {
            setEditing(false)
            mutation.mutate(e.target.value as Role)
          }}
        >
          <option value="admin">{translate("Администратор")}</option>
          <option value="member">{translate("Участник")}</option>
          <option value="restricted">{translate("Ограниченный")}</option>
        </select>
      )}
      {error && <p className="shake w-full text-xs text-destructive">{error}</p>}
    </div>
  )
}

/** Экран «Участники» — роли, подписанты и приглашение по ссылке. Разметка по макету. */
export function MembersPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/members' })
  const membersQuery = useQuery(membersOptions(fundId))
  const meQuery = useQuery(meOptions)
  const [role, setRole] = useState<'member' | 'restricted'>('member')
  const [inviteLink, setInviteLink] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const inviteMutation = useMutation({
    mutationFn: () => createInvite(fundId, { role }, freshIdempotencyKey()),
    onSuccess: (invite) => {
      setInviteLink(`${globalThis.location.origin}/invites/accept?token=${invite.token}`)
      setCopied(false)
    },
  })

  const members = membersQuery.data?.items ?? []
  const fresh = useFreshKeys(members.map((m) => m.id), 'tail', membersQuery.isSuccess)
  const rows = useExitingItems(members, (m) => m.id)
  const myRole = members.find((m) => m.user_id === meQuery.data?.id)?.role
  const canEdit = myRole === 'owner' || myRole === 'admin'

  return (
    <div className="stagger">
      <h1 className="mb-[18px] text-2xl font-extrabold">{translate("Участники")}</h1>
      {membersQuery.isError && <Alert variant="destructive">{errorText(membersQuery.error)}</Alert>}
      <div className="stagger no-enter flex flex-wrap items-start gap-6">
        <div className="card min-w-0 flex-[1_1_520px] !p-[24px_28px_8px]">
          <h2 className="text-xl font-extrabold">{translate("Участники (")}{members.length})</h2>
          <Loadable pending={membersQuery.isPending} skeleton={<Skeleton className="mt-2 h-20" />} className="mt-2">
            {() =>
              rows.map(({ item: member, key, exiting }) => (
                <ExitItem key={key} exiting={exiting}>
                  <MemberRow
                    fundId={fundId}
                    member={member}
                    isMe={member.user_id === meQuery.data?.id}
                    canEdit={canEdit}
                    fresh={fresh.has(member.id)}
                  />
                </ExitItem>
              ))
            }
          </Loadable>
        </div>
        <aside className="flex w-full min-w-[280px] flex-col lg:w-[380px] lg:flex-none">
          {myRole !== undefined && !canEdit && <Note>{translate("Приглашать участников могут владелец и администраторы.")}</Note>}
          {canEdit && (
            <div className="card">
              <div className="row gap-2.5 text-[18px] font-extrabold">
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                  <path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1" />
                </svg>{translate("Пригласить по ссылке")}</div>
              <p className="mut mt-2 text-[14px] leading-[1.5]">{translate("Ссылка одноразовая и действует 7 дней. Её увидит только тот, кому вы её отправите.")}</p>
              <label className="l mt-[18px]" htmlFor="role">{translate("Роль")}</label>
              <select id="role" className="f appearance-none" value={role} onChange={(e) => setRole(e.target.value as 'member' | 'restricted')}>
                <option value="member">{translate("Участник")}</option>
                <option value="restricted">{translate("Ограниченный")}</option>
              </select>
              <button
                type="button"
                onClick={() => inviteMutation.mutate()}
                disabled={inviteMutation.isPending}
                className="btn btn-bg mt-4 w-full !min-h-[48px]"
              >{translate("Создать ссылку")}</button>
              {inviteMutation.isError && <Alert variant="destructive" className="shake mt-3">{errorText(inviteMutation.error)}</Alert>}
              {inviteLink && (
                <div className="enter">
                  <div className="sep my-5" />
                  <span className="l">{translate("Новая ссылка")}</span>
                  <div className="row gap-2">
                    <div className="f mut overflow-hidden whitespace-nowrap">{inviteLink}</div>
                    <button
                      type="button"
                      aria-label={translate("Скопировать ссылку")}
                      onClick={() => {
                        void navigator.clipboard.writeText(inviteLink)
                        setCopied(true)
                      }}
                      className="btn btn-bo min-w-[48px] px-[14px]"
                    >
                      <CopyGlyph copied={copied} className="size-5" />
                    </button>
                  </div>
                  <Collapse open={copied}>
                    <p className="pt-2 text-[13px] text-[#13683A]" role="status">{translate("Скопировано")}</p>
                  </Collapse>
                </div>
              )}
            </div>
          )}
        </aside>
      </div>
    </div>
  )
}
