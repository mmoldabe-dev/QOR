import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'

/**
 * Регрессии финальной проверки на настоящем бэкенде (E2E_BACKEND=1): «не найдено» и чужой фонд, вход гостя и
 * истёкшая сессия, права (приглашения, голосование), ошибки сервера по-русски, фонд без ключа, длинные тексты
 * на телефоне, обрыв WebSocket, лимит календаря. Фонд «2 из 2»: владелец и подписант, плюс ограниченный и посторонний.
 */

test.skip(process.env['E2E_BACKEND'] !== '1', 'запускается только с E2E_BACKEND=1 против бэкенда')

const BACKEND = process.env['E2E_BACKEND_URL'] ?? 'http://127.0.0.1:8080'
const APP_ORIGIN = process.env['VITE_APP_ORIGIN'] ?? 'http://localhost:5173'
const PASSWORD = 'correct-horse-battery'
const KEY_PASSWORD = 'share-password-123'
const RECIPIENT = 'utest1qorwalkrecipientaddress0123456789abcdefghijklmnopqrstuvwxyz'
const FUND_NAME = 'Фонд проверки'

interface Person {
  name: string
  email: string
  context: BrowserContext
  page: Page
}

async function register(browser: Browser, name: string, email: string): Promise<Person> {
  const context = await browser.newContext()
  const page = await context.newPage()
  await page.goto('/register')
  await page.locator('#name').fill(name)
  await page.locator('#email').fill(email)
  await page.locator('#password').fill(PASSWORD)
  await page.locator('#password-repeat').fill(PASSWORD)
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/\/$/)
  return { name, email, context, page }
}

async function dev(path: string, body: Record<string, unknown> = {}): Promise<void> {
  const response = await fetch(`${BACKEND}${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Origin: APP_ORIGIN },
    body: JSON.stringify(body),
  })
  expect(response.status, path).toBe(200)
}

/** Запрос к API от имени вошедшего пользователя: куки контекста, CSRF и ключ идемпотентности. */
async function api<T = Record<string, unknown>>(person: Person, method: 'GET' | 'POST' | 'PATCH', path: string, body?: unknown): Promise<{ status: number; json: T }> {
  const response = await person.context.request.fetch(`/api/v1${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Protection': '1', 'Idempotency-Key': crypto.randomUUID() },
    data: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await response.text()
  return { status: response.status(), json: (text ? JSON.parse(text) : null) as T }
}

async function unlockShare(page: Page): Promise<void> {
  const field = page.locator('input[id^=unlock-]')
  await field.fill(KEY_PASSWORD)
  await page.getByLabel('Повторите пароль', { exact: true }).fill(KEY_PASSWORD)
  await page.getByRole('button', { name: 'Разблокировать долю' }).click()
  await expect(field).toBeHidden()
}

const expiresIn = (days: number): string => new Date(Date.now() + days * 86_400_000).toISOString()

async function createSpend(person: Person, fundId: string, purpose: string): Promise<string> {
  const created = await api<{ id: string }>(person, 'POST', `/funds/${fundId}/proposals`, {
    kind: 'spend',
    amount_zat: '10000000',
    max_fee_zat: '15000',
    recipient: RECIPIENT,
    purpose,
    expires_at: expiresIn(2),
  })
  expect(created.status).toBe(201)
  return created.json.id
}

async function horizontalOverflow(page: Page): Promise<number> {
  return page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
}

let owner: Person
let bek: Person
let gosha: Person
let yan: Person
let fundId = ''

test.describe.configure({ mode: 'serial' })

test.beforeAll(async ({ browser }) => {
  test.setTimeout(240_000)
  const stamp = Date.now()
  owner = await register(browser, 'Алия', `qa-owner${stamp}@example.test`)
  bek = await register(browser, 'Бек', `qa-bek${stamp}@example.test`)
  gosha = await register(browser, 'Гоша', `qa-gosha${stamp}@example.test`)
  yan = await register(browser, 'Ян', `qa-yan${stamp}@example.test`)

  await owner.page.goto('/funds/new')
  await owner.page.locator('#name').fill(FUND_NAME)
  await owner.page.locator('button[type=submit]').click()
  await expect(owner.page).toHaveURL(/\/funds\/[0-9a-f-]{36}$/)
  fundId = owner.page.url().split('/funds/')[1] as string

  for (const [guest, role] of [[bek, 'member'], [gosha, 'restricted']] as const) {
    await owner.page.goto(`/funds/${fundId}/members`)
    await owner.page.locator('#role').selectOption(role)
    await owner.page.getByRole('button', { name: 'Создать ссылку' }).click()
    const link = (await owner.page.locator('.f.mut').first().textContent())?.trim() ?? ''
    await guest.page.goto(link)
    await guest.page.getByRole('button', { name: 'Принять' }).click()
    await expect(guest.page).toHaveURL(new RegExp(`/funds/${fundId}$`))
  }

  await owner.page.goto(`/funds/${fundId}`)
  await owner.page.getByRole('button', { name: 'Запустить церемонию' }).click()
  const signers = [owner, bek]
  for (const person of signers) {
    await person.page.goto(`/funds/${fundId}/keygen`)
    await expect(person.page.getByText('Создание ключа:')).toBeVisible()
  }
  for (const person of signers) await person.page.getByRole('button', { name: 'Отправить пакет раунда 1' }).click()
  for (const person of signers) await person.page.getByRole('button', { name: 'Отправить пакеты раунда 2' }).click({ timeout: 30_000 })
  for (const person of signers) {
    await person.page.locator('#share-password').fill(KEY_PASSWORD)
    await person.page.locator('#share-password-repeat').fill(KEY_PASSWORD)
    await person.page.locator('#share-understood').check()
    await person.page.getByRole('button', { name: 'Завершить церемонию' }).click({ timeout: 30_000 })
  }
  await expect(owner.page.getByText('Ключ создан, фонд активен')).toBeVisible({ timeout: 60_000 })
  await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 500_000_000 })
})

