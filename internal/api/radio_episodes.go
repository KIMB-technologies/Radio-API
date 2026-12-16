package api

import (
	"context"
	"log"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/proxy"
	"kimb-technologies.eu/radio-api/internal/store"
)

// nextcloudType is the item type of a Nextcloud share.
const nextcloudType = "nc"

// podcastItem returns the item with itemID of rd if it is a podcast.
// On failure it writes the response and returns false.
func (s *Server) podcastItem(w http.ResponseWriter, r *http.Request, rd store.Radio, itemID int) (store.Item, bool) {
	content, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return store.Item{}, false
	}
	it, err := s.store.GetItem(r.Context(), content, itemID)
	if err != nil {
		writeStoreError(w, err)
		return store.Item{}, false
	}
	if it.Kind != store.KindPodcast {
		writeError(w, http.StatusBadRequest, "item is not a podcast")
		return store.Item{}, false
	}
	return it, true
}

// podcastFeed loads the feed of a podcast item. A source that cannot be loaded is answered with 502.
func (s *Server) podcastFeed(w http.ResponseWriter, r *http.Request, it store.Item) (podcast.Feed, bool) {
	feed, err := s.podcasts.Load(r.Context(), it.URL, it.Type)
	if err != nil {
		log.Printf("api: podcast %d: %v", it.ID, err)
		writeError(w, http.StatusBadGateway, "podcast could not be loaded")
		return podcast.Feed{}, false
	}
	return feed, true
}

// episodeAt returns the episode with the 1-based number episodeID of feed.
func episodeAt(feed podcast.Feed, episodeID int) (podcast.Episode, bool) {
	if episodeID < 1 || episodeID > len(feed.Episodes) {
		return podcast.Episode{}, false
	}
	return feed.Episodes[episodeID-1], true
}

// stateRadioID returns the ID of the radio whose stations, podcasts and listening state rd uses: its merge
// target, or rd itself. Items, finished episodes, last streams and unread state are keyed by this ID.
func (s *Server) stateRadioID(ctx context.Context, rd store.Radio) (int, error) {
	return s.store.ContentRadioID(ctx, rd.ID)
}

// playURL plays the audio at rawURL for item it. A proxied item streams it through the server, a final_url
// item redirects to the address the URL finally resolves to, and any other item redirects to rawURL.
func (s *Server) playURL(w http.ResponseWriter, r *http.Request, it store.Item, rawURL string) {
	if it.Proxy {
		if err := proxy.Stream(w, r, s.outbound, rawURL); err != nil {
			log.Printf("api: stream %d: %v", it.ID, err)
			writeError(w, http.StatusBadGateway, "stream could not be loaded")
		}
		return
	}
	target := rawURL
	if it.FinalURL {
		final, err := proxy.FinalURL(r.Context(), s.outbound, rawURL)
		if err != nil {
			log.Printf("api: final url %d: %v", it.ID, err)
			writeError(w, http.StatusBadGateway, "stream could not be loaded")
			return
		}
		target = final
	}
	http.Redirect(w, r, target, http.StatusFound)
}

// ListEpisodes previews a podcast: its title, logo and episodes with the finished state of each.
func (s *Server) ListEpisodes(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	it, ok := s.podcastItem(w, r, rd, itemId)
	if !ok {
		return
	}
	feed, ok := s.podcastFeed(w, r, it)
	if !ok {
		return
	}
	key, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.touch(r.Context(), key, "")
	finished, err := s.store.FinishedURLs(r.Context(), key)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := Episodes{Title: feed.Title, Logo: feed.Logo, Episodes: make([]Episode, 0, len(feed.Episodes))}
	for i, ep := range feed.Episodes {
		out.Episodes = append(out.Episodes, Episode{
			Id:          i + 1,
			Title:       ep.Title,
			Description: ep.Description,
			Finished:    finished[ep.URL],
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// PlayEpisode plays one episode of a podcast, numbered as in the preview.
func (s *Server) PlayEpisode(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId, episodeId EpisodeId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	it, ok := s.podcastItem(w, r, rd, itemId)
	if !ok {
		return
	}
	feed, ok := s.podcastFeed(w, r, it)
	if !ok {
		return
	}
	ep, ok := episodeAt(feed, episodeId)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	key, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.touch(r.Context(), key, ep.URL)
	if err := s.startEpisode(r.Context(), key, ep.URL); err != nil {
		// playing must not fail because the state could not be stored
		log.Printf("api: start episode of state %d: %v", key, err)
	}
	s.playURL(w, r, it, ep.URL)
}

// SetEpisodeFinished marks an episode of a podcast as finished or unread.
func (s *Server) SetEpisodeFinished(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId, episodeId EpisodeId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var body EpisodeFinished
	if !readJSON(w, r, &body) {
		return
	}
	it, ok := s.podcastItem(w, r, rd, itemId)
	if !ok {
		return
	}
	feed, ok := s.podcastFeed(w, r, it)
	if !ok {
		return
	}
	ep, ok := episodeAt(feed, episodeId)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	key, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.store.SetFinished(r.Context(), key, ep.URL, body.Finished); err != nil {
		writeStoreError(w, err)
		return
	}
	s.forgetEpisode(key)
	w.WriteHeader(http.StatusNoContent)
}

// PlayItem plays a station. Nextcloud stations have no single stream and are not supported yet.
func (s *Server) PlayItem(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	content, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	it, err := s.store.GetItem(r.Context(), content, itemId)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if it.Kind != store.KindStation {
		writeError(w, http.StatusBadRequest, "item is not a station")
		return
	}
	if it.Type == nextcloudType {
		writeError(w, http.StatusNotImplemented, "playing Nextcloud stations is not supported yet")
		return
	}
	key, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.touch(r.Context(), key, "")
	s.playURL(w, r, it, it.URL)
}
