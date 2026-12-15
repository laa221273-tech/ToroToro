import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { adminApi, AdminApiError, errorMessage, type AdminSession, type SellerProfile } from './api'
import { MenuWorkspace } from './MenuWorkspace'
import { OrdersWorkspace } from './OrdersWorkspace'
import { SellerProfileWorkspace } from './SellerProfileWorkspace'
import { ShiftSettings } from './ShiftSettings'
import { StorefrontWorkspace } from './StorefrontWorkspace'

type AppProps = { path?: string }

function showPath(path: string) {
  if (typeof window !== 'undefined') window.history.replaceState(null, '', path)
}

export function App({ path }: AppProps) {
  const [checkExistingSession] = useState(() => {
    const currentPath = path ?? (typeof window === 'undefined' ? '/admin/' : window.location.pathname)
    return currentPath !== '/admin/sign-in'
  })
  const [session, setSession] = useState<AdminSession | null>(null)
  const [loading, setLoading] = useState(checkExistingSession)
  const [sessionError, setSessionError] = useState<string>()
  const [retry, setRetry] = useState(0)
  const [signingOut, setSigningOut] = useState(false)
  const [linkedOrder] = useState(() => {
    if (typeof window === 'undefined') return undefined
    const number = Number(new URLSearchParams(window.location.search).get('order'))
    return Number.isSafeInteger(number) && number > 0 ? number : undefined
  })
  const [workspace, setWorkspace] = useState<'menu' | 'orders' | 'settings' | 'storefront' | 'seller'>(linkedOrder ? 'orders' : 'menu')
  const [newOrderCount, setNewOrderCount] = useState(0)
  const [sellerProfile, setSellerProfile] = useState<SellerProfile | null>()
  const [sellerProfileError, setSellerProfileError] = useState<string>()
  const [sellerProfileRetry, setSellerProfileRetry] = useState(0)

  useEffect(() => {
    if (!checkExistingSession) return
    const controller = new AbortController()
    adminApi.session(controller.signal)
      .then((authenticated) => {
        if (!controller.signal.aborted) setSession(authenticated)
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return
        if (error instanceof AdminApiError && error.status === 401) {
          showPath('/admin/sign-in' + (linkedOrder ? '?order=' + linkedOrder : ''))
          return
        }
        setSessionError(errorMessage(error))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [checkExistingSession, retry, linkedOrder])

  const returnToSignIn = useCallback(() => {
    setSession(null)
    setSessionError(undefined)
    setNewOrderCount(0)
    showPath('/admin/sign-in')
  }, [])

  useEffect(() => {
    setSellerProfile(undefined)
    setSellerProfileError(undefined)
    if (!session) return
    const request = new AbortController()
    adminApi.sellerProfile(request.signal).then(({ profile }) => {
      if (!request.signal.aborted) setSellerProfile(profile)
    }).catch((error: unknown) => {
      if (request.signal.aborted) return
      if (error instanceof AdminApiError && error.status === 401) returnToSignIn()
      else setSellerProfileError(errorMessage(error))
    })
    return () => request.abort()
  }, [session, returnToSignIn, sellerProfileRetry])

  async function signOut() {
    if (!session) return
    setSigningOut(true)
    setSessionError(undefined)
    try {
      await adminApi.signOut(session.csrfToken)
      returnToSignIn()
    } catch (error) {
      if (error instanceof AdminApiError && error.status === 401) returnToSignIn()
      else setSessionError(errorMessage(error))
    } finally {
      setSigningOut(false)
    }
  }

  return (
    <div className="admin-shell">
      <header className="admin-header">
        <a className="brand" href="/">Торо<span>Торо</span>
          <img src="/torotoro-logo.png" alt="" width="119" height="144" />
        </a>
        {session ? (
          <button type="button" className="secondary-action" disabled={signingOut} onClick={signOut}>
            Выйти
          </button>
        ) : <a className="back-link" href="/">Открыть витрину</a>}
      </header>
      {session ? (
        <>
          {sessionError && <p className="notice workspace-notice" role="alert">{sessionError}</p>}
          <nav className="admin-workspace-nav" aria-label="Разделы панели">
            <button type="button" className="secondary-action" aria-pressed={workspace === 'menu'}
              onClick={() => setWorkspace('menu')}>Меню</button>
            <button type="button" className="secondary-action" aria-pressed={workspace === 'orders'}
              onClick={() => setWorkspace('orders')}>
              Заказы {newOrderCount > 0 && <span className="order-nav-count" aria-label={`${newOrderCount} новых`}>{newOrderCount}</span>}
            </button>
            <button type="button" className="secondary-action" aria-pressed={workspace === 'settings'}
              onClick={() => setWorkspace('settings')}>Настройки смены</button>
            <button type="button" className="secondary-action" aria-pressed={workspace === 'storefront'}
              onClick={() => setWorkspace('storefront')}>Витрина</button>
            <button type="button" className="secondary-action" aria-pressed={workspace === 'seller'}
              onClick={() => setWorkspace('seller')}>Реквизиты</button>
          </nav>
          {sellerProfile === null && workspace !== 'seller' && <div className="notice workspace-notice">
            <p role="status">Заполните реквизиты продавца для контактов и правовых документов витрины.</p>
            <button type="button" className="secondary-action" onClick={() => setWorkspace('seller')}>Заполнить реквизиты</button>
          </div>}
          {workspace === 'menu' && <MenuWorkspace csrfToken={session.csrfToken} onSessionExpired={returnToSignIn} />}
          {workspace === 'settings' && <ShiftSettings csrfToken={session.csrfToken} onSessionExpired={returnToSignIn} />}
          {workspace === 'storefront' && <StorefrontWorkspace csrfToken={session.csrfToken} onSessionExpired={returnToSignIn} />}
          {workspace === 'seller' && <SellerProfileWorkspace profile={sellerProfile} loadError={sellerProfileError}
            onRetry={() => setSellerProfileRetry((value) => value + 1)} csrfToken={session.csrfToken}
            onSaved={setSellerProfile} onSessionExpired={returnToSignIn} />}
          <OrdersWorkspace
            linkedOrder={linkedOrder}
            csrfToken={session.csrfToken}
            active={workspace === 'orders'}
            onSessionExpired={returnToSignIn}
            onNewOrderCountChange={setNewOrderCount}
          />
        </>
      ) : loading ? (
        <main className="panel"><p role="status">Проверяем вход…</p></main>
      ) : sessionError ? (
        <main className="panel">
          <h1>Панель ресторана</h1>
          <p role="alert">{sessionError}</p>
          <button type="button" className="primary-action" onClick={() => {
            setLoading(true)
            setSessionError(undefined)
            setRetry((count) => count + 1)
          }}>Повторить</button>
        </main>
      ) : (
        <SignInForm onSignedIn={(authenticated) => {
          showPath('/admin/' + (linkedOrder ? '?order=' + linkedOrder : ''))
          setSession(authenticated)
        }} />
      )}
    </div>
  )
}

function SignInForm({ onSignedIn }: { onSignedIn: (session: AdminSession) => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()

  async function signIn(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    setError(undefined)
    setBusy(true)
    try {
      onSignedIn(await adminApi.signIn(String(fields.get('login')).trim(), String(fields.get('password'))))
    } catch (failure) {
      setError(errorMessage(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="panel sign-in-panel">
      <h1>Вход администратора</h1>
      <form className="editor-form" onSubmit={signIn}>
        <label className="field">
          <span>Логин</span>
          <input name="login" autoComplete="username" autoCapitalize="none" required />
        </label>
        <label className="field">
          <span>Пароль</span>
          <input name="password" type="password" autoComplete="current-password" required />
        </label>
        {error && <p className="notice" role="alert">{error}</p>}
        <button type="submit" className="primary-action" disabled={busy}>
          {busy ? 'Вход…' : 'Войти'}
        </button>
      </form>
    </main>
  )
}
