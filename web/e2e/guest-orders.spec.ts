import { resolve } from 'node:path'
import { devices, expect, test as base, type Page } from '@playwright/test'
import type { Catalog, Schedule, StorefrontContent } from '../admin/src/api'

const dish = 'Ролл для проверки заказа'
const tomskCalendar = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Tomsk',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
})

const tomskClock = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Tomsk', dateStyle: 'short', timeStyle: 'medium',
})

function requiredEnv(name: string) {
  const value = process.env[name]
  if (!value) throw new Error(`Missing ${name} for the isolated guest order test`)
  return value
}

const test = base.extend<{ openSchedule: void }>({
  openSchedule: [async ({ request }, use) => {
    const origin = requiredEnv('TOROTORO_E2E_URL')
    const session = await request.post(new URL('/api/v1/admin/session', origin).href, { data: {
      login: requiredEnv('TOROTORO_E2E_ADMIN_USER'), password: requiredEnv('TOROTORO_E2E_ADMIN_PASSWORD'),
    } })
    expect(session.status()).toBe(200)
    const { csrfToken } = await session.json()
    const headers = { 'X-CSRF-Token': csrfToken }
    const url = new URL('/api/v1/admin/operations/schedule', origin).href
    const response = await request.get(url)
    expect(response.ok()).toBeTruthy()
    const previous: Schedule = await response.json()
    const weekly = Object.fromEntries([...Array(7)].map((_, day) => [day + 1, { open: '00:00', close: '24:00' }]))
    try {
      const saved = await request.put(url, { headers, data: { ...previous, weekly, exceptions: {}, paused: false,
        preordersEnabled: true, preordersWhenClosed: true, prepMinutes: 0, intervalMinutes: 30,
        orderWindow: { open: '00:00', close: '24:00' }, intervalChange: null } })
      expect(saved.ok()).toBeTruthy()
      await use()
    } finally { expect((await request.put(url, { headers, data: previous })).ok()).toBeTruthy() }
  }, { auto: true }],
})

async function openOrderQueue(admin: Page, origin: string, signIn = false) {
  await admin.goto(new URL(signIn ? '/admin/sign-in' : '/admin/', origin).href)
  if (signIn) {
    await admin.getByLabel('Логин').fill(requiredEnv('TOROTORO_E2E_ADMIN_USER'))
    await admin.getByLabel('Пароль').fill(requiredEnv('TOROTORO_E2E_ADMIN_PASSWORD'))
    await admin.getByRole('button', { name: 'Войти', exact: true }).click()
  }
  await admin.getByRole('button', { name: /^Заказы/ }).click()
  const queue = admin.getByRole('region', { name: 'Активные заказы' })
  await expect(queue).toBeVisible()
  return queue
}

async function openCheckout(guest: Page, origin: string) {
  await guest.goto(new URL('/', origin).href)
  await guest.getByRole('button', { name: `Добавить ${dish} в корзину` }).click()
  await guest.getByRole('button', { name: 'Оформить заказ' }).click()
  await fillCheckoutPhone(guest)
}

async function fillCheckoutPhone(guest: Page) {
  const form = guest.locator('form')
  await expect(form.getByRole('textbox')).toHaveCount(1)
  await expect(form.getByLabel('Имя', { exact: true })).toHaveCount(0)
  await expect(form.getByRole('checkbox')).toHaveCount(0)
  await form.getByLabel('Телефон', { exact: true }).fill('+7 900 000-00-00')
}

