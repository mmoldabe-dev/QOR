import { expect, test } from '@playwright/test'

/**
 * Сквозной smoke по демо-сценарию на моках MSW (VITE_ENABLE_MSW=1 в dev).
 * Полный сценарий «три контекста = три участника» — этап 3 ТЗ.
 */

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

test('вход ведёт на дашборд с балансом и адресом', async ({ page }) => {
  await page.goto('/login')
  await page.fill('#email', 'madiyar@example.test')
  await page.fill('#password', 'example-password')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByText('Общий баланс фонда')).toBeVisible()

  // Адрес пополнения раскрывается кнопкой «Пополнить»
  await page.getByRole('button', { name: 'Пополнить' }).click()
  await expect(page.getByText('Копировать адрес')).toBeVisible()
})

test('гостю действие требует входа', async ({ page }) => {
  await page.goto('/demo')
  await page.getByRole('button', { name: 'Одобрить', exact: true }).first().click()
  await expect(page).toHaveURL(/\/login/)
})

test('голос «за» доводит заявку до подписи и отправки', async ({ page }) => {
  test.setTimeout(60_000)
  await page.goto('/login')
  await page.fill('#email', 'madiyar@example.test')
  await page.fill('#password', 'example-password')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/$/)

  // Открыть голосующую заявку «Аренда квартиры» с дашборда
  await page.getByText('Аренда квартиры').click()
  await expect(page.getByRole('button', { name: 'Разрешить' })).toBeVisible()

  // Разрешить: порог 2 из 3, у демо-заявки уже 1 голос «за» → одобрена
  await page.getByRole('button', { name: 'Разрешить' }).click()
  await expect(page.getByText('Одобрена')).toBeVisible({ timeout: 10_000 })

  // Второй шаг «разрешить»: commitment, затем пакет и подпись
  await page.getByRole('button', { name: 'Отправить commitment' }).click()
  await page.getByRole('button', { name: 'Подписать на устройстве' }).click({ timeout: 10_000 })
  await expect(page.getByText('Транзакция отправлена в сеть', { exact: false })).toBeVisible({ timeout: 10_000 })
  await expect(page.getByText('Расход подтверждён сетью', { exact: false })).toBeVisible({ timeout: 15_000 })
})
