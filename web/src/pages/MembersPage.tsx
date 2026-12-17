import { useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { membersOptions, fundOptions, meOptions } from '../api/queries'
import { createInvite, updateMemberRole } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { Avatar } from '../lib/avatars'
import { Alert, Skeleton } from '../components/ui/feedback'
import { ChevronRight } from 'lucide-react'
import type { components } from '../api/types.gen'

type Member = components['schemas']['Member']
type Role = components['schemas']['Role']

const ROLE_PILL: Record<Role, { label: string; cls: string }> = {
  owner: { label: 'Владелец', cls: 'bg-accent text-[#13683A]' },
  admin: { label: 'Администратор', cls: 'bg-[#E4EAF8] text-[#2F56A5]' },
  member: { label: 'Участник', cls: 'bg-[#ECEFEC] text-[#3A4A41]' },
  restricted: { label: 'Ограниченный', cls: 'bg-[#ECEFEC] text-[#3A4A41]' },
}

function MemberRow({
  fundId,
  member,
  isMe,
  canEdit,
}: {
  fundId: string
  member: Member
  isMe: boolean
  canEdit: boolean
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
    <div className="row sep flex-wrap py-4">
      <Avatar name={member.name} size="md" className="!h-12 !w-12 !text-base" />
      <div className="min-w-0 flex-[1_1_180px]">
        <div className="text-base font-bold">
          {member.name}
          {isMe && ' (вы)'}
        </div>
        {member.is_signer && (
          <div className="mut mt-[3px] flex items-center gap-1.5 text-[14px]">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <circle cx="8" cy="15" r="4" />
              <path d="m11 12 9-9M16 7l3 3M14 9l2 2" />
            </svg>
            Подписант
          </div>
        )}
      </div>
      <span className={`pill ${ROLE_PILL[member.role].cls}`}>{ROLE_PILL[member.role].label}</span>
      {canEdit && !isMe && member.role !== 'owner' && !editing && (
        <button type="button" onClick={() => setEditing(true)} className="btn btn-bo !min-h-[38px] !px-[14px] !text-[14px]">
          Изменить
          <ChevronRight className="size-4" strokeWidth={1.8} />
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
          <option value="admin">Администратор</option>
          <option value="member">Участник</option>
          <option value="restricted">Ограниченный</option>
        </select>
      )}
      {error && <p className="w-full text-xs text-destructive">{error}</p>}
    </div>
  )
}

/** Экран «Участники» — роли, подписанты и приглашение по ссылке. Разметка по макету. */
export function MembersPage() {
  const { fundId } = useParams({ from: '/funds/$fundId/members' })
  const fundQuery = useQuery(fundOptions(fundId))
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
  const myRole = members.find((m) => m.user_id === meQuery.data?.id)?.role
  const canEdit = myRole === 'owner' || myRole === 'admin'

  return (
    <div>
      <Link to="/funds/$fundId" params={{ fundId }} className="row mb-6 items-center gap-4">
        <span aria-hidden className="relative size-[72px] flex-none overflow-hidden rounded-[20px] bg-gradient-to-b from-[#9CC8E6] via-[#DCEBF4] to-white">
          <svg viewBox="0 0 72 72" width="100%" height="100%" className="absolute inset-0">
            <polygon points="0,72 22,30 34,44 48,22 72,60 72,72" fill="#4F7F9A" />
            <polygon points="22,30 15,42 22,38 28,44" fill="#fff" />
            <polygon points="48,22 40,36 48,32 54,38" fill="#fff" />
            <polygon points="0,72 0,58 14,50 30,72" fill="#2E6B4F" />
            <polygon points="30,72 50,56 72,66 72,72" fill="#2E6B4F" />
          </svg>
        </span>
        <div>
          <h2 className="text-[30px] font-extrabold tracking-[-0.02em]">{fundQuery.data?.name ?? 'Фонд'}</h2>
          <p className="mut mt-1 text-[15px]">Управление составом фонда</p>
        </div>
        <ChevronRight className="size-6 text-[#3A4A41]" strokeWidth={1.8} />
      </Link>

      <h1 className="mb-[18px] text-2xl font-extrabold">Участники</h1>
      {membersQuery.isError && <Alert variant="destructive">{errorText(membersQuery.error)}</Alert>}
      <div className="flex flex-wrap items-start gap-6">
        <div className="card min-w-0 flex-[1_1_520px] !p-[24px_28px_8px]">
          <h2 className="text-xl font-extrabold">Участники ({members.length})</h2>
          <div className="mt-2">
            {membersQuery.isPending && <Skeleton className="mt-2 h-20" />}
            {members.map((member) => (
              <MemberRow
                key={member.id}
                fundId={fundId}
                member={member}
                isMe={member.user_id === meQuery.data?.id}
                canEdit={canEdit}
              />
            ))}
          </div>
        </div>
        <aside className="flex w-full min-w-[280px] flex-col lg:w-[380px] lg:flex-none">
          <div className="card">
            <div className="row gap-2.5 text-[18px] font-extrabold">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1" />
              </svg>
              Пригласить по ссылке
            </div>
            <p className="mut mt-2 text-[14px] leading-[1.5]">
              Ссылка одноразовая и действует 7 дней. Её увидит только тот, кому вы её отправите.
            </p>
            <label className="l mt-[18px]" htmlFor="role">
              Роль
            </label>
            <select id="role" className="f appearance-none" value={role} onChange={(e) => setRole(e.target.value as 'member' | 'restricted')}>
              <option value="member">Участник</option>
              <option value="restricted">Ограниченный</option>
            </select>
            <button
              type="button"
              onClick={() => inviteMutation.mutate()}
              disabled={inviteMutation.isPending}
              className="btn btn-bg mt-4 w-full !min-h-[48px]"
            >
              Создать ссылку
            </button>
            {inviteMutation.isError && <Alert variant="destructive" className="mt-3">{errorText(inviteMutation.error)}</Alert>}
            {inviteLink && (
              <>
                <div className="sep my-5" />
                <span className="l">Новая ссылка</span>
                <div className="row gap-2">
                  <div className="f mut overflow-hidden whitespace-nowrap">{inviteLink}</div>
                  <button
                    type="button"
                    aria-label="Скопировать ссылку"
                    onClick={() => {
                      void navigator.clipboard.writeText(inviteLink)
                      setCopied(true)
                    }}
                    className="btn btn-bo min-w-[48px] px-[14px]"
                  >
                    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                      <rect x="8" y="8" width="12" height="12" rx="2" />
                      <path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2" />
                    </svg>
                  </button>
                </div>
                {copied && <p className="mt-2 text-[13px] text-[#13683A]">Скопировано</p>}
              </>
            )}
          </div>
        </aside>
      </div>
    </div>
  )
}
