package api

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// The views of a radio: /api/radios/{id}/radio/... (GET only). The service gives the pages of the radio
// tree as typed values; these handlers only check the request, map a Place to a path and an Entry to
// JSON. The directory names are translated to the language of the request.

// episodeKey parses an episode ID: the podcast ID and the episode number, joined with X.
var episodeKey = regexp.MustCompile(`^([0-9]+)X([0-9]+)$`)

// ownStreamKey parses the ID of an own stream (1 to 999). An own stream that is not live is an episode with this ID.
var ownStreamKey = regexp.MustCompile(`^[1-9][0-9]{0,2}$`)

// viewPath returns the path of a place of the radio tree of the radio id.
func viewPath(id int, p service.Place) string {
	base := fmt.Sprintf("/api/radios/%d/radio", id)
	switch p.Kind {
	case service.PlaceRoot, service.PlaceGUI:
		return base
	case service.PlaceSection:
		if p.Type == store.KindPodcast {
			return base + "/podcasts"
		}
		return base + "/stations"
	case service.PlaceCategory:
		link := fmt.Sprintf("%s/category/%d", base, p.ID)
		if p.Type != "" {
			link += "?type=" + p.Type
		}
		return link
	case service.PlacePodcast:
		return fmt.Sprintf("%s/podcast/%d", base, p.ID)
	case service.PlaceStation:
		if p.UUID != "" {
			return base + "/station/" + p.UUID
		}
		return fmt.Sprintf("%s/station/%d", base, p.ID)
	case service.PlaceEpisode:
		return fmt.Sprintf("%s/episodes/%dX%d", base, p.ID, p.Episode)
	case service.PlaceRecent:
		return base + "/recent"
	case service.PlaceOwnStreams:
		return base + "/own-streams"
	case service.PlaceBrowse:
		link := base + "/radio-browser"
		if p.By != "" {
			link += "/" + url.PathEscape(p.By)
			if p.Term != "" {
				link += "/" + url.PathEscape(p.Term)
			}
		}
		if p.Offset > 0 {
			link += "?offset=" + strconv.Itoa(p.Offset)
		}
		return link
	}
	return ""
}

// episodeID is the ID of an episode place: <podcast ID>X<number>. An own stream that is not live is an episode
// without a number, so its ID is the stream ID alone.
func episodeID(p service.Place) string {
	if p.Episode == 0 {
		return strconv.Itoa(p.ID)
	}
	return fmt.Sprintf("%dX%d", p.ID, p.Episode)
}

// stationID is the ID of a station place: its item ID, or the Radio-Browser station ID.
func stationID(p service.Place) string {
	if p.UUID != "" {
		return p.UUID
	}
	return strconv.Itoa(p.ID)
}

// streamURL is the stream of a station or episode for the client: the stream route of this server (the
// Nextcloud route for a Nextcloud station), which the logged in client plays with its login cookie, or an
// outside URL. The route adds no identity here.
func streamURL(l service.Link) string {
	if l.StreamID != "" {
		if l.Nextcloud {
			return fmt.Sprintf("/api/radios/%d/utils/nextcloud/%s", l.RadioID, l.StreamID)
		}
		return fmt.Sprintf("/api/radios/%d/utils/stream/%s", l.RadioID, l.StreamID)
	}
	return l.URL
}

// radioEntry converts one entry of a listing.
func radioEntry(id int, msgs i18n.Messages, e service.Entry) RadioEntry {
	out := RadioEntry{Url: viewPath(id, e.Place), Name: e.Name}
	switch e.Kind {
	case service.EntryDir:
		out.Type = RadioEntryTypeDir
		out.Name = msgs.Translate(e.Name)
	case service.EntryStation:
		out.Type = RadioEntryTypeStation
		sid := stationID(e.Place)
		out.Id = &sid
	case service.EntryPodcast:
		out.Type = RadioEntryTypePodcast
		pid := strconv.Itoa(e.Place.ID)
		out.Id = &pid
	case service.EntryEpisode:
		out.Type = RadioEntryTypeEpisode
		out.Name = e.Title
		eid := episodeID(e.Place)
		out.Id = &eid
		unread := e.Unread
		out.Unread = &unread
	}
	return out
}

