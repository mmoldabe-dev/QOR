import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'
import { mkdirSync } from 'node:fs'

/**
 * Расходы и долги, календарь, чат и аналитика на настоящем бэкенде (E2E_BACKEND=1).
 * Четыре контекста: владелец, два участника-подписанта и ограниченный участник; фонд «2 из 3» с DKG на stub.
 * Скриншоты в каталог SHOTS_DIR, если он задан.
 */

test.skip(process.env['E2E_BACKEND'] !== '1', 'запускается только с E2E_BACKEND=1 против бэкенда')

const BACKEND = process.env['E2E_BACKEND_URL'] ?? 'http://127.0.0.1:8080'
const APP_ORIGIN = process.env['VITE_APP_ORIGIN'] ?? 'http://localhost:5173'
const PASSWORD = 'correct-horse-battery'
const KEY_PASSWORD = 'share-password-123'
const RECIPIENT = 'utest1qorwalkrecipientaddress0123456789abcdefghijklmnopqrstuvwxyz'
const SHOTS = process.env['SHOTS_DIR']

interface Person {
  name: string
  context: BrowserContext
  page: Page
}

/** Ошибки консоли и неудачные запросы за прогон: печатаются в конце, ожидаемые отказы API (4xx) среди них. */
const issues: string[] = []

function watch(page: Page, name: string): void {
  page.on('console', (message) => {
    if (message.type() === 'error') issues.push(`[${name}] console: ${message.text().slice(0, 200)}`)
  })
  page.on('pageerror', (error) => issues.push(`[${name}] pageerror: ${error.message.slice(0, 200)}`))
  page.on('requestfailed', (request) => issues.push(`[${name}] failed: ${request.method()} ${request.url()} ${request.failure()?.errorText ?? ''}`))
  page.on('response', (response) => {
    if (response.status() >= 400) issues.push(`[${name}] ${response.status()} ${response.request().method()} ${new URL(response.url()).pathname}`)
  })
}

async function register(browser: Browser, name: string, email: string): Promise<Person> {
  const context = await browser.newContext()
  // Эти сценарии проверяют точность до одного zatoshi. Курс отдельно проверяется в аналитике.
  await context.route('**/api/v1/rates/zec-kzt', (route) => route.fulfill({ status: 404, json: { code: 'not_found', message: 'Курс недоступен' } }))
  const page = await context.newPage()
  watch(page, name)
  await page.goto('/register?lang=ru')
  await page.locator('#name').fill(name)
  await page.locator('#email').fill(email)
  await page.locator('#password').fill(PASSWORD)
  await page.locator('#password-repeat').fill(PASSWORD)
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/\/$/)
  return { name, context, page }
}

