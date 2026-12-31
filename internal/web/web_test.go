package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	buildinfo "kimb-technologies.eu/radio-api"
	"kimb-technologies.eu/radio-api/internal/i18n"
)

func newHandler(t *testing.T, allowRegister bool) http.Handler {
	t.Helper()
	h, err := New(Options{AllowRegister: allowRegister})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func get(t *testing.T, h http.Handler, path string, header map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPagesRender(t *testing.T) {
	h := newHandler(t, true)
	for _, path := range []string{"/app/", "/app/admin", "/app/login"} {
		rec := get(t, h, path, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d", path, rec.Code)
			continue
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
			t.Errorf("%s: CSP = %q", path, csp)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: missing nosniff", path)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s: content type %q", path, rec.Header().Get("Content-Type"))
		}
		if strings.Contains(rec.Body.String(), "<script>") {
			t.Errorf("%s: contains an inline script, which the CSP forbids", path)
		}
	}
	if rec := get(t, h, "/app/nope", nil); rec.Code != http.StatusNotFound {
		t.Errorf("/app/nope: status %d", rec.Code)
	}
}

func TestLanguageSelection(t *testing.T) {
	h := newHandler(t, false)

	rec := get(t, h, "/app/login", map[string]string{"Accept-Language": "de-DE,de;q=0.9,en;q=0.5"})
	if !strings.Contains(rec.Body.String(), `<html lang="de">`) {
		t.Error("Accept-Language de: page is not German")
	}

	rec = get(t, h, "/app/login?lang=de", map[string]string{"Accept-Language": "en"})
	if !strings.Contains(rec.Body.String(), `<html lang="de">`) {
		t.Error("?lang=de: page is not German")
	}
	var set bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == langCookie && c.Value == "de" {
			set = true
		}
	}
	if !set {
		t.Error("?lang=de did not set the language cookie")
	}

	rec = get(t, h, "/app/login", map[string]string{"Accept-Language": "en"}, &http.Cookie{Name: langCookie, Value: "de"})
	if !strings.Contains(rec.Body.String(), `<html lang="de">`) {
		t.Error("language cookie should win over Accept-Language")
	}

	rec = get(t, h, "/app/login", map[string]string{"Accept-Language": "fr"})
	if !strings.Contains(rec.Body.String(), `<html lang="en">`) {
		t.Error("unsupported language should fall back to en")
	}
}

func TestI18nScriptBlockIsJSON(t *testing.T) {
	rec := get(t, newHandler(t, false), "/app/", nil)
	match := regexp.MustCompile(`(?s)<script type="application/json" id="i18n">(.*?)</script>`).FindStringSubmatch(rec.Body.String())
	if match == nil {
		t.Fatal("i18n JSON block not found")
	}
	var msgs map[string]string
	if err := json.Unmarshal([]byte(match[1]), &msgs); err != nil {
		t.Fatalf("i18n block is not valid JSON: %v", err)
	}
	if msgs["app.title"] != "Radio-API" {
		t.Errorf("app.title = %q", msgs["app.title"])
	}
}

func TestRegisterFormOnlyWhenAllowed(t *testing.T) {
	with := get(t, newHandler(t, true), "/app/login", nil).Body.String()
	if !strings.Contains(with, `id="register-form"`) {
		t.Error("register form missing while registration is allowed")
	}
	without := get(t, newHandler(t, false), "/app/login", nil).Body.String()
	if strings.Contains(without, `id="register-form"`) {
		t.Error("register form shown while registration is disabled")
	}
}

func TestEditPage(t *testing.T) {
	h := newHandler(t, false)

	rec := get(t, h, "/app/radios/12/edit", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit status %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `data-page="edit"`) || !strings.Contains(body, `data-radio-id="12"`) {
		t.Error("edit page does not carry the page and radio id")
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "media-src 'self' https: http:") {
		t.Errorf("edit CSP does not allow streams: %q", csp)
	}

	for _, path := range []string{"/app/radios/abc/edit", "/app/radios/0/edit", "/app/radios/012/edit", "/app/radios/-1/edit"} {
		if rec := get(t, h, path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, rec.Code)
		}
	}

	if body := get(t, h, "/app/", nil).Body.String(); !strings.Contains(body, `data-radio-id=""`) {
		t.Error("other pages should carry an empty radio id")
	}
}