test.afterAll(async () => {
  for (const person of [owner, bek, gosha, yan]) await person?.context.close()
})

test.describe('адреса и вход', () => {
  test('несуществующая страница и чужой фонд: понятные экраны внутри оболочки', async () => {
    await owner.page.goto('/nope')
    await expect(owner.page.getByRole('heading', { name: 'Страница не найдена' })).toBeVisible()
    await expect(owner.page.getByRole('navigation', { name: 'Основное меню' }).getByRole('link', { name: 'Фонды' })).toBeVisible()

    // Фонд, где пользователя нет: ссылка не раскрывает, есть ли он вообще
    for (const path of ['', '/pots', '/proposals']) {
      await yan.page.goto(`/funds/${fundId}${path}`)
      await expect(yan.page.getByRole('heading', { name: 'Фонд не найден' })).toBeVisible()
    }
    await yan.page.getByRole('link', { name: 'К списку фондов' }).click()
    await expect(yan.page).toHaveURL(/\/funds$/)
  })

  test('гость уходит на вход, а после входа и истёкшей сессии возвращается на ту же страницу', async ({ browser }) => {
    const context = await browser.newContext()
    const page = await context.newPage()
    await page.goto(`/funds/${fundId}/pots`)
    await expect(page).toHaveURL(/\/login\?redirect=/)
    await page.locator('#email').fill(owner.email)
    await page.locator('#password').fill(PASSWORD)
    await page.locator('#password-repeat').fill(PASSWORD)
    await page.locator('button[type=submit]').click()
    await expect(page).toHaveURL(new RegExp(`/funds/${fundId}/pots$`))
    await expect(page.getByRole('heading', { name: 'Копилки', exact: true })).toBeVisible()

    // Сессия кончилась: следующий запрос с 401 ведёт на вход с возвратом
    await context.clearCookies()
    await page.getByRole('navigation', { name: 'Разделы фонда' }).getByRole('link', { name: 'Заявки', exact: true }).click()
    await expect(page).toHaveURL(/\/login\?redirect=/)
    expect(decodeURIComponent(new URL(page.url()).search)).toContain(`/funds/${fundId}/`)
    await page.locator('#email').fill(owner.email)
    await page.locator('#password').fill(PASSWORD)
    await page.locator('#password-repeat').fill(PASSWORD)
    await page.locator('button[type=submit]').click()
    await expect(page).toHaveURL(new RegExp(`/funds/${fundId}/(pots|proposals)$`))
    await context.close()
  })

  test('битая ссылка приглашения объясняет причину по-русски', async () => {
    await yan.page.goto('/invites/accept?token=bogus')
    await yan.page.getByRole('button', { name: 'Принять приглашение' }).click()
    await expect(yan.page.getByRole('alert').filter({ hasText: 'Приглашение истекло или уже использовано' })).toBeVisible()
  })
})

