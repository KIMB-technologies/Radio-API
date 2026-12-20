package radioapi

import (
	"fmt"
	"net/url"
	"strings"

	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/service"
)

// maxText is the longest text a radio shows (legacy cleanText).
const maxText = 100

// Text prepares the texts and URLs of one response: it translates known
// words, removes characters a radio cannot show and fixes the URL scheme to
// the one of the request.
type Text struct {
	Msgs   i18n.Messages // texts of the response language, from the i18n bundle
	Secure bool          // the request came in over HTTPS
	Base   string        // radio base URL with trailing slash, e.g. http://host:8080/
	// Token is the query that gives the utility token of the radio to its stream and logo links, e.g.
	// "radio_token=…"; empty if none.
	Token string
}

// NewText returns the texts for a response in lang ("de" or "en"). An unknown
// language falls back to English.
func NewText(b *i18n.Bundle, lang, base string, secure bool) Text {
	t := Text{Secure: secure, Base: base}
	if b != nil {
		if !b.Has(lang) {
			lang = i18n.DefaultLang
		}
		t.Msgs = b.Messages(lang)
	}
	return t
}

// URL returns the absolute URL of a radio path, e.g. "list?tid=1".
func (t Text) URL(path string) string {
	return t.Base + path
}

// Clean removes the characters " & < > / and cuts the text to 100 characters
// (legacy cleanText). With translate, the part before the first colon is
// translated and the rest, including the colon, is kept.
func (t Text) Clean(s string, translate bool) string {
	s = strings.ToValidUTF8(s, "")
	if translate {
		s = t.Msgs.Translate(s)
	}
	s = strings.NewReplacer(`"`, "", "&", "", "<", "", ">", "", "/", "").Replace(s)
	if r := []rune(s); len(r) > maxText {
		s = string(r[:maxText])
	}
	return s
}

// CleanURL removes < and > and sets the scheme to http or https, as the
// request was made (legacy cleanUrl). With addHTTPS false, an http:// URL is
// kept as it is.
func (t Text) CleanURL(s string, addHTTPS bool) string {
	u := strings.NewReplacer("<", "", ">", "").Replace(strings.ToValidUTF8(s, ""))
	if !addHTTPS && strings.HasPrefix(u, "http://") {
		return u
	}
	scheme := "http:"
	if t.Secure {
		scheme = "https:"
	}
	i := strings.Index(u, "//")
	if i < 0 {
		i = 0
	}
	return scheme + u[i:]
}

// rawURLEncode is PHP rawurlencode: like url.QueryEscape, but a space is %20.
func rawURLEncode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// phpEmpty reports whether a query value is empty in PHP terms, where "0" is empty too.
func phpEmpty(s string) bool {
	return s == "" || s == "0"
}

// Image returns the URL of a logo: the image route of this server with the token of the radio, the logo
// outside, or the default image for an entry without one. The default image needs no token.
func (t Text) Image(img service.Image) string {
	switch {
	case img.ImageID != "":
		return t.withToken(t.URL(fmt.Sprintf("api/radios/%d/utils/image/%s", img.RadioID, img.ImageID)))
	case strings.HasPrefix(img.URL, "http"):
		return img.URL
	}
	return t.URL("logo-default.png")
}

// withToken adds the token query of the radio to the URL u, when the radio has one.
func (t Text) withToken(u string) string {
	if t.Token == "" {
		return u
	}
	return u + "?" + t.Token
}
