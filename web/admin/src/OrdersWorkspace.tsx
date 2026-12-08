import { useEffect, useRef, useState, type FormEvent } from 'react'
import { adminApi, AdminApiError, errorMessage, type AdminOrder, type OrderArchive } from './api'
import { formatPrice } from './MenuEditors'

const timeZone = 'Asia/Tomsk'
const orderClock = new Intl.DateTimeFormat('ru-RU', { timeZone, hour: '2-digit', minute: '2-digit' })
const orderDate = new Intl.DateTimeFormat('en', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' })
const pollInterval = 5_000

const statusNames: Record<AdminOrder['status'], string> = {
  new: 'Новый',
  accepted: 'Ожидает оплаты',
  declined: 'Отклонён',
  paid: 'Оплачен',
}

function todayInTomsk() {
  const parts = orderDate.formatToParts(new Date())
  return ['year', 'month', 'day'].map((part) => parts.find(({ type }) => type === part)?.value).join('-')
}

function isSessionExpired(error: unknown) {
  return error instanceof AdminApiError && error.status === 401
}

function playOrderChime(context: AudioContext) {
  if (context.state !== 'running') return
  const oscillator = context.createOscillator()
  const volume = context.createGain()
  const now = context.currentTime
  oscillator.frequency.value = 740
  volume.gain.setValueAtTime(0.13, now)
  volume.gain.exponentialRampToValueAtTime(0.001, now + 0.26)
  oscillator.connect(volume)
  volume.connect(context.destination)
  oscillator.onended = () => {
    oscillator.disconnect()
    volume.disconnect()
  }
  oscillator.start(now)
  oscillator.stop(now + 0.27)
}

type Props = {
  active: boolean
  csrfToken: string
  onSessionExpired: () => void
  onNewOrderCountChange: (count: number) => void
}

type OrderAction = 'accept' | 'decline' | 'pay'

export function OrdersWorkspace({ active, csrfToken, onSessionExpired, onNewOrderCountChange }: Props) {
  const [section, setSection] = useState<'queue' | 'archive'>('queue')
  const [orders, setOrders] = useState<AdminOrder[]>()
  const [date, setDate] = useState(todayInTomsk)
  const [archive, setArchive] = useState<{ date: string; data: OrderArchive }>()
  const [loadError, setLoadError] = useState<string>()
  const [archiveError, setArchiveError] = useState<string>()
  const [archiveVersion, setArchiveVersion] = useState(0)
  const [actionError, setActionError] = useState<string>()
  const [busyOrders, setBusyOrders] = useState(new Set<number>())
  const [message, setMessage] = useState('')
  const [soundEnabled, setSoundEnabled] = useState(false)
  const [enablingSound, setEnablingSound] = useState(false)
  const [soundError, setSoundError] = useState<string>()
  const audioContext = useRef<AudioContext>(null)
  const soundOn = useRef(false)
  const refreshQueue = useRef<() => void>(() => {})
  const previousNewOrders = useRef<Set<number> | null>(null)

  useEffect(() => {
    let request: AbortController | undefined
    let timer: ReturnType<typeof setTimeout> | undefined

    async function poll() {
      clearTimeout(timer)
      request?.abort()
      const current = new AbortController()
      request = current
      try {
        const { orders: nextOrders } = await adminApi.orders(current.signal)
        if (current.signal.aborted) return
        const newNumbers = new Set(nextOrders.filter(({ status }) => status === 'new').map(({ number }) => number))
        const previous = previousNewOrders.current
        previousNewOrders.current = newNumbers
        onNewOrderCountChange(newNumbers.size)
        setOrders(nextOrders)
        setLoadError(undefined)
        if (soundOn.current && audioContext.current && previous && [...newNumbers].some((number) => !previous.has(number))) {
          try {
            playOrderChime(audioContext.current)
          } catch {
            soundOn.current = false
            setSoundEnabled(false)
            setSoundError('Звук недоступен. Новые заказы отмечаются в очереди.')
          }
        }
      } catch (error) {
        if (current.signal.aborted) return
        if (isSessionExpired(error)) onSessionExpired()
        else setLoadError(errorMessage(error))
      } finally {
        if (!current.signal.aborted) timer = setTimeout(poll, pollInterval)
      }
    }

    refreshQueue.current = () => { void poll() }
    refreshQueue.current()
    return () => {
      request?.abort()
      clearTimeout(timer)
      refreshQueue.current = () => {}
    }
  }, [onNewOrderCountChange, onSessionExpired])

  useEffect(() => {
    if (!active || section !== 'archive' || !date) return
    const request = new AbortController()
    adminApi.orderArchive(date, request.signal).then((data) => {
      if (!request.signal.aborted) {
        setArchive({ date, data })
        setArchiveError(undefined)
      }
    }).catch((error: unknown) => {
      if (request.signal.aborted) return
      if (isSessionExpired(error)) onSessionExpired()
      else setArchiveError(errorMessage(error))
    })
    return () => request.abort()
  }, [active, section, date, archiveVersion, onSessionExpired])

  useEffect(() => () => {
    const context = audioContext.current
    audioContext.current = null
    soundOn.current = false
    if (context) void context.close().catch(() => {})
  }, [])

  async function toggleSound() {
    setSoundError(undefined)
    if (soundOn.current) {
      soundOn.current = false
      setSoundEnabled(false)
      return
    }
    setEnablingSound(true)
    try {
      const context = audioContext.current ?? new AudioContext()
      audioContext.current = context
      await context.resume()
      if (audioContext.current !== context) return
      soundOn.current = true
      setSoundEnabled(true)
      playOrderChime(context)
    } catch {
      soundOn.current = false
      setSoundEnabled(false)
      setSoundError('Звук недоступен. Новые заказы отмечаются в очереди.')
    } finally {
      setEnablingSound(false)
    }
  }

  async function changeOrder(order: AdminOrder, action: OrderAction, reason?: string) {
    const { number } = order
    setBusyOrders((current) => new Set(current).add(number))
    setActionError(undefined)
    setMessage('')
    try {
      const updated = action === 'pay'
        ? await adminApi.payOrder(number, csrfToken)
        : await adminApi.decideOrder(number, action, csrfToken, reason)
      setOrders((current) => current?.flatMap((entry) => {
        if (entry.number !== number) return [entry]
        return updated.status === 'accepted' ? [updated] : []
      }))
      setArchiveVersion((current) => current + 1)
      setMessage(action === 'pay' ? `Оплата заказа №${number} зафиксирована.` :
        action === 'accept' ? `Заказ №${number} подтверждён.` : `Заказ №${number} отклонён.`)
    } catch (error) {
      if (isSessionExpired(error)) onSessionExpired()
      else setActionError(errorMessage(error))
    } finally {
      refreshQueue.current()
      setBusyOrders((current) => {
        const next = new Set(current)
        next.delete(number)
        return next
      })
    }
  }

  if (!active) return null

  const visibleArchive = archive?.date === date ? archive.data : undefined
  return (
    <main className="workspace">
      <div className="workspace-title">
        <h1>Заказы</h1>
        <nav className="section-switch" aria-label="Разделы заказов">
          <button type="button" aria-pressed={section === 'queue'} onClick={() => setSection('queue')}>Очередь</button>
          <button type="button" aria-pressed={section === 'archive'} onClick={() => {
            setArchiveError(undefined)
            setSection('archive')
          }}>Архив</button>
        </nav>
      </div>

      {message && <p className="workspace-notice success" role="status">{message}</p>}
      {actionError && <p className="workspace-notice notice" role="alert">{actionError}</p>}
      {section === 'queue' ? (
        <section className="surface" aria-label="Активные заказы">
          <div className="surface-heading order-list-heading">
            <h2>Очередь заказов</h2>
            <button type="button" className="secondary-action" disabled={enablingSound} aria-pressed={soundEnabled} onClick={toggleSound}>
              {soundEnabled ? 'Выключить звук' : 'Включить звук'}
            </button>
          </div>
          {soundError && <p className="notice" role="status">{soundError}</p>}
          {loadError && (
            <div className="order-connection" role="status">
              <p>{loadError}</p>
              <button type="button" className="secondary-action" onClick={() => refreshQueue.current()}>Обновить</button>
            </div>
          )}
          {!orders && !loadError && <p role="status">Загружаем заказы…</p>}
          {orders?.length === 0 && <p className="muted">Активных заказов нет.</p>}
          <div className="order-cards">
            {orders?.map((order) => (
              <OrderCard key={order.number} order={order} busy={busyOrders.has(order.number)} onAction={changeOrder} />
            ))}
          </div>
        </section>
      ) : (
        <section className="surface" aria-label="Суточный архив">
          <div className="surface-heading order-list-heading">
            <h2>Суточный архив</h2>
            <label className="field order-date">
              <span>Дата оплаты по Томску</span>
              <input type="date" value={date} onChange={(event) => {
                setArchiveError(undefined)
                setDate(event.target.value)
              }} />
            </label>
          </div>
          {!date && <p role="status">Выберите дату оплаты.</p>}
          {archiveError && (
            <div className="order-connection" role="status">
              <p>{archiveError}</p>
              <button type="button" className="secondary-action" onClick={() => {
                setArchiveError(undefined)
                setArchiveVersion((current) => current + 1)
              }}>Повторить</button>
            </div>
          )}
          {date && !visibleArchive && !archiveError && <p role="status">Загружаем архив…</p>}
          {visibleArchive && <ArchiveContents archive={visibleArchive} />}
        </section>
      )}
    </main>
  )
}

function ArchiveContents({ archive }: { archive: OrderArchive }) {
  const { summary, orders } = archive
  return (
    <>
      <dl className="order-summary">
        <div><dt>Выручка</dt><dd>{formatPrice(summary.revenueKopecks)}</dd></div>
        <div><dt>Заказы</dt><dd>{summary.orderCount}</dd></div>
        <div><dt>Блюда</dt><dd>{summary.itemCount}</dd></div>
        <div><dt>Платные доставки</dt><dd>{summary.paidDeliveries}</dd></div>
        <div><dt>Бесплатные доставки</dt><dd>{summary.freeDeliveries}</dd></div>
      </dl>
      {orders.length === 0 && <p className="muted">За этот день оплат нет.</p>}
      <div className="order-cards">
        {orders.map((order) => <OrderCard key={order.number} order={order} />)}
      </div>
    </>
  )
}

function OrderCard({ order, busy = false, onAction }: {
  order: AdminOrder
  busy?: boolean
  onAction?: (order: AdminOrder, action: OrderAction, reason?: string) => Promise<void>
}) {
  const [declining, setDeclining] = useState(false)
  const [reason, setReason] = useState('')

  function decline(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (reason.trim()) void onAction?.(order, 'decline', reason.trim())
  }

  return (
    <article className={`order-card${order.status === 'new' ? ' order-card-new' : ''}`} aria-labelledby={`order-title-${order.number}`}>
      <div className="order-card-heading">
        <h3 id={`order-title-${order.number}`}>Заказ №{order.number}</h3>
        <span className={`order-status order-status-${order.status}`}>{statusNames[order.status]}</span>
      </div>
      <p className="order-meta">
        {order.fulfillment === 'delivery' ? 'Доставка' : 'Самовывоз'}
        <span aria-hidden="true">·</span>
        {order.paidAt ? 'Оплата ' : 'Создан '}
        <time dateTime={order.paidAt ?? order.createdAt}>{orderClock.format(new Date(order.paidAt ?? order.createdAt))}</time>
      </p>
      <p className="order-contact">{order.name} <a href={`tel:${order.phone}`}>{order.phone}</a></p>
      {order.address && <p className="order-address">{order.address}</p>}
      <ul className="order-items">
        {order.items.map((item) => (
          <li key={item.dishId}>
            <span>{item.name} × {item.quantity}</span><span>{formatPrice(item.lineTotalKopecks)}</span>
          </li>
        ))}
      </ul>
      <div className="order-totals">
        {order.fulfillment === 'delivery' && <span>Доставка {formatPrice(order.deliveryKopecks)}</span>}
        <span>{order.paymentMethod === 'cash' ? 'Наличными' : 'Картой'} при получении</span>
        <strong>Итого {formatPrice(order.totalKopecks)}</strong>
      </div>
      {onAction && order.status === 'new' && (declining ? (
        <form className="order-decline" onSubmit={decline}>
          <label className="field">
            <span>Причина отказа</span>
            <textarea value={reason} onChange={(event) => setReason(event.target.value)} maxLength={500} required autoFocus disabled={busy} />
          </label>
          <div className="order-actions">
            <button className="secondary-action" type="button" disabled={busy} onClick={() => setDeclining(false)}>Отмена</button>
            <button className="primary-action" type="submit" disabled={busy || !reason.trim()}>Отклонить заказ</button>
          </div>
        </form>
      ) : (
        <div className="order-actions">
          <button className="primary-action" type="button" disabled={busy} onClick={() => { void onAction(order, 'accept') }}>Подтвердить</button>
          <button className="secondary-action" type="button" disabled={busy} onClick={() => setDeclining(true)}>Отказать</button>
        </div>
      ))}
      {onAction && order.status === 'accepted' && (
        <button className="primary-action" type="button" disabled={busy} onClick={() => { void onAction(order, 'pay') }}>Отметить оплату</button>
      )}
    </article>
  )
}
