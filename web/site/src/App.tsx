export function App() {
  return (
    <div className="page-shell">
      <header className="topbar">
        <a className="brand" href="/" aria-label="ТороТоро — главная">
          Торо<span>Торо</span>
        </a>
        <a className="admin-link" href="/admin/">
          Вход для команды
        </a>
      </header>

      <main>
        <section className="hero" aria-labelledby="hero-title">
          <p className="eyebrow">Северск · Коммунистический проспект, 49Б</p>
          <h1 id="hero-title">Любимые роллы — скоро в новом меню</h1>
          <p className="lead">
            Мы готовим каталог и оформление заказа. Эта страница уже работает
            на новой платформе ТороТоро.
          </p>
          <div className="status-card" role="status">
            <span className="status-dot" aria-hidden="true" />
            Сервис запущен, меню появится на следующем этапе
          </div>
        </section>
      </main>

      <footer>© ТороТоро</footer>
    </div>
  )
}
