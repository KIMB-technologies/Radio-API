// Package web serves the Web UI under /app/. The pages are Go templates; their data comes from the JSON API in the browser.
package web

import (
	"bytes"
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"

	"github.com/KIMB-technologies/Radio-API/internal/i18n"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

// contentSecurityPolicy allows only scripts and styles from this server; the pages have no inline script.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

const langCookie = "lang"

// Options configures the Web UI.
type Options struct {
	// AllowRegister shows the registration form on the login page.
	AllowRegister bool
}

type pageData struct {
	Lang          string
	Page          string
	Title         string
	T             i18n.Messages
	AllowRegister bool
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
}

// New returns the handler for /app/.
func New(opts Options) (http.Handler, error) {
	bundle, err := i18n.Load()
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{}
	for _, name := range []string{"user", "admin", "login"} {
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

	h := &handler{bundle: bundle, pages: pages, allowRegister: opts.AllowRegister}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app/{$}", h.page("user"))
	mux.HandleFunc("GET /app/admin", h.page("admin"))
	mux.HandleFunc("GET /app/login", h.page("login"))
	mux.Handle("GET /app/static/", http.StripPrefix("/app/static/", http.FileServerFS(static)))
	return mux, nil
}

func (h *handler) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang := h.language(w, r)
		msgs := h.bundle.Messages(lang)
		data := pageData{Lang: lang, Page: name, Title: msgs[name+".title"], T: msgs, AllowRegister: h.allowRegister}

		var buf bytes.Buffer
		if err := h.pages[name].ExecuteTemplate(&buf, "layout", data); err != nil {
			http.Error(w, "template error", http.StatusInternalServerError)
			return
		}
		header := w.Header()
		header.Set("Content-Type", "text/html; charset=utf-8")
		header.Set("Content-Security-Policy", contentSecurityPolicy)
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
