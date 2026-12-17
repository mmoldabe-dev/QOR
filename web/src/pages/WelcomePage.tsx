import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Fingerprint, ScrollText, TestTube2, Vote } from 'lucide-react'
import { meOptions } from '../api/queries'
import { DashboardPage } from './DashboardPage'
import { Button } from '../components/ui/button'
import { Card, CardContent } from '../components/ui/card'

/**
 * Приветственная страница для гостей: что за проект, как устроен,
 * и как выглядит внутри (скриншоты живого демо из public/).
 * Демо целиком — на /demo; авторизованные сразу попадают на дашборд.
 */

const FEATURES = [
  {
    icon: Fingerprint,
    title: 'Подпись группы, не галочка в базе',
    text: 'Пороговая подпись FROST: расход разрешают m-из-n участников. Доля ключа каждого шифруется паролем и живёт только в его браузере — сервер подписать транзакцию не может физически.',
  },
  {
    icon: Vote,
    title: 'Заявка и голосование',
    text: 'Любая трата — заявка: сумма, получатель, цель. Когда «за» набирает порог, браузеры участников автоматически досылают частичные подписи, и транзакция уходит в сеть.',
  },
  {
    icon: ScrollText,
    title: 'Учёт по проводкам',
    text: 'Двойная запись, как в банке: баланс считается из неизменяемых проводок и регулярно сверяется с блокчейном. Копилки, долги и резервы видны отдельно.',
  },
  {
    icon: TestTube2,
    title: 'Только тестовые ZEC',
    text: 'Работаем на Zcash testnet: приватные транзакции и настоящая криптография без реальных денег. Хакатонный MVP, но код — как для финтех-продукта.',
  },
] as const

export function WelcomePage() {
  return (
    <div className="space-y-10 pb-4">
      {/* Hero */}
      <section className="mx-auto max-w-3xl space-y-5 pt-6 text-center">
        <span className="inline-flex items-center gap-2 rounded-full bg-accent px-3 py-1 text-xs font-semibold text-accent-foreground">
          <TestTube2 className="size-3.5" />
          Zcash testnet · MVP хакатона
        </span>
        <h1 className="text-3xl font-bold leading-tight md:text-5xl md:leading-tight">
          Общие деньги группы —<br />
          под коллективной подписью
        </h1>
        <p className="text-balance text-muted-foreground md:text-lg">
          QOR — общий кошелёк для друзей, семьи или соседей по квартире на Zcash. Складываетесь вместе,
          а тратите только по коллективному решению: «разрешить расход» — это не галочка в базе,
          а криптографическая подпись на устройстве каждого участника.
        </p>
        <div className="flex flex-wrap justify-center gap-3">
          <Link to="/demo">
            <Button size="lg">Открыть живое демо</Button>
          </Link>
          <Link to="/register">
            <Button size="lg" variant="outline">
              Создать аккаунт
            </Button>
          </Link>
          <Link to="/login">
            <Button size="lg" variant="ghost">
              Войти
            </Button>
          </Link>
        </div>
        <p className="text-xs text-muted-foreground">
          Демо открыто без регистрации — тестовые данные Zcash testnet, никаких реальных денег.
        </p>
      </section>

      {/* Как это выглядит внутри */}
      <section className="space-y-4">
        <h2 className="text-center text-xl font-bold md:text-2xl">Как это выглядит внутри</h2>
        <p className="mx-auto max-w-2xl text-center text-sm text-muted-foreground">
          Скриншоты живого демо: дашборд фонда с балансом и кнопками действий; на телефоне —
          нижнее меню и голосование в один тап.
        </p>
        <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_320px]">
          <figure className="space-y-2">
            <div className="overflow-hidden rounded-2xl border bg-card shadow-md">
              <img src="/preview-desktop.png" alt="Дашборд фонда QOR на компьютере" className="w-full" loading="lazy" />
            </div>
            <figcaption className="text-center text-xs text-muted-foreground">
              Дашборд фонда: баланс, действия, расходы на одобрении с голосованием ✓/✗
            </figcaption>
          </figure>
          <figure className="space-y-2 mx-auto max-w-[300px] lg:max-w-none">
            <div className="overflow-hidden rounded-[2rem] border-4 border-zinc-900 bg-card shadow-md">
              <img src="/preview-mobile.png" alt="Дашборд фонда QOR на телефоне" className="w-full" loading="lazy" />
            </div>
            <figcaption className="text-center text-xs text-muted-foreground">
              Мобильная версия: нижнее меню и быстрый доступ к тратам
            </figcaption>
          </figure>
        </div>
      </section>

      {/* Как это работает */}
      <section className="space-y-4">
        <h2 className="text-center text-xl font-bold md:text-2xl">Почему деньги не уйдут в одиночку</h2>
        <div className="grid gap-4 sm:grid-cols-2">
          {FEATURES.map((feature) => (
            <Card key={feature.title} className="h-full">
              <CardContent className="flex gap-3 p-5">
                <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-accent text-accent-foreground">
                  <feature.icon className="size-5" />
                </span>
                <div>
                  <p className="font-semibold">{feature.title}</p>
                  <p className="mt-1 text-sm leading-relaxed text-muted-foreground">{feature.text}</p>
                </div>
              </CardContent>
            </Card>
          ))}
        </div>
      </section>

      {/* Как попробовать */}
      <section className="mx-auto max-w-2xl space-y-4 rounded-2xl border bg-card p-6 text-center shadow-sm">
        <h2 className="text-lg font-bold">Попробовать за три шага</h2>
        <ol className="space-y-2 text-sm text-muted-foreground">
          <li>
            <span className="font-semibold text-foreground">1.</span> Откройте{' '}
            <Link to="/demo" className="text-primary hover:underline">
              живое демо
            </Link>{' '}
            — фонд «Поездка в Бурабай» с историей и голосованием.
          </li>
          <li>
            <span className="font-semibold text-foreground">2.</span> Нажмите ✓ у расхода на одобрении —
            это голос «за» и частичная подпись на вашем устройстве.
          </li>
          <li>
            <span className="font-semibold text-foreground">3.</span> Зарегистрируйтесь и создайте свой фонд —
            пригласите участников ссылкой и задайте порог подписей.
          </li>
        </ol>
        <div className="flex justify-center gap-3 pt-1">
          <Link to="/demo">
            <Button>Открыть демо</Button>
          </Link>
          <Link to="/register">
            <Button variant="outline">Создать аккаунт</Button>
          </Link>
        </div>
      </section>

      <footer className="pb-2 text-center text-xs text-muted-foreground">
        <p>
          Хакатонный MVP: модульный монолит на Go, zcash-svc на Rust с FROST, учёт с интеграционными тестами.
          <br />
          Только Zcash testnet — реальные деньги, карты и банки не поддерживаются.
        </p>
      </footer>
    </div>
  )
}

/** Развилка первой страницы: гость — лендинг, авторизованный — дашборд. */
export function HomePage() {
  const meQuery = useQuery(meOptions)
  if (meQuery.isPending) {
    return <WelcomePage />
  }
  return meQuery.data ? <DashboardPage /> : <WelcomePage />
}
