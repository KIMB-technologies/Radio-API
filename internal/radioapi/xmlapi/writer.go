package xmlapi

import (
	"fmt"
	"strconv"
	"strings"

	"kimb-technologies.eu/radio-api/internal/radioapi"
)

// field is one element of an XML item, kept in the order the legacy writer uses.
type field struct {
	key, value string
}

// Write returns the XML document of a page, as the legacy OutputXML wrote it.
// Values are written as they are, except for the cleaning done by the texts.
// The ItemCount is the number of entries; the Previous item is not counted.
func Write(p radioapi.Page) string {
	t := p.Text
	lines := []string{
		`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`,
		"<ListOfItems>",
		"  <ItemCount>" + strconv.Itoa(len(p.Entries)) + "</ItemCount>",
	}
	if p.Prev != "" {
		lines = append(lines, item(
			field{"ItemType", "Previous"},
			field{"UrlPrevious", t.CleanURL(p.Prev, true)},
			field{"UrlPreviousBackUp", t.CleanURL(p.Prev, true)},
		)...)
	}
	for _, e := range p.Entries {
		lines = append(lines, item(entryFields(t, e)...)...)
	}
	lines = append(lines, "</ListOfItems>")
	return strings.Join(lines, "\n")
}

// item renders one Item element with its fields.
func item(fs ...field) []string {
	lines := []string{"  <Item>"}
	for _, f := range fs {
		lines = append(lines, fmt.Sprintf("    <%s>%s</%s>", f.key, f.value, f.key))
	}
	return append(lines, "  </Item>")
}

// entryFields returns the fields of an entry. Stations and episodes that are
// only listed (status Info) get fewer fields, as in the legacy writer.
func entryFields(t radioapi.Text, e radioapi.Entry) []field {
	switch e.Kind {
	case radioapi.KindDir:
		return []field{
			{"ItemType", "Dir"},
			{"Title", t.Clean(e.Name, true)},
			{"UrlDir", t.CleanURL(e.URL, true)},
			{"UrlDirBackUp", t.CleanURL(e.URL, true)},
		}
	case radioapi.KindStation:
		fs := []field{
			{"ItemType", "Station"},
			{"StationId", e.ID},
			{"StationName", t.Clean(e.Name, true)},
		}
		if e.Status == radioapi.StatusInfo {
			return fs
		}
		return append(fs,
			field{"StationUrl", t.CleanURL(e.URL, true)},
			field{"StationDesc", t.Clean(e.Desc, false)},
			field{"Logo", t.CleanURL(t.Image(e.Logo), true)},
			field{"StationFormat", "Radio"},
			field{"StationLocation", "Earth"},
			field{"StationBandWidth", "32"},
			field{"StationMime", "MP3"},
			field{"Relia", "5"},
		)
	case radioapi.KindPodcast:
		return []field{
			{"ItemType", "ShowOnDemand"},
			{"ShowOnDemandID", e.ID},
			{"ShowOnDemandName", t.Clean(e.Name, true)},
			{"ShowOnDemandURL", t.CleanURL(e.URL, true)},
			{"ShowOnDemandURLBackUp", t.CleanURL(e.URL, true)},
			{"BookmarkShow", ""},
		}
	case radioapi.KindEpisode:
		return []field{
			{"ItemType", "ShowEpisode"},
			{"ShowEpisodeID", fmt.Sprintf("%sX%d", e.PodcastID, e.EpisodeID)},
			{"ShowName", t.Clean(e.Name, true)},
			{"Logo", t.CleanURL(t.Image(e.Logo), true)},
			{"ShowEpisodeName", t.Clean(e.Title, true)},
			{"ShowEpisodeURL", t.CleanURL(e.URL, true)},
			{"BookmarkShow", ""},
			{"ShowDesc", t.Clean(e.Desc, false)},
			{"ShowFormat", "Podcast"},
			{"Lang", "KIMBisch"},
			{"Country", "KIMB"},
			{"ShowMime", "MP3"},
		}
	}
	return nil
}
