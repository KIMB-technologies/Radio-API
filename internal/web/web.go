// Package web serves the Web UI under /app/. The pages are Go templates; their data comes from the JSON API in the browser.
package web

import (
	"bytes"
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	buildinfo "kimb-technologies.eu/radio-api"
	"kimb-technologies.eu/radio-api/internal/i18n"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

// contentSecurityPolicy allows only scripts and styles from this server; the pages have no inline script.
// Audio may come from any http or https host, because the play routes redirect to the stream address.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; media-src 'self' https: http:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; img-src 'self'"

// policy returns the Content-Security-Policy of the page name. The preview shows the logo of what it plays.
// Without the logo cache that is an address outside, so only then, and only there, images may come from any host.
func (h *handler) policy(name string) string {
	if name == "preview" && !h.imageCache {
		return contentSecurityPolicy + " https: http:"
	}
	return contentSecurityPolicy
}

const langCookie = "lang"

// Options configures the Web UI.
type Options struct {
	// AllowRegister shows the registration form on the login page.
	AllowRegister bool
	// ImageCache tells that all logos come from this server (IMAGE_CACHE is a directory). It shows the logo cache
	// section of the admin page, and without it the preview may load images from other hosts.
	ImageCache bool
	// FooterHTML is put into the footer of every page as it is (FOOTER_HTML). It comes from the config of the
	// server, never from a user; the Content-Security-Policy still blocks scripts and inline styles in it.
	FooterHTML string
	// Texts are the translations, shared with the other routes; nil loads them.
	Texts *i18n.Bundle
}

type pageData struct {
	Lang          string
	Page          string
	Title         string
	T             i18n.Messages
	AllowRegister bool
	ImageCache    bool
	FooterHTML    template.HTML
	Build         buildinfo.Info
	// BuildType is full or minimal. The minimal build cannot turn the logo cache on.
	BuildType string
	// RadioID is the radio of the edit page; empty on other pages.
	RadioID string
}

// Tr returns the text for key; a missing key is shown as the key itself.
func (p pageData) Tr(key string) string {
	if s, ok := p.T[key]; ok {
		return s
	}
	return key
}

type handler struct {
	bundle        *i18n.Bundle
	pages         map[string]*template.Template
	allowRegister bool
	imageCache    bool
	footerHTML    template.HTML
}

// New returns the handler for /app/.
func New(opts Options) (http.Handler, error) {
	bundle := opts.Texts
	if bundle == nil {
		var err error
		if bundle, err = i18n.Load(); err != nil {
			return nil, err
		}
	}
	pages := map[string]*template.Template{}
	for _, name := range []string{"user", "admin", "login", "edit", "preview"} {
		tpl, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		pages[name] = tpl
	}
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}

	h := &handler{bundle: bundle, pages: pages, allowRegister: opts.AllowRegister, imageCache: opts.ImageCache, footerHTML: template.HTML(opts.FooterHTML)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app/{$}", h.page("user"))
	mux.HandleFunc("GET /app/admin", h.page("admin"))
	mux.HandleFunc("GET /app/login", h.page("login"))
	mux.HandleFunc("GET /app/radios/{id}/edit", canonicalID(h.page("edit")))
	mux.HandleFunc("GET /app/radios/{id}/preview", canonicalID(h.page("preview")))
	mux.Handle("GET /app/static/", http.StripPrefix("/app/static/", http.FileServerFS(static)))
	return mux, nil
}

// canonicalID passes the request on if the {id} path value is a positive number written without leading zeros or signs; otherwise it answers 404.
func canonicalID(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if n, err := strconv.Atoi(id); err != nil || n < 1 || strconv.Itoa(n) != id {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (h *handler) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang := h.language(w, r)
		msgs := h.bundle.Messages(lang)
		data := pageData{Lang: lang, Page: name, Title: msgs[name+".title"], T: msgs, AllowRegister: h.allowRegister, ImageCache: h.imageCache, FooterHTML: h.footerHTML, Build: buildinfo.Current(), BuildType: buildinfo.Type, RadioID: r.PathValue("id")}

		var buf bytes.Buffer
		if err := h.pages[name].ExecuteTemplate(&buf, "layout", data); err != nil {
			http.Error(w, "template error", http.StatusInternalServerError)
			return
		}
		header := w.Header()
		header.Set("Content-Type", "text/html; charset=utf-8")
		header.Set("Content-Security-Policy", h.policy(name))
		header.Set("X-Content-Type-Options", "nosniff")
		w.Write(buf.Bytes())
	}
}

// language picks the UI language: the lang query parameter (saved in a cookie), the cookie, then Accept-Language.
func (h *handler) language(w http.ResponseWriter, r *http.Request) string {
	if lang := r.URL.Query().Get("lang"); h.bundle.Has(lang) {
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: lang, Path: "/app/", MaxAge: 365 * 24 * 60 * 60, SameSite: http.SameSiteLaxMode})
		return lang
	}
	if c, err := r.Cookie(langCookie); err == nil && h.bundle.Has(c.Value) {
		return c.Value
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		for _, lang := range h.bundle.Languages() {
			if strings.HasPrefix(tag, lang) {
				return lang
			}
		}
	}
	return i18n.DefaultLang
}
