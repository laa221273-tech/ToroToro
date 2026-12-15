import { useState, type FormEvent } from 'react'
import { AdminApiError, adminApi, errorMessage, type ContactRetentionReason, type OrderContactRetention } from './api'

const tomsk = { timeZone: 'Asia/Tomsk', dateStyle: 'medium', timeStyle: 'short' } as const
const clock = new Intl.DateTimeFormat('ru-RU', tomsk)
const inputClock = new Intl.DateTimeFormat('sv-SE', { ...tomsk, dateStyle: 'short' })
const reasons: Record<ContactRetentionReason, string> = {
  purpose_ended: 'Цель обработки достигнута',
  consent_withdrawn: 'Гость отозвал согласие',
}

function displayTime(value: string) {
  return clock.format(new Date(value))
}

export function ContactRetention({ initialOrder, csrfToken, onSessionExpired }: {
  initialOrder?: number; csrfToken: string; onSessionExpired: () => void
}) {
  const [search, setSearch] = useState(initialOrder?.toString() ?? '')
  const [current, setCurrent] = useState<{ number: number; retention: OrderContactRetention }>()
  const [problem, setProblem] = useState('')
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)

  async function run(change: () => Promise<void>, success = '') {
    setBusy(true)
    setProblem('')
    setMessage('')
    try {
      await change()
      setMessage(success)
    } catch (error) {
      if (error instanceof AdminApiError && error.status === 401) onSessionExpired()
      else setProblem(errorMessage(error))
    } finally { setBusy(false) }
  }

  function find(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const number = Number(search.trim())
    if (!Number.isSafeInteger(number) || number < 1) {
      setProblem('Введите номер заказа.')
      return
    }
    setCurrent(undefined)
    void run(async () => setCurrent({ number, retention: await adminApi.orderContactRetention(number) }))
  }

  function schedule(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!current) return
    const fields = new FormData(event.currentTarget)
    const reason = fields.get('reason') as ContactRetentionReason
    const time = String(fields.get('effectiveAt') ?? '')
    const effectiveAt = time ? new Date(time + '+07:00') : undefined
    if (effectiveAt && !Number.isFinite(effectiveAt.getTime())) {
      setProblem('Укажите дату и время события.')
      return
    }
    const { number } = current
    void run(async () => {
      const retention = await adminApi.scheduleContactErasure(number, reason, effectiveAt?.toISOString(), csrfToken)
      setCurrent({ number, retention })
    }, 'Срок удаления сохранён.')
  }

  function erase() {
    if (!current) return
    const { number } = current
    if (!window.confirm(`Удалить контактные данные из заказа №${number}? Восстановить контакты в карточке будет нельзя.`)) return
    void run(async () => {
      const retention = await adminApi.eraseOrderContacts(number, csrfToken)
      setCurrent({ number, retention })
    }, 'Контакты удалены.')
  }

  function cancel() {
    if (!current) return
    const { number } = current
    void run(async () => {
      await adminApi.cancelContactErasure(number, csrfToken)
      setCurrent({ number, retention: await adminApi.orderContactRetention(number) })
    }, 'Плановое удаление отменено.')
  }

  const retention = current?.retention
  return <section className="surface" aria-labelledby="retention-title">
    <h2 id="retention-title">Хранение контактов</h2>
    <form className="editor-form" onSubmit={find}>
      <label className="field order-date">Номер заказа
        <input value={search} inputMode="numeric" pattern="[0-9]+" required disabled={busy}
          onChange={(event) => setSearch(event.currentTarget.value)} />
      </label>
      <button className="primary-action" type="submit" disabled={busy}>Найти заказ</button>
    </form>
    {problem && <p className="notice" role="alert">{problem}</p>}
    {message && <p className="success" role="status">{message}</p>}
    {current && retention && <div className="editor-section">
      <h3>Заказ №{current.number}</h3>
      {retention.erasedAt ? <p>Контакты удалены {displayTime(retention.erasedAt)} по Томску.</p>
        : retention.eraseBy ? <>
          <p>Причина — {retention.reason ? reasons[retention.reason] : 'окончание хранения'}. Удаление запланировано до {displayTime(retention.eraseBy)} по Томску.</p>
          <div className="bulk-actions">
            <button type="button" className="primary-action" disabled={busy} onClick={erase}>Удалить контакты сейчас</button>
            <button type="button" className="secondary-action" disabled={busy} onClick={cancel}>Отменить срок при наличии основания хранить</button>
          </div>
        </> : retention.status === 'new' || retention.status === 'accepted'
          ? <p>Срок удаления можно установить после закрытия заказа.</p>
          : <form className="editor-form" onSubmit={schedule}>
            <label className="field">Причина окончания хранения
              <select name="reason" disabled={busy} defaultValue="purpose_ended">
                {Object.entries(reasons).map(([reason, name]) => <option value={reason} key={reason}>{name}</option>)}
              </select>
            </label>
            <label className="field">Дата и время события по Томску
              <input name="effectiveAt" type="datetime-local" max={inputClock.format(new Date()).replace(' ', 'T')}
                aria-describedby="retention-time-help" disabled={busy} />
            </label>
            <p id="retention-time-help" className="muted">Для события, которое произошло сейчас, оставьте поле пустым.</p>
            <label className="check-field"><input name="confirmed" type="checkbox" required disabled={busy} />
              Законные основания для дальнейшего хранения контактов отпали
            </label>
            <button type="submit" className="primary-action" disabled={busy}>Запланировать удаление</button>
          </form>}
    </div>}
  </section>
}
