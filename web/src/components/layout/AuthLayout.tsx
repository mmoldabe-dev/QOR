import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'

/**
 * Оболочка экранов «Вход» и «Регистрация» по макету:
 * слева градиентная панель с логотипом и заголовком, справа — форма в карточке.
 */
export function AuthSidePanel({
  heading,
  text,
  children,
}: {
  heading: string
  text: string
  children: ReactNode
}) {
  return (
    <div className="flex min-h-dvh flex-wrap">
      <div
        className="relative flex min-h-[360px] flex-[1_1_420px] flex-col justify-between overflow-hidden p-[40px_48px] text-white max-md:min-h-[300px] max-md:p-8"
        style={{ background: 'linear-gradient(150deg,#0C4A37,#13634A 70%,#1B7458)' }}
      >
        <svg viewBox="0 0 400 200" preserveAspectRatio="xMaxYMax slice" aria-hidden className="absolute bottom-0 right-0 h-full w-[64%] opacity-80">
          <polygon points="110,200 250,50 300,105 345,62 400,135 400,200" fill="#2F8A6C" opacity=".55" />
          <polygon points="190,200 320,95 400,165 400,200" fill="#48A184" opacity=".5" />
          <polygon points="250,50 233,84 250,76 264,92 278,78 300,105" fill="#fff" opacity=".4" />
        </svg>
        <Link to="/" className="enter-fade relative flex min-h-11 items-center">
          <span className="row gap-3">
            <span aria-hidden className="grid size-[38px] place-items-center rounded-xl bg-white/20">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
                <path d="m9 12 2 2 4-4" />
              </svg>
            </span>
            <span className="text-[20px] font-extrabold tracking-[-0.01em]">Zcash Fund</span>
          </span>
        </Link>
        <div className="stagger relative max-w-[420px] py-12">
          <h2 className="text-[38px] font-extrabold leading-[1.1] tracking-[-0.02em]">{heading}</h2>
          <p className="mt-4 text-[17px] leading-[1.55] opacity-90">{text}</p>
        </div>
      </div>
      <div className="stagger grid min-w-0 flex-[1_1_420px] place-items-center bg-[#F4F7F4] p-[40px_32px]">{children}</div>
    </div>
  )
}
