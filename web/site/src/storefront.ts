import { useEffect, useState } from 'react'

export const pickupAddress = 'Северск, Коммунистический проспект, 49Б'

export const pages = {
  menu: { path: '/', title: 'Меню' },
  delivery: { path: '/delivery', title: 'Доставка' },
  privacy: { path: '/privacy', title: 'Политика конфиденциальности' },
  terms: { path: '/terms', title: 'Условия заказа' },
} as const

export type Page = keyof typeof pages
export type View = Page | 'checkout' | 'order'

const privatePaths = { checkout: '/checkout', order: '/order' } as const

export function pathForView(view: View): string {
  return view === 'checkout' || view === 'order' ? privatePaths[view] : pages[view].path
}

export function viewForPath(path: string): View {
  const cleanPath = path.replace(/\/$/, '') || '/'
  if (cleanPath === privatePaths.checkout) return 'checkout'
  if (cleanPath === privatePaths.order) return 'order'
  if (cleanPath === '/contacts') return 'terms'
  return (Object.keys(pages) as Page[]).find((page) => pages[page].path === cleanPath) ?? 'menu'
}

type Banner = { title: string; imageUrl: string; linkUrl: string }
export type PartnerBanner = Banner & { id: string }
export type SellerProfile = {
  legalName: string
  ogrnip: string
  registeringAuthority: string
  registeredAddress: string
  appealEmail?: string
  appealPostalAddress?: string
  phone?: string
}
export type StorefrontContent = {
  message: string; delivery: string; privacy: string; terms: string;
  sellerProfile?: SellerProfile; banners: PartnerBanner[]
}

function usePublicData<T>(path: string, active: boolean, timeout: number) {
  const [data, setData] = useState<T | null>()

  useEffect(() => {
    if (!active) {
      setData(undefined)
      return
    }
    setData(undefined)
    let activeEffect = true
    let request: AbortController
    let refresh: number

    async function load() {
      request = new AbortController()
      const timer = window.setTimeout(() => request.abort(), timeout)
      try {
        const response = await fetch(path, {
          cache: 'no-store', credentials: 'omit', referrerPolicy: 'no-referrer', signal: request.signal,
        })
        const result: T | null = response.ok ? await response.json() : null
        if (activeEffect) setData(result)
      } catch {
        if (activeEffect) setData(null)
      } finally {
        window.clearTimeout(timer)
        if (activeEffect) refresh = window.setTimeout(load, 30_000)
      }
    }

    void load()
    return () => { activeEffect = false; request.abort(); window.clearTimeout(refresh) }
  }, [active, path, timeout])

  return data
}

export function useStorefrontContent(active: boolean) {
  return usePublicData<StorefrontContent>('/api/v1/storefront', active, 4_000)
}

export function useDeveloperAd() {
  return usePublicData<{ banner: Banner | null }>('/api/v1/ts-ad', true, 1_500)?.banner
}
