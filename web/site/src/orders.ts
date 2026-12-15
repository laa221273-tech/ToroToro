import type { CartItem } from './catalog'

export type Fulfillment = 'delivery' | 'pickup'
export type PaymentMethod = 'cash' | 'card'
export type Selection = { fulfillment: Fulfillment; items: CartItem[]; address?: string; scheduledFor?: string }

export type Availability = {
  date: string
  today: string
  acceptingNow: boolean
  preordersEnabled: boolean
  slots: string[]
  message: string
  schedule: string
  contactPhone: string
}

export type OrderQuote = {
  fulfillment: Fulfillment
  items: Array<CartItem & {
    name: string
    composition: string
    unitPriceKopecks: number
    lineTotalKopecks: number
  }>
  unavailableDishIds: string[]
  subtotalKopecks: number
  deliveryKopecks: number
  totalKopecks: number
  version: string
}

export type OrderCreation = Selection & {
  quoteVersion: string
  phone: string
  paymentMethod: PaymentMethod
}

export type OrderStatus = {
  number: number
  status: 'new' | 'accepted' | 'declined' | 'paid'
  createdAt: string
  reason?: string
  paidAt?: string
  scheduledFor?: string
  deliveryMessage?: string
  deliveryKopecks?: number
  totalKopecks?: number
}

export type OrderAttempt = {
  key: string
  token: string
  // Pending attempts from the older checkout can still be retried with their original payload.
  input: OrderCreation & { name?: string; consent?: true; consentVersion?: string }
}
export type SavedOrder = { token: string; order: OrderStatus }

export class OrderRequestError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly field?: string,
    readonly quote?: OrderQuote,
  ) {
    super(message)
    this.name = 'OrderRequestError'
  }
}

async function orderRequest<T>(path: string, init: RequestInit): Promise<T> {
  const response = await fetch('/api/v1' + path, { ...init, cache: 'no-store' })
  if (!response.ok) {
    const problem = await response.json().catch(() => null)
    throw new OrderRequestError(
      response.status,
      problem?.message ?? 'Не удалось выполнить запрос. Попробуйте ещё раз.',
      problem?.field,
      problem?.quote,
    )
  }
  return response.json()
}

export function requestQuote(selection: Selection, signal?: AbortSignal) {
  return orderRequest<OrderQuote>('/orders/quote', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(selection),
    signal,
  })
}

export function getAvailability(date: string, signal: AbortSignal) {
  const search = date ? '?date=' + encodeURIComponent(date) : ''
  return orderRequest<Availability>('/order-availability' + search, { signal })
}

export function submitOrder(attempt: OrderAttempt, signal?: AbortSignal) {
  return orderRequest<OrderStatus>('/orders', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Idempotency-Key': attempt.key,
      'X-Order-Token': attempt.token,
    },
    body: JSON.stringify(attempt.input),
    signal,
  })
}

export function fetchOrderStatus(saved: SavedOrder, signal?: AbortSignal) {
  return orderRequest<OrderStatus>(`/orders/${saved.order.number}/status`, {
    headers: { 'X-Order-Token': saved.token },
    signal,
  })
}

function randomSecret() {
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(32))
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export function makeOrderAttempt(input: OrderCreation): OrderAttempt {
  return { key: randomSecret(), token: randomSecret(), input }
}

const attemptKey = 'torotoro.order-attempt.v1'
const orderKey = 'torotoro.last-order.v1'
const canonicalSecret = /^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/

function readLocalValue(key: string, storage: 'sessionStorage' | 'localStorage') {
  try {
    return JSON.parse(window[storage].getItem(key) ?? 'null')
  } catch {
    return null
  }
}

export function readOrderAttempt(): OrderAttempt | null {
  const attempt = readLocalValue(attemptKey, 'sessionStorage')
  if (!attempt || typeof attempt.key !== 'string' || typeof attempt.token !== 'string' ||
      !canonicalSecret.test(attempt.key) || !canonicalSecret.test(attempt.token)) return null
  const input = attempt.input
  if (!input || !Array.isArray(input.items) || input.items.length === 0 || !input.items.every(
    (item: unknown) => !!item && typeof item === 'object' && 'dishId' in item && typeof item.dishId === 'string' &&
      'quantity' in item && typeof item.quantity === 'number' && Number.isSafeInteger(item.quantity) && item.quantity > 0,
  )) return null
  if (!['pickup', 'delivery'].includes(input.fulfillment) ||
      !['cash', 'card'].includes(input.paymentMethod) || (input.consent !== undefined && input.consent !== true) ||
      typeof input.phone !== 'string' || (input.name !== undefined && typeof input.name !== 'string') ||
      typeof input.quoteVersion !== 'string' || (input.address !== undefined && typeof input.address !== 'string') ||
      (input.scheduledFor !== undefined && typeof input.scheduledFor !== 'string') ||
      (input.consentVersion !== undefined && typeof input.consentVersion !== 'string')) return null
  return attempt
}

export function writeOrderAttempt(attempt: OrderAttempt | null) {
  try {
    if (attempt) window.sessionStorage.setItem(attemptKey, JSON.stringify(attempt))
    else window.sessionStorage.removeItem(attemptKey)
  } catch {
    // The in-memory attempt can still be retried in this tab.
  }
}

export function readSavedOrder(): SavedOrder | null {
  const saved = readLocalValue(orderKey, 'localStorage')
  if (!saved || typeof saved.token !== 'string' || !canonicalSecret.test(saved.token) ||
      !Number.isSafeInteger(saved.order?.number) ||
      saved.order.number < 1 || !['new', 'accepted', 'declined', 'paid'].includes(saved.order.status)) return null
  return saved
}

export function writeSavedOrder(saved: SavedOrder) {
  try {
    window.localStorage.setItem(orderKey, JSON.stringify(saved))
  } catch {
    // The current order is still accessible in this tab.
  }
}
