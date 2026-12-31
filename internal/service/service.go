// Package service holds the logic of all radio tasks: ownership and merges of radios, stations,
// podcasts and categories, podcast feeds and episodes, the listening state, Radio-Browser and the
// play decisions.
//
// The adapters (the JSON API, the radio XML and JSON protocols) authenticate the request, parse it,
// call the service and write their own format. The service knows nothing about HTTP requests or
// wire formats: it gets the already authenticated user or radio and returns Go types and errors.
// Its dependencies are created once by the caller and shared, so all adapters use the same caches
// and the same listening state.
package service

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	"kimb-technologies.eu/radio-api/internal/access"
	"kimb-technologies.eu/radio-api/internal/media"
	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/media/images"
	"kimb-technologies.eu/radio-api/internal/media/music"
	"kimb-technologies.eu/radio-api/internal/media/ownstreams"
	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/cache"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// Errors of the service. The adapters map them to their own answers with errors.Is. Errors with a
// message for the user match one of these sentinels and carry their own text.
var (
	// ErrNotFound means the requested radio, item, episode or station does not exist (or is not visible to the caller).
	ErrNotFound = store.ErrNotFound
	// ErrConflict means the change clashes with existing data.
	ErrConflict = store.ErrConflict
	// ErrInvalid means the input is wrong, e.g. a station asked for as a podcast.
	ErrInvalid = store.ErrInvalid
	// ErrUpstream means an outside source (podcast feed, Radio-Browser, a stream to resolve) failed.
	ErrUpstream = errors.New("upstream source failed")
	// ErrUnsupported means the feature is not implemented yet.
	ErrUnsupported = errors.New("not supported yet")
)

// NextcloudType is the item type of a Nextcloud share, for stations and podcasts.
const NextcloudType = "nc"

// Stream is the audio a play request answers with: see media.Stream.
type Stream = media.Stream

// Options are the shared dependencies of a Service. The caller creates them once.
type Options struct {
	Store    *store.Store
	Client   *http.Client    // outbound client of the played streams; nil is outbound.NewClient(false)
	Fetch    *http.Client    // outbound client of the final URLs, with the limit of fetches (see limit.Fetches); nil is Client
	Podcasts *podcast.Loader // loads podcast feeds
	Browser  *browser.Client // Radio-Browser client
	Tracker  *Tracker        // listening state, shared with all adapters
	// Images caches the logos. Nil turns the image cache off (IMAGE_CACHE = off).
	Images *images.Cache
	// Streams loads the own streams (STREAM_JSON). Nil turns them off.
	Streams *ownstreams.Loader
	// Access checks the allowed networks of the radios. It is shared with ALLOWED_DOMAIN, so both use the same
	// resolved domains. Nil makes one of its own.
	Access *access.Resolver
	// CacheExpire is how long Radio-Browser answers are kept in memory.
	CacheExpire time.Duration
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
}

// Service answers all radio tasks. It is safe for concurrent use.
type Service struct {
	store    *store.Store
	client   *http.Client
	fetch    *http.Client
	podcasts *podcast.Loader
	browser  *browser.Client
	tracker  *Tracker
	images   *images.Cache
	streams  *ownstreams.Loader // the own streams, nil when off
	access   *access.Resolver
	now      func() time.Time
	sessions *music.Cache                    // the streams of Nextcloud stations, see nextcloud.go
	stations *cache.Cache[[]browser.Station] // Radio-Browser station lists, by path and query
	entries  *cache.Cache[[]browser.Entry]   // Radio-Browser lists of names, by path and query
	browses  *cache.Cache[Place]             // the last Radio-Browser page of each radio, see SetLastBrowse
	playing  *limit.Streams                  // the running streams of each radio, see StartStream
}

// New returns a Service with the given dependencies.
func New(o Options) *Service {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	client := o.Client
	if client == nil {
		client = outbound.NewClient(false)
	}
	fetch := o.Fetch
	if fetch == nil {
		fetch = client
	}
	resolver := o.Access
	if resolver == nil {
		resolver = access.NewResolver(o.CacheExpire)
	}
	return &Service{
		store:    o.Store,
		client:   client,
		fetch:    fetch,
		podcasts: o.Podcasts,
		browser:  o.Browser,
		tracker:  o.Tracker,
		images:   o.Images,
		streams:  o.Streams,
		access:   resolver,
		now:      now,
		sessions: music.NewCache(),
		stations: cache.NewLimited[[]browser.Station](o.CacheExpire, maxBrowserAnswers, nil),
		entries:  cache.NewLimited[[]browser.Entry](o.CacheExpire, maxBrowserAnswers, nil),
		browses:  cache.NewLimited(browseLifetime, maxBrowses, placeSize),
		playing:  limit.NewStreams(maxStreams),
	}
}

