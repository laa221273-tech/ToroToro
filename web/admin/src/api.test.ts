import { afterEach, describe, expect, it, vi } from 'vitest'
import { adminApi } from './api'

afterEach(() => vi.unstubAllGlobals())

describe('admin catalog requests', () => {
  it.each([
    ['categories', adminApi.removeCategory],
    ['dishes', adminApi.removeDish],
  ] as const)('deletes one entry from %s with the session CSRF token', async (collection, remove) => {
    const fetch = vi.fn(async (_url: string, _request: RequestInit) => new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetch)

    await expect(remove('item/1', 'session-token')).resolves.toBeUndefined()
    const [[url, request]] = fetch.mock.calls
    expect(url).toBe(`/api/v1/admin/${collection}/item%2F1`)
    expect(request.method).toBe('DELETE')
    expect(new Headers(request.headers).get('X-CSRF-Token')).toBe('session-token')
    expect(request.body).toBeUndefined()
  })

  it('preserves the reason why a category cannot be deleted', async () => {
    const message = 'Сначала перенесите или удалите блюда этой категории.'
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({
      message, code: 'category_not_empty',
    }, { status: 409 })))

    await expect(adminApi.removeCategory('category-1', 'session-token'))
      .rejects.toMatchObject({ status: 409, message })
  })

  it('uploads photos as multipart with the session CSRF token', async () => {
    const photo = new File(['image'], 'dish.png', { type: 'image/png' })
    const uploaded = { id: 'photo-1', url: '/photo.png', thumbnailUrl: '/thumbnail.png', sortOrder: 0 }
    const fetch = vi.fn(async (_url: string, request: RequestInit) => {
      expect(request.method).toBe('POST')
      expect(new Headers(request.headers).get('X-CSRF-Token')).toBe('session-token')
      expect(new Headers(request.headers).get('Content-Type')).toBeNull()
      expect((request.body as FormData).get('photo')).toBe(photo)
      return Response.json(uploaded, { status: 201 })
    })
    vi.stubGlobal('fetch', fetch)

    await expect(adminApi.uploadPhoto('dish-1', photo, 'session-token')).resolves.toEqual(uploaded)
    expect(fetch.mock.calls[0][0]).toBe('/api/v1/admin/dishes/dish-1/photos')
  })

  it('preserves field validation errors from the server', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({
      message: 'Цена должна быть неотрицательной.',
      field: 'priceKopecks',
    }, { status: 422 })))

    await expect(adminApi.saveDish('dish-1', {
      categoryId: 'category-1',
      name: 'Пробное блюдо',
      composition: '',
      priceKopecks: -10,
      weightGrams: null,
      quantity: null,
      calories: null,
      proteinGrams: null,
      fatGrams: null,
      carbohydrateGrams: null,
      allergens: [],
      tags: [],
      sortOrder: 0,
      available: true,
      published: false,
    }, 'session-token')).rejects.toMatchObject({
      status: 422,
      field: 'priceKopecks',
      message: 'Цена должна быть неотрицательной.',
    })
  })

  it('sends one change for all selected dishes', async () => {
    const fetch = vi.fn(async (_url: string, request: RequestInit) => {
      expect(request.method).toBe('PATCH')
      expect(JSON.parse(String(request.body))).toEqual({ dishIds: ['dish-1', 'dish-2'], available: false })
      expect(new Headers(request.headers).get('X-CSRF-Token')).toBe('session-token')
      return new Response(null, { status: 204 })
    })
    vi.stubGlobal('fetch', fetch)

    await expect(adminApi.setAvailability(['dish-1', 'dish-2'], false, 'session-token')).resolves.toBeUndefined()
    expect(fetch.mock.calls[0][0]).toBe('/api/v1/admin/dishes/availability')
  })
})

describe('admin order requests', () => {
  it('sends the decline reason and payment through separate protected actions', async () => {
    const fetch = vi.fn(async (_url: string, _request: RequestInit) => Response.json({ number: 42 }))
    vi.stubGlobal('fetch', fetch)

    await adminApi.decideOrder(42, 'decline', 'session-token', 'Позиция закончилась')
    await adminApi.payOrder(42, 'session-token')

    const [[decisionUrl, decision], [paymentUrl, payment]] = fetch.mock.calls
    expect(decisionUrl).toBe('/api/v1/admin/orders/42/decision')
    expect(decision.method).toBe('POST')
    expect(JSON.parse(String(decision.body))).toEqual({ decision: 'decline', reason: 'Позиция закончилась' })
    expect(paymentUrl).toBe('/api/v1/admin/orders/42/payment')
    expect(payment.method).toBe('POST')
    expect(payment.body).toBeUndefined()
    for (const action of [decision, payment]) {
      expect(new Headers(action.headers).get('X-CSRF-Token')).toBe('session-token')
    }
  })

  it('requests the selected archive date without caching customer data', async () => {
    const fetch = vi.fn(async (_url: string, _request: RequestInit) => Response.json({ date: '2026-03-16', orders: [] }))
    vi.stubGlobal('fetch', fetch)
    const controller = new AbortController()

    await adminApi.orderArchive('2026-03-16', controller.signal)

    expect(fetch).toHaveBeenCalledWith('/api/v1/admin/orders/archive?date=2026-03-16', expect.objectContaining({
      credentials: 'same-origin', cache: 'no-store', signal: controller.signal,
    }))
  })
})
