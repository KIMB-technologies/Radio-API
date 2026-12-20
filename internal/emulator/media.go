package emulator

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type mediaKind int

const (
	mediaStream mediaKind = iota
	mediaLogo
)

// Media is the check of one stream or logo URL. Like the radio, it does not send the radio parameters.
type Media struct {
	Kind        string // "stream" or "logo"
	URL         string
	Method      string // the method that gave the answer: HEAD, or GET when HEAD was refused
	Exchanges   []Exchange
	Findings    []Finding
	ContentType string
	Dialed      string
}

// audioTypes are the types the radio's own MP3 and AAC streams come with, by the StationMime/ShowMime value.
var audioTypes = map[string][]string{
	"MP3": {"audio/mpeg", "audio/mp3", "audio/mpeg3", "audio/x-mpeg"},
	"AAC": {"audio/aac", "audio/aacp", "audio/mp4", "audio/x-m4a", "audio/m4a"},
}

// playlistTypes are the playlists an XML radio follows (HLS/M3U). The JSON radio does not support them.
var playlistTypes = []string{"audio/x-mpegurl", "audio/mpegurl", "application/vnd.apple.mpegurl", "application/x-mpegurl", "audio/x-scpls", "audio/x-pls"}

// logoTypes are the image types the radio shows: JPG and PNG.
var logoTypes = []string{"image/png", "image/jpeg", "image/jpg", "image/pjpeg"}

// media checks a stream or a logo. A HEAD request is sent first, as asked. Servers that refuse it (405, 501,
// or no answer) get a GET instead, of which only the headers are read, as a radio that streams would do.
// mime is the StationMime or ShowMime of the item (empty for logos).
func (s *Session) media(ctx context.Context, raw string, kind mediaKind, mime string) Media {
	m := Media{Kind: "stream", URL: raw}
	if kind == mediaLogo {
		m.Kind = "logo"
	}
	if raw == "" {
		m.Findings = append(m.Findings, errf("the %s URL is empty", m.Kind))
		return m
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		m.Findings = append(m.Findings, errf("the %s URL %q is not an absolute URL", m.Kind, raw))
		return m
	}
	if strings.EqualFold(u.Scheme, "https") && s.target.Radio == RadioXML {
		m.Findings = append(m.Findings, errf("the %s URL is https (%s); the XML radio does not support HTTPS", m.Kind, raw))
	}

	ex := s.client.Do(ctx, http.MethodHead, raw, nil, false)
	m.Method = http.MethodHead
	m.Exchanges = append(m.Exchanges, ex)
	if ex.Err != nil || ex.Status == http.StatusMethodNotAllowed || ex.Status == http.StatusNotImplemented {
		reason := fmt.Sprintf("HEAD refused (%d)", ex.Status)
		if ex.Err != nil {
			reason = "HEAD failed: " + ex.Err.Error()
		}
		ex = s.client.Do(ctx, http.MethodGet, raw, nil, false)
		ex.Note = reason + ", GET used"
		m.Method = http.MethodGet
		m.Exchanges = append(m.Exchanges, ex)
	}
	last := m.Exchanges[len(m.Exchanges)-1]
	m.Dialed = last.Dialed
	if last.Err != nil {
		m.Findings = append(m.Findings, errf("the %s could not be reached: %v", m.Kind, last.Err))
		return m
	}
	if len(last.Redirects) > 0 {
		m.Findings = append(m.Findings, infof("the %s redirected %d time(s), last to %s", m.Kind, len(last.Redirects), last.FinalURL))
	}
	if last.Status < 200 || last.Status > 299 {
		text := fmt.Sprintf("the %s answers with status %s", m.Kind, last.StatusText)
		if last.Status == http.StatusBadGateway && strings.Contains(u.Path, "/utils/") {
			text += "; the Radio-API could not load it (a proxied stream on a local or private address needs PROXY_LOCAL_RANGE=true)"
		}
		m.Findings = append(m.Findings, errf("%s", text))
		return m
	}

	ct := mediaType(last.Received.Get("Content-Type"))
	m.ContentType = ct
	if kind == mediaLogo {
		m.Findings = append(m.Findings, checkLogoType(ct)...)
	} else {
		fs := checkStreamType(ct, mime)
		if s.target.Radio == RadioJSON && contains(playlistTypes, ct) {
			fs = []Finding{errf("stream is a playlist (%s); the JSON radio does not support HLS or M3U", ct)}
		}
		m.Findings = append(m.Findings, fs...)
	}
	return m
}

// checkLogoType checks the content type of a logo.
func checkLogoType(ct string) []Finding {
	switch {
	case ct == "":
		return []Finding{warnf("the logo has no Content-Type")}
	case ct == "text/html":
		return []Finding{errf("the logo answers with a web page (text/html), not an image")}
	case contains(logoTypes, ct):
		return []Finding{infof("logo is %s", ct)}
	case strings.HasPrefix(ct, "image/"):
		return []Finding{warnf("logo is %s; the radio shows JPG and PNG", ct)}
	}
	return []Finding{warnf("logo has the type %s, not an image", ct)}
}

// checkStreamType checks the content type of a stream against the MIME of its item.
func checkStreamType(ct, mime string) []Finding {
	switch {
	case ct == "":
		return []Finding{warnf("the stream has no Content-Type")}
	case ct == "text/html":
		return []Finding{errf("the stream answers with a web page (text/html), not audio")}
	case contains(playlistTypes, ct):
		return []Finding{infof("stream is a playlist (%s); the XML radio follows playlists", ct)}
	}
	if want, ok := audioTypes[strings.ToUpper(mime)]; ok {
		if contains(want, ct) {
			return []Finding{infof("stream is %s, as %s is announced", ct, mime)}
		}
		if strings.HasPrefix(ct, "audio/") {
			return []Finding{warnf("stream is %s, but the item announces %s", ct, mime)}
		}
	}
	if strings.HasPrefix(ct, "audio/") {
		return []Finding{infof("stream is %s", ct)}
	}
	if ct == "application/octet-stream" {
		return []Finding{warnf("stream has the generic type application/octet-stream; the radio may not know the format")}
	}
	return []Finding{warnf("stream has the type %s, not audio", ct)}
}

// mediaType returns the lower-case media type of a Content-Type header, without its parameters.
func mediaType(header string) string {
	if i := strings.Index(header, ";"); i >= 0 {
		header = header[:i]
	}
	return strings.ToLower(strings.TrimSpace(header))
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
