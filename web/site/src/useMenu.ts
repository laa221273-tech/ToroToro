import { useCallback, useEffect, useRef, useState } from 'react'
import type { Menu } from './catalog'

type MenuRequest = {
  menu: Menu | null
  state: 'loading' | 'ready' | 'error'
}

export function useMenu(active = true) {
  const [request, setRequest] = useState<MenuRequest>({ menu: null, state: 'loading' })
  const pending = useRef<AbortController | null>(null)

  const refreshMenu = useCallback(async () => {
    if (pending.current) return
    const controller = new AbortController()
    pending.current = controller
    setRequest((latest) => latest.menu ? latest : { menu: null, state: 'loading' })

    try {
      const response = await fetch('/api/v1/menu', { cache: 'no-store', signal: controller.signal })
      if (!response.ok) throw new Error('Failed to load menu')
      const menu: Menu = await response.json()
      if (!controller.signal.aborted) setRequest({ menu, state: 'ready' })
    } catch {
      if (!controller.signal.aborted) {
        setRequest((latest) => ({ ...latest, state: 'error' }))
      }
    } finally {
      if (pending.current === controller) pending.current = null
    }
  }, [])

  useEffect(() => {
    if (!active) return
    function refreshVisible() {
      if (document.visibilityState === 'visible') void refreshMenu()
    }

    void refreshMenu()
    window.addEventListener('focus', refreshVisible)
    window.addEventListener('pageshow', refreshVisible)
    document.addEventListener('visibilitychange', refreshVisible)
    const timer = window.setInterval(refreshVisible, 30_000)

    return () => {
      pending.current?.abort()
      pending.current = null
      window.removeEventListener('focus', refreshVisible)
      window.removeEventListener('pageshow', refreshVisible)
      document.removeEventListener('visibilitychange', refreshVisible)
      window.clearInterval(timer)
    }
  }, [active, refreshMenu])

  return { ...request, refreshMenu }
}
