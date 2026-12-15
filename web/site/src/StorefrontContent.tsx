import { useEffect, useRef, useState } from 'react'
import { PrivacyPolicy } from './PrivacyPolicy'
import { pages, pickupAddress, useDeveloperAd, type Page, type PartnerBanner, type SellerProfile, type StorefrontContent } from './storefront'

export function StorefrontNotice({ message }: { message?: string }) {
  return <aside className="storefront-notice" aria-label="Информация ресторана">
    {message?.trim() ? <p>{message}</p> : <img src="/torotoro-logo.png" alt="ТороТоро" width="119" height="144" />}
  </aside>
}

const pickupPoint = '84.875155,56.60316'
const mapQuery = `ll=${pickupPoint}&z=17&pt=${pickupPoint},pm2rdm`

function PickupMap() {
  return <section className="pickup-map" aria-labelledby="pickup-title">
    <h2 id="pickup-title">Самовывоз</h2>
    <address>{pickupAddress}</address>
    <iframe title={`Самовывоз ТороТоро на карте — ${pickupAddress}`}
      src={`https://yandex.ru/map-widget/v1/?${mapQuery}`} loading="lazy" referrerPolicy="no-referrer" />
    <a href={`https://yandex.ru/maps/?${mapQuery}`} target="_blank" rel="noopener noreferrer">Открыть в Яндекс Картах</a>
  </section>
}

export function StorefrontPage({ page, content }: {
  page: Exclude<Page, 'menu'>; content?: StorefrontContent | null
}) {
  const status = content === undefined ? <p role="status">Загружаем сведения…</p>
    : content === null ? <p role="status">Сведения временно недоступны.</p> : null
  const text = content?.[page].trim() ? <p className="information-text">{content[page]}</p> : null

  if (page === 'delivery') {
    return <article className="delivery-layout" aria-labelledby="page-title">
      <div className="delivery-info">
        <h1 id="page-title">{pages.delivery.title}</h1>
        {status ?? text ?? <p>Сведения пока не опубликованы.</p>}
      </div>
      <PickupMap />
    </article>
  }

  return <article className="information-page" aria-labelledby="page-title">
    <h1 id="page-title">{pages[page].title}</h1>
    {content?.sellerProfile && <SellerIdentity profile={content.sellerProfile}
      operator={page === 'privacy'} />}
    {status ?? text ?? (page === 'privacy'
      ? <PrivacyPolicy hasProfile={!!content?.sellerProfile} />
      : <img className="terms-logo" src="/torotoro-logo.png" alt="ТороТоро" width="119" height="144" />)}
  </article>
}

function SellerIdentity({ profile, operator }: { profile: SellerProfile; operator: boolean }) {
  return <section className="seller-identity" aria-labelledby="seller-identity-title">
    <h2 id="seller-identity-title">{operator ? 'Оператор персональных данных' : 'Реквизиты продавца'}</h2>
    <dl>
      <div><dt>Полное наименование</dt><dd>{profile.legalName}</dd></div>
      <div><dt>ОГРНИП</dt><dd>{profile.ogrnip}</dd></div>
      {!operator && <div><dt>Регистрирующий орган</dt><dd>{profile.registeringAuthority}</dd></div>}
      <div><dt>Адрес регистрации</dt><dd>{profile.registeredAddress}</dd></div>
      {profile.appealEmail && <div><dt>Электронная почта для обращений</dt><dd>
        <a href={'mailto:' + encodeURIComponent(profile.appealEmail).replace(/%40/g, '@')}>{profile.appealEmail}</a>
      </dd></div>}
      {profile.appealPostalAddress && <div><dt>Почтовый адрес для обращений</dt><dd>{profile.appealPostalAddress}</dd></div>}
      {!operator && profile.phone && <div><dt>Телефон для покупателей</dt><dd><a href={'tel:' + profile.phone}>{profile.phone}</a></dd></div>}
    </dl>
  </section>
}

function RestaurantBanner({ banner }: { banner: PartnerBanner }) {
  const link = useRef<HTMLAnchorElement>(null)
  const recorded = useRef(false)
  const [loaded, setLoaded] = useState(false)
  const [failed, setFailed] = useState(false)
  const path = '/api/v1/storefront/banners/' + encodeURIComponent(banner.id)

  useEffect(() => {
    if (!loaded || failed || recorded.current || !link.current || typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver((entries) => {
      if (recorded.current || !entries.some((entry) => entry.isIntersecting)) return
      recorded.current = true
      observer.disconnect()
      void fetch(path + '/impression', {
        method: 'POST', credentials: 'omit', referrerPolicy: 'no-referrer', keepalive: true,
      }).catch(() => {})
    })
    observer.observe(link.current)
    return () => observer.disconnect()
  }, [failed, loaded, path])

  return failed ? null : <a className="storefront-banner" href={path + '/click'} rel="noopener noreferrer" aria-label={banner.title} ref={link}>
    <img src={banner.imageUrl} alt={banner.title} loading="lazy" referrerPolicy="no-referrer"
      onLoad={() => setLoaded(true)} onError={() => setFailed(true)} />
  </a>
}

export function StorefrontBanners({ partners }: { partners?: PartnerBanner[] }) {
  const banner = useDeveloperAd()
  const [failedImage, setFailedImage] = useState<string>()
  const activeAd = banner && banner.imageUrl !== failedImage ? banner : null

  if (!partners?.length && !activeAd) return null
  return <aside className="storefront-banners" aria-label="Реклама">
    {partners?.map((partner) => <RestaurantBanner banner={partner} key={partner.id + partner.imageUrl} />)}
    {activeAd && (
      <a className="storefront-banner" href={activeAd.linkUrl} rel="noopener noreferrer">
        <img src={activeAd.imageUrl} alt={activeAd.title} loading="lazy" referrerPolicy="no-referrer"
          onError={() => setFailedImage(activeAd.imageUrl)} />
      </a>
    )}
  </aside>
}