func TestStaticFiles(t *testing.T) {
	h := newHandler(t, false)
	for path, typ := range map[string]string{
		"/app/static/app.js":    "javascript",
		"/app/static/common.js": "javascript",
		"/app/static/app.css":   "text/css",
	} {
		rec := get(t, h, path, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d", path, rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), typ) {
			t.Errorf("%s: content type %q", path, rec.Header().Get("Content-Type"))
		}
	}
}

func TestPreviewPage(t *testing.T) {
	h := newHandler(t, false)

	rec := get(t, h, "/app/radios/12/preview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `data-page="preview"`) || !strings.Contains(body, `data-radio-id="12"`) {
		t.Error("preview page does not carry the page and radio id")
	}
	for _, id := range []string{"entries", "audio", "up", "mark-all"} {
		if !strings.Contains(body, `id="`+id+`"`) {
			t.Errorf("preview page has no #%s", id)
		}
	}

	for _, path := range []string{"/app/radios/abc/preview", "/app/radios/0/preview", "/app/radios/012/preview", "/app/radios/-1/preview"} {
		if rec := get(t, h, path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, rec.Code)
		}
	}
}

// TestImagePolicy checks that only the preview without the logo cache may load images from other hosts.
func TestImagePolicy(t *testing.T) {
	for _, cache := range []bool{true, false} {
		h, err := New(Options{ImageCache: cache})
		if err != nil {
			t.Fatal(err)
		}
		for path, preview := range map[string]bool{"/app/": false, "/app/admin": false, "/app/login": false, "/app/radios/1/edit": false, "/app/radios/1/preview": true} {
			want := "img-src 'self'"
			if preview && !cache {
				want += " https: http:"
			}
			if got := get(t, h, path, nil).Header().Get("Content-Security-Policy"); !strings.HasSuffix(got, "; "+want) {
				t.Errorf("cache %v, %s: policy %q, want it to end with %q", cache, path, got, want)
			}
		}
	}
}

// sources returns the text of all templates and scripts of the Web UI by file name.
func sources(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for dir, files := range map[string]interface {
		ReadDir(string) ([]os.DirEntry, error)
		ReadFile(string) ([]byte, error)
	}{"templates": templateFiles, "static": staticFiles} {
		entries, err := files.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			src, err := files.ReadFile(dir + "/" + e.Name())
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = string(src)
		}
	}
	return out
}

// TestTemplateKeysExist checks that every text key the templates and scripts use is in both languages.
func TestTemplateKeysExist(t *testing.T) {
	bundle, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, src := range sources(t) {
		for _, m := range regexp.MustCompile(`\.Tr "([^"]+)"|\bt\('([^']+)'[,)]`).FindAllStringSubmatch(src, -1) {
			keys[m[1]+m[2]] = true
		}
	}
	if len(keys) < 150 {
		t.Fatalf("only %d keys found; the patterns no longer match the sources", len(keys))
	}
	for _, lang := range []string{"de", "en"} {
		msgs := bundle.Messages(lang)
		for key := range keys {
			if msgs[key] == "" {
				t.Errorf("%s: no text for %q", lang, key)
			}
		}
	}
}

