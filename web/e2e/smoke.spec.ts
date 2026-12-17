import { expect, test } from '@playwright/test'

/**
 * Smoke на моках MSW: playwright.config поднимает dev-сервер с VITE_ENABLE_MSW=1.
 * Сценарий на настоящем бэкенде — backend.spec.ts (E2E_BACKEND=1).
 */

const realBackend = process.env['E2E_BACKEND'] === '1'

test('первая страница — лендинг проекта по макету, без регистрации', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByText('никто не потратит в одиночку', { exact: false })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Что умеет Zcash Fund' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Как это работает' })).toBeVisible()
  // Живое демо открывается с лендинга
  await page.getByRole('link', { name: 'Посмотреть демо-фонд' }).click()
  await expect(page).toHaveURL(/\/demo/)
  await expect(page.getByText('Общий баланс фонда')).toBeVisible()
  await expect(page.getByText('Поездка в Бурабай', { exact: false }).first()).toBeVisible()
})

test('вход ведёт на дашборд, «Пополнить» открывает адрес с QR', async ({ page }) => {
  test.skip(realBackend, 'мок принимает любой email, это проверяет backend.spec.ts')
  await page.goto('/login')
  await page.fill('#email', 'madiyar@example.test')
  await page.fill('#password', 'example-password')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByText('Общий баланс фонда')).toBeVisible()

  await page.getByRole('link', { name: 'Пополнить' }).click()
  await expect(page).toHaveURL(/\/deposit/)
  await expect(page.getByText('Адрес фонда (тестовая сеть)')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Скопировать адрес' })).toBeVisible()
})

test('гостю действие требует входа', async ({ page }) => {
  await page.goto('/demo')
  await page.getByRole('button', { name: 'Одобрить', exact: true }).first().click()
  await expect(page).toHaveURL(/\/login/)
})

test('голос «за» доводит заявку до подписи и отправки', async ({ page }) => {
  test.skip(realBackend, 'мок-сценарий с готовой заявкой; на бэкенде его заменяет backend.spec.ts')
  test.setTimeout(60_000)
  await page.goto('/login')
  await page.fill('#email', 'madiyar@example.test')
  await page.fill('#password', 'example-password')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/$/)

  // Открыть голосующую заявку «Аренда квартиры» с дашборда
  await page.getByText('Аренда квартиры').click()
  await expect(page.getByRole('button', { name: 'Одобрить' })).toBeVisible()

  // Одобрить: порог 2 из 3, у демо-заявки уже 1 голос «за» → порог набран
  await page.getByRole('button', { name: 'Одобрить' }).click()
  await expect(page.getByText('Порог набран')).toBeVisible({ timeout: 10_000 })

  // Второй шаг «разрешить»: commitment, затем пакет и подпись
  await page.getByRole('button', { name: 'Отправить commitment' }).click()
  await page.getByRole('button', { name: 'Подписать на устройстве' }).click({ timeout: 10_000 })
  await expect(page.getByText('Транзакция отправлена', { exact: false })).toBeVisible({ timeout: 10_000 })
  await expect(page.getByText('Расход подтверждён', { exact: false })).toBeVisible({ timeout: 20_000 })
})
