// Package podcast loads the episodes of podcast feeds (RSS, Atom) and Nextcloud share folders.
package podcast

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/KIMB-technologies/Radio-API/internal/cache"
	"github.com/KIMB-technologies/Radio-API/internal/outbound"
)

// Kinds of podcast sources.
const (
	KindFeed      = "rss"
	KindNextcloud = "nc"
)

// maxBody limits the size of a feed or a WebDAV listing.
const maxBody = 10 << 20

// loadTimeout limits one load from a remote host.
const loadTimeout = 20 * time.Second

// Episode is one playable item of a podcast.
type Episode struct {
	Title       string
	Description string
	URL         string
}

// Feed is the loaded content of a podcast source. Episodes are numbered from 1 in list order.
type Feed struct {
	Title    string
	Logo     string
	Episodes []Episode
}

// Loader loads podcast sources and caches the results.
type Loader struct {
	client *http.Client
	cache  *cache.Cache[Feed]
}

// NewLoader creates a loader that uses client for requests and keeps results for ttl.
func NewLoader(client *http.Client, ttl time.Duration) *Loader {
	return &Loader{client: client, cache: cache.New[Feed](ttl)}
}

// Load returns the feed for rawURL of the given kind (KindFeed or KindNextcloud). Failed loads are not cached.
func (l *Loader) Load(ctx context.Context, rawURL, kind string) (Feed, error) {
	key := kind + " " + rawURL
	if feed, ok := l.cache.Get(key); ok {
		return feed, nil
	}
	ctx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()

	var (
		feed Feed
		err  error
	)
	switch kind {
	case KindNextcloud:
		feed, err = l.loadNextcloud(ctx, rawURL)
	case KindFeed:
		feed, err = l.loadFeed(ctx, rawURL)
	default:
		return Feed{}, fmt.Errorf("unknown podcast kind %q", kind)
	}
	if err != nil {
		return Feed{}, err
	}
	l.cache.Set(key, feed)
	return feed, nil
}

// get downloads a document and returns its body, limited to maxBody bytes.
func (l *Loader) get(ctx context.Context, method, rawURL string, header http.Header) ([]byte, error) {
	resp, err := outbound.Fetch(ctx, l.client, method, rawURL, header)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("source answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, errors.New("source is too large")
	}
	return body, nil
}

// rssDoc is the subset of an RSS 2.0 document that is used.
type rssDoc struct {
	Channel struct {
		Title string `xml:"title"`
		Image struct {
			URL string `xml:"url"`
		} `xml:"image"`
		Items []struct {
			Title       string      `xml:"title"`
			Description string      `xml:"description"`
			Enclosures  []enclosure `xml:"enclosure"`
		} `xml:"item"`
	} `xml:"channel"`
}