test.describe('права и голосование', () => {
  test('приглашать могут только владелец и администратор', async () => {
    await bek.page.goto(`/funds/${fundId}/members`)
    await expect(bek.page.getByText('Приглашать участников могут владелец и администраторы')).toBeVisible()
    await expect(bek.page.getByRole('button', { name: 'Создать ссылку' })).toHaveCount(0)
    await owner.page.goto(`/funds/${fundId}/members`)
    await expect(owner.page.getByRole('button', { name: 'Создать ссылку' })).toBeVisible()
  })

  test('ограниченный видит заявку без права голоса, в списке голосов только подписанты', async () => {
    const id = await createSpend(owner, fundId, 'Права на голос')
    await gosha.page.goto(`/funds/${fundId}/proposals/${id}`)
    await expect(gosha.page.getByText('Голосуют только подписанты фонда')).toBeVisible()
    await expect(gosha.page.getByRole('button', { name: 'Одобрить' })).toHaveCount(0)
    await expect(gosha.page.getByText('Ждём голос')).toHaveCount(2)

    // На дашборде у ограниченного нет ни кнопок голоса, ни «Отправить»
    await gosha.page.goto('/')
    await expect(gosha.page.getByText('Права на голос')).toBeVisible()
    await expect(gosha.page.getByRole('button', { name: 'Одобрить' })).toHaveCount(0)
    await expect(gosha.page.getByRole('link', { name: 'Отправить' })).toHaveCount(0)
  })

  test('повторный голос: русская ошибка, кнопки исчезают после обновления данных', async () => {
    const id = await createSpend(owner, fundId, 'Повторный голос')
    const url = `/funds/${fundId}/proposals/${id}`
    const first = bek.page
    const second = await bek.context.newPage()
    // Второе окно не получает событий: оно «не знает», что голос уже отдан
    await second.routeWebSocket(/\/ws/, () => undefined)
    await first.goto(url)
    await second.goto(url)
    await unlockShare(first)
    await unlockShare(second)
    await first.getByRole('button', { name: 'Одобрить' }).click()
    await expect(first.getByRole('button', { name: 'Одобрить' })).toBeHidden({ timeout: 15_000 })

    await second.getByRole('button', { name: 'Одобрить' }).click()
    await expect(second.getByText('Вы уже проголосовали', { exact: true })).toBeVisible()
    await expect(second.getByRole('button', { name: 'Одобрить' })).toBeHidden({ timeout: 10_000 })
    await second.close()
  })

  test('устаревшая версия заявки: ошибка по-русски и повтор после обновления проходит', async () => {
    const id = await createSpend(owner, fundId, 'Устаревшая версия')
    const stale = await owner.context.newPage()
    await stale.routeWebSocket(/\/ws/, () => undefined)
    await stale.goto(`/funds/${fundId}/proposals/${id}`)
    await expect(stale.getByRole('button', { name: 'Отменить заявку' })).toBeVisible()

    const edited = await api<{ version: number }>(owner, 'GET', `/proposals/${id}`)
    const patched = await api(owner, 'PATCH', `/proposals/${id}`, { version: edited.json.version, purpose: 'Устаревшая версия, правка' })
    expect(patched.status).toBe(200)

    await stale.getByRole('button', { name: 'Отменить заявку' }).click()
    await expect(stale.getByText('Заявка изменилась, обновите данные')).toBeVisible()
    await expect(stale.getByRole('heading', { name: 'Устаревшая версия, правка' })).toBeVisible()
    await stale.getByRole('button', { name: 'Отменить заявку' }).click()
    await expect(stale.getByText('Автор отменил заявку')).toBeVisible()
    await stale.close()
  })
})

