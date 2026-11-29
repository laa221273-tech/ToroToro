type AppProps = {
  path?: string
}

export function App({ path }: AppProps) {
  const currentPath =
    path ?? (typeof window === 'undefined' ? '/admin/' : window.location.pathname)

  if (currentPath === '/admin/sign-in') {
    return <SignInPlaceholder />
  }

  return (
    <div className="admin-shell">
      <header>
        <a className="brand" href="/">
          Торо<span>Торо</span>
        </a>
        <span className="section-label">Администрирование</span>
      </header>
      <main className="panel">
        <p className="eyebrow">Рабочее пространство</p>
        <h1>Панель ресторана готовится</h1>
        <p>
          Управление заказами и меню будет добавлено отдельными этапами. Вход
          подключается после появления защищённой авторизации.
        </p>
        <a className="primary-action" href="/admin/sign-in">
          Открыть страницу входа
        </a>
      </main>
    </div>
  )
}

function SignInPlaceholder() {
  return (
    <div className="admin-shell">
      <header>
        <a className="brand" href="/">
          Торо<span>Торо</span>
        </a>
        <a className="back-link" href="/admin/">
          Назад
        </a>
      </header>
      <main className="panel sign-in-panel">
        <p className="eyebrow">Безопасный доступ</p>
        <h1>Вход администратора</h1>
        <p>
          Форма пока недоступна. Здесь появится настоящая серверная
          авторизация — демонстрационные учётные данные не используются.
        </p>
        <div className="notice" role="status">
          Авторизация будет подключена в изменении ресторанных операций.
        </div>
      </main>
    </div>
  )
}
