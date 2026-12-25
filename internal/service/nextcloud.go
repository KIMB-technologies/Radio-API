package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/music"
	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// ErrOtherRoute means the station is played through its own route, not through the stream route: a
// Nextcloud station is played through /utils/nextcloud/. The stream route redirects to that route.
var ErrOtherRoute = errors.New("the station has its own route")

// ErrRange means the requested bytes are past the end of the stream (answer 416). The plan of the error carries
// the session, so the answer can give the length.
var ErrRange = errors.New("requested range not satisfiable")

// NextcloudRequest is the byte range a radio asks for on the Nextcloud route: the first byte From, and
// the last byte Last that it accepts, or -1 for the end of the stream.
type NextcloudRequest struct {
	From, Last int64
}

// NextcloudPlan is what the Nextcloud route sends: the bytes [From, To) of the stream of Session. If
// Restart is set, nothing is sent: the radio is redirected to the same URL with Restart as its
// restart marker, which makes the next request start the session at byte 0.
type NextcloudPlan struct {
	Session  *music.Session
	From, To int64
	Restart  string
}

// NextcloudStream decides what the Nextcloud route of the station id of rd answers. The stream of a
// radio and a station is one session (see music.Cache). A request for the first bytes (no range, or
// from byte 0) starts the session again: an existing session is kept if it is younger than
// music.Reshuffle, else the share is shuffled again. A request for later bytes continues the current
// session. Without a current session (it expired, or the radio was restarted by the server) the
// session is created now and the radio is redirected to start it. restart is the marker of such a
// redirect: a request with it starts the session that the marker names at byte 0, and never redirects.
//
// Errors: ErrNotFound for an unknown station, one that is not a Nextcloud station, or a share without
// playable files; ErrRange for bytes past the end; ErrUpstream when the share cannot be listed.
func (s *Service) NextcloudStream(ctx context.Context, rd store.Radio, id int, req NextcloudRequest, restart string) (NextcloudPlan, error) {
	ctx = forRadio(ctx, rd)
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return NextcloudPlan{}, err
	}
	it, err := s.store.GetItem(ctx, key, id)
	if err != nil {
		return NextcloudPlan{}, err
	}
	if it.Kind != store.KindStation || it.Type != NextcloudType {
		return NextcloudPlan{}, fail(ErrNotFound, "not a Nextcloud station", nil)
	}
	mk := music.Key{Radio: rd.ID, Station: id, Share: it.URL}
	now := s.now()

	if restart != "" {
		if sess := s.sessions.ByID(restart, now); sess != nil && sess.Key == mk {
			return nextcloudPlan(sess, 0, -1), nil
		}
		sess, err := s.newNextcloudSession(ctx, it, mk, now)
		if err != nil {
			return NextcloudPlan{}, err
		}
		return nextcloudPlan(sess, 0, -1), nil
	}

	cur := s.sessions.Current(mk, now)
	if req.From == 0 {
		if cur != nil && now.Sub(cur.Created) < music.Reshuffle {
			return nextcloudPlan(cur, 0, req.Last), nil
		}
		sess, err := s.newNextcloudSession(ctx, it, mk, now)
		if err != nil {
			return NextcloudPlan{}, err
		}
		return nextcloudPlan(sess, 0, req.Last), nil
	}

	if cur != nil {
		if req.From >= cur.Total() {
			return NextcloudPlan{Session: cur}, ErrRange
		}
		return nextcloudPlan(cur, req.From, req.Last), nil
	}
	sess, err := s.newNextcloudSession(ctx, it, mk, now)
	if err != nil {
		return NextcloudPlan{}, err
	}
	return NextcloudPlan{Session: sess, Restart: sess.ID}, nil
}

// nextcloudPlan returns the plan that sends the bytes from from to the last byte last (or the end).
func nextcloudPlan(sess *music.Session, from, last int64) NextcloudPlan {
	to := sess.Total()
	if last >= 0 && last+1 < to {
		to = last + 1
	}
	return NextcloudPlan{Session: sess, From: from, To: to}
}

// newNextcloudSession lists the share of the station it, shuffles its files and makes the session the
// current one of mk. A share without a playable file is ErrNotFound.
func (s *Service) newNextcloudSession(ctx context.Context, it store.Item, mk music.Key, now time.Time) (*music.Session, error) {
	feed, err := s.podcasts.Load(ctx, it.URL, podcast.KindNextcloud)
	if err != nil {
		return nil, fail(ErrUpstream, "share could not be loaded", fmt.Errorf("station %d: %w", it.ID, err))
	}
	files := make([]music.File, 0, len(feed.Episodes))
	for _, e := range feed.Episodes {
		files = append(files, music.File{Name: e.Title, URL: e.URL, Size: e.Size})
	}
	sess := music.NewSession(mk, music.Dominant(files), files, now, rand.Shuffle)
	if sess.Total() == 0 {
		return nil, fail(ErrNotFound, "the share has no MP3 or AAC files", nil)
	}
	s.sessions.Put(sess, now)
	return sess, nil
}

// NextcloudBody returns the bytes of the plan: the files of its session, joined and read from the share
// through the outbound client. The caller closes the reader.
func (s *Service) NextcloudBody(ctx context.Context, plan NextcloudPlan) io.ReadCloser {
	return music.Body(ctx, s.nextcloudSource, plan.Session, plan.From, plan.To)
}

// nextcloudSource opens the file at rawURL from byte offset: a server that ignores the range request
// (answers 200) is read and the bytes before the offset are dropped.
func (s *Service) nextcloudSource(ctx context.Context, rawURL string, offset int64) (io.ReadCloser, error) {
	header := http.Header{}
	if offset > 0 {
		header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := outbound.Fetch(ctx, s.client, http.MethodGet, rawURL, header)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusPartialContent:
		return resp.Body, nil
	case resp.StatusCode == http.StatusOK:
		if _, err := io.CopyN(io.Discard, resp.Body, offset); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("skip to byte %d: %w", offset, err)
		}
		return resp.Body, nil
	default:
		resp.Body.Close()
		return nil, fmt.Errorf("file answered %s", resp.Status)
	}
}