test('a guest order survives a lost response and reaches the paid archive', async ({ browser }) => {
  test.setTimeout(60_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const desktop = await browser.newContext()
  const mobile = await browser.newContext(devices['Pixel 7'])

  try {
    const admin = await desktop.newPage()
    const queue = await openOrderQueue(admin, origin, true)
    await expect(queue.getByText('Активных заказов нет.')).toBeVisible()

    const guest = await mobile.newPage()
    await openCheckout(guest, origin)
    await guest.getByLabel('Получение').selectOption('delivery')
    await guest.getByLabel('Место доставки').fill('Тестовая улица, 1')
    await expect(guest.locator('form').getByRole('textbox')).toHaveCount(2)
    await guest.getByLabel('Оплата при получении').selectOption('cash')
    await expect(guest.getByRole('region', { name: 'Расчёт заказа' })).toContainText(/275(?:[,.]00)?\s*₽/)

    const createUrl = new URL('/api/v1/orders', origin).href
    let firstResponseStatus: number | undefined
    let firstOrderNumber: number | undefined
    await guest.route(createUrl, async (route) => {
      if (route.request().method() !== 'POST') {
        await route.continue()
        return
      }
      const submitted = route.request().postDataJSON()
      expect(submitted).toMatchObject({
        phone: '+7 900 000-00-00', address: 'Тестовая улица, 1',
      })
      expect(submitted).not.toHaveProperty('name')
      expect(submitted).not.toHaveProperty('consent')
      expect(submitted).not.toHaveProperty('consentVersion')
      const upstream = await route.fetch()
      firstResponseStatus = upstream.status()
      if (upstream.ok()) {
        const order: { number: number } = await upstream.json()
        firstOrderNumber = order.number
      }
      await route.abort()
    })

    await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()
    const retry = guest.getByRole('button', { name: 'Повторить отправку' })
    await expect(retry).toBeVisible()
    expect(firstResponseStatus).toBe(201)
    expect(firstOrderNumber).toBeGreaterThan(0)
    await guest.unroute(createUrl)
    await guest.reload()
    await expect(retry).toBeVisible()

    const replayPromise = guest.waitForResponse(response =>
      response.url() === createUrl && response.request().method() === 'POST',
    )
    await retry.click()
    const replay = await replayPromise
    expect(replay.status()).toBe(200)
    expect(await replay.json()).toMatchObject({ number: firstOrderNumber, status: 'new' })
    const title = `Заказ №${firstOrderNumber}`
    await expect(guest.getByRole('heading', { name: title })).toBeVisible()
    await expect(guest.getByText('Ждём подтверждения ресторана')).toBeVisible()

    const queuedOrder = queue.getByRole('article', { name: title })
    await expect(queuedOrder).toBeVisible({ timeout: 12_000 })
    await expect(queue.getByRole('article')).toHaveCount(1)
    await queuedOrder.getByRole('button', { name: 'Подтвердить', exact: true }).click()
    await expect(queuedOrder.getByText('Ожидает оплаты')).toBeVisible()
    await expect(guest.getByText('Заказ принят')).toBeVisible({ timeout: 12_000 })

    const paymentPromise = admin.waitForResponse(response =>
      response.url().endsWith(`/api/v1/admin/orders/${firstOrderNumber}/payment`) && response.request().method() === 'POST',
    )
    await queuedOrder.getByRole('button', { name: 'Отметить оплату' }).click()
    const payment = await paymentPromise
    expect(payment.ok()).toBeTruthy()
    const paid: { paidAt: string; totalKopecks: number } = await payment.json()
    expect(paid.totalKopecks).toBe(27500)
    await expect(queuedOrder).toHaveCount(0)
    await expect(guest.getByText('Заказ оплачен')).toBeVisible({ timeout: 12_000 })

    await admin.getByRole('button', { name: 'Архив', exact: true }).click()
    await admin.getByLabel('Дата оплаты по Томску').fill(tomskCalendar.format(new Date(paid.paidAt)))
    const archive = admin.getByRole('region', { name: 'Суточный архив' })
    const archivedOrder = archive.getByRole('article', { name: title })
    await expect(archivedOrder.getByText('Оплачен', { exact: true })).toBeVisible()
    await expect(archivedOrder).toContainText(dish)
    await expect(archive.getByRole('article')).toHaveCount(1)
    await expect(archive.getByText('Выручка', { exact: true }).locator('..')).toContainText(/275(?:[,.]00)?\s*₽/)
    await expect(archive.getByText('Платные доставки', { exact: true }).locator('..').locator('dd')).toHaveText('1')
  } finally {
    await Promise.all([desktop.close(), mobile.close()])
  }
})

test('a guest sees why the restaurant declined a pickup order', async ({ browser, request }) => {
  test.setTimeout(60_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const desktop = await browser.newContext({ storageState: await request.storageState() })
  const mobile = await browser.newContext(devices['Pixel 7'])

  try {
    const admin = await desktop.newPage()
    const queue = await openOrderQueue(admin, origin)
    const guest = await mobile.newPage()
    await openCheckout(guest, origin)
    await guest.getByLabel('Получение').selectOption('pickup')
    await expect(guest.getByLabel('Место доставки')).toHaveCount(0)
    await guest.getByLabel('Оплата при получении').selectOption('card')
    const quote = guest.getByRole('region', { name: 'Расчёт заказа' })
    await expect(quote.getByText('Самовывоз', { exact: true }).locator('..').locator('dd')).toHaveText(/^0(?:[,.]00)?\s*₽$/)
    await expect(quote.getByText('Итого', { exact: true }).locator('..').locator('dd')).toHaveText(/^125(?:[,.]00)?\s*₽$/)
    await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()

    const heading = guest.getByRole('heading', { name: /^Заказ №[0-9]+$/ })
    await expect(heading).toBeVisible()
    const title = await heading.innerText()
    const queuedOrder = queue.getByRole('article', { name: title })
    await expect(queuedOrder).toBeVisible({ timeout: 12_000 })
    await expect(queuedOrder).toContainText('Самовывоз')
    await queuedOrder.getByRole('button', { name: 'Отказать', exact: true }).click()
    const reason = 'Тестовое блюдо закончилось.'
    await queuedOrder.getByLabel('Причина отказа').fill(reason)
    await queuedOrder.getByRole('button', { name: 'Отклонить заказ' }).click()
    await expect(queuedOrder).toHaveCount(0)
    await expect(guest.getByText('Заказ отклонён')).toBeVisible({ timeout: 12_000 })
    await expect(guest.getByText(reason, { exact: true })).toBeVisible()

    await admin.getByRole('button', { name: 'Архив', exact: true }).click()
    const archive = admin.getByRole('region', { name: 'Суточный архив' })
    await expect(archive.getByText('Выручка', { exact: true })).toBeVisible()
    await expect(archive.getByRole('article', { name: title })).toHaveCount(0)
  } finally {
    await Promise.all([desktop.close(), mobile.close()])
  }
})

test('the cart recalculates a checkpoint fee and keeps its selected time at checkout', async ({ page, request }) => {
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const tomorrow = tomskCalendar.format(new Date(Date.now() + 86_400_000))
  const admin = new URL('/api/v1/admin/', origin)
  const { csrfToken } = await (await request.get(new URL('session', admin).href)).json()
  const scheduleURL = new URL('operations/schedule', admin).href
  const schedule: Schedule = await (await request.get(scheduleURL)).json()
  const configured = await request.put(scheduleURL, {
    headers: { 'X-CSRF-Token': csrfToken },
    data: {
      ...schedule,
      exceptions: { [tomorrow]: { open: '14:00', close: '23:00' } },
      intervalMinutes: 15,
      intervalChange: { from: '17:00', minutes: 10 },
    },
  })
  expect(configured.ok()).toBeTruthy()
  await page.goto(new URL('/', origin).href)
  await page.getByRole('button', { name: `Добавить ${dish} в корзину` }).click()
  const cart = page.getByRole('complementary')
  await cart.getByRole('combobox', { name: 'Получение', exact: true }).selectOption('delivery')
  await cart.getByLabel('Место доставки').fill('Северск, улица Ленина, 10')
  const total = cart.getByText('Итого', { exact: true }).locator('..').locator('dd')
  await expect(total).toHaveText(/^275(?:[,.]00)?\s*₽$/)
  await cart.getByLabel('Место доставки').fill('Сосновский КПП')
  await expect(total).toHaveText(/^325(?:[,.]00)?\s*₽$/)
  const addOne = cart.getByRole('button', { name: 'Увеличить количество · ' + dish })
  for (let count = 1; count < 8; count++) await addOne.click()
  await expect(total).toHaveText(/^1\s?000(?:[,.]00)?\s*₽$/)
  await cart.getByLabel('Когда получить').selectOption('later')
  await cart.getByLabel('Дата получения').fill(tomorrow)
  const timeChoice = cart.getByLabel('Время по Томску')
  await expect(timeChoice.locator('option').nth(1)).toHaveAttribute('value', new RegExp('^' + tomorrow))
  const actualTimes = () => timeChoice.locator('option').allTextContents()
  await expect.poll(actualTimes).toEqual(expect.arrayContaining(['14:00', '14:15', '16:45', '17:00', '17:10', '23:00']))
  expect(await actualTimes()).not.toContain('17:15')
  await timeChoice.selectOption({ label: '17:10' })
  const selectedTime = await timeChoice.inputValue()
  await cart.getByRole('button', { name: 'Оформить заказ' }).click()
  await expect(page.getByLabel('Место доставки')).toHaveValue('Сосновский КПП')
  await expect(page.getByLabel('Дата получения')).toHaveValue(tomorrow)
  await expect(page.getByLabel('Время по Томску')).toHaveValue(selectedTime)
  await expect(page.getByRole('region', { name: 'Расчёт заказа' })).toContainText(/1\s?000(?:[,.]00)?\s*₽/)
})

test('the shift can agree a checkpoint fee, waive it and inspect the report and audit', async ({ page: admin, browser, request }) => {
  test.setTimeout(60_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  await admin.context().addCookies((await request.storageState()).cookies)
  const queue = await openOrderQueue(admin, origin)
  const guest = await browser.newPage()
  try {
    await openCheckout(guest, origin)
    await guest.getByLabel('Получение').selectOption('delivery')
    await guest.getByLabel('Место доставки').fill('КПП №3')
    const receipt = guest.getByRole('region', { name: 'Расчёт заказа' })
    await expect(receipt.getByText('Итого').locator('..')).toContainText(/325\s*₽/)
    await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()
    const heading = guest.getByRole('heading', { name: /^Заказ №\d+$/ })
    await expect(heading).toBeVisible()
    const name = await heading.innerText()
    const card = queue.getByRole('article', { name })
    await card.getByText('Изменить доставку').click()
    await card.getByLabel('Согласованный тариф на КПП, ₽').fill('180')
    await card.getByLabel('Причина изменения').fill('Согласовано при звонке')
    await card.getByLabel('Гость согласился с новой стоимостью').check()
    await card.getByRole('button', { name: 'Сохранить стоимость' }).click()
    await expect(card).toContainText(/Итого 305\s*₽/)
    await card.getByRole('button', { name: 'Сделать доставку бесплатной' }).click()
    await expect(guest.getByText('Доставка для Вас будет бесплатная')).toBeVisible({ timeout: 12_000 })
    await expect(guest.getByText(/Итого: 125\s*₽/)).toBeVisible()
    await card.getByRole('button', { name: 'Подтвердить', exact: true }).click()
    await expect(card.getByText('Изменить доставку')).toHaveCount(0)
    await admin.getByRole('button', { name: 'Отчёт', exact: true }).click()
    const report = admin.getByRole('region', { name: 'Отчёт смены' })
    await report.getByLabel('Номер заказа или телефон').fill(name.replace('Заказ ', ''))
    await expect(report.getByRole('row')).toHaveCount(2)
    await expect(report.getByRole('link', { name: 'Скачать CSV' })).toHaveAttribute('href', /report\.csv\?/)
    await admin.getByRole('button', { name: 'Журнал', exact: true }).click()
    await expect(admin.getByRole('region', { name: 'Журнал изменений' })).toContainText('Согласовано при звонке')
  } finally { await guest.close() }
})

test('the mobile storefront shows timed discounts and tracks partner banners during an ad outage', async ({ browser, request }) => {
  test.setTimeout(90_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const api = `${origin}/api/v1/admin`
  const session = await request.get(`${api}/session`)
  const headers = { 'X-CSRF-Token': (await session.json()).csrfToken }
  const originalContent = await (await request.get(`${api}/storefront`)).json()
  const catalog = await (await request.get(`${api}/catalog`)).json()
  const itemId: string = catalog.dishes.find((item: { name: string }) => item.name === dish).id
  const promotion = `${api}/storefront/promotions/${itemId}`
  const workspace = await browser.newContext({ storageState: await request.storageState() })
  const mobile = await browser.newContext(devices['Pixel 7'])
  const banner = 'Тестовый партнёр'
  const imageURL = 'https://example.com/fixture-banner.png'
  const destination = 'https://example.com/fixture-partner'
  let bannerId: string | undefined
  let promoSaved = false

  try {
    const admin = await workspace.newPage()
    admin.setDefaultTimeout(10_000)
    await admin.goto(`${origin}/admin/`)
    await admin.getByRole('button', { name: 'Витрина', exact: true }).click()
    await admin.getByLabel('Сообщение на витрине').fill('Сообщение тестовой смены')
    await expect(admin.getByRole('textbox', { name: 'Политика обработки персональных данных', exact: true })).toHaveCount(0)
    await admin.getByRole('button', { name: 'Сохранить сведения' }).click()
    await expect(admin.getByText('Сведения сохранены.')).toBeVisible()
    await admin.getByRole('combobox', { name: 'Блюдо', exact: true }).selectOption(itemId)
    const promo = admin.getByRole('region', { name: 'Акции на блюда' })
    const now = Date.now()
    await promo.getByLabel('Акционная цена, ₽').fill('99')
    await promo.getByLabel('Начало по Томску').fill(tomskClock.format(now - 3_600_000).replace(' ', 'T'))
    await promo.getByLabel('Окончание по Томску').fill(tomskClock.format(now + 3_600_000).replace(' ', 'T'))
    await promo.getByRole('button', { name: 'Сохранить акцию' }).click()
    await expect(admin.getByText('Акция сохранена.')).toBeVisible()
    promoSaved = true

    const banners = admin.getByRole('region', { name: 'Партнёрские баннеры' })
    await banners.getByLabel('Название').fill(banner)
    await banners.getByLabel('Адрес изображения').fill(imageURL)
    await banners.getByLabel('Ссылка для перехода').fill(destination)
    await banners.getByLabel('Показывать баннер').check()
    const created = admin.waitForResponse(response => response.url() === `${api}/storefront/banners` && response.request().method() === 'POST')
    await banners.getByRole('button', { name: 'Сохранить баннер' }).click()
    bannerId = (await (await created).json()).id
    expect(bannerId).toBeTruthy()

    const guest = await mobile.newPage()
    guest.setDefaultTimeout(10_000)
    let adRequests = 0
    await guest.route('**/api/v1/ts-ad', (route) => { adRequests++; return route.abort('failed') })
    await guest.route(imageURL, (route) => route.fulfill({
      path: resolve('site/public/torotoro-logo.png'),
      contentType: 'image/png',
    }))
    await guest.goto(origin)
    await expect(guest.getByText('Сообщение тестовой смены')).toBeVisible()
    const trackedLink = guest.getByRole('link', { name: banner })
    await trackedLink.scrollIntoViewIfNeeded()
    await expect.poll(async () => {
      const { banners: current } = await (await request.get(`${api}/storefront/banners`)).json()
      return current.find((entry: { id: string }) => entry.id === bannerId)?.impressions
    }).toBe(1)
    const target = await trackedLink.getAttribute('href')
    expect(target).toContain(`/api/v1/storefront/banners/${bannerId}/click`)
    const click = await request.get(new URL(target!, origin).href, { maxRedirects: 0 })
    expect(click.status()).toBe(302)
    expect(click.headers().location).toBe(destination)
    const { banners: current } = await (await request.get(`${api}/storefront/banners`)).json()
    expect(current.find((entry: { id: string }) => entry.id === bannerId)?.clicks).toBe(1)
    expect(adRequests).toBeGreaterThan(0)
    const requestsOnMenu = adRequests

    const promotedCard = guest.getByRole('article').filter({ has: guest.getByRole('heading', { name: dish, exact: true }) })
    const previousPrice = promotedCard.getByRole('button').filter({ has: guest.locator('del') })
    const struckPrice = previousPrice.locator('del')
    await expect(previousPrice).toBeDisabled()
    await expect(struckPrice.locator('strong')).toHaveText(/^125(?:[,.]00)?\s*₽$/)
    await expect(struckPrice).toContainText('В корзину')
    await expect(struckPrice).toHaveCSS('text-decoration-line', 'line-through')
    const add = promotedCard.getByRole('button', { name: `Добавить ${dish} в корзину` })
    await expect(add.locator('strong')).toHaveText(/^99(?:[,.]00)?\s*₽$/)
    const isGreen = await add.evaluate((button) => {
      const shades = getComputedStyle(button).backgroundColor.match(/[\d.]+/g)?.slice(0, 3).map(Number)
      return shades && shades[1] > shades[0] && shades[1] > shades[2]
    })
    expect(isGreen).toBe(true)
    const oldBox = (await previousPrice.boundingBox())!
    const addBox = (await add.boundingBox())!
    expect(addBox.x).toBeGreaterThanOrEqual(oldBox.x + oldBox.width - 1)
    expect(addBox.y).toBeLessThan(oldBox.y + oldBox.height)
    expect(oldBox.y).toBeLessThan(addBox.y + addBox.height)

    const basket = guest.getByRole('link', { name: /^Корзина/ })
    const count = basket.locator('[data-cart-count]')
    const subtotal = basket.locator('[data-cart-total]')
    await add.click()
    await expect(count).toHaveText('1')
    await expect(subtotal).toHaveText(/^99(?:[,.]00)?\s*₽$/)
    await add.click()
    await expect(count).toHaveText('2')
    await expect(subtotal).toHaveText(/^198(?:[,.]00)?\s*₽$/)
    await guest.getByRole('button', { name: `Уменьшить количество · ${dish}` }).click()
    await expect(count).toHaveText('1')
    await expect(subtotal).toHaveText(/^99(?:[,.]00)?\s*₽$/)
    await guest.getByRole('button', { name: 'Оформить заказ' }).click()
    await fillCheckoutPhone(guest)
    await expect(trackedLink).toHaveCount(0)
    const receipt = guest.getByRole('region', { name: 'Расчёт заказа' })
    await expect(receipt.getByText('Итого').locator('..')).toContainText(/99\s*₽/)
    const expired = await request.put(promotion, { headers, data: {
      priceKopecks: 9900, startsAt: new Date(now - 7_200_000).toISOString(), endsAt: new Date(now - 3_600_000).toISOString(),
    } })
    expect(expired.ok()).toBeTruthy()
    await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()
    await expect(receipt.getByText('Итого').locator('..')).toContainText(/125\s*₽/)
    await expect(guest.getByRole('heading', { name: /^Заказ №\d+$/ })).toHaveCount(0)
    await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()
    await expect(guest.getByRole('heading', { name: /^Заказ №\d+$/ })).toBeVisible()
    await expect(trackedLink).toHaveCount(0)
    expect(adRequests).toBe(requestsOnMenu)

    await guest.goto(new URL('/', origin).href)
    await expect(promotedCard).toContainText(/125(?:[,.]00)?\s*₽/)
    await expect(promotedCard.locator('del')).toHaveCount(0)
    await expect(promotedCard.locator('.add-button-discount')).toHaveCount(0)
    await guest.goto(`${origin}/delivery`)
    await expect(guest.getByRole('link', { name: 'Контакты', exact: true })).toHaveCount(0)
    await guest.getByRole('link', { name: 'Условия заказа', exact: true }).focus()
    await guest.keyboard.press('Enter')
    await expect(guest).toHaveURL(/\/terms$/)
    await expect(guest.getByRole('heading', { name: 'Условия заказа', exact: true })).toBeVisible()
  } finally {
    if (promoSaved) await request.delete(promotion, { headers })
    if (bannerId) await request.delete(`${api}/storefront/banners/${bannerId}`, { headers })
    await request.put(`${api}/storefront`, { headers, data: originalContent })
    await Promise.all([workspace.close(), mobile.close()])
  }
})

test('menu edits and storefront documents reach desktop and mobile guests', async ({ browser, request }) => {
  test.setTimeout(90_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const adminAPI = new URL('/api/v1/admin/', origin)
  const session = await request.get(new URL('session', adminAPI).href)
  expect(session.ok()).toBeTruthy()
  const headers = { 'X-CSRF-Token': (await session.json()).csrfToken }
  const catalog: Catalog = await (await request.get(new URL('catalog', adminAPI).href)).json()
  const fixture = catalog.dishes.find((item) => item.name === dish)
  if (!fixture) throw new Error('Missing the catalog dish seeded for browser tests')
  const { id, photos, ...originalDish } = fixture
  expect(photos).toHaveLength(0)
  const dishURL = new URL(`dishes/${id}`, adminAPI).href
  const photoURL = `${dishURL}/photos`
  const storefrontURL = new URL('storefront', adminAPI).href
  const originalContent: StorefrontContent = await (await request.get(storefrontURL)).json()
  const sellerURL = new URL('storefront/seller', adminAPI).href
  const seller = await request.get(sellerURL)
  expect(seller.ok()).toBeTruthy()
  expect((await seller.json()).profile).toBeNull()
  const sellerName = 'ИП Тестовый продавец'
  const sellerEmail = 'seller@example.invalid'
  const sample = {
    delivery: 'Тест приёмки. Условия доставки.',
    contacts: 'Тест приёмки. Публичные контакты.',
    privacy: 'Тест приёмки. Текст политики конфиденциальности.',
    terms: 'Тест приёмки. Условия заказа.',
  }
  const composition = 'Рис, нори и огурец для технической приёмки'
  const workspace = await browser.newContext({ storageState: await request.storageState() })
  const desktop = await browser.newContext()
  const mobile = await browser.newContext(devices['Pixel 7'])
  let edited = false
  let contentEdited = false
  let photoId: string | undefined

  try {
    const admin = await workspace.newPage()
    admin.setDefaultTimeout(10_000)
    await admin.goto(new URL('/admin/', origin).href)
    await admin.getByRole('button', { name: 'Заполнить реквизиты' }).click()
    await admin.getByLabel('Полное наименование ИП').fill(sellerName)
    await admin.getByLabel('ОГРНИП').fill('300000000000001')
    await admin.getByLabel('Орган, зарегистрировавший ИП').fill('Тестовый регистрирующий орган')
    await admin.getByLabel('Адрес регистрации').fill('Тестовый адрес регистрации, 1')
    const saveSeller = admin.getByRole('button', { name: 'Сохранить реквизиты' })
    await saveSeller.click()
    await expect(admin.getByRole('alert')).toContainText('Укажите электронную почту или почтовый адрес')
    await admin.getByLabel('Электронная почта для обращений').fill(sellerEmail)
    await saveSeller.click()
    await expect(admin.getByText('Реквизиты продавца сохранены.', { exact: true })).toBeVisible()
    await admin.getByRole('navigation', { name: 'Разделы панели' }).getByRole('button', { name: 'Меню', exact: true }).click()
    await expect(admin.getByRole('button', { name: 'Заполнить реквизиты' })).toHaveCount(0)
    await admin.getByRole('button', { name: new RegExp('^' + dish) }).click()
    const editor = admin.getByRole('region', { name: 'Редактор блюда' })
    await editor.getByLabel('Цена, ₽', { exact: true }).fill('187,50')
    await editor.locator('textarea[name="composition"]').fill(composition)
    const savedDish = admin.waitForResponse(response => response.url() === dishURL && response.request().method() === 'PUT')
    await editor.getByRole('button', { name: 'Сохранить блюдо' }).click()
    expect((await savedDish).ok()).toBeTruthy()
    edited = true
    await expect(admin.getByText('Блюдо сохранено.', { exact: true })).toBeVisible()
    await editor.getByLabel('Выбрать фотографию').setInputFiles(resolve('site/public/torotoro-logo.png'))
    const savedPhoto = admin.waitForResponse(response => response.url() === photoURL && response.request().method() === 'POST')
    await editor.getByRole('button', { name: 'Загрузить фотографию' }).click()
    const uploaded = await savedPhoto
    expect(uploaded.ok()).toBeTruthy()
    const photo = await uploaded.json() as { id: string; thumbnailUrl: string }
    photoId = photo.id
    await expect(admin.getByText('Фотография загружена.', { exact: true })).toBeVisible()

    expect((await request.put(storefrontURL, { headers, data: { ...originalContent, ...sample } })).ok()).toBeTruthy()
    contentEdited = true
    const publicContent = await request.get(new URL('/api/v1/storefront', origin).href)
    expect(publicContent.ok()).toBeTruthy()
    expect(await publicContent.json()).not.toHaveProperty('contacts')

    for (const context of [desktop, mobile]) {
      const guest = await context.newPage()
      guest.setDefaultTimeout(10_000)
      await guest.goto(origin)
      const card = guest.getByRole('article').filter({ has: guest.getByRole('heading', { name: dish, exact: true }) })
      await expect(card).toContainText(composition)
      await expect(card).toContainText(/187,50\s*₽/)
      const image = card.locator('img')
      await expect(image).toHaveAttribute('src', photo.thumbnailUrl)
      await image.scrollIntoViewIfNeeded()
      await expect.poll(() => image.evaluate(node => (node as HTMLImageElement).naturalWidth)).toBeGreaterThan(0)
      expect(await guest.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(guest.viewportSize()!.width)
      await expect(guest.getByRole('link', { name: 'Контакты', exact: true })).toHaveCount(0)
      await expect(guest.locator('a[href="/contacts"], a[href="/contacts/"]')).toHaveCount(0)

      for (const [label, path, text] of [
        ['Доставка', '/delivery', sample.delivery],
        ['Политика конфиденциальности', '/privacy', sample.privacy], ['Условия заказа', '/terms', sample.terms],
      ]) {
        await guest.getByRole('link', { name: label, exact: true }).click()
        await expect(guest).toHaveURL(new URL(path, origin).href)
        await expect(guest.getByRole('heading', { name: label, exact: true })).toBeVisible()
        await expect(guest.getByText(text, { exact: true })).toBeVisible()
        if (path !== '/delivery') {
          const identity = guest.getByRole('region', { name: path === '/privacy' ? 'Оператор персональных данных' : 'Реквизиты продавца' })
          await expect(identity).toContainText(sellerName)
          await expect(identity.getByRole('link', { name: sellerEmail })).toHaveAttribute('href', `mailto:${sellerEmail}`)
        }
        const pageWidth = await guest.evaluate(() => document.documentElement.scrollWidth)
        expect(pageWidth, `Horizontal overflow on ${path}`).toBeLessThanOrEqual(guest.viewportSize()!.width)
      }

      const legacy = new URL(context === desktop ? '/contacts' : '/contacts/', origin)
      const redirected = guest.waitForResponse(response => response.url() === legacy.href)
      await guest.goto(legacy.href)
      expect((await redirected).status()).toBe(308)
      await expect(guest).toHaveURL(new URL('/terms', origin).href)
      await expect(guest.getByRole('region', { name: 'Реквизиты продавца' })).toContainText(sellerName)
      await expect(guest.getByText(sample.contacts, { exact: true })).toHaveCount(0)

      await guest.getByRole('link', { name: 'Меню', exact: true }).click()
      await guest.getByRole('button', { name: `Добавить ${dish} в корзину` }).click()
      await guest.getByRole('button', { name: 'Оформить заказ' }).click()
      const form = guest.locator('form')
      await expect(form.getByRole('checkbox')).toHaveCount(0)
      await expect(guest.locator('a[href="/consent"]')).toHaveCount(0)
      await expect(form.locator('a[href="/privacy"]')).toBeVisible()
      await expect(form.locator('a[href="/terms"]')).toBeVisible()
    }
  } finally {
    try {
      const cleanup = [
        photoId ? request.delete(`${photoURL}/${photoId}`, { headers }) : undefined,
        edited ? request.put(dishURL, { headers, data: originalDish }) : undefined,
        contentEdited ? request.put(storefrontURL, { headers, data: originalContent }) : undefined,
      ]
      for (const response of await Promise.all(cleanup)) {
        if (response) expect(response.ok()).toBeTruthy()
      }
    } finally { await Promise.all([workspace.close(), desktop.close(), mobile.close()]) }
  }
})

test('a restaurant admin can erase contacts early while the paid order stays in the report', async ({ browser, page: guest, request }) => {
  test.setTimeout(60_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const api = `${origin}/api/v1/admin`
  const session = await request.get(`${api}/session`)
  expect(session.ok()).toBeTruthy()
  const headers = { 'X-CSRF-Token': (await session.json()).csrfToken }
  const phone = '+7 900 000-14-23'
  await openCheckout(guest, origin)
  await guest.getByLabel('Телефон').fill(phone)
  await guest.getByLabel('Получение').selectOption('delivery')
  await guest.getByLabel('Место доставки').fill('Северск, улица Ленина, 10')
  const created = guest.waitForResponse(response => response.url() === `${origin}/api/v1/orders` && response.request().method() === 'POST')
  await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()
  const response = await created
  expect(response.status()).toBe(201)
  const { number } = await response.json() as { number: number }
  expect((await request.post(`${api}/orders/${number}/decision`, { headers, data: { decision: 'accept' } })).ok()).toBeTruthy()
  expect((await request.post(`${api}/orders/${number}/payment`, { headers })).ok()).toBeTruthy()

  const getReport = async (q: string) => {
    const report = await request.get(`${api}/orders/report?q=${encodeURIComponent(q)}`)
    expect(report.ok()).toBeTruthy()
    return report.json()
  }
  const before = await getReport(String(number))
  expect(before.orders).toHaveLength(1)
  expect(before.orders[0].phone).toBeTruthy()

  const adminContext = await browser.newContext({ storageState: await request.storageState() })
  try {
    const admin = await adminContext.newPage()
    admin.setDefaultTimeout(10_000)
    await admin.goto(`${origin}/admin/`)
    await admin.getByRole('button', { name: /^Заказы/ }).click()
    await admin.getByRole('button', { name: 'Хранение контактов' }).click()
    await admin.getByLabel('Номер заказа').fill(String(number))
    await admin.getByRole('button', { name: 'Найти заказ' }).click()
    await admin.getByRole('checkbox', { name: 'Законные основания для дальнейшего хранения контактов отпали' }).check()
    await admin.getByRole('button', { name: 'Запланировать удаление' }).click()
    await expect(admin.getByText('Срок удаления сохранён.')).toBeVisible()
    admin.once('dialog', (dialog) => dialog.accept())
    await admin.getByRole('button', { name: 'Удалить контакты сейчас' }).click()
    await expect(admin.getByText('Контакты удалены.', { exact: true })).toBeVisible()
    await admin.getByRole('button', { name: 'Журнал', exact: true }).click()
    await expect(admin.getByRole('region', { name: 'Журнал изменений' })).toContainText('Контакты удалены администратором')

    const after = await getReport(String(number))
    expect(after.orders).toHaveLength(1)
    expect(after.orders[0]).toMatchObject({ number, status: 'paid', totalKopecks: before.orders[0].totalKopecks, name: '', phone: '' })
    expect(after.orders[0].address).toBeUndefined()
    expect(after.summary.revenueKopecks).toBe(before.summary.revenueKopecks)
    expect((await getReport(phone)).orders).toHaveLength(0)
  } finally { await adminContext.close() }
})