// TestElementsExist checks that every element a page script looks up by its ID is in the template of the page
// or in the layout.
func TestElementsExist(t *testing.T) {
	src := sources(t)
	for _, page := range []string{"login", "user", "edit", "preview", "admin"} {
		html := src["layout.html"] + src[page+".html"]
		for _, m := range regexp.MustCompile(`\$\('#([a-z-]+)[' ]`).FindAllStringSubmatch(src[page+".js"], -1) {
			if !strings.Contains(html, `id="`+m[1]+`"`) {
				t.Errorf("%s.js looks for #%s, which is not on the page", page, m[1])
			}
		}
		for _, m := range regexp.MustCompile(`href="#([a-z]+)" role="tab"`).FindAllStringSubmatch(html, -1) {
			if !strings.Contains(html, `id="tab-`+m[1]+`"`) {
				t.Errorf("%s.html: tab %s has no panel", page, m[1])
			}
		}
	}
}

// TestAPICallsAreInSpec checks that every call of the scripts and every link to the JSON API is an operation of
// the OpenAPI spec, with its method.
func TestAPICallsAreInSpec(t *testing.T) {
	spec, err := os.ReadFile("../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	param := regexp.MustCompile(`\{[^}]*\}`)
	operations := map[string]bool{}
	path := ""
	for _, line := range strings.Split(string(spec), "\n") {
		if m := regexp.MustCompile(`^  (/api/\S*):$`).FindStringSubmatch(line); m != nil {
			path = param.ReplaceAllString(m[1], "{}")
		} else if m := regexp.MustCompile(`^    (get|post|put|delete):$`).FindStringSubmatch(line); m != nil {
			operations[strings.ToUpper(m[1])+" "+path] = true
		}
	}

	calls := 0
	check := func(file, method, path string) {
		calls++
		if op := method + " " + path; !operations[op] {
			t.Errorf("%s: %s is not in the spec", file, op)
		}
	}
	for file, src := range sources(t) {
		for _, m := range regexp.MustCompile("\\bapi\\('([A-Z]+)', ['`]([^'`?]+)").FindAllStringSubmatch(src, -1) {
			check(file, m[1], "/api"+regexp.MustCompile(`\$\{[^}]*\}`).ReplaceAllString(m[2], "{}"))
		}
		for _, m := range regexp.MustCompile(`href="(/api/[^"]+)"`).FindAllStringSubmatch(src, -1) {
			check(file, "GET", regexp.MustCompile(`\{\{[^}]*\}\}`).ReplaceAllString(m[1], "{}"))
		}
	}
	if calls < 30 {
		t.Fatalf("only %d calls found; the patterns no longer match the sources", calls)
	}
}

// TestBuildType: every page names the build type in the footer, and the admin page of the minimal build does
// not advise IMAGE_CACHE, which that build ignores.
func TestBuildType(t *testing.T) {
	body := get(t, newHandler(t, false), "/app/admin", nil).Body.String()
	if want := buildinfo.Current().Version + " (" + buildinfo.Type + " build)"; !strings.Contains(body, want) &&
		!strings.Contains(body, buildinfo.Current().Version+"</a> ("+buildinfo.Type+" build)") {
		t.Errorf("the footer has no %q", want)
	}
	// The texts are also in the page as JSON for the scripts, so only the paragraph counts.
	want, not := "<p>The logo cache is off", "<p>This server runs the minimal build"
	if buildinfo.Type == "minimal" {
		want, not = not, want
	}
	if !strings.Contains(body, want) || strings.Contains(body, not) {
		t.Errorf("the logo cache section should have %q and not %q", want, not)
	}
}

func TestFooter(t *testing.T) {
	const custom = `<a href="https://example.org/imprint">Imprint &amp; more</a>`
	h, err := New(Options{FooterHTML: custom})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/app/login", "/app/", "/app/admin", "/app/radios/1/edit", "/app/radios/1/preview"} {
		body := get(t, h, path, nil).Body.String()
		for _, want := range []string{custom, `href="/api/"`, `href="https://github.com/KIMB-technologies/Radio-API"`, buildinfo.Current().Version} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the footer has no %s", path, want)
			}
		}
	}
	if body := get(t, newHandler(t, false), "/app/", nil).Body.String(); strings.Contains(body, "footer-custom") {
		t.Error("the footer has a custom part without FOOTER_HTML")
	}
}
