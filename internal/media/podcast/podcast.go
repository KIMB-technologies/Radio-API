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
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html/charset"

	"kimb-technologies.eu/radio-api/internal/utils/cache"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
	"kimb-technologies.eu/radio-api/internal/utils/natural"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// Kinds of podcast sources.
const (
	KindFeed      = "rss"
	KindNextcloud = "nc"
)

// maxBody limits the size of a feed or a WebDAV listing.
const maxBody = 10 << 20 // 10 MiB

// maxCache limits the size of all cached feeds, in bytes as feedSize counts them.
var maxCache = limit.Server(64 << 20) // 64 MiB

// loadTimeout limits one load from a remote host.
const loadTimeout = 20 * time.Second

// Episode is one playable item of a podcast.
type Episode struct {
	Title       string
	Description string
	URL         string
	// Size is the size of the file in bytes, when the source reports it (Nextcloud shares do).
	Size int64
}

// Feed is the loaded content of a podcast source. Episodes are numbered from 1 in list order.
type Feed struct {
	Title    string
	Logo     string
	Episodes []Episode
}

// feedSize is about the memory a cached feed takes, in bytes: its texts and, per episode, the Episode value.
func feedSize(key string, f Feed) int {
	const episode = 64
	n := len(key) + len(f.Title) + len(f.Logo) + episode*(1+cap(f.Episodes))
	for _, e := range f.Episodes {
		n += len(e.Title) + len(e.Description) + len(e.URL)
	}
	return n
}

// trim returns s without the space around it, as a copy: a substring would keep all of s in memory, which
// feedSize does not see.
func trim(s string) string {
	return strings.Clone(strings.TrimSpace(s))
}

// Loader loads podcast sources and caches the results. Concurrent loads of the same source share one
// request: the later callers wait for the first one and get its result.
type Loader struct {
	client *http.Client
	cache  *cache.Cache[Feed]

	mu      sync.Mutex
	loading map[string]*loadCall // sources being loaded, by cache key
}

// loadCall is one running load; done is closed when feed and err are set.
type loadCall struct {
	done chan struct{}
	feed Feed
	err  error
}

// NewLoader creates a loader that uses client for requests and keeps results for ttl.
func NewLoader(client *http.Client, ttl time.Duration) *Loader {
	return &Loader{client: client, cache: cache.NewLimited(ttl, maxCache, feedSize), loading: map[string]*loadCall{}}
}

// Load returns the feed for rawURL of the given kind (KindFeed or KindNextcloud). Failed loads are not cached.
// If the same source is already being loaded, Load waits for that load instead of starting another one.
func (l *Loader) Load(ctx context.Context, rawURL, kind string) (Feed, error) {
	if kind != KindFeed && kind != KindNextcloud {
		return Feed{}, fmt.Errorf("unknown podcast kind %q", kind)
	}
	key := kind + " " + rawURL
	if feed, ok := l.cache.Get(key); ok {
		return feed, nil
	}

	l.mu.Lock()
	call, running := l.loading[key]
	if !running {
		// checked again under the lock: a load may have finished since the first look
		if feed, ok := l.cache.Get(key); ok {
			l.mu.Unlock()
			return feed, nil
		}
		call = &loadCall{done: make(chan struct{})}
		l.loading[key] = call
	}
	l.mu.Unlock()

	if !running {
		// In its own goroutine and not bound to ctx: other callers wait for this load, so it must go on
		// when the first caller gives up. loadTimeout still ends it.
		go func() {
			loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTimeout)
			defer cancel()
			call.feed, call.err = l.load(loadCtx, rawURL, kind)
			l.mu.Lock()
			if call.err == nil {
				l.cache.Set(key, call.feed)
			}
			delete(l.loading, key)
			l.mu.Unlock()
			close(call.done)
		}()
	}

	select {
	case <-call.done:
		return call.feed, call.err
	case <-ctx.Done():
		return Feed{}, ctx.Err()
	}
}

// load fetches and parses one podcast source.
func (l *Loader) load(ctx context.Context, rawURL, kind string) (Feed, error) {
	if kind == KindNextcloud {
		return l.loadNextcloud(ctx, rawURL)
	}
	return l.loadFeed(ctx, rawURL)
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
	dec.CharsetReader = charset.NewReaderLabel // feeds in ISO-8859-1 and others; the decoder reads UTF-8 by itself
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
		feed.Title = trim(doc.Channel.Title)
		if logo := trim(doc.Channel.Image.URL); outbound.IsHTTPURL(logo) {
			feed.Logo = logo
		}
		for _, item := range doc.Channel.Items {
			enc, ok := pickEnclosure(item.Enclosures)
			if !ok {
				continue
			}
			feed.Episodes = append(feed.Episodes, Episode{
				Title:       titleOr(item.Title),
				Description: trim(item.Description),
				URL:         enc,
			})
		}
	case "feed":
		var doc atomDoc
		if err := dec.DecodeElement(&doc, &start); err != nil {
			return Feed{}, fmt.Errorf("invalid Atom: %w", err)
		}
		feed.Title = trim(doc.Title)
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
				Description: trim(entry.Summary),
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

// pickEnclosure returns the URL of the first audio enclosure, or of the first enclosure of any type,
// provided it is an http or https URL.
func pickEnclosure(encs []enclosure) (string, bool) {
	for _, e := range encs {
		if strings.HasPrefix(e.Type, "audio") && outbound.IsHTTPURL(e.URL) {
			return e.URL, true
		}
	}
	for _, e := range encs {
		if outbound.IsHTTPURL(e.URL) {
			return e.URL, true
		}
	}
	return "", false
}

func titleOr(title string) string {
	if t := trim(title); t != "" {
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
				ContentType   string `xml:"getcontenttype"`
				ContentLength string `xml:"getcontentlength"`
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
	header.Set("Depth", "1") // the shared folder only; without it, WebDAV means all subfolders too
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
		mime, size := "", int64(0)
		for _, ps := range r.Propstat {
			if mime == "" && ps.Prop.ContentType != "" {
				mime = ps.Prop.ContentType
			}
			if size == 0 {
				size, _ = strconv.ParseInt(strings.TrimSpace(ps.Prop.ContentLength), 10, 64)
			}
		}
		filename := fileName(r.Href)
		if filename == "" {
			continue
		}
		streamURL := server + "/public.php/dav/files/" + url.PathEscape(share) + "/" + url.PathEscape(filename)

		switch {
		case strings.HasPrefix(mime, "audio/"):
			feed.Episodes = append(feed.Episodes, Episode{Title: filename, URL: streamURL, Size: size})
		case strings.HasPrefix(mime, "image/") && strings.HasPrefix(filename, "logo"):
			feed.Logo = streamURL
		}
	}
	sort.SliceStable(feed.Episodes, func(i, j int) bool {
		return natural.Less(feed.Episodes[i].Title, feed.Episodes[j].Title)
	})
	return feed, nil
}

// fileName returns the decoded last path element of a WebDAV href.
func fileName(href string) string {
	href = strings.TrimSuffix(href, "/")
	if unescaped, err := url.PathUnescape(href); err == nil {
		href = unescaped
	}
	return strings.Clone(path.Base(href)) // a copy, see trim
}