test.describe('формы и состояния', () => {
  test('форма фонда: дата временного фонда и длина названия проверяются до отправки', async () => {
    const page = owner.page
    await page.goto('/funds/new')
    await page.locator('#name').fill('Поездка')
    await page.getByRole('button', { name: /Временный/ }).click()
    await page.locator('button[type=submit]').click()
    await expect(page.getByText('Укажите дату окончания временного фонда')).toBeVisible()
    await page.locator('#endsAt').fill('2020-01-01T10:00')
    await page.locator('button[type=submit]').click()
    await expect(page.getByText('Дата окончания должна быть в будущем')).toBeVisible()
    await page.getByRole('button', { name: /Постоянный/ }).click()
    await page.locator('#name').fill('я'.repeat(101))
    await page.locator('button[type=submit]').click()
    await expect(page.getByText('Не больше 100 символов')).toBeVisible()
    await expect(page).toHaveURL(/\/funds\/new$/)
  })

  test('фонд без ключа: дашборд остаётся на действующем фонде, запросов баланса и адреса нет', async () => {
    const created = await api<{ id: string }>(owner, 'POST', '/funds', { name: 'Новый без ключа', type: 'permanent', threshold: 2 })
    expect(created.status).toBe(201)
    const failures: string[] = []
    owner.page.on('response', (response) => {
      if (response.url().includes('/api/') && response.status() >= 400) failures.push(`${response.status()} ${new URL(response.url()).pathname}`)
    })

    await owner.page.goto('/')
    await expect(owner.page.getByRole('heading', { level: 1, name: FUND_NAME })).toBeVisible()
    await owner.page.goto('/funds')
    await expect(owner.page.getByRole('link', { name: /Новый без ключа/ })).toBeVisible()
    await owner.page.goto(`/funds/${created.json.id}/deposit`)
    await expect(owner.page.getByText('Адрес появится после создания ключа')).toBeVisible()
    await owner.page.goto(`/funds/${created.json.id}`)
    await expect(owner.page.getByRole('button', { name: 'Запустить церемонию' })).toBeVisible()
    expect(failures).toEqual([])
  })

  test('длинные названия и сообщения не раздвигают страницы на телефоне и десктопе', async () => {
    const long = 'Ы'.repeat(100)
    const pot = await api(owner, 'POST', `/funds/${fundId}/pots`, { name: long })
    expect(pot.status).toBe(201)
    const startsAt = new Date(Date.now() + 3_600_000).toISOString()
    expect((await api(owner, 'POST', `/funds/${fundId}/calendar/events`, { title: 'К'.repeat(200), starts_at: startsAt, visibility: 'fund' })).status).toBe(201)
    expect((await api(owner, 'POST', `/funds/${fundId}/chat/messages`, { body: 'Ч'.repeat(1900) })).status).toBe(201)
    expect((await api(owner, 'POST', '/funds', { name: long, type: 'permanent', threshold: 2 })).status).toBe(201)

    const page = owner.page
    for (const [viewport, paths] of [
      [{ width: 390, height: 844 }, ['/funds', `/funds/${fundId}/pots`, `/funds/${fundId}/calendar`, `/funds/${fundId}/chat`, '/profile']],
      [{ width: 1440, height: 900 }, [`/funds/${fundId}/calendar`, `/funds/${fundId}/pots`]],
    ] as const) {
      await page.setViewportSize(viewport)
      for (const path of paths) {
        await page.goto(path)
        await page.waitForLoadState('networkidle')
        expect(await horizontalOverflow(page), `${viewport.width}px: ${path}`).toBeLessThanOrEqual(1)
      }
    }
    await page.setViewportSize({ width: 1440, height: 900 })
  })
})

test.describe('сеть и лимиты', () => {
  test('после обрыва WebSocket данные догружаются при переподключении', async () => {
    const page = await owner.context.newPage()
    let blocked = false
    const links: Array<{ close: () => void }> = []
    await page.routeWebSocket(/\/ws/, (ws) => {
      if (blocked) {
        void ws.close()
        return
      }
      const server = ws.connectToServer()
      links.push(ws, server)
    })
    await page.goto(`/funds/${fundId}`)
    await expect(page.getByText('Мой адрес пополнения')).toBeVisible()
    await expect.poll(() => links.length).toBeGreaterThan(0)

    // Обрыв: сокет закрыт и новые подключения отвергаются, пока идёт пополнение
    blocked = true
    for (const link of links) void link.close()
    await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 12_345_678 })
    await page.waitForTimeout(2_500)
    blocked = false
    await expect(page.getByRole('main')).toContainText('5,12345678', { timeout: 25_000 })
    await page.close()
  })

  test('лимит событий календаря показывается в окне по-русски', async () => {
    test.setTimeout(120_000)
    const startsAt = new Date(Date.now() + 2 * 86_400_000)
    const batch = 25
    for (let sent = 0; sent < 500; sent += batch) {
      const results = await Promise.all(
        Array.from({ length: batch }, (_, i) => api(gosha, 'POST', `/funds/${fundId}/calendar/events`, { title: `Заметка ${sent + i}`, starts_at: new Date(startsAt.getTime() + (sent + i) * 60_000).toISOString() })),
      )
      for (const result of results) expect(result.status).toBe(201)
    }
    const day = startsAt.toISOString().slice(0, 10)
    await gosha.page.goto(`/funds/${fundId}/calendar`)
    await gosha.page.getByRole('button', { name: 'Добавить событие' }).click()
    const dialog = gosha.page.getByRole('dialog')
    await dialog.getByLabel('Название').fill('Лишнее событие')
    await dialog.getByLabel('Когда').fill(`${day}T23:00`)
    await dialog.getByRole('button', { name: 'Добавить' }).click()
    await expect(dialog.getByRole('alert').filter({ hasText: 'Достигнут лимит событий календаря' })).toBeVisible()
  })
})
