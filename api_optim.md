
# API Optim.
> A sub step of step 8

This focusses on the OpenAPI API under /api/ and the radio views it serves under `/api/radios/{id}/radio/...`.
Status and open points: [step8-plan.md](step8-plan.md), substep "Clear modern API for radio access".

- The current structure for the /app/ is good.
- Swagger groups the endpoints by tags (in this order):
	- app
		- POST /api/register
		- POST /api/login
		- POST /api/logout
		- GET /api/me
		- GET /api/radio-browser/search (new name for /api/radio-browser/stations)
	- app_radios
		- GET /api/radios
		- POST /api/radios/claim
		- DELETE /api/radios/{id}
		- POST /api/radios/{id}/unclaim
		- GET /api/radios/{id}/merge
		- PUT /api/radios/{id}/merge
		- DELETE /api/radios/{id}/merge
		- GET /api/radios/{id}/radio-browser-latest (recent Radio-Browser items of the radio, for the app GUI; the radio id selects which recent items; renamed from `last-streams`, same data)
	- app_radios_items
		- GET /api/radios/{id}/categories
		- POST /api/radios/{id}/categories
		- PUT /api/radios/{id}/categories/{categoryId}
		- DELETE /api/radios/{id}/categories/{categoryId}
		- GET /api/radios/{id}/items
		- POST /api/radios/{id}/items
		- GET /api/radios/{id}/items/{itemId}
		- PUT /api/radios/{id}/items/{itemId}
		- DELETE /api/radios/{id}/items/{itemId}
		- PUT /api/radios/{id}/items/{itemId}/episodes/{episodeId}/finished (`episodeId` is the episode number, as today)
	- app_admin
		- GET /api/admin/users
		- POST /api/admin/users
		- PUT /api/admin/users/{id}
		- DELETE /api/admin/users/{id}
		- GET /api/admin/radios
		- POST /api/admin/radios
		- PUT /api/admin/radios/{id}
		- GET /api/admin/export
		- POST /api/admin/import
	- radio
		- All `GET /api/radios/{id}/radio/...` routes, described below (there is no POST)
- Endpoints to be removed (the web UI is changed in the same step)
	- GET /api/radios/{id}/items/{itemId}/play
		- Replaced by `GET /api/radios/{id}/radio/station/{stationId}`, which also puts the station in Recent; the stream URL is in the view (`stream`)
	- GET /api/radios/{id}/items/{itemId}/episodes/{episodeId}/play
		- Replaced by `GET /api/radios/{id}/radio/episodes/{episodeId}`, which also sets the listening state; the stream URL is in the view
	- GET /api/radios/{id}/browser-stations/{stationId}/play
		- Replaced by `GET /api/radios/{id}/radio/station/{uuid}`
	- GET /api/radios/{id}/items/{itemId}/episodes
		- Replaced by `GET /api/radios/{id}/radio/podcast/{podcastId}` to list the episodes; the finished state still changes with `PUT .../episodes/{episodeId}/finished`
- Renamed, not removed: GET /api/radios/{id}/last-streams becomes GET /api/radios/{id}/radio-browser-latest


## Radio views: `/api/radios/{id}/radio/...`
The main JSON API for the views of a radio. The preview uses it, and the two legacy Radio-APIs (XML and JSON) use the same views.

- Base path: `/api/radios/{id}/radio` (no trailing slash). The user must own the radio, or be an admin (admins may view every radio). A merged radio shows the content of its merge target, as elsewhere.
- Authentication: cookie or `Authorization: Bearer` token, as the other /api/ routes. Language from the `Accept-Language` header (de or en).
- All responses are JSON. Errors use the same JSON error format as the rest of /api/.
- Nextcloud stations are listed and their detail answers 200; their stream is not supported yet, so `stream.php` answers 501 (as in the legacy API).