// atomDoc is the subset of an Atom document that is used.
type atomDoc struct {
	Title   string `xml:"title"`
	Entries []struct {
		Title   string `xml:"title"`
		Summary string `xml:"summary"`
		Links   []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
			Type string `xml:"type,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

type enclosure struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}

// loadFeed loads an RSS or Atom feed.
func (l *Loader) loadFeed(ctx context.Context, rawURL string) (Feed, error) {
	body, err := l.get(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Feed{}, err
	}
	return parseFeed(body)
}

// parseFeed reads an RSS 2.0 or Atom document. Items without an audio enclosure are skipped.
func parseFeed(body []byte) (Feed, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	start, err := rootElement(dec)
	if err != nil {
		return Feed{}, err
	}

	var feed Feed
	switch start.Name.Local {
	case "rss":
		var doc rssDoc
		if err := dec.DecodeElement(&doc, &start); err != nil {
			return Feed{}, fmt.Errorf("invalid RSS: %w", err)
		}
		feed.Title = strings.TrimSpace(doc.Channel.Title)
		feed.Logo = strings.TrimSpace(doc.Channel.Image.URL)
		for _, item := range doc.Channel.Items {
			enc, ok := pickEnclosure(item.Enclosures)
			if !ok {
				continue
			}
			feed.Episodes = append(feed.Episodes, Episode{
				Title:       titleOr(item.Title),
				Description: strings.TrimSpace(item.Description),
				URL:         enc,
			})
		}
	case "feed":
		var doc atomDoc
		if err := dec.DecodeElement(&doc, &start); err != nil {
			return Feed{}, fmt.Errorf("invalid Atom: %w", err)
		}
		feed.Title = strings.TrimSpace(doc.Title)
		for _, entry := range doc.Entries {
			var encs []enclosure
			for _, link := range entry.Links {
				if link.Rel == "enclosure" {
					encs = append(encs, enclosure{URL: link.Href, Type: link.Type})
				}
			}
			enc, ok := pickEnclosure(encs)
			if !ok {
				continue
			}
			feed.Episodes = append(feed.Episodes, Episode{
				Title:       titleOr(entry.Title),
				Description: strings.TrimSpace(entry.Summary),
				URL:         enc,
			})
		}
	default:
		return Feed{}, fmt.Errorf("unknown feed format %q", start.Name.Local)
	}
	return feed, nil
}

// rootElement returns the first start element of the document.
func rootElement(dec *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, fmt.Errorf("invalid XML: %w", err)
		}
		if start, ok := tok.(xml.StartElement); ok {
			return start, nil
		}
	}
}

// pickEnclosure returns the URL of the first audio enclosure, or of the first enclosure of any type.
func pickEnclosure(encs []enclosure) (string, bool) {
	for _, e := range encs {
		if strings.HasPrefix(e.Type, "audio") && e.URL != "" {
			return e.URL, true
		}
	}
	for _, e := range encs {
		if e.URL != "" {
			return e.URL, true
		}
	}
	return "", false
}

func titleOr(title string) string {
	if t := strings.TrimSpace(title); t != "" {
		return t
	}
	return "Unnamed"
}

// ncShare matches a public Nextcloud share link, with or without index.php in front of /s/.
var ncShare = regexp.MustCompile(`^(https?://.+?)(?:/index\.php)?/s/([0-9A-Za-z]+)/?$`)

// davMultistatus is the subset of a WebDAV PROPFIND answer that is used.
type davMultistatus struct {
	Responses []struct {
		Href     string `xml:"href"`
		Propstat []struct {
			Prop struct {
				ContentType string `xml:"getcontenttype"`
			} `xml:"prop"`
		} `xml:"propstat"`
	} `xml:"response"`
}

// loadNextcloud lists the files of a public Nextcloud share. Audio files become episodes, and an image
// whose name starts with "logo" becomes the logo.
func (l *Loader) loadNextcloud(ctx context.Context, rawURL string) (Feed, error) {
	m := ncShare.FindStringSubmatch(strings.TrimSpace(rawURL))
	if m == nil {
		return Feed{}, errors.New("not a Nextcloud share link")
	}
	server, share := m[1], m[2]

	header := http.Header{}
	header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(share+":")))
	body, err := l.get(ctx, "PROPFIND", server+"/public.php/webdav/", header)
	if err != nil {
		return Feed{}, err
	}

	var doc davMultistatus
	if err := xml.Unmarshal(body, &doc); err != nil {
		return Feed{}, fmt.Errorf("invalid WebDAV answer: %w", err)
	}

	var feed Feed
	for _, r := range doc.Responses {
		mime := ""
		for _, ps := range r.Propstat {
			if ps.Prop.ContentType != "" {
				mime = ps.Prop.ContentType
				break
			}
		}
		filename := fileName(r.Href)
		if filename == "" {
			continue
		}
		streamURL := server + "/public.php/dav/files/" + url.PathEscape(share) + "/" + url.PathEscape(filename)

		switch {
		case strings.HasPrefix(mime, "audio/"):
			feed.Episodes = append(feed.Episodes, Episode{Title: filename, URL: streamURL})
		case strings.HasPrefix(mime, "image/") && strings.HasPrefix(filename, "logo"):
			feed.Logo = streamURL
		}
	}
	sort.SliceStable(feed.Episodes, func(i, j int) bool {
		return naturalLess(feed.Episodes[i].Title, feed.Episodes[j].Title)
	})
	return feed, nil
}

// fileName returns the decoded last path element of a WebDAV href.
func fileName(href string) string {
	href = strings.TrimSuffix(href, "/")
	if unescaped, err := url.PathUnescape(href); err == nil {
		href = unescaped
	}
	return path.Base(href)
}

// naturalLess compares strings case-insensitively and compares digit runs by their numeric value,
// so "Episode 2" sorts before "Episode 10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		if isDigit(a[0]) && isDigit(b[0]) {
			na, ra := splitDigits(a)
			nb, rb := splitDigits(b)
			na, nb = strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = ra, rb
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

// isDigit reports whether c is an ASCII digit.
func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// splitDigits splits s into its leading digit run and the rest.
func splitDigits(s string) (string, string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}
