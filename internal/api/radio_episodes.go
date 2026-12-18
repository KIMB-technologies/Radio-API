package api

import (
	"log"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/service"
)

// playURL plays the stream of a station or episode: streamed through the server, redirected to the
// resolved address, or redirected to the URL, as the service decided.
func (s *Server) playURL(w http.ResponseWriter, r *http.Request, st service.Stream) {
	if err := playback.Play(w, r, s.client, st); err != nil {
		log.Printf("api: play %s: %v", st.URL, err)
		writeError(w, http.StatusBadGateway, "stream could not be loaded")
	}
}

// ListEpisodes previews a podcast: its title, logo and episodes with the finished state of each.
func (s *Server) ListEpisodes(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	p, err := s.svc.Podcast(r.Context(), rd, itemId)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	finished, err := s.svc.Finished(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := Episodes{Title: p.Feed.Title, Logo: p.Feed.Logo, Episodes: make([]Episode, 0, len(p.Feed.Episodes))}
	for i, ep := range p.Feed.Episodes {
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
	playing, err := s.svc.PlayEpisode(r.Context(), rd, itemId, episodeId)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.playURL(w, r, playing.Stream)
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
	if err := s.svc.SetFinished(r.Context(), rd, itemId, episodeId, body.Finished); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PlayItem plays a station. Nextcloud stations have no single stream and are not supported yet.
func (s *Server) PlayItem(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	_, stream, err := s.svc.PlayItem(r.Context(), rd, itemId)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.playURL(w, r, stream)
}
