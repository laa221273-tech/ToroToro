package app

import (
	"encoding/xml"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type storefrontSEO struct {
	root   string
	origin string
}

type storefrontMetadata struct {
	path        string
	title       string
	description string
}

var publicStorefrontPages = []storefrontMetadata{
	{"/", "Меню", "Меню ТороТоро, роллы с доставкой и самовывозом в Северске."},
	{"/delivery", "Доставка", "Условия доставки и самовывоза ТороТоро в Северске."},
	{"/privacy", "Политика конфиденциальности", "Политика конфиденциальности ТороТоро."},
	{"/terms", "Условия заказа", "Условия оформления заказа в ТороТоро."},
}

var (
	storefrontTitle       = regexp.MustCompile(`<title>[^<]*</title>`)
	storefrontDescription = regexp.MustCompile(`<meta name="description"[^>]*>`)
	storefrontRobots      = regexp.MustCompile(`<meta name="robots"[^>]*>`)
)

func storefrontOrigin(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.Opaque != "" || parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.EscapedPath() != "" && parsed.EscapedPath() != "/") {
		return ""
	}
	return "https://" + parsed.Host
}

func (seo storefrontSEO) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /robots.txt", seo.robots)
	mux.HandleFunc("GET /sitemap.xml", seo.sitemap)
	for path, destination := range map[string]string{"/contacts": "/terms", "/consent": "/privacy"} {
		redirect := func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, destination, http.StatusPermanentRedirect)
		}
		mux.HandleFunc("GET "+path, redirect)
		mux.HandleFunc("GET "+path+"/{$}", redirect)
	}
	for _, page := range publicStorefrontPages {
		seo.registerPage(mux, page)
		if page.path != "/" {
			mux.HandleFunc("GET "+page.path+"/{$}", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, page.path, http.StatusPermanentRedirect)
			})
		}
	}
	seo.registerPage(mux, storefrontMetadata{"/checkout", "Оформление заказа", ""})
	seo.registerPage(mux, storefrontMetadata{"/order", "Ваш заказ", ""})
	static := spaHandler(seo.root)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		static.ServeHTTP(w, r)
	}))
}

func (seo storefrontSEO) registerPage(mux *http.ServeMux, page storefrontMetadata) {
	pattern := "GET " + page.path
	if page.path == "/" {
		pattern += "{$}"
	}
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		index, err := os.ReadFile(filepath.Join(seo.root, "index.html"))
		if err != nil {
			http.Error(w, "web client is not built", http.StatusServiceUnavailable)
			return
		}
		title := "<title>ТороТоро — " + html.EscapeString(page.title) + "</title>"
		robots := `noindex, nofollow`
		if seo.origin != "" && page.description != "" {
			robots = `index, follow`
			title += `<link rel="canonical" href="` + html.EscapeString(seo.origin+page.path) + `" />`
		} else {
			w.Header().Set("X-Robots-Tag", robots)
		}
		body := storefrontTitle.ReplaceAllStringFunc(string(index), func(string) string { return title })
		body = storefrontDescription.ReplaceAllStringFunc(body, func(string) string {
			return `<meta name="description" content="` + html.EscapeString(page.description) + `" />`
		})
		body = storefrontRobots.ReplaceAllString(body, `<meta name="robots" content="`+robots+`" />`)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(body))
	})
}

func (seo storefrontSEO) robots(w http.ResponseWriter, r *http.Request) {
	body := "User-agent: *\nDisallow: /\n"
	if seo.origin != "" {
		body = "User-agent: *\nDisallow: /admin\nDisallow: /api/\nDisallow: /checkout\nDisallow: /order\nDisallow: /confirmation\n" +
			"Sitemap: " + seo.origin + "/sitemap.xml\n"
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	http.ServeContent(w, r, "robots.txt", time.Time{}, strings.NewReader(body))
}

func (seo storefrontSEO) sitemap(w http.ResponseWriter, r *http.Request) {
	type location struct {
		URL string `xml:"loc"`
	}
	result := struct {
		XMLName xml.Name   `xml:"urlset"`
		NS      string     `xml:"xmlns,attr"`
		URLs    []location `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	if seo.origin != "" {
		for _, page := range publicStorefrontPages {
			result.URLs = append(result.URLs, location{URL: seo.origin + page.path})
		}
	}
	body, err := xml.Marshal(result)
	if err != nil {
		http.Error(w, "sitemap unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	http.ServeContent(w, r, "sitemap.xml", time.Time{}, strings.NewReader(xml.Header+string(body)))
}
