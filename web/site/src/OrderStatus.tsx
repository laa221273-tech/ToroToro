import { useEffect, useRef, useState } from 'react'
import { type SavedOrder, fetchOrderStatus, readSavedOrder, writeSavedOrder } from './orders'
import { formatPrice } from './catalog'

const statusLabels = {
  new: 'Ждём подтверждения ресторана',
  accepted: 'Заказ принят',
  declined: 'Заказ отклонён',
  paid: 'Заказ оплачен',
}

export function OrderStatusView({ saved, onBack }: { saved: SavedOrder; onBack: () => void }) {
  const [order, setOrder] = useState(saved.order)
  const [unreachable, setUnreachable] = useState(false)
  const title = useRef<HTMLHeadingElement>(null)

  useEffect(() => {
    title.current?.focus()
    let pending: AbortController | null = null
    let finished = false

    async function refresh() {
      if (pending || finished || document.visibilityState === 'hidden') return
      const controller = new AbortController()
      pending = controller
      try {
        const current = await fetchOrderStatus(saved, controller.signal)
        if (controller.signal.aborted) return
        setOrder(current)
        setUnreachable(false)
        if (readSavedOrder()?.order.number === current.number) {
          writeSavedOrder({ order: current, token: saved.token })
        }
        finished = current.status === 'declined' || current.status === 'paid'
      } catch {
        if (!controller.signal.aborted) setUnreachable(true)
      } finally {
        pending = null
      }
    }

    void refresh()
    const timer = window.setInterval(refresh, 8_000)
    window.addEventListener('online', refresh)
    document.addEventListener('visibilitychange', refresh)
    return () => {
      pending?.abort()
      window.clearInterval(timer)
      window.removeEventListener('online', refresh)
      document.removeEventListener('visibilitychange', refresh)
    }
  }, [saved])

  return (
    <section className="order-panel" aria-labelledby="order-status-title">
      <h1 id="order-status-title" ref={title} tabIndex={-1}>Заказ №{order.number}</h1>
      <div className="order-status" role="status">
        <p><strong>{statusLabels[order.status]}</strong></p>
        {order.status === 'accepted' && <p>Оплатите заказ при получении.</p>}
        {order.status === 'declined' && order.reason && <p>{order.reason}</p>}
        {order.scheduledFor && <p>Получение: {new Date(order.scheduledFor).toLocaleString('ru-RU', { timeZone: 'Asia/Tomsk', dateStyle: 'short', timeStyle: 'short' })} по Томску</p>}
        {order.deliveryMessage && <p>{order.deliveryMessage}</p>}
        {order.deliveryKopecks !== undefined && <p>Доставка: {formatPrice(order.deliveryKopecks)}</p>}
        {order.totalKopecks !== undefined && <p>Итого: {formatPrice(order.totalKopecks)}</p>}
        {unreachable && <p>Не удалось обновить статус. Повторим при восстановлении связи.</p>}
      </div>
      <button type="button" className="secondary-button" onClick={onBack}>Вернуться в меню</button>
    </section>
  )
}
