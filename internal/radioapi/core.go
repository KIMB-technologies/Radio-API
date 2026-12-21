package radioapi

import (
	"regexp"

	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/service"
)

// Options are the dependencies of a Core.
type Options struct {
	Service *service.Service // all radio tasks; shared with the other adapters
	Bundle  *i18n.Bundle     // texts of the responses
}

// Core builds the pages of the Radio-API. It turns the views of the service into pages with the texts and
// the links of a format (see Format), so the two adapters, the XML and the JSON protocol, show the same tree
// with their own paths. It knows nothing about the wire formats (the format writers do that) and nothing
// about the database or the network (the service does that).
type Core struct {
	svc    *service.Service
	bundle *i18n.Bundle
}

// New returns a Core with the given dependencies.
func New(o Options) *Core {
	return &Core{svc: o.Service, bundle: o.Bundle}
}

// Service returns the service of the core. The adapters use it for the shared state of the Radio-API only
// (see the last Radio-Browser page in Builder.Browse).
func (c *Core) Service() *service.Service {
	return c.svc
}

// Messages of the pages that are not views of the service. They are the texts of the legacy app.
const (
	msgNoItem        = "No item found for this ID!"
	msgNoCategory    = "No item found for this tID or Category!"
	msgNoRecent      = "You do not have recent streams."
	msgNoStreams     = "No Stream Items found or error on JSON parse."
	msgInvalidBrowse = "Invalid request!"
	msgBrowseFailed  = "Error fetching data from Radio-Browser API!"
	msgNoBrowserID   = "Unable to find station by ID!"
)

var (
	digitsPattern = regexp.MustCompile(`^\d+$`)
	episodeSearch = regexp.MustCompile(`^(\d+)X(\d+)$`)
)
