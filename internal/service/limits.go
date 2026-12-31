package service

import (
	"context"
	"strconv"
	"time"

	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
)

var (
	// maxStreams is how many streams that pass through the server (proxied and Nextcloud) one radio plays at once.
	maxStreams = limit.User(3)
	// maxBrowserAnswers is how many Radio-Browser answers are kept, for the stations and for the names each.
	maxBrowserAnswers = limit.Server(1000)
	// maxBrowses is the size of the last Radio-Browser pages of all radios, in bytes.
	maxBrowses = limit.Server(4 << 20) // 4 MiB
)

// browseLifetime is how long the last Radio-Browser page of a radio is kept.
const browseLifetime = 24 * time.Hour

// placeSize is about the size of a remembered Radio-Browser page in bytes.
func placeSize(key string, p Place) int {
	return 200 + len(key) + len(p.By) + len(p.Term)
}

// forRadio returns a context whose fetches count for the user of rd, or for rd itself when nobody claimed it
// (see limit.Fetches).
func forRadio(ctx context.Context, rd store.Radio) context.Context {
	if rd.UserID != nil {
		return forUser(ctx, *rd.UserID)
	}
	return limit.WithOwner(ctx, "radio "+strconv.Itoa(rd.ID))
}

// forUser returns a context whose fetches count for the user userID.
func forUser(ctx context.Context, userID int) context.Context {
	return limit.WithOwner(ctx, "user "+strconv.Itoa(userID))
}

// StartStream registers a stream of rd that passes through the server. If rd plays more than maxStreams, its
// oldest stream is stopped: the context of that stream ends. The caller calls done when the stream is over.
func (s *Service) StartStream(ctx context.Context, rd store.Radio) (streamCtx context.Context, done func()) {
	return s.playing.Start(ctx, rd.ID)
}
