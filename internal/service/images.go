package service

import (
	"context"
	"errors"
	"log"

	"kimb-technologies.eu/radio-api/internal/media/images"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// Image is the logo of an entry. An image of this server is named by its radio and its image ID: the ID
// of a station or of a podcast (all its episodes share its logo), or the UUID of a Radio-Browser station.
// The adapter builds the path /api/radios/{RadioID}/utils/image/{ImageID}. Otherwise URL is a logo outside,
// and both are empty for an entry without a logo, which the adapter answers with the default image.
type Image struct {
	RadioID int
	ImageID string
	URL     string
}

// ImageResult is the answer of the image route. Data is a PNG to serve. URL, if set, is the outside logo
// to redirect to (the image cache is off). Fallback is set for the default image, which is not cached.
type ImageResult struct {
	Data     []byte
	URL      string
	Fallback bool
}

// ParseImageID reads the image ID of the image route: a station or podcast ID, an own stream ID, or a Radio-Browser
// UUID. An episode ID is not an image ID: episodes have the logo of their podcast.
func ParseImageID(text string) (StreamID, error) {
	id, err := ParseStreamID(text)
	if err != nil {
		return StreamID{}, err
	}
	if id.Kind == StreamEpisode {
		return StreamID{}, fail(ErrInvalid, "an image has the ID of its station or podcast, not of an episode", nil)
	}
	return id, nil
}

// logo returns the logo of the entry with the image ID imageID of radio radioID, and the outside logo
// external (its URL, maybe empty). Whether an entry links to this server's image route depends on the build
// and on IMAGE_CACHE: with the cache on, all entries do; without it, only the ones without an outside logo,
// so that the default image is served for them.
func (s *Service) logo(radioID int, imageID, external string) Image {
	if !outbound.IsHTTPURL(external) {
		external = ""
	}
	if !images.Available || imageID == "" {
		return Image{URL: external}
	}
	if s.images.Enabled() || external == "" {
		return Image{RadioID: radioID, ImageID: imageID, URL: external}
	}
	return Image{URL: external}
}

// ImageOf returns the image of the item imageID of radio radioID, as the image route answers it. An item
// that does not exist, an empty logo, and a logo that cannot be loaded all give the default image. The
// errors are ErrNotFound for an unknown radio, ErrInvalid for a bad ID, and ErrUnsupported in the minimal build.
func (s *Service) ImageOf(ctx context.Context, radioID int, text string) (ImageResult, error) {
	if !images.Available {
		return ImageResult{}, fail(ErrUnsupported, "images are not part of this build", nil)
	}
	id, err := ParseImageID(text)
	if err != nil {
		return ImageResult{}, err
	}
	rd, err := s.store.GetRadio(ctx, radioID)
	if err != nil {
		return ImageResult{}, err
	}
	ctx = forRadio(ctx, rd)
	source, err := s.imageSource(ctx, rd, id)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			log.Printf("service: image %s of radio %d: %v", text, radioID, err)
		}
		source = ""
	}
	if source == "" {
		return defaultImage(), nil
	}
	if !s.images.Enabled() {
		// the outside logo is redirected to, so only an http(s) address is used (a feed's logo is not checked)
		if outbound.IsHTTPURL(source) {
			return ImageResult{URL: source}, nil
		}
		return defaultImage(), nil
	}
	data, ok := s.images.Get(ctx, source)
	if !ok {
		return defaultImage(), nil
	}
	return ImageResult{Data: data}, nil
}

func defaultImage() ImageResult {
	return ImageResult{Data: images.DefaultPNG, Fallback: true}
}

// imageSource returns the outside logo URL of the item id of rd: a station's logo, a podcast's logo (see Podcast.Logo),
// or the favicon of a Radio-Browser station that the app has seen. A podcast feed is loaded if needed.
// An item that does not exist is ErrNotFound.
func (s *Service) imageSource(ctx context.Context, rd store.Radio, id StreamID) (string, error) {
	if id.Kind == StreamBrowser {
		b, err := s.store.GetBrowserStation(ctx, id.UUID)
		if err != nil {
			return "", err
		}
		return b.Logo, nil
	}
	if id.Kind == StreamOwn {
		return s.ownImageSource(ctx, id.ID)
	}
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return "", err
	}
	it, err := s.store.GetItem(ctx, key, id.ID)
	if err != nil {
		return "", err
	}
	if it.Kind == store.KindStation {
		return it.Logo, nil
	}
	pod, err := s.podcast(ctx, key, id.ID)
	if err != nil {
		return "", err
	}
	return pod.Logo(), nil
}

// ClearImages deletes the cached logos, for all radios and users. It is ErrUnsupported if the cache is off.
// It returns the number of images removed.
func (s *Service) ClearImages() (int, error) {
	if !s.images.Enabled() {
		return 0, fail(ErrUnsupported, "the image cache is off", nil)
	}
	return s.images.Clear()
}
