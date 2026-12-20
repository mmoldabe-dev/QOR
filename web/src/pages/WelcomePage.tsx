import { translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { meOptions } from '../api/queries'
import { DashboardPage } from './DashboardPage'
import { BarFill } from '../components/money/ProgressBar'
import { Reveal, ScrollReveal } from '../components/ui/motion'

/**
 * Лендинг «О программе» — разметка 1:1 по макету «дизайн экранов» (в макете бренд назывался иначе, в продукте — QOR).
 * Своя шапка с якорями (без сайдбара приложения), герой с мини-моком фонда,
 * секции «Что умеет», «Как это работает», «Безопасность» и футер.
 * Показывается только гостям; авторизованные сразу попадают на дашборд.
 */

function HeroPreviewCard() {
  const avatars = [
    { initial: translate("А"), bg: '#C26A3D' },
    { initial: translate("М"), bg: '#7A6BC4' },
    { initial: translate("И"), bg: '#3E8E7E' },
    { initial: translate("О"), bg: '#D0617F' },
    { initial: translate("Е"), bg: '#4A78C2' },
  ]
  return (
    <div
      className="relative rounded-[28px] border border-[#E3EAE4] bg-white p-[18px]"
      style={{ boxShadow: '0 30px 60px -30px rgba(15,70,50,.35)' }}
    >
      <div
        className="relative overflow-hidden rounded-[20px] p-[22px_24px] text-white"
        style={{ background: 'linear-gradient(120deg,#0C4A37,#13634A 60%,#1B7458)' }}
      >
        <svg viewBox="0 0 400 200" preserveAspectRatio="xMaxYMax slice" aria-hidden className="absolute bottom-0 right-0 h-full w-[64%]">
          <polygon points="110,200 250,50 300,105 345,62 400,135 400,200" fill="#2F8A6C" opacity=".55" />
          <polygon points="190,200 320,95 400,165 400,200" fill="#48A184" opacity=".5" />
          <polygon points="250,50 233,84 250,76 264,92 278,78 300,105" fill="#fff" opacity=".4" />
        </svg>
        <div className="relative">
          <div className="text-[14px] font-semibold opacity-90">{translate("Общий баланс фонда")}</div>
          <div className="mt-1 text-[clamp(24px,6.7vw,38px)] font-extrabold tracking-[-0.02em]">≈ 24{'\u00A0'}918{'\u00A0'}000 ₸</div>
          <div className="text-[14px] font-medium opacity-85">1 245,90 ZEC</div>
        </div>
      </div>
      <div className="mt-[14px] rounded-2xl border border-[#F6DFCF] bg-[#FFF6EF] p-[14px_16px]">
        <div className="row gap-2.5 text-[15px] font-extrabold text-[#14231C]">
          <span className="text-[#B54708]">
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <circle cx="12" cy="12" r="9" />
              <path d="M12 7v5l3 2" />
            </svg>
          </span>{translate("Нужна ваша подпись")}</div>
        <div className="row mt-2.5 justify-between text-[14px]">
          <span>
            <b>{translate("Проживание")}</b>{translate(" · 1 из 2 голосов")}</span>
          <b className="text-right">≈ −9 600 000 ₸<span className="mut block text-xs font-medium">−480,00 ZEC</span></b>
        </div>
        <div className="mt-2.5 h-2 rounded-full bg-[#F0DCCB]">
          <BarFill percent={50} />
        </div>
      </div>
      <div className="row mt-[14px] gap-2">
        <div className="flex">
          {avatars.map((a, i) => (
            <span key={a.initial} style={{ backgroundColor: a.bg, marginLeft: i === 0 ? 0 : -10 }} className="av !h-9 !w-9 !text-[12px]">
              {a.initial}
            </span>
          ))}
        </div>
        <span className="mut text-[14px]">{translate("5 участников")}</span>
      </div>
    </div>
  )
}

const FEATURES = [
  {
    iconBg: '#E3F3E8',
    iconColor: '#0F6B45',
    icon: (
      <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <circle cx="9" cy="8" r="3.5" />
        <path d="M2 20c0-3.6 3-6 7-6s7 2.4 7 6M16 4.5a3.5 3.5 0 0 1 0 7M18 14c2.4.6 4 2.4 4 5" />
      </svg>
    ),
    title: translate("Подпись m из n"),
    text: translate("Владелец задаёт порог, например 2 из 3. Деньги уходят только после нужного числа голосов."),
  },
  {
    iconBg: '#E3F3E8',
    iconColor: '#0F6B45',
    icon: (
      <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <rect x="5" y="11" width="14" height="10" rx="2" />
        <path d="M8 11V8a4 4 0 0 1 8 0v3" />
      </svg>
    ),
    title: translate("Приватность Zcash"),
    text: translate("Адреса и суммы защищены. Сведения о фонде видят только его участники."),
  },
  {
    iconBg: '#FDE6D2',
    iconColor: '#B54708',
    icon: (
      <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <path d="M6 3h8l4 4v14H6z" />
        <path d="M14 3v4h4M9 13h6M9 17h6" />
      </svg>
    ),
    title: translate("Понятный учёт"),
    text: translate("Каждое пополнение и расход записаны двойной записью. Остаток всегда сходится."),
  },
  {
    iconBg: '#E4EAF8',
    iconColor: '#2F56A5',
    icon: (
      <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
        <path d="m9 12 2 2 4-4" />
      </svg>
    ),
    title: translate("Журнал без подделок"),
    text: translate("Действия в фонде собраны в цепочку хешей. Кнопка «Проверить» покажет, что ничего не менялось."),
  },
] as const

const STEPS = [
  { title: translate("Создайте фонд"), text: translate("Название, тип и порог подписей. Вы становитесь владельцем.") },
  { title: translate("Пригласите участников"), text: translate("Отправьте ссылку-приглашение. Она одноразовая и действует 7 дней.") },
  { title: translate("Создайте ключ вместе"), text: translate("Участники проходят церемонию создания ключа. Ключ живёт в браузерах, на сервере его нет.") },
  { title: translate("Тратьте по голосованию"), text: translate("Любой создаёт заявку, остальные одобряют и подписывают. Затем платёж уходит в сеть.") },
] as const

const SECURITY_POINTS = [
  translate("Пароли хранятся только в виде хеша argon2id"),
  translate("Сессия в защищённой cookie, недоступной для скриптов"),
  translate("Каждое действие записано в журнал, который можно проверить"),
] as const

export function WelcomePage() {
  return (
    <div style={{ background: 'linear-gradient(#EAF4EC,#F4F7F4 520px)' }} className="min-h-dvh">
      {/* Шапка лендинга */}
      <header className="enter-fade mx-auto flex max-w-[1200px] flex-wrap items-center justify-between gap-4 px-8 py-[22px] max-md:px-4">
        <div className="row gap-3">
          <span aria-hidden className="grid size-[38px] place-items-center rounded-xl bg-[#0F6B45]">
            <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
              <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
              <path d="m9 12 2 2 4-4" />
            </svg>
          </span>
          <span className="text-[20px] font-extrabold tracking-[-0.01em]">QOR</span>
        </div>
        <nav aria-label={translate("Разделы")} className="flex gap-7 text-[15px] font-semibold max-md:hidden">
          <a href="#features" className="flex min-h-10 items-center">{translate("Возможности")}</a>
          <a href="#how" className="flex min-h-10 items-center">{translate("Как это работает")}</a>
          <a href="#security" className="flex min-h-10 items-center">{translate("Безопасность")}</a>
        </nav>
        <div className="flex gap-2.5">
          <Link to="/login" className="btn btn-bo">{translate("Войти")}</Link>
          <Link to="/register" className="btn btn-bg max-sm:hidden">{translate("Создать аккаунт")}</Link>
        </div>
      </header>

      {/* Герой */}
      <section className="mx-auto flex max-w-[1200px] flex-wrap items-center gap-x-14 gap-y-8 px-8 pb-[84px] pt-9 max-md:px-4">
        <div className="stagger min-w-0 flex-[1_1_440px]">
          <span className="pill border border-[#D5E3D9] bg-white">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <rect x="5" y="11" width="14" height="10" rx="2" />
              <path d="M8 11V8a4 4 0 0 1 8 0v3" />
            </svg>{translate("Тестовая сеть Zcash (testnet)")}</span>
          <h1 className="mt-[22px] text-[38px] font-extrabold leading-[1.05] tracking-[-0.03em] md:text-[clamp(38px,5vw,60px)]">{translate("Общие деньги, которые никто не потратит в одиночку")}</h1>
          <p className="mut mt-[22px] max-w-[520px] text-[19px] leading-[1.55]">{translate("Фонды для друзей, семьи и команд на Zcash. Любой платёж подтверждают несколько участников, а баланс и переводы остаются приватными.")}</p>
          <div className="mt-8 flex flex-wrap gap-3">
            <Link to="/register" className="btn btn-bg !min-h-[54px] !px-7 !text-base">{translate("Создать аккаунт")}<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <path d="M5 12h14M13 6l6 6-6 6" />
              </svg>
            </Link>
            <Link to="/demo" className="btn btn-bo !min-h-[54px] !px-[26px] !text-base">{translate("Посмотреть демо-фонд")}</Link>
          </div>
          <p className="mut mt-4 text-[14px]">{translate("Демо открыто без регистрации. Все данные на нём тестовые.")}</p>
        </div>
        <Reveal index={3} className="min-w-0 max-w-[520px] flex-[1_1_400px]">
          <HeroPreviewCard />
        </Reveal>
      </section>

      {/* Что умеет */}
      <section id="features" className="mx-auto max-w-[1200px] px-8 pb-[84px] max-md:px-4">
        <ScrollReveal>
          <h2 className="text-[34px] font-extrabold tracking-[-0.02em]">{translate("Что умеет QOR")}</h2>
          <p className="mut mt-2.5 max-w-[620px] text-[17px]">{translate("Всё, чтобы вести общий бюджет без доверия к одному человеку.")}</p>
        </ScrollReveal>
        <div className="mt-8 flex flex-wrap gap-[18px]">
          {FEATURES.map((feature, index) => (
            <ScrollReveal as="article" index={index} key={feature.title} className="card lift min-w-0 flex-[1_1_240px] p-[26px]">
              <div className="ic" style={{ background: feature.iconBg, color: feature.iconColor, width: 52, height: 52, borderRadius: 16 }}>
                {feature.icon}
              </div>
              <h3 className="mt-5 text-[19px] font-extrabold">{feature.title}</h3>
              <p className="mut mt-2 text-[15px] leading-[1.55]">{feature.text}</p>
            </ScrollReveal>
          ))}
        </div>
      </section>

      {/* Как это работает */}
      <section id="how" className="border-y border-[#E3EAE4] bg-white">
        <div className="mx-auto max-w-[1200px] px-8 pb-[76px] pt-[72px] max-md:px-4">
          <ScrollReveal>
            <h2 className="text-[34px] font-extrabold tracking-[-0.02em]">{translate("Как это работает")}</h2>
          </ScrollReveal>
          <ol className="mt-9 flex flex-wrap gap-8 p-0">
            {STEPS.map((step, index) => (
              <ScrollReveal as="li" index={index} key={step.title} className="relative list-none flex-[1_1_220px]">
                <div className="grid size-11 place-items-center rounded-full bg-[#13804A] text-[18px] font-extrabold text-white">
                  {index + 1}
                </div>
                <h3 className="mt-4 text-[18px] font-extrabold">{step.title}</h3>
                <p className="mut mt-1.5 text-[15px] leading-[1.55]">{step.text}</p>
              </ScrollReveal>
            ))}
          </ol>
        </div>
      </section>

      {/* Безопасность */}
      <section id="security" className="mx-auto max-w-[1200px] px-8 py-[84px] max-md:px-4">
        <ScrollReveal
          className="relative overflow-hidden rounded-[32px] p-[48px_56px] text-white max-md:p-8"
          style={{ background: 'linear-gradient(120deg,#0C4A37,#13634A 70%,#1B7458)' }}
        >
          <svg viewBox="0 0 400 200" preserveAspectRatio="xMaxYMax slice" aria-hidden className="absolute bottom-0 right-0 h-full w-[64%] opacity-70">
            <polygon points="110,200 250,50 300,105 345,62 400,135 400,200" fill="#2F8A6C" opacity=".55" />
            <polygon points="190,200 320,95 400,165 400,200" fill="#48A184" opacity=".5" />
            <polygon points="250,50 233,84 250,76 264,92 278,78 300,105" fill="#fff" opacity=".4" />
          </svg>
          <div className="relative max-w-[560px]">
            <h2 className="text-[34px] font-extrabold leading-[1.15] tracking-[-0.02em]">{translate("Ключи не покидают ваши устройства")}</h2>
            <p className="mt-4 text-[17px] leading-[1.6] opacity-90">{translate("Подпись собирается из долей, и каждая доля создаётся в браузере участника. Сервер координирует голосование, но потратить деньги сам не может.")}</p>
            <ul className="mt-[26px] flex list-none flex-col gap-[14px] p-0 text-[16px] font-semibold">
              {SECURITY_POINTS.map((point) => (
                <li key={point} className="row gap-3">
                  <span className="grid size-7 shrink-0 place-items-center rounded-full bg-white/20">
                    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                      <path d="m5 12.5 4.5 4.5L19 7.5" />
                    </svg>
                  </span>
                  {point}
                </li>
              ))}
            </ul>
          </div>
        </ScrollReveal>
      </section>

      {/* CTA */}
      <section className="mx-auto max-w-[1200px] px-8 pb-[72px] text-center max-md:px-4">
        <ScrollReveal>
        <h2 className="text-[34px] font-extrabold tracking-[-0.02em]">{translate("Начните с общего фонда")}</h2>
        <p className="mut mt-2.5 text-[17px]">{translate("Регистрация занимает минуту.")}</p>
        <div className="mt-[26px] flex flex-wrap justify-center gap-3">
          <Link to="/register" className="btn btn-bg !min-h-[54px] !px-[30px] !text-base">{translate("Создать аккаунт")}</Link>
          <Link to="/login" className="btn btn-bo !min-h-[54px] !px-[30px] !text-base">{translate("У меня есть аккаунт")}</Link>
        </div>
        </ScrollReveal>
      </section>

      {/* Футер */}
      <footer className="border-t border-[#E3EAE4]">
        <div className="mut mx-auto flex max-w-[1200px] flex-wrap justify-between gap-4 px-8 pb-[30px] pt-[26px] max-md:px-4">
          <span className="text-[14px]">{translate("QOR · проект хакатона, работает в тестовой сети")}</span>
          <span className="text-[14px]">{translate("Не является финансовой услугой")}</span>
        </div>
      </footer>
    </div>
  )
}

/** Развилка первой страницы: гость — лендинг, авторизованный — дашборд в оболочке приложения. */
export function HomePage() {
  const meQuery = useQuery(meOptions)
  return meQuery.data ? <DashboardPage /> : <WelcomePage />
}
