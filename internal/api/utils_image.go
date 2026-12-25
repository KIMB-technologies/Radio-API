package api

import (
	"net/http"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/links"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// imageURL is the logo of an entry as the JSON views give it: a path on this server, or the logo outside.
// The default image is the path /logo-default.png.
func imageURL(img service.Image) string {
	if path := links.Image(img); path != "" {
		return path
	}
	if outbound.IsHTTPURL(img.URL) {
		return img.URL
	}
	return links.DefaultImage
}

// ImageItem answers the logo of the item imageId of radio id as a PNG: the image cache serves it, or the
// logo outside is redirected to (IMAGE_CACHE off). The route needs the radio_token of the radio, or a token
// of its owner or an admin, as the streams do: a logo outside may carry a secret link, so it is not given
// to anyone else. The default image is answered for an item without a logo, for an unknown item and for a
// logo that cannot be loaded, so a radio always gets a picture.
func (s *Server) ImageItem(w http.ResponseWriter, r *http.Request, id Id, imageId ImageId, params ImageItemParams) {
	if _, ok := s.utilityRadio(w, r, id, params.RadioToken); !ok {
		return
	}
	res, err := s.svc.ImageOf(r.Context(), id, imageId)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if res.URL != "" {
		w.Header().Set("Location", res.URL)
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	// the radios check the length: send it, as the legacy image.php does
	h.Set("Content-Length", strconv.Itoa(len(res.Data)))
	if res.Fallback {
		// the default image is not cached: a logo that comes later should show
		h.Set("Cache-Control", "no-cache")
	} else {
		// private: the route needs a token, so no cache between the app and the client may keep the logo
		h.Set("Cache-Control", "private, max-age=86400")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Data)
}

// AdminClearImageCache deletes all cached logos (admin). The cache is shared, so this affects all radios.
func (s *Server) AdminClearImageCache(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	removed, err := s.svc.ClearImages()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ImageCacheCleared{Removed: removed})
}