### Paths
- `GET /api/radios/{id}/radio` (root view). Order: the favorite categories first, then the dirs below by name, the `GUI-Code` dir last (this is the legacy order: the legacy sorts its entries by key)
	- dir `Radio stations` (German: `Radiosender`) → `/api/radios/{id}/radio/stations`
	- dir `Podcast` → `/api/radios/{id}/radio/podcasts`
	- dir `Recent` → `/api/radios/{id}/radio/recent`
	- dir `Radio-Browser` → `/api/radios/{id}/radio/radio-browser`
	- dir `GUI-Code: <code>` → the root; the code is what claims the radio
	- one dir per favorite category, first in the list → `/api/radios/{id}/radio/category/{categoryId}` (no `type`, so both kinds)
	- Own Stream: later (step 11) → `/api/radios/{id}/radio/own-streams`
- `GET /api/radios/{id}/radio/podcasts`: the podcasts without a category, then the categories that hold podcasts → `.../category/{categoryId}?type=podcast`
	- `GET /api/radios/{id}/radio/podcast/{podcastId}`: the episodes of the podcast (see Side effects)
- `GET /api/radios/{id}/radio/stations`: the stations without a category, then the categories that hold stations → `.../category/{categoryId}?type=station`
	- `GET /api/radios/{id}/radio/station/{stationId}`: the full view of a station (`stationId` is the database item ID, or the 32 hex Radio-Browser UUID)
- `GET /api/radios/{id}/radio/category/{categoryId}?type=station|podcast`: the items of that kind in the category. Without `type` (the favorites) it lists stations and podcasts.
- `GET /api/radios/{id}/radio/recent`: the last streams of the radio, newest first (stations, podcasts and Radio-Browser stations)
- `GET /api/radios/{id}/radio/radio-browser`: the Radio-Browser overview
	- Länder
	- Sprachen
	- Kategorien
	- Am meisten gehört
	- Am höchsten bewertet
	- `GET /api/radios/{id}/radio/radio-browser/{by}`: a list by `by`
	- `GET /api/radios/{id}/radio/radio-browser/{by}/{term}`: a list by `by` and term (the term is URL encoded, one path segment); pages are selected with the `offset` query parameter
	- Radio-Browser stations link to `/api/radios/{id}/radio/station/{uuid}`
- `GET /api/radios/{id}/radio/episodes/{episodeId}`: the full view of an episode. `episodeId` is `<podcastId>X<n>`, e.g. `1001X2`.

The OpenAPI spec has `episodeId` as one string path parameter with the pattern `^[0-9]+X[0-9]+$`, parsed in the handler. A path segment can hold only one parameter, so `{podcastId}X{n}` is not a route. The URL clients see is the same.

### Previous (`previous`)
Stateless: it follows the tree, not the user's history. It is the same place the legacy page goes back to, except for Radio-Browser stations (see the Stage B note in step8-plan.md).
- root: empty
- `stations`, `podcasts`, `recent`, `radio-browser`: the root
- station from the database: `category/{id}?type=station` if it has a category, else `stations`
- podcast: `category/{id}?type=podcast` if it has a category, else `podcasts`
- episode: its podcast, `podcast/{podcastId}`
- category with `type`: its section (`stations` or `podcasts`)
- category without `type` (a favorite): the root
- Radio-Browser station: `radio-browser`
- `radio-browser/{by}`: `radio-browser`; `radio-browser/{by}/{term}`: `radio-browser/{by}`

### Response format (JSON)

A list (root, podcasts, stations, category, recent, Radio-Browser lists, the episodes of a podcast):
```json
{
	"previous" : "url to the previous page, as above, empty for the root",
	"items" : [
		{
			"type" : "dir",
			"url" : "the url to open/ view the dir",
			"name" : "the name to show as link"
		},
		{
			"type" : "station",
			"url" : "the url to open the station details",
			"id" : "station id (database item ID or 32 hex Radio-Browser UUID)",
			"name" : "name to show"
		},
		{
			"type" : "podcast",
			"url" : "the url to the list of episodes",
			"id" : "podcast id (database item ID)",
			"name" : "name to show"
		},
		{
			"type" : "episode",
			"url" : "the url to open the episode details",
			"id" : "episode id (<podcast id>X<nr>)",
			"name" : "episode name to show",
			"unread" : true
		}
	]
}
```