// radioList converts a listing of the radio id.
func radioList(id int, msgs i18n.Messages, l service.Listing) RadioList {
	out := RadioList{Previous: viewPath(id, l.Prev), Items: make([]RadioEntry, 0, len(l.Entries))}
	for _, e := range l.Entries {
		out.Items = append(out.Items, radioEntry(id, msgs, e))
	}
	return out
}

// messages returns the texts of the language the request asks for.
func (s *Server) messages(r *http.Request) i18n.Messages {
	if s.texts == nil {
		return nil
	}
	return s.texts.Messages(i18n.AcceptLanguage(r.Header.Get("Accept-Language")))
}

// writeListing answers with a listing of the radio id, or with the error of its view.
func (s *Server) writeListing(w http.ResponseWriter, r *http.Request, id int, l service.Listing, err error) {
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, radioList(id, s.messages(r), l))
}

// RadioRoot answers the start page of a radio.
func (s *Server) RadioRoot(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	l, err := s.svc.Root(r.Context(), rd)
	s.writeListing(w, r, id, l, err)
}

// RadioStations answers the stations without a category, and the categories that hold stations.
func (s *Server) RadioStations(w http.ResponseWriter, r *http.Request, id Id) {
	s.section(w, r, id, store.KindStation)
}

// RadioPodcasts answers the podcasts without a category, and the categories that hold podcasts.
func (s *Server) RadioPodcasts(w http.ResponseWriter, r *http.Request, id Id) {
	s.section(w, r, id, store.KindPodcast)
}

// section answers the section of one kind of a radio.
func (s *Server) section(w http.ResponseWriter, r *http.Request, id int, kind string) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	l, err := s.svc.Section(r.Context(), rd, kind)
	s.writeListing(w, r, id, l, err)
}

// RadioCategory answers the items of a category, with the optional type filter.
func (s *Server) RadioCategory(w http.ResponseWriter, r *http.Request, id Id, categoryId CategoryId, params RadioCategoryParams) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	kind := ""
	if params.Type != nil {
		kind = string(*params.Type)
	}
	if kind != "" && kind != store.KindStation && kind != store.KindPodcast {
		writeError(w, http.StatusBadRequest, "type must be station or podcast")
		return
	}
	l, err := s.svc.Category(r.Context(), rd, categoryId, kind)
	s.writeListing(w, r, id, l, err)
}

// RadioPodcast answers the episodes of a podcast.
func (s *Server) RadioPodcast(w http.ResponseWriter, r *http.Request, id Id, podcastId PodcastId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	l, err := s.svc.PodcastView(r.Context(), rd, podcastId)
	s.writeListing(w, r, id, l, err)
}

// RadioOwnStreams answers the own streams of the server.
func (s *Server) RadioOwnStreams(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	l, err := s.svc.OwnStreams(r.Context(), rd)
	s.writeListing(w, r, id, l, err)
}

