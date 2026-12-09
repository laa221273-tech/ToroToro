import { useEffect, useMemo, useState } from 'react'
import type { CartItem, Menu } from './catalog'
import { getAvailability, OrderRequestError, readOrderAttempt, requestQuote, type Availability, type OrderQuote, type Selection } from './orders'

type Problem = { field?: string; message: string }

export function useOrderPlanning(cart: CartItem[], menu: Menu | null, active: boolean) {
  const [restored] = useState(() => readOrderAttempt()?.input)
  const [fulfillment, setFulfillment] = useState(restored?.fulfillment ?? 'pickup')
  const [address, setAddress] = useState(restored?.address ?? '')
  const [date, setDate] = useState(restored?.scheduledFor?.slice(0, 10) ?? '')
  const [slot, setSlot] = useState(restored?.scheduledFor ?? '')
  const [later, setLater] = useState(Boolean(restored?.scheduledFor))
  const [version, setVersion] = useState(0)
  const [availability, setAvailability] = useState<{ requestedDate: string; data?: Availability; error?: string }>()
  const [estimate, setEstimate] = useState<{ selection: Selection; quote?: OrderQuote; error?: Problem }>()
  const enabled = active && cart.length > 0

  useEffect(() => {
    if (!enabled) return
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    async function refresh() {
      try {
        const data = await getAvailability(date, controller.signal)
        if (!controller.signal.aborted) setAvailability({ requestedDate: date, data })
      } catch {
        if (!controller.signal.aborted) setAvailability({ requestedDate: date, error: 'Не удалось загрузить доступное время.' })
      } finally {
        if (!controller.signal.aborted) timer = setTimeout(refresh, 30_000)
      }
    }
    void refresh()
    return () => { controller.abort(); clearTimeout(timer) }
  }, [enabled, date, version])

  const availabilityState = availability?.requestedDate === date ? availability : undefined
  const schedule = availabilityState?.data
  const scheduled = Boolean(schedule?.preordersEnabled && (later || !schedule.acceptingNow))
  const scheduledFor = scheduled && schedule?.slots.includes(slot) ? slot : undefined
  const timeAvailable = scheduled ? Boolean(scheduledFor) : Boolean(schedule?.acceptingNow)
  const deliveryAddress = fulfillment === 'delivery' ? address.trim() : undefined
  const selection = useMemo<Selection>(() => ({
    fulfillment, items: cart,
    ...(deliveryAddress !== undefined ? { address: deliveryAddress } : {}),
    ...(scheduledFor ? { scheduledFor } : {}),
  }), [fulfillment, cart, deliveryAddress, scheduledFor])
  const ready = timeAvailable && enabled && deliveryAddress !== ''
  const current = ready && estimate?.selection === selection ? estimate : undefined

  useEffect(() => {
    if (!ready) return
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      try {
        const quote = await requestQuote(selection, controller.signal)
        if (!controller.signal.aborted) setEstimate({ selection, quote })
      } catch (error) {
        if (!controller.signal.aborted) setEstimate({
          selection, error: error instanceof OrderRequestError ? error : { message: 'Не удалось рассчитать стоимость. Проверьте подключение.' },
        })
      }
    }, 200)
    return () => { clearTimeout(timer); controller.abort() }
  }, [ready, selection, menu, version])

  function refresh() {
    setEstimate(undefined)
    setVersion((value) => value + 1)
  }

  return {
    fulfillment, setFulfillment, address, setAddress, date: date || schedule?.today || '', setDate,
    scheduled, setLater, scheduledFor, setSlot, schedule, availabilityError: availabilityState?.error,
    selection, quote: current?.quote, quoteError: current?.error, calculating: ready && !current,
    refresh,
  }
}

export type OrderPlanning = ReturnType<typeof useOrderPlanning>
