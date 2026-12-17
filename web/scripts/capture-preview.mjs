/**
 * Регенерация превью для гостевого лендинга: снимает дашборд демо-фонда
 * в двух вьюпортах и кладёт в public/. Запуск: node scripts/capture-preview.mjs
 * (dev-сервер на 5174 должен быть поднят).
 */
import { chromium } from '@playwright/test'

const b = await chromium.launch()
try {
  const desktop = await b.newPage({ viewport: { width: 1280, height: 800 } })
  await desktop.goto('http://localhost:5174/demo')
  await desktop.waitForTimeout(1800)
  await desktop.screenshot({ path: 'public/preview-desktop.png', fullPage: true })
  const mobile = await b.newPage({ viewport: { width: 390, height: 844 } })
  await mobile.goto('http://localhost:5174/demo')
  await mobile.waitForTimeout(1800)
  await mobile.screenshot({ path: 'public/preview-mobile.png', fullPage: true })
  console.log('captured')
} catch (error) {
  console.error('capture failed:', error)
  process.exitCode = 1
} finally {
  await b.close()
}
