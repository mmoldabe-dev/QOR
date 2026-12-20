import { translate } from '../../i18n/translate'
import { Link } from '@tanstack/react-router'
import { SearchX } from 'lucide-react'
import type { ReactNode } from 'react'

/** Экран «не найдено»: адрес, фонд или запись недоступны. Заголовок h1, действие ведёт обратно. */
export function NotFoundState({ title, text, action }: { title: string; text: string; action: ReactNode }) {
  return (
    <div className="card enter mx-auto mt-6 flex max-w-xl flex-col items-center gap-2 px-6 py-12 text-center">
      <span className="grid size-14 place-items-center rounded-full bg-accent text-[#13683A]">
        <SearchX className="size-7" strokeWidth={1.8} aria-hidden />
      </span>
      <h1 className="mt-2 text-[24px] font-extrabold tracking-[-0.02em]">{title}</h1>
      <p className="mut max-w-md text-[15px] leading-relaxed">{text}</p>
      <div className="mt-3">{action}</div>
    </div>
  )
}

/** Несуществующий адрес. */
export function NotFoundPage() {
  return (
    <NotFoundState
      title={translate("Страница не найдена")}
      text={translate("Такого адреса нет: возможно, ссылка устарела или в ней опечатка.")}
      action={
        <Link to="/" className="btn btn-bg">{translate("На главную")}</Link>
      }
    />
  )
}

/** Фонда нет или пользователь не его участник: сервер отвечает одинаково, чтобы не раскрывать чужие фонды. */
export function FundUnavailable() {
  return (
    <NotFoundState
      title={translate("Фонд не найден")}
      text={translate("Такого фонда нет, либо вы в нём не участвуете. Попросите владельца прислать приглашение по ссылке.")}
      action={
        <Link to="/funds" className="btn btn-bg">{translate("К списку фондов")}</Link>
      }
    />
  )
}

/** Запись (заявка, копилка, заём) не найдена в этом фонде. */
export function EntityNotFound({ fundId, title }: { fundId: string; title: string }) {
  return (
    <NotFoundState
      title={title}
      text={translate("Записи нет в этом фонде или у вас нет к ней доступа.")}
      action={
        <Link to="/funds/$fundId" params={{ fundId }} className="btn btn-bg">{translate("В фонд")}</Link>
      }
    />
  )
}
