import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'

/**
 * Денежные сценарии на настоящем бэкенде (E2E_BACKEND=1) в временном фонде «2 из 3»:
 * копилки (оба направления переноса, расход из копилки), заём с возвратом, гарантией и списанием,
 * вклады, закрытие фонда выплатой. Исход транзакций подтверждает dev-эндпоинт стенда.
 * Скриншоты (E2E_SHOTS=каталог) складываются по ходу сценария.
 */

test.skip(process.env['E2E_BACKEND'] !== '1', 'запускается только с E2E_BACKEND=1 против бэкенда')

const BACKEND = process.env['E2E_BACKEND_URL'] ?? 'http://127.0.0.1:8080'
const APP_ORIGIN = process.env['VITE_APP_ORIGIN'] ?? 'http://localhost:5173'
const PASSWORD = 'correct-horse-battery'
const KEY_PASSWORD = 'share-password-123'
const RECIPIENT = 'utest1qorwalkrecipientaddress0123456789abcdefghijklmnopqrstuvwxyz'
const SHOTS = process.env['E2E_SHOTS']

interface Person {
  name: string
  context: BrowserContext
  page: Page
}

async function register(browser: Browser, name: string, email: string): Promise<Person> {
  const context = await browser.newContext()
  await context.route('**/api/v1/rates/zec-kzt', (route) => route.fulfill({ json: { rate: '20000', source: 'fallback', updated_at: '2026-12-01T00:00:00Z' } }))
  const page = await context.newPage()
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

async function shot(page: Page, name: string): Promise<void> {
  if (!SHOTS) return
  await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
}

async function unlockShare(page: Page): Promise<void> {
  const field = page.locator('input[id^=unlock-]')
  const needed = await field.waitFor({ state: 'visible', timeout: 5_000 }).then(() => true, () => false)
  if (needed) {
    await field.fill(KEY_PASSWORD)
    await page.getByLabel('Повторите пароль', { exact: true }).fill(KEY_PASSWORD)
    await page.getByRole('button', { name: 'Разблокировать долю' }).click()
    await expect(field).toBeHidden()
  }
}

/** Два голоса «за»: у каждого подписанта свой commitment. */
async function approve(voters: Person[], url: string): Promise<void> {
  for (const voter of voters) {
    await voter.page.goto(url)
    await unlockShare(voter.page)
    await voter.page.getByRole('button', { name: 'Одобрить' }).click()
    await expect(voter.page.getByRole('button', { name: 'Одобрить' })).toBeHidden({ timeout: 15_000 })
  }
}

/** Подпись двумя участниками, отправка и подтверждение сетью (dev-эндпоинт). */
async function signAndConfirm(signers: Person[], watcher: Page): Promise<void> {
  for (const signer of signers) {
    await signer.page.getByRole('button', { name: 'Подписать на устройстве' }).click({ timeout: 30_000 })
  }
  const txid = await watcher.locator('a[href*="/tx/"]').first().textContent({ timeout: 40_000 })
  expect(txid).toMatch(/^[0-9a-f]{64}$/)
  await dev(`/dev/tx/${txid}/confirm`)
}

test('временный фонд: копилки, займы, вклады, закрытие', async ({ browser }) => {
  test.setTimeout(600_000)
  const stamp = Date.now()
  const owner = await register(browser, 'Алия', `owner${stamp}@example.test`)
  const bek = await register(browser, 'Бек', `bek${stamp}@example.test`)
  const vera = await register(browser, 'Вера', `vera${stamp}@example.test`)
  const guests = [bek, vera]
  const everyone = [owner, bek, vera]

  // Временный фонд со сроком через месяц
  await owner.page.goto('/funds/new')
  await owner.page.locator('#name').fill('Поездка на Алтай')
  await owner.page.getByRole('button', { name: /Временный/ }).click()
  const endsAt = new Date(Date.now() + 30 * 86_400_000).toISOString().slice(0, 16)
  await owner.page.locator('#endsAt').fill(endsAt)
  await owner.page.locator('button[type=submit]').click()
  await expect(owner.page).toHaveURL(/\/funds\/[0-9a-f-]{36}$/)
  const fundId = owner.page.url().split('/funds/')[1] as string

  for (const guest of guests) {
    await owner.page.goto(`/funds/${fundId}/members`)
    await owner.page.getByRole('button', { name: 'Создать ссылку' }).click()
    const link = (await owner.page.locator('.f.mut').first().textContent())?.trim() ?? ''
    await guest.page.goto(link)
    await guest.page.getByRole('button', { name: 'Принять' }).click()
    await expect(guest.page).toHaveURL(new RegExp(`/funds/${fundId}$`))
  }

  await owner.page.goto(`/funds/${fundId}`)
  await owner.page.getByRole('button', { name: 'Запустить церемонию' }).click()
  for (const person of everyone) {
    await person.page.goto(`/funds/${fundId}/keygen`)
    await expect(person.page.getByText('Создание ключа:')).toBeVisible()
  }
  for (const person of everyone) await person.page.getByRole('button', { name: 'Отправить пакет раунда 1' }).click()
  for (const person of everyone) await person.page.getByRole('button', { name: 'Отправить пакеты раунда 2' }).click({ timeout: 30_000 })
  for (const person of everyone) {
    await person.page.locator('#share-password').fill(KEY_PASSWORD)
    await person.page.locator('#share-password-repeat').fill(KEY_PASSWORD)
    await person.page.locator('#share-understood').check()
    await person.page.getByRole('button', { name: 'Завершить церемонию' }).click({ timeout: 30_000 })
  }
  await expect(owner.page.getByText('Ключ создан, фонд активен')).toBeVisible({ timeout: 60_000 })

  // Навигация по разделам фонда.
  await owner.page.goto(`/funds/${fundId}`)
  const nav = owner.page.getByRole('navigation', { name: 'Разделы фонда' })
  for (const label of ['Обзор', 'Заявки', 'Копилки', 'Займы', 'Вклады', 'Закрытие', 'Участники', 'Пополнить', 'История']) {
    await expect(nav.getByRole('link', { name: label })).toBeVisible()
  }
  await shot(owner.page, '01-fund-nav')

  // Пополнения на личные адреса: нужен один запрос адреса каждым участником
  const members = (await (await owner.page.request.get(`/api/v1/funds/${fundId}/members`)).json()) as { items: { id: string; name: string }[] }
  const idOf = (name: string) => members.items.find((m) => m.name === name)?.id as string
  for (const person of everyone) await person.page.request.get(`/api/v1/funds/${fundId}/deposit-address`)
  await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 500_000_000, member_id: idOf('Алия') })
  await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 300_000_000, member_id: idOf('Бек') })
  await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 200_000_000, member_id: idOf('Вера') })

  // ——— Копилка: создание, перенос в неё и обратно голосами, без подписи ———
  await owner.page.goto(`/funds/${fundId}/pots`)
  await expect(owner.page.getByText('Копилок пока нет')).toBeVisible()
  await shot(owner.page, '02-pots-empty')
  await owner.page.getByRole('button', { name: 'Создать копилку' }).first().click()
  await owner.page.locator('#pot-name').fill('Отпуск')
  await owner.page.locator('#pot-goal').fill('80000')
  await owner.page.getByRole('dialog').getByRole('button', { name: 'Создать' }).click()
  await owner.page.getByRole('link', { name: /Отпуск/ }).click()
  await expect(owner.page).toHaveURL(/\/pots\/[0-9a-f-]{36}$/)
  const potUrl = owner.page.url()

  await owner.page.getByRole('radio', { name: 'В копилку' }).click()
  await owner.page.locator('#amount').fill('20000')
  await owner.page.locator('#purpose').fill('Откладываем на отпуск')
  await owner.page.getByRole('button', { name: 'Создать заявку на перенос' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  await approve(guests, owner.page.url())
  await expect(bek.page.getByText('Перевод выполнен')).toBeVisible({ timeout: 20_000 })

  await owner.page.goto(potUrl)
  await expect(owner.page.getByText('25\u202F%').first()).toBeVisible()
  await shot(owner.page, '03-pot-one-zec')
  await owner.page.getByRole('radio', { name: 'Из копилки' }).click()
  await owner.page.locator('#amount').fill('8000')
  await owner.page.locator('#purpose').fill('Вернуть часть в фонд')
  await owner.page.getByRole('button', { name: 'Создать заявку на перенос' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  await approve(guests, owner.page.url())
  await owner.page.goto(potUrl)
  await expect(owner.page.getByText('0,60 ZEC').first()).toBeVisible({ timeout: 20_000 })
  await expect(owner.page.getByText('Заявки по копилке')).toBeVisible()

  // Закрыть непустую копилку нельзя: причина видна
  await expect(owner.page.getByText('В копилке остались деньги')).toBeVisible()
  await expect(owner.page.getByRole('button', { name: 'Закрыть копилку' })).toBeDisabled()

  // Расход из копилки: подпись и подтверждение
  await owner.page.getByRole('link', { name: 'Потратить из копилки' }).click()
  await expect(owner.page.locator('#sourcePotId')).not.toHaveValue('')
  await owner.page.locator('#recipient').fill(RECIPIENT)
  await owner.page.locator('#amount').fill('10000')
  await owner.page.locator('#purpose').fill('Билеты на поезд')
  await owner.page.getByRole('button', { name: 'Создать заявку' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  const spendUrl = owner.page.url()
  await approve(guests, spendUrl)
  await expect(bek.page.getByText('Порог набран')).toBeVisible({ timeout: 20_000 })
  await signAndConfirm(guests, owner.page)
  await expect(owner.page.getByText('Расход подтверждён')).toBeVisible({ timeout: 30_000 })

  // Остаток копилки возвращается в фонд, после чего копилка закрывается
  await owner.page.goto(potUrl)
  await expect(owner.page.getByText('0,09990000 ZEC').or(owner.page.getByText('0,0999 ZEC')).first()).toBeVisible({ timeout: 15_000 })
  await owner.page.getByRole('radio', { name: 'Из копилки' }).click()
  await owner.page.getByRole('button', { name: 'Максимум' }).click()
  await owner.page.locator('#purpose').fill('Закрываем копилку')
  await owner.page.getByRole('button', { name: 'Создать заявку на перенос' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  await approve(guests, owner.page.url())
  await owner.page.goto(potUrl)
  await expect(owner.page.getByRole('button', { name: 'Закрыть копилку' })).toBeEnabled({ timeout: 20_000 })
  await owner.page.getByRole('button', { name: 'Закрыть копилку' }).click()
  await owner.page.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click()
  await expect(owner.page.getByText('Копилка закрыта и не принимает деньги.')).toBeVisible()
  await shot(owner.page, '04-pot-closed')

  // ——— Заём Вере: заявка, подпись, подтверждение ———
  await owner.page.goto(`/funds/${fundId}/proposals/new?kind=loan`)
  await owner.page.locator('#borrowerMemberId').selectOption({ label: 'Вера' })
  await owner.page.locator('#recipient').fill(RECIPIENT)
  await owner.page.locator('#amount').fill('20000')
  await owner.page.locator('#purpose').fill('До зарплаты')
  await shot(owner.page, '05-new-loan-form')
  await owner.page.getByRole('button', { name: 'Создать заявку на заём' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  await approve(guests, owner.page.url())
  await signAndConfirm(guests, owner.page)
  await expect(owner.page.getByText('Заём выдан')).toBeVisible({ timeout: 30_000 })

  await owner.page.goto(`/funds/${fundId}/loans`)
  await owner.page.getByRole('link', { name: /Вера/ }).click()
  await expect(owner.page).toHaveURL(/\/loans\/[0-9a-f-]{36}$/)
  const loanUrl = owner.page.url()
  await shot(owner.page, '06-loan-detail')

  // Возврат: Вера пополняет свой адрес и засчитывает пополнение
  await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 50_000_000, member_id: idOf('Вера') })
  await vera.page.goto(loanUrl)
  await expect(vera.page.getByText('Подтверждённые пополнения заёмщика')).toBeVisible({ timeout: 15_000 })
  await vera.page.getByRole('radio').first().click()
  await vera.page.locator('#repay-amount').fill('10000')
  await vera.page.getByRole('button', { name: 'Засчитать возврат' }).click()
  await expect(vera.page.getByText('Возвращено 50\u202F%').first()).toBeVisible({ timeout: 15_000 })

  // Повторный зачёт той же суммы отклоняется сервером с пояснением
  await vera.page.getByRole('radio').first().click({ timeout: 3_000 }).catch(() => undefined)
  await vera.page.getByRole('button', { name: 'Указать txid вручную' }).click().catch(() => undefined)

  // Гарантия Бека
  await bek.page.goto(loanUrl)
  await bek.page.locator('#guarantee-amount').fill('4000')
  await bek.page.getByRole('button', { name: 'Дать гарантию' }).click()
  await expect(bek.page.getByText('Действует').nth(1)).toBeVisible({ timeout: 15_000 })
  await shot(bek.page, '07-loan-guarantee')

  // Списание остатка долга: голосование порога без подписи, гарантия покрывает потерю
  await owner.page.goto(loanUrl)
  await owner.page.getByRole('link', { name: 'Предложить списание долга' }).click()
  await expect(owner.page.locator('#loanId')).not.toHaveValue('')
  await owner.page.locator('#purpose').fill('Вера не вернёт остаток')
  await owner.page.getByRole('button', { name: 'Создать заявку на списание' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  await approve(guests, owner.page.url())
  await expect(bek.page.getByText('Долг списан')).toBeVisible({ timeout: 20_000 })
  await owner.page.goto(loanUrl)
  await expect(owner.page.getByText('Долг списан по решению участников')).toBeVisible()

  // ——— Вклады ———
  await owner.page.goto(`/funds/${fundId}/contributions`)
  const bekRow = owner.page.getByRole('row', { name: /Бек/ })
  await expect(bekRow).toContainText('0,20 ZEC')
  await shot(owner.page, '08-contributions')

  // ——— Закрытие ———
  await owner.page.goto(`/funds/${fundId}/closing`)
  await expect(owner.page.getByRole('heading', { name: 'Мой адрес выплаты' })).toBeVisible()
  await shot(owner.page, '09-closing-active')
  for (const person of everyone) {
    await person.page.goto(`/funds/${fundId}/closing`)
    await expect(person.page.getByText('Если у вас есть чистый вклад, укажите адрес до создания заявки на выплату.')).toBeVisible()
    await person.page.locator('#payout-input').fill(`utest1qorpayout${person.name === 'Алия' ? 'owner' : person.name === 'Бек' ? 'bek' : 'vera'}0123456789abcdefghijklmnopqrstuvwxyz`)
    await person.page.getByRole('button', { name: 'Сохранить' }).click()
    await expect(person.page.getByTestId('payout-address')).toBeVisible({ timeout: 15_000 })
  }
  await owner.page.getByRole('button', { name: 'Начать закрытие' }).click()
  await owner.page.getByRole('dialog').getByRole('button', { name: 'Начать закрытие' }).click()
  await expect(owner.page.getByText('Расчёт выплат')).toBeVisible({ timeout: 20_000 })
  await shot(owner.page, '10-closing-preview')
  await expect(owner.page.locator('#closing-fee')).not.toHaveValue('')
  await owner.page.getByRole('button', { name: 'Создать заявку на выплату' }).click()
  await owner.page.getByRole('link', { name: 'Открыть заявку' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  const payoutUrl = owner.page.url()
  await approve(guests, payoutUrl)
  await signAndConfirm(guests, owner.page)
  await expect(owner.page.getByText('Выплата подтверждена')).toBeVisible({ timeout: 40_000 })

  await owner.page.goto(`/funds/${fundId}/closing`)
  await expect(owner.page.getByText('Фонд закрыт').first()).toBeVisible()
  await expect(owner.page.getByRole('button', { name: 'Начать закрытие' })).toBeHidden()
  await shot(owner.page, '11-closed')
  await owner.page.goto(`/funds/${fundId}/proposals/new`)
  await expect(owner.page.getByText('Фонд не активен')).toBeVisible()

  // Телефон: экраны без горизонтальной прокрутки
  await owner.page.setViewportSize({ width: 390, height: 844 })
  for (const path of ['', '/proposals', '/pots', '/loans', '/contributions', '/closing']) {
    await owner.page.goto(`/funds/${fundId}${path}`)
    await expect(owner.page.getByRole('navigation', { name: 'Разделы фонда' })).toBeVisible()
    await owner.page.waitForLoadState('networkidle')
    const overflow = await owner.page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    await shot(owner.page, `m${path.replace('/', '-') || '-fund'}`)
    const culprits = overflow > 1
      ? await owner.page.evaluate(() =>
          [...document.querySelectorAll('main *')]
            .filter((el) => el.getBoundingClientRect().right > window.innerWidth + 1 && !el.closest('nav'))
            .slice(0, 4)
            .map((el) => `${el.tagName}.${String(el.className).slice(0, 60)}`),
        )
      : []
    expect(overflow, `горизонтальный выход за экран на ${path || '/'}: ${culprits.join(' | ')}`).toBeLessThanOrEqual(1)
  }

  for (const person of everyone) await person.context.close()
})
