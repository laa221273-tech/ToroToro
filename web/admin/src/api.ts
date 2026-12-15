export type AdminSession = {
  csrfToken: string
}

export type CategoryFields = {
  name: string
  sortOrder: number
  published: boolean
}

export type Category = CategoryFields & { id: string }

export type Photo = {
  id: string
  url: string
  thumbnailUrl: string
  sortOrder: number
}

export type DishFields = {
  categoryId: string
  name: string
  composition: string
  weightGrams: number | null
  quantity: number | null
  calories: number | null
  proteinGrams: number | null
  fatGrams: number | null
  carbohydrateGrams: number | null
  allergens: string[]
  tags: string[]
  priceKopecks: number
  discountPriceKopecks?: number | null
  sortOrder: number
  published: boolean
  available: boolean
}

export type Dish = DishFields & { id: string; photos: Photo[] }

export type Catalog = { categories: Category[]; dishes: Dish[] }

export type AdminOrder = {
  canAdjustCheckpointFee: boolean
  scheduledFor?: string
  deliveryMessage?: string
  number: number
  status: 'new' | 'accepted' | 'declined' | 'paid'
  createdAt: string
  paidAt?: string
  reason?: string
  fulfillment: 'delivery' | 'pickup'
  name: string
  phone: string
  address?: string
  paymentMethod: 'cash' | 'card'
  items: { dishId: string; name: string; quantity: number; lineTotalKopecks: number }[]
  subtotalKopecks: number
  deliveryKopecks: number
  totalKopecks: number
}

export type OrderArchive = {
  date: string
  orders: AdminOrder[]
  summary: {
    orderCount: number
    itemCount: number
    revenueKopecks: number
    paidDeliveries: number
    freeDeliveries: number
  }
}

export type Hours = { open: string; close: string } | null
export type Schedule = {
  weekly: Record<string, Hours>
  exceptions: Record<string, Hours>
  paused: boolean
  preordersEnabled: boolean
  preordersWhenClosed: boolean
  prepMinutes: number
  intervalMinutes: number
  orderWindow?: Hours
  intervalChange?: { from: string; minutes: number } | null
  contactPhone: string
}

export type DeliveryChange = { mode: 'waive' } | { mode: 'checkpoint'; deliveryKopecks: number; reason: string; consent: true }
export type ShiftReport = {
  date: string
  orders: AdminOrder[]
  summary: {
    orderCount: number
    orderedKopecks: number
    paidCount: number
    revenueKopecks: number
    averagePaidKopecks: number
    declinedCount: number
    popularDishes: { dishId: string; name: string; quantity: number }[]
  }
}
export type AuditEntry = { action: string; actor: string; at: string; orderNumber?: number; detail: string }

export type ContactRetentionReason = 'purpose_ended' | 'consent_withdrawn'
export type OrderContactRetention = {
  status: AdminOrder['status']
  reason?: ContactRetentionReason
  effectiveAt?: string
  eraseBy?: string
  erasedAt?: string
}

export type StorefrontContent = {
  message: string
  delivery: string
  contacts: string
  privacy: string
  terms: string
}

export type SellerProfile = {
  legalName: string
  ogrnip: string
  registeringAuthority: string
  registeredAddress: string
  appealEmail?: string
  appealPostalAddress?: string
  phone?: string
}

export type BannerFields = {
  title: string
  imageUrl: string
  linkUrl: string
  startsAt: string | null
  endsAt: string | null
  enabled: boolean
}

export type PartnerBanner = BannerFields & { id: string; impressions: number; clicks: number }
export type PromotionFields = { priceKopecks: number; startsAt: string; endsAt: string }
export type Promotion = PromotionFields & { itemId: string }

export class AdminApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly field?: string,
  ) {
    super(message)
  }
}

export function errorMessage(error: unknown): string {
  return error instanceof AdminApiError
    ? error.message
    : 'Не удалось связаться с сервером. Попробуйте ещё раз.'
}

async function request<T>(
  path: string,
  init: RequestInit = {},
  csrfToken?: string,
): Promise<T> {
  const headers = new Headers({ Accept: 'application/json' })
  if (typeof init.body === 'string') headers.set('Content-Type', 'application/json')
  if (csrfToken) headers.set('X-CSRF-Token', csrfToken)

  const response = await fetch(`/api/v1/admin${path}`, {
    credentials: 'same-origin',
    cache: 'no-store',
    ...init,
    headers,
  })

  if (!response.ok) {
    const error = await response.json().catch(() => null)
    throw new AdminApiError(
      typeof error?.message === 'string' ? error.message : 'Сервер отклонил запрос.',
      response.status,
      typeof error?.field === 'string' ? error.field : undefined,
    )
  }
  if (response.status === 204) return undefined as T
  return response.json()
}

