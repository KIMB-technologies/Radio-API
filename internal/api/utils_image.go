package api

import (
	"fmt"
	"net/http"
	"strings"

	"kimb-technologies.eu/radio-api/internal/service"
)

// imageURL is the logo of an entry as the JSON views give it: a path on this server, or the logo outside.
// The default image is the path /media/default.png.
func imageURL(img service.Image) string {
	switch {
	case img.ImageID != "":
		return fmt.Sprintf("/api/radios/%d/utils/image/%s", img.RadioID, img.ImageID)
	case strings.HasPrefix(img.URL, "http"):
		return img.URL
	}
	return "/media/default.png"
}

// ImageItem answers the logo of the item imageId of radio id as a PNG: the image cache serves it, or the
// logo outside is redirected to (IMAGE_CACHE off). The route needs no login, as the radios fetch it without
// one. The default image is answered for an item without a logo, for an unknown item and for a logo that
// cannot be loaded, so a radio always gets a picture.
func (s *Server) ImageItem(w http.ResponseWriter, r *http.Request, id Id, imageId ImageId) {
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
	if res.Fallback {
		// the default image is not cached: a logo that comes later should show
		h.Set("Cache-Control", "no-cache")
	} else {
		h.Set("Cache-Control", "public, max-age=86400")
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
