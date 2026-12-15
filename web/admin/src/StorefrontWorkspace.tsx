import { useEffect, useState, type FormEvent } from 'react'
import {
  AdminApiError, adminApi, errorMessage, type BannerFields, type Dish, type PartnerBanner,
  type Promotion, type PromotionFields, type StorefrontContent,
} from './api'
import { decimalPrice, priceInKopecks } from './MenuEditors'

const contentFields = {
  message: 'Сообщение на витрине',
  delivery: 'Доставка',
  terms: 'Условия заказа',
} satisfies Record<Exclude<keyof StorefrontContent, 'contacts' | 'privacy'>, string>

const tomskDateTime = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Tomsk', dateStyle: 'short', timeStyle: 'medium',
})

function displayTime(value?: string | null) {
  return value ? tomskDateTime.format(new Date(value)).replace(' ', 'T') : ''
}

function inputTime(form: FormData, key: string) {
  const value = String(form.get(key) ?? '')
  return value ? new Date(value + '+07:00').toISOString() : null
}

function PeriodFields({ startsAt, endsAt, required = false }: {
  startsAt?: string | null; endsAt?: string | null; required?: boolean
}) {
  return <div className="field-row">
    <label className="field">Начало по Томску
      <input type="datetime-local" name="startsAt" step="1" defaultValue={displayTime(startsAt)} required={required} />
    </label>
    <label className="field">Окончание по Томску
      <input type="datetime-local" name="endsAt" step="1" defaultValue={displayTime(endsAt)} required={required} />
    </label>
  </div>
}