export const adminApi = {
  orderContactRetention: (number: number, signal?: AbortSignal) =>
    request<OrderContactRetention>(`/orders/${number}/contact-retention`, { signal }),
  scheduleContactErasure: (number: number, reason: ContactRetentionReason, effectiveAt: string | undefined, token: string) =>
    request<OrderContactRetention>(`/orders/${number}/contact-retention`, {
      method: 'PUT', body: JSON.stringify({ reason, effectiveAt }),
    }, token),
  cancelContactErasure: (number: number, token: string) =>
    request<void>(`/orders/${number}/contact-retention`, { method: 'DELETE' }, token),
  eraseOrderContacts: (number: number, token: string) =>
    request<OrderContactRetention>(`/orders/${number}/contact-retention/erase`, { method: 'POST' }, token),
  sellerProfile: (signal: AbortSignal) => request<{ profile: SellerProfile | null }>('/storefront/seller', { signal }),
  saveSellerProfile: (profile: SellerProfile, token: string) => request<{ profile: SellerProfile }>('/storefront/seller', {
    method: 'PUT', body: JSON.stringify(profile),
  }, token),
  storefront: (signal: AbortSignal) => request<StorefrontContent>('/storefront', { signal }),
  saveStorefront: ({ contacts: _, ...content }: StorefrontContent, token: string) => request<StorefrontContent>('/storefront', {
    method: 'PUT', body: JSON.stringify(content),
  }, token),
  banners: (signal: AbortSignal) => request<{ banners: PartnerBanner[] }>('/storefront/banners', { signal }),
  saveBanner: (id: string | undefined, fields: BannerFields, token: string) => request<PartnerBanner>(
    id ? '/storefront/banners/' + encodeURIComponent(id) : '/storefront/banners',
    { method: id ? 'PUT' : 'POST', body: JSON.stringify(fields) }, token,
  ),
  removeBanner: (id: string, token: string) => request<void>('/storefront/banners/' + encodeURIComponent(id), {
    method: 'DELETE',
  }, token),
  promotions: (signal: AbortSignal) => request<{ promotions: Promotion[] }>('/storefront/promotions', { signal }),
  savePromotion: (id: string, fields: PromotionFields, token: string) => request<Promotion>(
    '/storefront/promotions/' + encodeURIComponent(id), { method: 'PUT', body: JSON.stringify(fields) }, token,
  ),
  removePromotion: (id: string, token: string) => request<void>('/storefront/promotions/' + encodeURIComponent(id), {
    method: 'DELETE',
  }, token),
  schedule: (signal: AbortSignal) => request<Schedule>('/operations/schedule', { signal }),
  saveSchedule: (schedule: Schedule, token: string) => request<Schedule>('/operations/schedule', {
    method: 'PUT', body: JSON.stringify(schedule),
  }, token),
  tariff: (signal: AbortSignal) => request<{ cityFeeKopecks: number }>('/delivery-tariff', { signal }),
  saveTariff: (cityFeeKopecks: number, token: string) => request<{ cityFeeKopecks: number }>('/delivery-tariff', {
    method: 'PUT', body: JSON.stringify({ cityFeeKopecks }),
  }, token),
  adjustDelivery: (number: number, change: DeliveryChange, token: string) => request<AdminOrder>(`/orders/${number}/delivery-fee`, {
    method: 'POST', body: JSON.stringify(change),
  }, token),
  report: (filters: URLSearchParams, signal: AbortSignal) => request<ShiftReport>('/orders/report?' + filters, { signal }),
  audit: (date: string, signal: AbortSignal) =>
    request<{ entries: AuditEntry[] }>('/orders/audit?date=' + encodeURIComponent(date), { signal }),
  session: (signal: AbortSignal) => request<AdminSession>('/session', { signal }),
  signIn: (login: string, password: string) =>
    request<AdminSession>('/session', {
      method: 'POST',
      body: JSON.stringify({ login, password }),
    }),
  signOut: (csrfToken: string) => request<void>('/session', { method: 'DELETE' }, csrfToken),
  catalog: (signal: AbortSignal) => request<Catalog>('/catalog', { signal }),
  orders: (signal: AbortSignal) => request<{ orders: AdminOrder[] }>('/orders', { signal }),
  orderArchive: (date: string, signal: AbortSignal) =>
    request<OrderArchive>(`/orders/archive?date=${encodeURIComponent(date)}`, { signal }),
  decideOrder: (number: number, decision: 'accept' | 'decline', csrfToken: string, reason?: string) =>
    request<AdminOrder>(`/orders/${number}/decision`, {
      method: 'POST',
      body: JSON.stringify({ decision, reason }),
    }, csrfToken),
  payOrder: (number: number, csrfToken: string) =>
    request<AdminOrder>(`/orders/${number}/payment`, { method: 'POST' }, csrfToken),
  saveCategory: (id: string | undefined, fields: CategoryFields, csrfToken: string) =>
    request<Category>(
      id ? `/categories/${encodeURIComponent(id)}` : '/categories',
      { method: id ? 'PUT' : 'POST', body: JSON.stringify(fields) },
      csrfToken,
    ),
  removeCategory: (id: string, csrfToken: string) =>
    request<void>(`/categories/${encodeURIComponent(id)}`, { method: 'DELETE' }, csrfToken),
  saveDish: (id: string | undefined, fields: DishFields, csrfToken: string) =>
    request<Dish>(
      id ? `/dishes/${encodeURIComponent(id)}` : '/dishes',
      { method: id ? 'PUT' : 'POST', body: JSON.stringify(fields) },
      csrfToken,
    ),
  removeDish: (id: string, csrfToken: string) =>
    request<void>(`/dishes/${encodeURIComponent(id)}`, { method: 'DELETE' }, csrfToken),
  setAvailability: (dishIds: string[], available: boolean, csrfToken: string) =>
    request<void>(
      '/dishes/availability',
      { method: 'PATCH', body: JSON.stringify({ dishIds, available }) },
      csrfToken,
    ),
  uploadPhoto: (dishId: string, photo: File, csrfToken: string) => {
    const body = new FormData()
    body.set('photo', photo)
    return request<Photo>(
      `/dishes/${encodeURIComponent(dishId)}/photos`,
      { method: 'POST', body },
      csrfToken,
    )
  },
  removePhoto: (dishId: string, photoId: string, csrfToken: string) =>
    request<void>(
      `/dishes/${encodeURIComponent(dishId)}/photos/${encodeURIComponent(photoId)}`,
      { method: 'DELETE' },
      csrfToken,
    ),
}
