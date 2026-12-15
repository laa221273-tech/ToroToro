import { useState, type FormEvent } from 'react'
import { adminApi, AdminApiError, errorMessage, type SellerProfile } from './api'

const fields: Array<{
  key: keyof SellerProfile
  label: string
  maxLength: number
  required?: boolean
  type?: 'email' | 'tel'
  inputMode?: 'numeric'
  pattern?: string
}> = [
  { key: 'legalName', label: 'Полное наименование ИП', maxLength: 300, required: true },
  { key: 'ogrnip', label: 'ОГРНИП', maxLength: 15, required: true, inputMode: 'numeric', pattern: '[0-9]{15}' },
  { key: 'registeringAuthority', label: 'Орган, зарегистрировавший ИП', maxLength: 300, required: true },
  { key: 'registeredAddress', label: 'Адрес регистрации', maxLength: 500, required: true },
  { key: 'appealEmail', label: 'Электронная почта для обращений', maxLength: 254, type: 'email' },
  { key: 'appealPostalAddress', label: 'Почтовый адрес для обращений', maxLength: 500 },
  { key: 'phone', label: 'Телефон для покупателей', maxLength: 40, type: 'tel' },
]

const emptyProfile: SellerProfile = { legalName: '', ogrnip: '', registeringAuthority: '', registeredAddress: '' }

export function SellerProfileWorkspace({ profile, loadError, onRetry, csrfToken, onSaved, onSessionExpired }: {
  profile?: SellerProfile | null
  loadError?: string
  onRetry: () => void
  csrfToken: string
  onSaved: (profile: SellerProfile) => void
  onSessionExpired: () => void
}) {
  return <main className="workspace">
    <div className="workspace-title"><h1>Реквизиты продавца</h1></div>
    {profile !== undefined
      ? <SellerProfileForm initialProfile={profile ?? emptyProfile} csrfToken={csrfToken}
          onSaved={onSaved} onSessionExpired={onSessionExpired} />
      : loadError ? <section className="surface">
          <p role="alert" className="notice">{loadError}</p>
          <button type="button" className="secondary-action" onClick={onRetry}>Повторить загрузку</button>
        </section> : <p role="status">Загружаем реквизиты…</p>}
  </main>
}

function SellerProfileForm({ initialProfile, csrfToken, onSaved, onSessionExpired }: {
  initialProfile: SellerProfile
  csrfToken: string
  onSaved: (profile: SellerProfile) => void
  onSessionExpired: () => void
}) {
  const [values, setValues] = useState(initialProfile)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<{ message: string; field?: string }>()
  const [saved, setSaved] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    setProblem(undefined)
    setSaved(false)
    if (!values.appealEmail?.trim() && !values.appealPostalAddress?.trim()) {
      setProblem({ field: 'appealEmail', message: 'Укажите электронную почту или почтовый адрес для обращений.' })
      return
    }
    setBusy(true)
    try {
      const { profile } = await adminApi.saveSellerProfile(values, csrfToken)
      setValues(profile)
      onSaved(profile)
      setSaved(true)
    } catch (error) {
      if (error instanceof AdminApiError && error.status === 401) onSessionExpired()
      else setProblem({ message: errorMessage(error), field: error instanceof AdminApiError ? error.field : undefined })
    } finally { setBusy(false) }
  }

  return <form className="surface editor-form" onSubmit={submit}>
    <p>Эти сведения появятся в условиях заказа и правовых документах витрины.</p>
    <fieldset className="shift-fieldset" disabled={busy}>
      <legend>Сведения для покупателей</legend>
      {fields.map(({ key, label, ...attributes }) => <label className="field" key={key}>
        {label}
        <input {...attributes} name={key} value={values[key] ?? ''}
          aria-invalid={problem?.field === key || undefined}
          aria-describedby={problem?.field === key ? 'seller-profile-problem' : undefined}
          onChange={(event) => {
            setValues({ ...values, [key]: event.target.value })
            setProblem(undefined)
            setSaved(false)
          }} />
      </label>)}
    </fieldset>
    <p>Введите 15 цифр ОГРНИП. Для обращений достаточно электронной почты или почтового адреса. Если вы принимаете письма по адресу регистрации, укажите его и в поле почтового адреса.</p>
    {problem && <p className="notice" role="alert" id="seller-profile-problem">{problem.message}</p>}
    {saved && <p className="success" role="status">Реквизиты продавца сохранены.</p>}
    <button type="submit" className="primary-action" disabled={busy}>Сохранить реквизиты</button>
  </form>
}
