import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Checkout } from './Checkout'
import { useOrderPlanning } from './useOrderPlanning'
import { OrderStatusView } from './OrderStatus'
import {
  type OrderCreation,
  type OrderStatus,
  OrderRequestError,
  fetchOrderStatus,
  makeOrderAttempt,
  readOrderAttempt,
  readSavedOrder,
  requestQuote,
  submitOrder,
  writeOrderAttempt,
  writeSavedOrder,
} from './orders'

const input: OrderCreation = {
  fulfillment: 'pickup',
  quoteVersion: 'a'.repeat(64),
  items: [{ dishId: '23ce17e2-a699-48e8-849c-5f37b7ac46c3', quantity: 2 }],
  phone: '+79990000001',
  paymentMethod: 'card',
}

const order: OrderStatus = { number: 42, status: 'new', createdAt: '2026-03-16T17:00:00Z' }

function TestCheckout() {
  const plan = useOrderPlanning(input.items, null, true)
  return <Checkout plan={plan} menu={null} onBack={() => {}} onCompleted={() => {}} />
}

function memoryStorage() {
  const values = new Map<string, string>()
  return {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => { values.set(key, value) },
    removeItem: (key: string) => { values.delete(key) },
    serialized: () => Array.from(values.values()).join(''),
  }
}

afterEach(() => vi.unstubAllGlobals())

describe('Guest checkout', () => {
  it('renders the checkout controls before asking for confirmation', () => {
    const html = renderToStaticMarkup(
      <TestCheckout />,
    )

    expect(html).toContain('Оформление заказа')
    expect(html).toContain('Загружаем время получения')
    expect(html).not.toContain('Подтвердить заказ')
    expect(html).toContain('type="tel"')
    expect(html).not.toContain('order-name')
    expect(html).not.toContain('href="/contacts"')
    expect(html).not.toContain('type="checkbox"')
    expect(html).not.toContain('href="/consent"')
    expect(html).toContain('href="/privacy"')
    expect(html).toContain('href="/terms"')
    expect(html).not.toContain('Адрес доставки')
  })

  it.each([
    { format: 'current', legacy: {} },
    { format: 'previous phone-only', legacy: { consent: true } },
    { format: 'previous named', legacy: { name: 'Покупатель', consent: true, consentVersion: 'b'.repeat(64) } },
  ] as const)('restores a $format pending attempt and retries the same body and keys', async ({ legacy }) => {
    const sessionStorage = memoryStorage()
    const localStorage = memoryStorage()
    vi.stubGlobal('window', { sessionStorage, localStorage })
    const fetch = vi.fn<typeof globalThis.fetch>()
      .mockRejectedValueOnce(new TypeError('NetworkError'))
      .mockResolvedValueOnce(Response.json(order, { status: 200 }))
    vi.stubGlobal('fetch', fetch)

    const attempt = makeOrderAttempt(input)
    attempt.input = { ...input, ...legacy }
    expect(attempt.key).toMatch(/^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/)
    expect(attempt.token).not.toBe(attempt.key)
    writeOrderAttempt(attempt)
    await expect(submitOrder(attempt)).rejects.toThrow('NetworkError')

    const html = renderToStaticMarkup(
      <TestCheckout />,
    )
    expect(html).toContain('Повторить отправку')
    expect(html).not.toContain(input.phone)
    const recovered = readOrderAttempt()
    expect(recovered).toEqual(attempt)
    if (!recovered) throw new Error('Pending order was not restored')
    await expect(submitOrder(recovered)).resolves.toEqual(order)

    expect(fetch.mock.calls[0]).toEqual(fetch.mock.calls[1])
    expect(fetch.mock.calls[1][0]).toBe('/api/v1/orders')
    expect(JSON.parse(String(fetch.mock.calls[1][1]?.body))).toEqual({ ...input, ...legacy })
    expect(fetch.mock.calls[1][1]?.headers).toMatchObject({
      'Idempotency-Key': attempt.key,
      'X-Order-Token': attempt.token,
    })
    writeSavedOrder({ order, token: attempt.token })
    writeOrderAttempt(null)
    expect(readOrderAttempt()).toBeNull()
    expect(readSavedOrder()).toEqual({ order, token: attempt.token })
    expect(localStorage.serialized()).not.toContain(input.phone)
  })

  it('returns the server phone error and refreshed quote without replacing their details', async () => {
    const quote = {
      fulfillment: 'pickup',
      items: [],
      unavailableDishIds: [input.items[0].dishId],
      subtotalKopecks: 0,
      deliveryKopecks: 0,
      totalKopecks: 0,
      version: 'b'.repeat(64),
    }
    const fetch = vi.fn<typeof globalThis.fetch>()
      .mockResolvedValueOnce(Response.json(quote))
      .mockResolvedValueOnce(Response.json({ message: 'Укажите телефон.', field: 'phone' }, { status: 400 }))
      .mockResolvedValueOnce(Response.json({ message: 'Условия изменились.', field: 'quoteVersion', quote }, { status: 409 }))
    vi.stubGlobal('fetch', fetch)

    const selection = { fulfillment: input.fulfillment, items: input.items }
    await expect(requestQuote(selection)).resolves.toEqual(quote)
    expect(fetch.mock.calls[0][1]?.body).toBe(JSON.stringify(selection))
    await expect(submitOrder(makeOrderAttempt({ ...input, phone: '123' }))).rejects.toMatchObject({
      status: 400,
      field: 'phone',
      message: 'Укажите телефон.',
    } satisfies Partial<OrderRequestError>)
    await expect(submitOrder(makeOrderAttempt(input))).rejects.toMatchObject({ status: 409, quote })
  })

  it('passes the status token in the header and renders the reason for declining', async () => {
    const declined: OrderStatus = { ...order, status: 'declined', reason: 'Блюдо закончилось' }
    const fetch = vi.fn<typeof globalThis.fetch>().mockResolvedValue(Response.json(declined))
    vi.stubGlobal('fetch', fetch)

    const saved = { order, token: makeOrderAttempt(input).token }
    await expect(fetchOrderStatus(saved)).resolves.toEqual(declined)
    expect(fetch.mock.calls[0][0]).toBe('/api/v1/orders/42/status')
    expect(fetch.mock.calls[0][1]?.headers).toEqual({ 'X-Order-Token': saved.token })
    const html = renderToStaticMarkup(<OrderStatusView saved={{ ...saved, order: declined }} onBack={() => {}} />)
    expect(html).toContain('Заказ №42')
    expect(html).toContain('Блюдо закончилось')
    expect(html).not.toContain(saved.token)
  })
})