// HTTPClient returns the outbound client of the service. The stream route plays with it (media.Play), so a
// played stream follows the same network rules (PROXY_LOCAL_RANGE) as the feeds and final URLs. It has no limit of
// fetches: streams are limited by StartStream.
func (s *Service) HTTPClient() *http.Client {
	return s.client
}

// detailError is an error with a message for the user. It matches its kind with errors.Is and keeps
// the cause reachable, so the adapters can show the message and the log the cause.
type detailError struct {
	kind  error
	msg   string
	cause error
}

func (e detailError) Error() string { return e.msg }

func (e detailError) Unwrap() error { return e.cause }

func (e detailError) Is(target error) bool { return target == e.kind }

// fail returns an error of the given kind with the message msg and an optional cause.
func fail(kind error, msg string, cause error) error {
	return detailError{kind: kind, msg: msg, cause: cause}
}

// LogText returns the text of err for the log: its message, and the cause after it when there is one.
// The message alone is what the adapters answer to a client, so the log needs LogText to show why.
func LogText(err error) string {
	var d detailError
	if errors.As(err, &d) && d.cause != nil {
		return d.msg + ": " + d.cause.Error()
	}
	return err.Error()
}

// contentKey returns the ID of the radio whose stations, podcasts, categories, finished episodes and
// last streams rd uses: its merge target, or rd itself.
func (s *Service) contentKey(ctx context.Context, rd store.Radio) (int, error) {
	return s.store.ContentRadioID(ctx, rd.ID)
}

// RegisterRadio returns the radio of a client that identifies itself by MAC (old radios) or R-ID (new
// radios). Exactly one of mac and rid is set. A new client is created without user, so it can be
// claimed later with its GUI code.
func (s *Service) RegisterRadio(ctx context.Context, mac, rid *string) (store.Radio, error) {
	return s.store.RegisterRadio(ctx, mac, rid)
}

// RadioAllows reports whether rd may be used from ip: its allowed networks have it, or it has no such limit. The
// adapters of the radios check it, since the MAC or R-ID alone is a weak secret. It does not replace ALLOWED_DOMAIN,
// which the server checks before. It may wait for a DNS lookup.
func (s *Service) RadioAllows(rd store.Radio, ip net.IP) bool {
	if rd.AllowedDomain == nil {
		return true
	}
	filter, err := s.access.Filter(*rd.AllowedDomain)
	if err != nil { // the store checks the list, so only a change of the database by hand leads here
		log.Printf("service: allowed networks of radio %d: %v", rd.ID, err)
		return false
	}
	return filter.Allowed(ip)
}

// SetAllowedDomain limits rd to the networks of list, in the format of ALLOWED_DOMAIN; nil and "all" remove the
// limit. It returns the list as it is stored.
func (s *Service) SetAllowedDomain(ctx context.Context, rd store.Radio, list *string) (*string, error) {
	return s.store.SetAllowedDomain(ctx, rd.ID, list)
}

// UserRadio returns the radio with id if user manages it: its owner, or any radio for an admin.
// Radios of other users answer ErrNotFound, so that their existence is not revealed.
func (s *Service) UserRadio(ctx context.Context, user store.User, id int) (store.Radio, error) {
	rd, err := s.store.GetRadio(ctx, id)
	if err != nil {
		return store.Radio{}, err
	}
	if !user.IsAdmin && (rd.UserID == nil || *rd.UserID != user.ID) {
		return store.Radio{}, ErrNotFound
	}
	return rd, nil
}

// Merge returns the radio whose stations and podcasts rd uses, or nil if it uses its own.
func (s *Service) Merge(ctx context.Context, rd store.Radio) (*store.MergeTarget, error) {
	return s.store.GetMergeTarget(ctx, rd.ID)
}

// SetMerge makes rd use the stations and podcasts of the radio with the GUI code targetCode.
// The target must belong to the same user, as its items may hold private links; admins may use any radio.
// Another radio of the user answers ErrNotFound, like an unknown code.
func (s *Service) SetMerge(ctx context.Context, rd store.Radio, targetCode string, user store.User) error {
	var owner *int
	if !user.IsAdmin {
		owner = &user.ID
	}
	return s.store.SetMergeTarget(ctx, rd.ID, targetCode, owner)
}

// DeleteMerge makes rd use its own stations and podcasts again.
func (s *Service) DeleteMerge(ctx context.Context, rd store.Radio) error {
	return s.store.DeleteMergeTarget(ctx, rd.ID)
}

// ownItems returns ErrConflict if rd uses the stations and podcasts of another radio, which cannot be
// changed through rd. Categories are changed the same way, since items refer to them.
func (s *Service) ownItems(ctx context.Context, rd store.Radio) error {
	target, err := s.store.GetMergeTarget(ctx, rd.ID)
	if err != nil {
		return err
	}
	if target != nil {
		return fail(ErrConflict, "radio uses the stations and podcasts of another radio", nil)
	}
	return nil
}