export function StorefrontWorkspace({ csrfToken, onSessionExpired }: { csrfToken: string; onSessionExpired: () => void }) {
  const [content, setContent] = useState<StorefrontContent>()
  const [banners, setBanners] = useState<PartnerBanner[]>([])
  const [promotions, setPromotions] = useState<Promotion[]>([])
  const [dishes, setDishes] = useState<Dish[]>([])
  const [bannerId, setBannerId] = useState('')
  const [dishId, setDishId] = useState('')
  const [problem, setProblem] = useState('')
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)
  const [retry, setRetry] = useState(0)
  const banner = banners.find((entry) => entry.id === bannerId)
  const promotion = promotions.find((entry) => entry.itemId === dishId)
  const dish = dishes.find((entry) => entry.id === dishId)

  useEffect(() => {
    const request = new AbortController()
    const { signal } = request
    Promise.all([adminApi.storefront(signal), adminApi.banners(signal), adminApi.promotions(signal), adminApi.catalog(signal)])
      .then(([settings, partnerBanners, specialPrices, catalog]) => {
        if (signal.aborted) return
        setContent(settings)
        setBanners(partnerBanners.banners)
        setPromotions(specialPrices.promotions)
        setDishes(catalog.dishes)
      })
      .catch((error: unknown) => {
        if (signal.aborted) return
        if (error instanceof AdminApiError && error.status === 401) onSessionExpired()
        else setProblem(errorMessage(error))
      })
    return () => request.abort()
  }, [onSessionExpired, retry])

  async function save(change: () => Promise<void>, success: string) {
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

  function submitBanner(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const fields: BannerFields = {
      title: String(form.get('title')).trim(), imageUrl: String(form.get('imageUrl')).trim(),
      linkUrl: String(form.get('linkUrl')).trim(), enabled: form.has('enabled'),
      startsAt: inputTime(form, 'startsAt'), endsAt: inputTime(form, 'endsAt'),
    }
    if (fields.startsAt && fields.endsAt && fields.startsAt >= fields.endsAt) {
      setMessage('')
      setProblem('Окончание показа должно быть позже начала.')
      return
    }
    void save(async () => {
      const saved = await adminApi.saveBanner(banner?.id, fields, csrfToken)
      setBanners((current) => banner ? current.map((entry) => entry.id === saved.id ? saved : entry) : [...current, saved])
      setBannerId(saved.id)
    }, 'Баннер сохранён.')
  }

  function submitPromotion(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!dish) return
    const form = new FormData(event.currentTarget)
    const priceKopecks = priceInKopecks(String(form.get('price')))
    const startsAt = inputTime(form, 'startsAt')
    const endsAt = inputTime(form, 'endsAt')
    if (priceKopecks === undefined || priceKopecks > dish.priceKopecks || !startsAt || !endsAt || startsAt >= endsAt) {
      setMessage('')
      setProblem('Укажите цену не выше обычной и период с окончанием позже начала.')
      return
    }
    const fields: PromotionFields = { priceKopecks, startsAt, endsAt }
    void save(async () => {
      const saved = await adminApi.savePromotion(dish.id, fields, csrfToken)
      setPromotions((current) => [...current.filter((entry) => entry.itemId !== saved.itemId), saved])
    }, 'Акция сохранена.')
  }

  return <main className="workspace">
    <div className="workspace-title"><h1>Витрина</h1></div>
    {problem && <p className="notice" role="alert">{problem}</p>}
    {message && <p className="success" role="status">{message}</p>}
    {!content && (problem ? <button type="button" className="secondary-action" onClick={() => {
      setProblem('')
      setRetry((value) => value + 1)
    }}>Повторить загрузку</button> : <p role="status">Загружаем витрину…</p>)}
    {content && <>
      <form className="surface editor-form" onSubmit={(event) => {
        event.preventDefault()
        void save(async () => setContent(await adminApi.saveStorefront(content, csrfToken)), 'Сведения сохранены.')
      }}>
        <fieldset className="shift-fieldset" disabled={busy}>
          <legend>Сведения ресторана</legend>
          {(Object.keys(contentFields) as (keyof typeof contentFields)[]).map((field) => <label className="field" key={field}>
            {contentFields[field]}
            <textarea rows={field === 'terms' ? 5 : 2} value={content[field] ?? ''}
              onChange={(event) => setContent({ ...content, [field]: event.target.value })} />
          </label>)}
          <p>Если сообщение пустое, витрина показывает логотип.</p>
        </fieldset>
        <button type="submit" className="primary-action" disabled={busy}>Сохранить сведения</button>
      </form>

      <section className="surface" aria-labelledby="promotion-title">
        <h2 id="promotion-title">Акции на блюда</h2>
        <label className="field">Блюдо
          <select value={dishId} disabled={busy || dishes.length === 0} onChange={(event) => setDishId(event.target.value)}>
            <option value="">Выберите блюдо</option>
            {dishes.map((item) => <option value={item.id} key={item.id}>
              {item.name}{promotions.some((entry) => entry.itemId === item.id) ? ' · есть акция' : ''}
            </option>)}
          </select>
        </label>
        {dish && <form key={dish.id} className="editor-form" onSubmit={submitPromotion}>
          <fieldset className="shift-fieldset" disabled={busy}>
            <label className="field">Акционная цена, ₽
              <input name="price" inputMode="decimal" required defaultValue={promotion ? decimalPrice(promotion.priceKopecks) : ''} />
            </label>
            <PeriodFields startsAt={promotion?.startsAt} endsAt={promotion?.endsAt} required />
          </fieldset>
          <div className="bulk-actions">
            <button type="submit" className="primary-action" disabled={busy}>Сохранить акцию</button>
            {promotion && <button type="button" className="secondary-action" disabled={busy} onClick={() => void save(async () => {
              await adminApi.removePromotion(dish.id, csrfToken)
              setPromotions((current) => current.filter((entry) => entry.itemId !== dish.id))
              setDishId('')
            }, 'Акция снята.')}>Снять акцию</button>}
          </div>
        </form>}
      </section>

      <section className="surface" aria-labelledby="banner-title">
        <h2 id="banner-title">Партнёрские баннеры</h2>
        <label className="field">Баннер
          <select value={bannerId} onChange={(event) => setBannerId(event.target.value)} disabled={busy}>
            <option value="">Новый баннер</option>
            {banners.map((entry) => <option value={entry.id} key={entry.id}>{entry.title}</option>)}
          </select>
        </label>
        {banner && <p>Показы — {banner.impressions} · Переходы — {banner.clicks}</p>}
        <form className="editor-form" key={banner?.id ?? 'new'} onSubmit={submitBanner}>
          <fieldset className="shift-fieldset" disabled={busy}>
            <label className="field">Название<input name="title" required defaultValue={banner?.title} /></label>
            <label className="field">Адрес изображения<input name="imageUrl" type="url" required defaultValue={banner?.imageUrl} /></label>
            <label className="field">Ссылка для перехода<input name="linkUrl" type="url" required defaultValue={banner?.linkUrl} /></label>
            <PeriodFields startsAt={banner?.startsAt} endsAt={banner?.endsAt} />
            <label className="check-field"><input name="enabled" type="checkbox" defaultChecked={banner?.enabled ?? false} />
              Показывать баннер</label>
          </fieldset>
          <div className="bulk-actions">
            <button type="submit" className="primary-action" disabled={busy}>Сохранить баннер</button>
            {banner && <button type="button" className="secondary-action" disabled={busy} onClick={() => void save(async () => {
              await adminApi.removeBanner(banner.id, csrfToken)
              setBanners((current) => current.filter((entry) => entry.id !== banner.id))
              setBannerId('')
            }, 'Баннер удалён.')}>Удалить баннер</button>}
          </div>
        </form>
      </section>
    </>}
  </main>
}