async function dev(path: string, body: Record<string, unknown> = {}): Promise<void> {
  const response = await fetch(`${BACKEND}${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Origin: APP_ORIGIN },
    body: JSON.stringify(body),
  })
  expect(response.status, path).toBe(200)
}

async function unlockShare(page: Page): Promise<void> {
  const field = page.locator('input[id^=unlock-]')
  await field.fill(KEY_PASSWORD)
  await page.getByLabel('Повторите пароль', { exact: true }).fill(KEY_PASSWORD)
  await page.getByRole('button', { name: 'Разблокировать долю' }).click()
  await expect(field).toBeHidden()
}

/** Запрос к API от имени вошедшего пользователя: куки контекста, CSRF и ключ идемпотентности. */
async function api<T = unknown>(page: Page, method: 'GET' | 'POST' | 'DELETE', path: string, body?: unknown): Promise<{ status: number; json: T }> {
  const response = await page.context().request.fetch(`/api/v1${path}`, {
    method,
    headers: {
      'Content-Type': 'application/json',
      'X-CSRF-Protection': '1',
      'Idempotency-Key': crypto.randomUUID(),
    },
    data: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await response.text()
  return { status: response.status(), json: (text ? JSON.parse(text) : null) as T }
}

async function shot(page: Page, name: string): Promise<void> {
  if (!SHOTS) return
  mkdirSync(SHOTS, { recursive: true })
  await page.waitForTimeout(1200)
  await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
}

type DebtBalances = { balances: Array<{ member_id: string; owes_zat: string; owed_zat: string }> }

function owesOf(debts: DebtBalances, memberId: string): bigint {
  const balance = debts.balances.find((b) => b.member_id === memberId)
  if (!balance) throw new Error(`нет сальдо участника ${memberId}`)
  return BigInt(balance.owes_zat)
}

let owner: Person
let bek: Person
let vera: Person
let gosha: Person
let fundId = ''
const memberIds: Record<string, string> = {}

test.describe.configure({ mode: 'serial' })

test.beforeAll(async ({ browser }) => {
  test.setTimeout(240_000)
  const stamp = Date.now()
  owner = await register(browser, 'Алия', `owner${stamp}@example.test`)
  bek = await register(browser, 'Бек', `bek${stamp}@example.test`)
  vera = await register(browser, 'Вера', `vera${stamp}@example.test`)
  gosha = await register(browser, 'Гоша', `gosha${stamp}@example.test`)

  await owner.page.goto('/funds/new')
  await owner.page.locator('#name').fill('Поездка в Бурабай')
  await owner.page.locator('button[type=submit]').click()
  await expect(owner.page).toHaveURL(/\/funds\/[0-9a-f-]{36}$/)
  fundId = owner.page.url().split('/funds/')[1] as string

  for (const [guest, role] of [[bek, 'member'], [vera, 'member'], [gosha, 'restricted']] as const) {
    await owner.page.goto(`/funds/${fundId}/members`)
    await owner.page.locator('#role').selectOption(role)
    await owner.page.getByRole('button', { name: 'Создать ссылку' }).click()
    const link = (await owner.page.locator('.f.mut').first().textContent())?.trim() ?? ''
    await guest.page.goto(link)
    await guest.page.getByRole('button', { name: 'Принять' }).click()
    await expect(guest.page).toHaveURL(new RegExp(`/funds/${fundId}$`))
  }

  // DKG: подписанты — все, кроме ограниченного
  const signers = [owner, bek, vera]
  await owner.page.goto(`/funds/${fundId}`)
  await owner.page.getByRole('button', { name: 'Запустить церемонию' }).click()
  for (const p of signers) {
    await p.page.goto(`/funds/${fundId}/keygen`)
    await expect(p.page.getByText('Создание ключа:')).toBeVisible()
  }
  for (const p of signers) await p.page.getByRole('button', { name: 'Отправить пакет раунда 1' }).click()
  for (const p of signers) await p.page.getByRole('button', { name: 'Отправить пакеты раунда 2' }).click({ timeout: 30_000 })
  for (const p of signers) {
    await p.page.locator('#share-password').fill(KEY_PASSWORD)
    await p.page.locator('#share-password-repeat').fill(KEY_PASSWORD)
    await p.page.locator('#share-understood').check()
    await p.page.getByRole('button', { name: 'Завершить церемонию' }).click({ timeout: 30_000 })
  }
  await expect(owner.page.getByText('Ключ создан, фонд активен')).toBeVisible({ timeout: 60_000 })

  const members = await api<{ items: Array<{ id: string; name: string }> }>(owner.page, 'GET', `/funds/${fundId}/members`)
  for (const m of members.json.items) memberIds[m.name] = m.id
})

test.afterAll(async () => {
  console.warn(`Замечания браузера (${issues.length}):\n${[...new Set(issues)].join('\n')}`)
  for (const p of [owner, bek, vera, gosha]) await p?.context.close()
})

const sharesList = (page: Page) => page.getByRole('list', { name: 'Доли участников' })
const shareRow = (page: Page, name: string) => sharesList(page).getByRole('listitem').filter({ hasText: name })
const debtsList = (page: Page) => page.getByRole('list', { name: 'Сальдо участников' })

async function fillSplit(page: Page, title: string, amount: string, payer: string, mode: string): Promise<void> {
  await page.locator('#split-title').fill(title)
  await page.locator('#split-amount').fill(amount)
  await page.locator('#split-payer').selectOption({ label: payer })
  await page.getByRole('radio', { name: mode, exact: true }).click()
}

test.describe('расходы и долги', () => {
  test('поровну: остаток достаётся первым, долги сходятся', async () => {
    const page = owner.page
    await page.goto(`/funds/${fundId}/splits`)
    await expect(page.getByText('Пока расходов нет')).toBeVisible()
    await fillSplit(page, 'Ужин', '1,00000002', 'Алия (вы)', 'Поровну')
    // Превью до отправки: участники в порядке списка, остаток 1 zatoshi первому
    await expect(shareRow(page, 'Алия')).toContainText('0,25000001 ZEC')
    await expect(shareRow(page, 'Бек')).toContainText('0,25000001 ZEC')
    await expect(shareRow(page, 'Вера')).toContainText('0,25 ZEC')
    await page.getByRole('button', { name: 'Записать расход' }).click()
    await expect(page.getByText('Расход разделён, долги пересчитаны')).toBeVisible()
    const item = page.getByTestId('split-item').filter({ hasText: 'Ужин' })
    await expect(item).toContainText('Заплатил(а) Алия')
    await expect(item).toContainText('1,00000002 ZEC')
    await expect(debtsList(page).getByRole('listitem').filter({ hasText: 'Бек' })).toContainText('Должен 0,25000001 ZEC')
    await expect(debtsList(page).getByRole('listitem').filter({ hasText: 'Вера' })).toContainText('Должен 0,25 ZEC')
    await expect(debtsList(page).getByRole('listitem').filter({ hasText: 'Алия' })).toContainText('Ему должны 0,75000001 ZEC')
    await shot(page, 'splits-desktop')
  })

  test('суммами: индикатор остатка и блокировка до нуля', async () => {
    const page = bek.page
    await page.goto(`/funds/${fundId}/splits`)
    await fillSplit(page, 'Такси', '0,9', 'Бек (вы)', 'Суммами')
    await page.getByLabel('Сумма: Алия').fill('0,3')
    await page.getByLabel('Сумма: Бек').fill('0,3')
    await expect(page.getByTestId('split-remaining')).toHaveText('Осталось распределить 0,30 ZEC')
    await page.getByRole('button', { name: 'Записать расход' }).click()
    await expect(page.getByRole('alert').filter({ hasText: 'Суммы долей меньше суммы расхода' })).toBeVisible()
    await page.getByLabel('Сумма: Вера').fill('0,4')
    await expect(page.getByTestId('split-remaining')).toHaveText('Превышение на 0,10 ZEC')
    await page.getByLabel('Сумма: Вера').fill('0,3')
    await expect(page.getByTestId('split-remaining')).toHaveText('Всё распределено')
    await page.getByRole('button', { name: 'Записать расход' }).click()
    await expect(page.getByTestId('split-item').filter({ hasText: 'Такси' })).toContainText('0,30 ZEC')
  })

  test('процентами: сумма долей равна расходу', async () => {
    const page = vera.page
    await page.goto(`/funds/${fundId}/splits`)
    await fillSplit(page, 'Билеты', '1,00000001', 'Вера (вы)', 'Процентами')
    await page.getByLabel('Процент: Алия').fill('33,33')
    await page.getByLabel('Процент: Бек').fill('33,33')
    await page.getByLabel('Процент: Вера').fill('33,33')
    await expect(page.getByTestId('split-remaining')).toHaveText('Осталось распределить 0,01\u00A0%')
    await page.getByLabel('Процент: Вера').fill('33,34')
    await expect(page.getByTestId('split-remaining')).toHaveText('Всё распределено')
    await expect(shareRow(page, 'Алия')).toContainText('0,3333 ZEC')
    await expect(shareRow(page, 'Вера')).toContainText('0,33340001 ZEC')
    await page.getByRole('button', { name: 'Записать расход' }).click()
    await expect(page.getByTestId('split-item').filter({ hasText: 'Билеты' })).toContainText('1,00000001 ZEC')
  })

  test('между выбранными: только отмеченные участвуют', async () => {
    const page = owner.page
    await page.goto(`/funds/${fundId}/splits`)
    await fillSplit(page, 'Сувениры', '0,5', 'Алия (вы)', 'Между выбранными')
    await page.getByRole('checkbox').nth(0).uncheck()
    await page.getByRole('checkbox').nth(3).uncheck()
    await expect(shareRow(page, 'Алия')).toContainText('—')
    await expect(shareRow(page, 'Бек')).toContainText('0,25 ZEC')
    await page.getByRole('button', { name: 'Записать расход' }).click()
    const item = page.getByTestId('split-item').filter({ hasText: 'Сувениры' })
    await expect(item).toContainText('Бек')
    await expect(item).not.toContainText('Гоша')
    await expect(item.getByRole('list', { name: /Доли расхода/ }).getByRole('listitem')).toHaveCount(2)
  })

  test('ограниченный видит долги, но не пишет', async () => {
    const page = gosha.page
    await page.goto(`/funds/${fundId}/splits`)
    await expect(page.getByText('Ограниченный участник не создаёт разделённые расходы')).toBeVisible()
    await expect(page.locator('#split-title')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Записать расчёт' })).toBeDisabled()
    await expect(page.getByText('Ограниченный участник не записывает расчёты')).toBeVisible()
    await shot(page, 'splits-restricted-mobile')
  })

  test('расчёт: кредитор записывает возврат, лишнее отвергается', async () => {
    const page = owner.page
    await page.goto(`/funds/${fundId}/splits`)
    const before = await api<DebtBalances>(page, 'GET', `/funds/${fundId}/debts`)
    const bekOwes = owesOf(before.json, memberIds['Бек'] as string)
    expect(bekOwes).toBeGreaterThan(0n)

    await page.getByRole('button', { name: 'Записать расчёт' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Кто вернул деньги').selectOption({ label: 'Бек' })
    await dialog.getByLabel('Сумма', { exact: true }).fill('999')
    await dialog.getByRole('button', { name: 'Записать расчёт' }).click()
    await expect(dialog.getByText(/Не больше .* ZEC: столько сейчас должен/)).toBeVisible()

    // Сервер тоже не пропускает превышение (проверка в обход интерфейса)
    const exceed = await api<{ code: string }>(page, 'POST', `/funds/${fundId}/debts/settlements`, { from_member_id: memberIds['Бек'], amount_zat: (bekOwes + 1n).toString() })
    expect(exceed.status).toBe(409)
    expect(exceed.json.code).toBe('amount_exceeds_debt')

    await dialog.getByLabel('Сумма', { exact: true }).fill('0,1')
    await dialog.getByRole('button', { name: 'Записать расчёт' }).click()
    await expect(dialog).toBeHidden()
    const after = await api<DebtBalances>(page, 'GET', `/funds/${fundId}/debts`)
    expect(owesOf(after.json, memberIds['Бек'] as string)).toBe(bekOwes - 10_000_000n)
  })

  test('должник не записывает расчёт', async () => {
    const page = bek.page
    await page.goto(`/funds/${fundId}/splits`)
    await expect(page.getByRole('button', { name: 'Записать расчёт' })).toBeDisabled()
    await expect(page.getByText('Расчёт записывает тот, кому должны')).toBeVisible()
  })
})

const localDay = (date: Date): string => `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`

test.describe('календарь', () => {
  test('событие фонда и личное: создание, видимость, ошибки формы', async () => {
    const page = owner.page
    const today = localDay(new Date())
    await page.goto(`/funds/${fundId}/calendar`)
    await expect(page.getByTestId(`day-${today}`)).toBeVisible()
    await expect(page.getByText('В этом периоде записей нет')).toBeVisible()

    await page.getByRole('button', { name: 'Добавить событие' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Название').fill('Взнос за январь')
    await dialog.getByLabel('Когда').fill(`${today}T12:00`)
    // Напоминание в прошлом отвергается формой до отправки
    await dialog.getByLabel('Напомнить (необязательно)').fill(`${today}T00:01`)
    await dialog.getByRole('button', { name: 'Добавить' }).click()
    await expect(dialog.getByText('Напоминание должно быть в будущем')).toBeVisible()
    await dialog.getByLabel('Напомнить (необязательно)').fill('')
    await dialog.getByRole('button', { name: 'Добавить' }).click()
    await expect(dialog).toBeHidden()
    const row = page.getByTestId('agenda-entry').filter({ hasText: 'Взнос за январь' })
    await expect(row).toContainText('Для фонда')
    await expect(row).toContainText('Событие')

    await page.getByRole('button', { name: 'Добавить событие' }).click()
    await dialog.getByLabel('Название').fill('Купить билеты');
    await dialog.getByLabel('Когда').fill(`${today}T18:30`)
    await dialog.getByText('Личное', { exact: true }).click()
    await dialog.getByRole('button', { name: 'Добавить' }).click()
    await expect(page.getByTestId('agenda-entry').filter({ hasText: 'Купить билеты' })).toContainText('Личное')
    await shot(page, 'calendar-desktop')

    // Участник видит событие фонда, но не личное чужое
    await bek.page.goto(`/funds/${fundId}/calendar`)
    await expect(bek.page.getByTestId('agenda-entry').filter({ hasText: 'Взнос за январь' })).toBeVisible()
    await expect(bek.page.getByText('Купить билеты')).toHaveCount(0)
  })

  test('права: ограниченный пишет только личное, чужое событие фонда не удалить', async () => {
    const today = localDay(new Date())
    const g = gosha.page
    await g.goto(`/funds/${fundId}/calendar`)
    await expect(g.getByTestId('agenda-entry').filter({ hasText: 'Взнос за январь' })).toBeVisible()
    await g.getByRole('button', { name: 'Добавить событие' }).click()
    const dialog = g.getByRole('dialog')
    await expect(dialog.getByLabel('Весь фонд')).toBeDisabled()
    await expect(dialog.getByText('Ограниченный участник создаёт только личные события')).toBeVisible()
    await dialog.getByLabel('Название').fill('Заметка Гоши')
    await dialog.getByLabel('Когда').fill(`${today}T09:00`)
    await dialog.getByRole('button', { name: 'Добавить' }).click()
    await expect(g.getByTestId('agenda-entry').filter({ hasText: 'Заметка Гоши' })).toContainText('Личное')
    // Удалять событие фонда у ограниченного нечем: кнопки нет
    await expect(g.getByRole('button', { name: 'Удалить событие «Взнос за январь»' })).toHaveCount(0)

    // Участник не автор: сервер отвечает отказом, интерфейс показывает его
    const b = bek.page
    await b.goto(`/funds/${fundId}/calendar`)
    await b.getByRole('button', { name: 'Удалить событие «Взнос за январь»' }).click()
    await b.getByRole('dialog').getByRole('button', { name: 'Удалить' }).click()
    await expect(b.getByRole('alert').filter({ hasText: 'Недостаточно прав' })).toBeVisible()
  })

  test('период до 366 дней и навигация по месяцам', async () => {
    const page = owner.page
    await page.goto(`/funds/${fundId}/calendar`)
    await page.getByRole('button', { name: 'Следующий месяц' }).click()
    await expect(page.getByText('В этом периоде записей нет')).toBeVisible()
    await page.getByRole('radio', { name: 'Период' }).click()
    await page.getByLabel('С', { exact: true }).fill('2026-01-01')
    await page.getByLabel('По', { exact: true }).fill('2027-12-31')
    await expect(page.getByText('Период не больше 366 дней')).toBeVisible()
    await page.getByLabel('По', { exact: true }).fill(localDay(new Date(Date.now() + 7 * 86_400_000)))
    await page.getByLabel('С', { exact: true }).fill(localDay(new Date()))
    await expect(page.getByTestId('agenda-entry').filter({ hasText: 'Взнос за январь' })).toBeVisible()
  })

  test('удаление своего события с подтверждением', async () => {
    const page = owner.page
    await page.goto(`/funds/${fundId}/calendar`)
    await page.getByRole('button', { name: 'Удалить событие «Купить билеты»' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Удалить' }).click()
    await expect(page.getByText('Купить билеты')).toHaveCount(0)
    await page.getByRole('button', { name: 'Удалить событие «Взнос за январь»' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Удалить' }).click()
    await expect(page.getByText('В этом периоде записей нет')).toBeVisible()
  })

  test('напоминание срабатывает: всплывает у участников и попадает в ленту', async () => {
    test.setTimeout(150_000)
    // Событие с близким напоминанием создаём через API: в форме время с точностью до минуты
    const startsAt = new Date(Date.now() + 120_000).toISOString()
    const remindAt = new Date(Date.now() + 4_000).toISOString()
    const created = await api(owner.page, 'POST', `/funds/${fundId}/calendar/events`, { title: 'Взнос за февраль', starts_at: startsAt, remind_at: remindAt, visibility: 'fund' })
    expect(created.status).toBe(201)
    await owner.page.goto(`/funds/${fundId}/calendar`)
    await bek.page.goto(`/funds/${fundId}/calendar`)
    for (const p of [owner, bek]) {
      await expect(p.page.getByTestId('toast').filter({ hasText: 'Напоминание: Взнос за февраль' })).toBeVisible({ timeout: 100_000 })
    }
    await shot(owner.page, 'calendar-toast')
    // Лента уведомлений живёт в памяти вкладки: уходим клиентской навигацией
    await owner.page.getByRole('link', { name: 'Уведомления' }).first().click()
    await expect(owner.page.getByRole('main').getByText('Напоминание: Взнос за февраль')).toBeVisible()
  })
})

const bubbles = (page: Page) => page.getByTestId('chat-message')

test.describe('чат', () => {
  test('сообщение уходит по Enter, доходит live, без дублей; Shift+Enter переносит строку', async () => {
    const a = owner.page
    const b = bek.page
    await a.goto(`/funds/${fundId}/chat`)
    await b.goto(`/funds/${fundId}/chat`)
    await expect(a.getByText('Пока нет сообщений')).toBeVisible()

    // Медленный ответ сервера: сообщение сразу в ленте, помечено «Отправляется…»
    await a.route('**/chat/messages', async (route) => {
      if (route.request().method() === 'POST') await new Promise((r) => setTimeout(r, 1200))
      await route.continue()
    })
    await a.locator('#chat-draft').fill('  Привет всем  ')
    await expect(a.getByTestId('chat-counter')).toHaveText('11 / 2000')
    await a.locator('#chat-draft').press('Enter')
    await expect(bubbles(a).filter({ hasText: 'Отправляется…' })).toHaveCount(1)
    await expect(a.locator('#chat-draft')).toHaveValue('')
    await expect(b.getByText('Привет всем')).toBeVisible({ timeout: 10_000 })
    await expect(bubbles(a).filter({ hasText: 'Отправляется…' })).toHaveCount(0)
    await a.unroute('**/chat/messages')
    await a.waitForTimeout(800)
    await expect(bubbles(a).filter({ hasText: 'Привет всем' })).toHaveCount(1)
    await expect(bubbles(b).filter({ hasText: 'Привет всем' })).toHaveCount(1)
    await expect(b.getByText('Алия', { exact: true })).toBeVisible()

    await a.locator('#chat-draft').fill('строка 1')
    await a.locator('#chat-draft').press('Shift+Enter')
    await a.locator('#chat-draft').pressSequentially('строка 2')
    await a.locator('#chat-draft').press('Enter')
    await expect(bubbles(b).filter({ hasText: 'строка 2' })).toHaveCount(1)
    expect(await bubbles(b).filter({ hasText: 'строка 2' }).locator('p').innerText()).toBe('строка 1\nстрока 2')
    await expect(a.getByText('Сегодня', { exact: true })).toBeVisible()
  })

  test('лимит 2000 символов и пустые сообщения не отправляются', async () => {
    const a = owner.page
    await a.locator('#chat-draft').fill('   ')
    await expect(a.getByRole('button', { name: 'Отправить сообщение' })).toBeDisabled()
    await a.locator('#chat-draft').fill('я'.repeat(2001))
    await expect(a.getByTestId('chat-counter')).toHaveText('2001 / 2000')
    await expect(a.getByRole('button', { name: 'Отправить сообщение' })).toBeDisabled()
    await a.locator('#chat-draft').fill('я'.repeat(2000))
    await expect(a.getByRole('button', { name: 'Отправить сообщение' })).toBeEnabled()
    await a.locator('#chat-draft').fill('')
  })

  test('бейдж у пункта «Чат» в меню, ограниченный пишет, лента уведомлений без сообщений', async () => {
    const b = bek.page
    await b.goto(`/funds/${fundId}/calendar`)
    const tab = b.getByRole('navigation', { name: 'Основное меню' }).getByRole('link', { name: /Чат/ })
    await expect(tab.getByLabel(/Непрочитанных/)).toHaveCount(0)
    await owner.page.locator('#chat-draft').fill('Ты тут?')
    await owner.page.locator('#chat-draft').press('Enter')
    await expect(tab.getByLabel('Непрочитанных: 1')).toBeVisible({ timeout: 10_000 })
    await tab.click()
    await expect(tab.getByLabel(/Непрочитанных/)).toHaveCount(0)
    await expect(b.getByText('Ты тут?')).toBeVisible()

    const g = gosha.page
    await g.goto(`/funds/${fundId}/chat`)
    await g.locator('#chat-draft').fill('Я тоже здесь')
    await g.locator('#chat-draft').press('Enter')
    await expect(owner.page.getByText('Я тоже здесь')).toBeVisible({ timeout: 10_000 })

    // Сообщения не засоряют ленту уведомлений
    await b.getByRole('link', { name: 'Уведомления' }).first().click()
    await expect(b.getByText('Сообщение в чате')).toHaveCount(0)
  })

  test('история подгружается вглубь при прокрутке вверх', async () => {
    for (let i = 1; i <= 25; i++) {
      const sent = await api(bek.page, 'POST', `/funds/${fundId}/chat/messages`, { body: `Архив ${String(i).padStart(2, '0')}` })
      expect(sent.status).toBe(201)
    }
    const g = gosha.page
    await g.goto(`/funds/${fundId}/chat`)
    await expect(g.getByText('Архив 25')).toBeVisible()
    await expect(g.getByText('Привет всем')).toHaveCount(0)
    const scroll = g.getByTestId('chat-scroll')
    await scroll.evaluate((el) => el.scrollTo({ top: 0 }))
    await expect(g.getByText('Привет всем')).toBeVisible({ timeout: 10_000 })
    await expect(g.getByText('Это начало переписки')).toBeVisible()
    // Читатель истории не уехал вниз сам
    expect(await scroll.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeGreaterThan(200)
    // Новое сообщение не дёргает его, а предлагает прыжок вниз
    await api(bek.page, 'POST', `/funds/${fundId}/chat/messages`, { body: 'Свежее' })
    await expect(g.getByRole('button', { name: /Новые сообщения: 1/ })).toBeVisible({ timeout: 10_000 })
    await g.getByRole('button', { name: /Новые сообщения/ }).click()
    await expect(g.getByText('Свежее')).toBeInViewport()
    await shot(g, 'chat-desktop')
  })

  test('rate_limited: откат сообщения, текст возвращается, виден отсчёт', async () => {
    for (let i = 1; i <= 30; i++) {
      const sent = await api(vera.page, 'POST', `/funds/${fundId}/chat/messages`, { body: `Спам ${i}` })
      expect(sent.status).toBe(201)
    }
    const v = vera.page
    await v.goto(`/funds/${fundId}/chat`)
    await expect(v.getByText('Спам 30')).toBeVisible()
    await v.locator('#chat-draft').fill('Тридцать первое')
    await v.locator('#chat-draft').press('Enter')
    await expect(v.getByText(/Писать снова можно через \d+ с/).first()).toBeVisible({ timeout: 10_000 })
    await expect(v.locator('#chat-draft')).toHaveValue('Тридцать первое')
    await expect(bubbles(v).filter({ hasText: 'Тридцать первое' })).toHaveCount(0)
    await expect(v.getByRole('button', { name: 'Отправить сообщение' })).toBeDisabled()
    await shot(v, 'chat-rate-limit')
  })
})

test.describe('аналитика и сроки голосования', () => {
  test('пополнения и подтверждённый расход попадают в аналитику', async () => {
    test.setTimeout(180_000)
    // Свои адреса пополнения: взнос привязывается к участнику, только если адрес запрошен
    for (const p of [owner, bek]) expect((await api(p.page, 'GET', `/funds/${fundId}/deposit-address`)).status).toBe(200)
    await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 400_000_000, member_id: memberIds['Алия'] })
    await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 100_000_000, member_id: memberIds['Бек'] })
    await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 50_000_000 })

    await owner.page.goto(`/funds/${fundId}/proposals/new`)
    await owner.page.locator('#recipient').fill(RECIPIENT)
    await owner.page.locator('#amount').fill('1,5')
    await owner.page.locator('#purpose').fill('Аренда домика')
    await owner.page.getByRole('button', { name: 'Создать заявку' }).click()
    await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
    const proposalUrl = owner.page.url()

    // Срок голосования виден в календаре и ведёт к заявке
    await owner.page.goto(`/funds/${fundId}/calendar`)
    const entry = owner.page.getByTestId('agenda-entry').filter({ hasText: 'Аренда домика' })
    await expect(entry).toContainText('Голосование')
    await entry.getByRole('link', { name: 'Аренда домика' }).click()
    await expect(owner.page).toHaveURL(proposalUrl)

    for (const guest of [bek, vera]) {
      await guest.page.goto(proposalUrl)
      await unlockShare(guest.page)
      await guest.page.getByRole('button', { name: 'Одобрить' }).click()
      await expect(guest.page.getByRole('button', { name: 'Одобрить' })).toBeHidden({ timeout: 15_000 })
    }
    for (const guest of [bek, vera]) {
      await guest.page.getByRole('button', { name: 'Подписать на устройстве' }).click({ timeout: 30_000 })
    }
    await expect(owner.page.getByText('Отправлена').first()).toBeVisible({ timeout: 30_000 })
    const txid = await owner.page.locator('a[href*="/tx/"]').first().textContent({ timeout: 30_000 })
    await dev(`/dev/tx/${txid}/confirm`)
    await expect(owner.page.getByText('Расход подтверждён')).toBeVisible({ timeout: 30_000 })
  })

  test('сводка, графики, взносы и получатели', async () => {
    const page = owner.page
    await page.goto(`/funds/${fundId}/analytics`)
    await expect(page.getByTestId('tile-Поступления')).toContainText('5,50 ZEC')
    await expect(page.getByTestId('tile-Расходы')).toContainText('1,5')
    await expect(page.getByTestId('tile-Комиссии')).toContainText('ZEC')
    await expect(page.getByTestId('tile-Остаток на конец периода')).toContainText('ZEC')
    const members = page.getByTestId('by-member')
    await expect(members).toHaveCount(2)
    await expect(members.first()).toContainText('Алия')
    await expect(members.first()).toContainText('4,00 ZEC')
    await expect(members.nth(1)).toContainText('Бек')
    await expect(members.nth(1)).toContainText('1,00 ZEC')
    await expect(page.getByTestId('top-recipient').first()).toContainText('1,50 ZEC')
    await expect(page.getByTestId('top-recipient').first()).toContainText('utest1qorwal')
    await expect(page.locator('.recharts-surface').first()).toBeVisible()
    await shot(page, 'analytics-desktop')

    // Текстовая альтернатива графику
    await page.getByRole('region', { name: 'Остаток фонда' }).getByRole('button', { name: 'Таблица' }).click()
    await expect(page.getByRole('table', { name: 'Остаток фонда' })).toBeVisible()
    await expect(page.getByRole('table', { name: 'Остаток фонда' }).getByRole('row').nth(1)).toContainText('ZEC')

    // Пресеты и группировка меняют запрос, итоги остаются
    await page.getByRole('radio', { name: '7 дней' }).click()
    await page.getByLabel('Группировка').selectOption('week')
    await expect(page.getByTestId('tile-Поступления')).toContainText('5,50 ZEC')
    await page.getByRole('radio', { name: 'Свой период' }).click()
    await page.getByLabel('С', { exact: true }).fill('2020-01-01')
    await page.getByLabel('По', { exact: true }).fill('2021-12-31')
    await expect(page.getByText('Период не больше 366 дней')).toBeVisible()
    await page.getByLabel('По', { exact: true }).fill('2020-01-31')
    await expect(page.getByText('За выбранный период движений нет')).toBeVisible()
    await expect(page.getByTestId('tile-Поступления')).toContainText('0,00 ZEC')
  })

  test('тенге показаны перед ZEC по курсу бэкенда; без курса остаётся только ZEC', async () => {
    const page = owner.page
    const url = `/funds/${fundId}/analytics`
    await page.route('**/api/v1/rates/zec-kzt', (route) => route.fulfill({ json: { rate: '20000', source: 'fallback', updated_at: '2026-12-01T00:00:00Z' } }))
    await page.goto(url)
    await expect(page.getByTestId('tile-Поступления')).toContainText(/≈\s110\s000\s₸\s*5,50 ZEC/)
    await page.unroute('**/api/v1/rates/zec-kzt')
    await page.route('**/api/v1/rates/zec-kzt', (route) => route.fulfill({ status: 404, json: { code: 'not_found', message: 'нет' } }))
    await page.goto(url)
    await expect(page.getByTestId('tile-Поступления')).toHaveText('5,50 ZEC')
    await page.unroute('**/api/v1/rates/zec-kzt')
  })

  test('аналитика доступна ограниченному участнику', async () => {
    await gosha.page.goto(`/funds/${fundId}/analytics`)
    await expect(gosha.page.getByTestId('tile-Поступления')).toContainText('5,50 ZEC')
  })
})

test.describe('телефон 390×844', () => {
  test('страницы без горизонтальной прокрутки', async ({ browser }) => {
    test.setTimeout(120_000)
    const context = await browser.newContext({ viewport: { width: 390, height: 844 }, storageState: await owner.context.storageState() })
    const page = await context.newPage()
    for (const section of ['splits', 'calendar', 'chat', 'analytics']) {
      await page.goto(`/funds/${fundId}/${section}`)
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
      await page.waitForTimeout(700)
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
      const offenders = await page.evaluate(() =>
        [...document.querySelectorAll('main *')]
          .filter((el) => el.getBoundingClientRect().right > window.innerWidth + 0.5 && !el.closest('nav'))
          .slice(0, 5)
          .map((el) => `${el.tagName}.${String(el.className).slice(0, 60)}`),
      )
      expect(overflow, `${section}: ${offenders.join(' | ')}`).toBeLessThanOrEqual(0)
      await shot(page, `${section}-mobile`)
    }
    await context.close()
  })
})
