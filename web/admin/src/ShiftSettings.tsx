import { useEffect, useState, type FormEvent } from 'react'
import { AdminApiError, adminApi, errorMessage, type Hours, type Schedule } from './api'
import { decimalPrice, priceInKopecks } from './MenuEditors'

const days = ['Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота', 'Воскресенье']

type Props = { csrfToken: string; onSessionExpired: () => void }

function HoursEditor({ name, hours, onChange }: { name: string; hours: Hours; onChange: (value: Hours) => void }) {
  return <fieldset className="hours-row">
    <legend>{name}</legend>
    <label className="check-field"><input type="checkbox" checked={hours !== null}
      onChange={(e) => onChange(e.target.checked ? { open: '14:00', close: '23:00' } : null)} />Рабочий день</label>
    {hours && <>
      <label className="field">Начало
        <input type="time" value={hours.open} required onChange={(e) => onChange({ ...hours, open: e.target.value })} />
      </label>
      <label className="field">Окончание
        <input type="time" value={hours.close === '24:00' ? '00:00' : hours.close} required
          onChange={(e) => onChange({ ...hours, close: e.target.value === '00:00' ? '24:00' : e.target.value })} />
      </label>
    </>}
  </fieldset>
}

export function ShiftSettings({ csrfToken, onSessionExpired }: Props) {
  const [schedule, setSchedule] = useState<Schedule>()
  const [cityFee, setCityFee] = useState('')
  const [exceptionDate, setExceptionDate] = useState('')
  const [version, setVersion] = useState(0)
  const [message, setMessage] = useState('')
  const [problem, setProblem] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    const request = new AbortController()
    Promise.all([adminApi.schedule(request.signal), adminApi.tariff(request.signal)]).then(([data, tariff]) => {
      if (request.signal.aborted) return
      setSchedule(data)
      setCityFee(decimalPrice(tariff.cityFeeKopecks))
      setProblem('')
    }).catch((error: unknown) => {
      if (request.signal.aborted) return
      if (error instanceof AdminApiError && error.status === 401) onSessionExpired()
      else setProblem(errorMessage(error))
    })
    return () => request.abort()
  }, [onSessionExpired, version])

  async function save(event: FormEvent<HTMLFormElement>, section: 'schedule' | 'tariff') {
    event.preventDefault()
    if (!schedule || busy) return
    setProblem('')
    setMessage('')
    const fee = priceInKopecks(cityFee)
    if (section === 'tariff' && (fee === undefined || fee < 0)) {
      setProblem('Введите стоимость доставки в рублях.')
      return
    }
    setBusy(true)
    try {
      if (section === 'schedule') {
        setSchedule(await adminApi.saveSchedule(schedule, csrfToken))
        setMessage('Условия приёма заказов сохранены.')
      } else if (fee !== undefined) {
        const saved = await adminApi.saveTariff(fee, csrfToken)
        setCityFee(decimalPrice(saved.cityFeeKopecks))
        setMessage('Городской тариф сохранён.')
      }
    } catch (error) {
      if (error instanceof AdminApiError && error.status === 401) onSessionExpired()
      else setProblem(errorMessage(error))
    } finally { setBusy(false) }
  }

  function update<K extends keyof Schedule>(key: K, value: Schedule[K]) {
    setSchedule((current) => current && ({ ...current, [key]: value }))
    setMessage('')
  }

  const orderWindow = schedule?.orderWindow
  const intervalChange = schedule?.intervalChange

  return <main className="workspace">
    <div className="workspace-title"><h1>Настройки смены</h1></div>
    {problem && <p className="notice" role="alert">{problem}</p>}
    {message && <p className="success" role="status">{message}</p>}
    {!schedule && (problem
      ? <button className="secondary-action" onClick={() => setVersion(version + 1)}>Повторить загрузку</button>
      : <p role="status">Загружаем настройки…</p>)}
    {schedule && <>
      <form className="surface editor-form" onSubmit={(e) => void save(e, 'schedule')}>
        <fieldset className="shift-fieldset" disabled={busy}>
          <legend>Приём заказов</legend>
          <label className="check-field"><input type="checkbox" checked={schedule.paused} onChange={(e) => update('paused', e.target.checked)} />Приостановить приём</label>
          {orderWindow && <div className="field-row">
            <label className="field">Приём заказов с, по Томску
              <input type="time" required value={orderWindow.open}
                onChange={(e) => update('orderWindow', { ...orderWindow, open: e.target.value })} />
            </label>
            <label className="field">Приём заказов до, по Томску
              <input type="time" required value={orderWindow.close === '24:00' ? '00:00' : orderWindow.close}
                onChange={(e) => update('orderWindow', { ...orderWindow, close: e.target.value === '00:00' ? '24:00' : e.target.value })} />
            </label>
          </div>}
          <label className="check-field"><input type="checkbox" checked={schedule.preordersEnabled} onChange={(e) => update('preordersEnabled', e.target.checked)} />Разрешить предзаказы</label>
          <label className="check-field"><input type="checkbox" checked={schedule.preordersWhenClosed} disabled={!schedule.preordersEnabled}
            onChange={(e) => update('preordersWhenClosed', e.target.checked)} />
            {orderWindow ? 'Принимать предзаказы на следующие дни в выходной или после окончания выдачи' : 'Принимать предзаказы вне рабочих часов'}
          </label>
          <div className="field-row">
            <label className="field">Приготовление, мин
              <input type="number" step={1} min={0} max={1440} required value={schedule.prepMinutes} onChange={(e) => update('prepMinutes', Number(e.target.value))} />
            </label>
            <label className="field">{intervalChange ? 'Шаг до смены интервала, мин' : 'Шаг интервалов, мин'}
              <input type="number" step={1} min={1} max={1440} required value={schedule.intervalMinutes} onChange={(e) => update('intervalMinutes', Number(e.target.value))} />
            </label>
            <label className="field">Телефон ресторана
              <input type="tel" value={schedule.contactPhone} required onChange={(e) => update('contactPhone', e.target.value)} />
            </label>
          </div>
          {intervalChange && <div className="field-row">
            <label className="field">Время смены интервала, по Томску
              <input type="time" required value={intervalChange.from}
                onChange={(e) => update('intervalChange', { ...intervalChange, from: e.target.value })} />
            </label>
            <label className="field">Шаг после смены интервала, мин
              <input type="number" step={1} min={1} max={1440} required value={intervalChange.minutes}
                onChange={(e) => update('intervalChange', { ...intervalChange, minutes: Number(e.target.value) })} />
            </label>
          </div>}
          <h2>{orderWindow ? 'Часы получения заказов по Томску' : 'Рабочие часы по Томску'}</h2>
          {days.map((day, i) => <HoursEditor key={day} name={day} hours={schedule.weekly[i + 1] ?? null}
            onChange={(hours) => update('weekly', { ...schedule.weekly, [i + 1]: hours })} />)}
          <h2>Исключения по датам</h2>
          {Object.entries(schedule.exceptions).sort(([a], [b]) => a.localeCompare(b)).map(([date, hours]) =>
            <div className="shift-exception" key={date}>
              <HoursEditor name={date} hours={hours} onChange={(next) => update('exceptions', { ...schedule.exceptions, [date]: next })} />
              <button type="button" className="secondary-action" aria-label={'Удалить исключение ' + date} onClick={() => {
                const next = { ...schedule.exceptions }
                delete next[date]
                update('exceptions', next)
              }}>Удалить</button>
            </div>)}
          <div className="field-row">
            <label className="field">Дата исключения
              <input type="date" value={exceptionDate} onChange={(e) => setExceptionDate(e.target.value)} />
            </label>
            <button type="button" className="secondary-action" disabled={!exceptionDate || Object.hasOwn(schedule.exceptions, exceptionDate)}
              onClick={() => { update('exceptions', { ...schedule.exceptions, [exceptionDate]: null }); setExceptionDate('') }}>Добавить исключение</button>
          </div>
        </fieldset>
        <button type="submit" className="primary-action" disabled={busy}>Сохранить настройки смены</button>
      </form>
      <form className="surface editor-form" onSubmit={(e) => void save(e, 'tariff')}>
        <h2>Доставка</h2>
        <label className="field">Тариф по обычному городскому адресу, ₽
          <input required inputMode="decimal" value={cityFee} disabled={busy} onChange={(e) => { setCityFee(e.target.value); setMessage('') }} />
        </label>
        <p>До 1 000 ₽ после скидок доставка в Иглаково и на любой КПП стоит 200 ₽. От 1 000 ₽ включительно доставка бесплатна по всему Северску.</p>
        <button type="submit" className="primary-action" disabled={busy}>Сохранить тариф</button>
      </form>
    </>}
  </main>
}
