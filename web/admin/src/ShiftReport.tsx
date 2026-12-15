import { useEffect, useState } from 'react'
import { adminApi, AdminApiError, errorMessage, type AdminOrder, type AuditEntry, type ShiftReport as Report } from './api'
import { formatPrice } from './MenuEditors'

export const statusNames: Record<AdminOrder['status'], string> = {
  new: 'Новый', accepted: 'Ожидает оплаты', declined: 'Отклонён', paid: 'Оплачен',
}
const clock = new Intl.DateTimeFormat('ru-RU', { timeZone: 'Asia/Tomsk', hour: '2-digit', minute: '2-digit' })
const auditActions: Record<string, string> = {
  order_status: 'Статус заказа', menu_price: 'Цена блюда', city_tariff: 'Городской тариф',
  dish_delete: 'Удалено блюдо', category_delete: 'Удалена категория',
  waive: 'Бесплатная доставка', checkpoint: 'Согласованный тариф КПП',
  storefront_content: 'Сведения ресторана', storefront_banner: 'Партнёрский баннер', storefront_promotion: 'Акция на блюдо',
  contact_scheduled: 'Назначено удаление контактов', contact_schedule_cleared: 'Срок удаления контактов отменён',
  contact_erased_manual: 'Контакты удалены администратором', contact_erased_automatic: 'Контакты удалены автоматически',
}

export function ShiftReport({ initialDate, initialSearch = '', audit, onSessionExpired }: {
  initialDate: string; initialSearch?: string; audit: boolean; onSessionExpired: () => void
}) {
  const [date, setDate] = useState(initialDate)
  const [search, setSearch] = useState(initialSearch)
  const [status, setStatus] = useState('')
  const [fulfillment, setFulfillment] = useState('')
  const [report, setReport] = useState<Report>()
  const [entries, setEntries] = useState<AuditEntry[]>()
  const [problem, setProblem] = useState('')
  const [version, setVersion] = useState(0)
  const filters = new URLSearchParams({ date })
  if (search.trim()) filters.set('q', search.trim())
  if (status) filters.set('status', status)
  if (fulfillment) filters.set('fulfillment', fulfillment)
  const query = filters.toString()
  const searchable = Boolean(date || (!audit && search.trim()))

  useEffect(() => {
    setReport(undefined)
    setEntries(undefined)
    setProblem('')
    if (!searchable) return
    const request = new AbortController()
    const timer = setTimeout(async () => {
      try {
        if (audit) {
          const result = await adminApi.audit(date, request.signal)
          if (!request.signal.aborted) setEntries(result.entries)
        } else {
          const result = await adminApi.report(new URLSearchParams(query), request.signal)
          if (!request.signal.aborted) setReport(result)
        }
      } catch (error) {
        if (request.signal.aborted) return
        if (error instanceof AdminApiError && error.status === 401) onSessionExpired()
        else setProblem(errorMessage(error))
      }
    }, 150)
    return () => { clearTimeout(timer); request.abort() }
  }, [audit, date, query, searchable, onSessionExpired, version])

  return <section className="surface" aria-label={audit ? 'Журнал изменений' : 'Отчёт смены'}>
    <div className="surface-heading">
      <h2>{audit ? 'Журнал изменений' : !date && search.trim() ? 'По результатам поиска' : 'Отчёт смены'}</h2>
      <div className="section-switch">
        {audit && date && Boolean(entries?.length) && <a className="secondary-action"
          href={'/api/v1/admin/orders/audit?date=' + encodeURIComponent(date)} download={'audit-' + date + '.json'}>Скачать журнал</a>}
        <button type="button" className="secondary-action" onClick={() => setVersion(version + 1)}>Обновить</button>
      </div>
    </div>
    <div className="field-row">
      <label className="field">Дата по Томску<input type="date" value={date} onChange={(e) => setDate(e.target.value)} /></label>
      {!audit && <>
        <label className="field">Номер заказа или телефон<input type="search" value={search} onChange={(e) => setSearch(e.target.value)} /></label>
        {date && search.trim() && <button type="button" className="secondary-action" onClick={() => setDate('')}>За все даты</button>}
        <label className="field">Статус заказа<select value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="">Все статусы</option>
          {Object.entries(statusNames).map(([key, name]) => <option value={key} key={key}>{name}</option>)}
        </select></label>
        <label className="field">Получение<select value={fulfillment} onChange={(e) => setFulfillment(e.target.value)}>
          <option value="">Все способы</option><option value="delivery">Доставка</option><option value="pickup">Самовывоз</option>
        </select></label>
      </>}
    </div>
    {!searchable ? <p>{audit ? 'Выберите дату.' : 'Выберите дату или введите номер заказа либо телефон.'}</p> : problem ? <p role="alert" className="notice">{problem}</p>
      : !entries && !report && <p role="status">Загружаем данные…</p>}
    {audit && entries && (entries.length ? <ul className="shift-history">{entries.map((event, index) =>
      <li key={index}><time dateTime={event.at}>{clock.format(new Date(event.at))}</time>{' '}
        <strong>{event.actor}</strong>{' · '}{auditActions[event.action] ?? event.action}
        {event.orderNumber && ' · №' + event.orderNumber}{' · '}{event.detail}</li>)}</ul>
      : <p>За эту дату записей нет.</p>)}
    {!audit && report && <>
      <dl className="order-summary">
        <div><dt>Создано заказов</dt><dd>{report.summary.orderCount}</dd></div>
        <div><dt>Заказано на сумму</dt><dd>{formatPrice(report.summary.orderedKopecks)}</dd></div>
        <div><dt>Оплачено заказов</dt><dd>{report.summary.paidCount}</dd></div>
        <div><dt>Выручка</dt><dd>{formatPrice(report.summary.revenueKopecks)}</dd></div>
        <div><dt>Средний оплаченный чек</dt><dd>{formatPrice(report.summary.averagePaidKopecks)}</dd></div>
        <div><dt>Отказы</dt><dd>{report.summary.declinedCount}</dd></div>
      </dl>
      {report.summary.popularDishes.length > 0 && <><h3>Популярные блюда</h3>
        <ul>{report.summary.popularDishes.map((dish) => <li key={dish.dishId}>{dish.name} × {dish.quantity}</li>)}</ul></>}
      <a className="secondary-action" href={'/api/v1/admin/orders/report.csv?' + query} download>Скачать CSV</a>
      {report.orders.length ? <div className="report-scroll"><table className="report-table"><thead><tr>
        <th>Заказ</th><th>Телефон</th><th>Статус</th><th>Получение</th><th>Сумма</th>
      </tr></thead><tbody>{report.orders.map((order) => <tr key={order.number}>
        <td>№{order.number}</td><td>{order.phone}</td><td>{statusNames[order.status]}</td>
        <td>{order.fulfillment === 'pickup' ? 'Самовывоз' : 'Доставка'}</td><td>{formatPrice(order.totalKopecks)}</td>
      </tr>)}</tbody></table></div> : <p>Заказов по этим условиям нет.</p>}
    </>}
  </section>
}