// RadioStation answers the details of a station: a number is a station of the radio, 32 hex digits a
// Radio-Browser station. The station is put in Recent, as the service describes. A number below 1000 is an own
// stream, which is not put in Recent; one that is not live is answered as an episode.
func (s *Server) RadioStation(w http.ResponseWriter, r *http.Request, id Id, stationId ViewStationId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var (
		d   service.Detail
		err error
	)
	if n, convErr := strconv.Atoi(stationId); convErr == nil && n > 0 {
		d, err = s.svc.Station(r.Context(), rd, n, true)
	} else {
		uuid, valid := browser.UUID(stationId)
		if !valid {
			writeError(w, http.StatusBadRequest, "invalid station id")
			return
		}
		d, err = s.svc.RadioBrowserStation(r.Context(), rd, uuid)
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeDetail(w, id, d)
}

// writeDetail answers the detail of a station, an own stream or an episode: an episode is the RadioEpisode
// JSON, anything else the RadioStation JSON. An own stream is answered as the kind it is (see the service).
func writeDetail(w http.ResponseWriter, id Id, d service.Detail) {
	if d.Entry.Kind == service.EntryEpisode {
		writeJSON(w, http.StatusOK, RadioEpisode{
			Previous:    viewPath(id, d.Prev),
			Type:        "episode",
			Id:          episodeID(d.Entry.Place),
			PodcastName: d.Entry.Name,
			EpisodeName: d.Entry.Title,
			Unread:      d.Entry.Unread,
			Stream:      streamURL(d.Entry.Stream),
			Description: d.Entry.Desc,
			Logo:        imageURL(d.Entry.Logo),
		})
		return
	}
	writeJSON(w, http.StatusOK, RadioStation{
		Previous:    viewPath(id, d.Prev),
		Type:        "station",
		Id:          stationID(d.Entry.Place),
		Name:        d.Entry.Name,
		Stream:      streamURL(d.Entry.Stream),
		Description: d.Entry.Desc,
		Logo:        imageURL(d.Entry.Logo),
	})
}

// RadioEpisode answers the details of an episode, and starts it. An own stream ID (1 to 999) is answered the
// same way as the station route answers it: a live stream as a station, one that is not live as an episode.
func (s *Server) RadioEpisode(w http.ResponseWriter, r *http.Request, id Id, episodeId RadioEpisodeId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var (
		d   service.Detail
		err error
	)
	if ownStreamKey.MatchString(episodeId) {
		n, _ := strconv.Atoi(episodeId)
		d, err = s.svc.Station(r.Context(), rd, n, true)
	} else {
		m := episodeKey.FindStringSubmatch(episodeId)
		if m == nil {
			writeError(w, http.StatusBadRequest, "invalid episode id")
			return
		}
		pid, errP := strconv.Atoi(m[1])
		n, errN := strconv.Atoi(m[2])
		if errP != nil || errN != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "invalid episode id")
			return
		}
		d, err = s.svc.Episode(r.Context(), rd, pid, n)
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeDetail(w, id, d)
}

// RadioRecent answers the last streams of a radio, newest first.
func (s *Server) RadioRecent(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	l, err := s.svc.Recent(r.Context(), rd)
	s.writeListing(w, r, id, l, err)
}

// RadioBrowserOverview answers the Radio-Browser overview.
func (s *Server) RadioBrowserOverview(w http.ResponseWriter, r *http.Request, id Id) {
	if _, ok := s.ownRadio(w, r, id); !ok {
		return
	}
	l, err := s.svc.Browse(r.Context(), "", "", 0)
	s.writeListing(w, r, id, l, err)
}

// RadioBrowserMenu answers a Radio-Browser menu, or the first page of a top list.
func (s *Server) RadioBrowserMenu(w http.ResponseWriter, r *http.Request, id Id, by By, params RadioBrowserMenuParams) {
	s.browse(w, r, id, by, "", params.Offset)
}

// RadioBrowserList answers a Radio-Browser list by a term.
func (s *Server) RadioBrowserList(w http.ResponseWriter, r *http.Request, id Id, by By, term Term, params RadioBrowserListParams) {
	s.browse(w, r, id, by, term, params.Offset)
}

// browse answers a Radio-Browser list of the radio id; offset is optional.
func (s *Server) browse(w http.ResponseWriter, r *http.Request, id int, by, term string, offset *int) {
	if _, ok := s.ownRadio(w, r, id); !ok {
		return
	}
	page := 0
	if offset != nil {
		page = *offset
	}
	if page < 0 {
		writeError(w, http.StatusBadRequest, "offset must not be negative")
		return
	}
	l, err := s.svc.Browse(r.Context(), by, term, page)
	s.writeListing(w, r, id, l, err)
}