The full view of a station:
```json
{
	"previous" : "url to the previous page, as above",
	"type" : "station",
	"id" : "station id (database item ID or 32 hex Radio-Browser UUID)",
	"name" : "station name",
	"stream" : "stream url, see below",
	"description" : "station description",
	"logo" : "logo url or empty"
}
```

The full view of an episode:
```json
{
	"previous" : "url to the previous page, as above (the podcast)",
	"type" : "episode",
	"id" : "episode id (<podcast id>X<nr>)",
	"podcast_name" : "podcast name",
	"episode_name" : "episode name",
	"unread" : true,
	"stream" : "stream url, see below",
	"description" : "episode description",
	"logo" : "logo url or empty"
}
```

- `stream` is the same link the Radio-API gives this radio, built by the same code:
	- a station: `stream.php?id=<stationId>` plus `&mac=<MAC>` or `&rid=<RID>` if it is proxied; otherwise the station's URL as stored (Radio-Browser stations too)
	- an episode (full view): `stream.php?id=<podcastId>&eid=<n>` plus the radio identifier if the podcast is proxied; otherwise the episode URL, resolved to its final URL when the podcast says so (as the legacy episode view does; an unreachable target gives the stored URL)
	- the radio identifier is exposed to the browser, as decided (later stage: headers or cookies)
- `unread` is `true` when the episode is not finished (the same flag the legacy `*` shows). Only podcast episodes have it. The client shows the mark; there is no `*` in the name. In the episode view the value is the state after the call, which marks the episode read, so it is normally `false`.
- Links are absolute paths on the same host, built like the Radio-API builds its URLs.

### Side effects
There is no POST. Recent and the unread status change only in these cases:
- `GET .../radio/station/{stationId}` puts the station at the front of Recent. For a Radio-Browser station it also records the last stream and counts the click at Radio-Browser, as the legacy station play does.
- `GET .../radio/episodes/{episodeId}` sets the listening state: the episode is marked read (finished), its podcast goes to the front of Recent, and the episode of the same podcast that was started before goes back to unread, if its window is still open.
- `GET .../radio/podcast/{podcastId}` sets the started episode of that podcast back to unread, if its window is still open (the legacy episode list does this).
- The window is 2 minutes (`playback.Window`). It lives in memory, not in SQLite, as in the legacy app; a restart ends all windows.
- The web app changes the unread status with `PUT .../items/{itemId}/episodes/{episodeId}/finished`. The last streams cannot be edited.
- Fetching a stream (`stream.php` or a direct URL) changes nothing.

### Abstraction: one set of views
- `internal/service` holds the views: stateless, typed, without URLs. A list has entries with a typed target (section, category with its type, podcast, station, episode, Radio-Browser by, term and offset) and the flags the legacy formats need (unread, last entry, logo, service).
- The new JSON API (`internal/api`, `radio_views.go`) maps these views to the JSON above and the targets to `/api/radios/{id}/radio/...` paths. Its handlers only authenticate, call the service and write JSON.
- The Radio XML and JSON APIs (`internal/radioapi`) use the same views. Their core loses its own directory and navigation code and maps the targets to its own paths, query parameters (`tid`, `id`, `cat`, `go` and so on) and output format. It keeps its own `previous` for Radio-Browser stations, which comes from the last browse page (state of the legacy protocol). The legacy output does not change: the comparison in step8-plan.md must stay green.
- A new radio API maps the same views to its own format.

### IDs
- 1 to 999: own streams (step 11, not in this substep)
- 1000 and up: stations and podcasts in the database
- 32 hex digits: Radio-Browser stations
- `<podcast id>X<nr>`: episodes
- Favorites are categories with the favorite flag; they are listed after the root entries, as in the legacy app
