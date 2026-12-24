# Radio views

The views of a radio: the menu a radio shows, and the way to reach each part of it. The main JSON form is `/api/radios/{id}/radio/...`. The web preview and the two Radio-API formats (XML and JSON) show the same views. The menu as a tree is in [Radio-Tree.md](Radio-Tree.md), and the paths the Radio-API gives for these views are in [Radio-Routes.md](Radio-Routes.md). How the service builds the views and how the Radio-API maps them is in [Architecture.md](Architecture.md#radio-views).

## Access and format

- Base path: `/api/radios/{id}/radio` (no trailing slash). Only GET; there is no POST.
- The user must own the radio, or be an admin, who may view every radio. A merged radio shows the content of its merge target.
- Authentication: cookie or `Authorization: Bearer`, as the other `/api/` routes. The language comes from `Accept-Language` (`de` or `en`).
- All responses are JSON. Errors use the same JSON error format as the rest of `/api/`.
- Nextcloud (`nc`) stations are listed and their detail answers 200. Their links go to the Nextcloud route, see [Nextcloud stations](Architecture.md#nextcloud-stations).

## Paths

- `GET /api/radios/{id}/radio`: the root. The favorite categories come first, then the directories in the legacy order (the legacy app sorts its entries by key), and the `GUI-Code` directory last. The legacy order is kept so that the legacy output does not change.
	- `Radio stations` (German `Radiosender`) → `/api/radios/{id}/radio/stations`
	- `Podcast` → `/api/radios/{id}/radio/podcasts`
	- `Recent` → `/api/radios/{id}/radio/recent`
	- `Radio-Browser` → `/api/radios/{id}/radio/radio-browser`
	- `GUI-Code: <code>` → the root. The code is what claims the radio.
	- one directory per favorite category → `/api/radios/{id}/radio/category/{categoryId}` (no `type`, so both kinds)
	- `Stream` (only when `STREAM_JSON` is set) → `/api/radios/{id}/radio/own-streams`
- `GET /api/radios/{id}/radio/own-streams`: the own streams of the server (`STREAM_JSON`), the same for all radios; empty when it is off. A live stream is a station (`id` is its number); a stream that is not live is an episode whose `id` is its number alone, with no `X`. Both link to `.../radio/station/{n}`. Sorted as the legacy app: the episodes by ID, then the stations by name.
	- `GET /api/radios/{id}/radio/station/{n}` for an own stream: a live one is a `station`, one that is not live is an `episode` (`podcast_name` and `episode_name` are its name, `unread` is `false`). Own streams are not put in Recent.
- `GET /api/radios/{id}/radio/episodes/{n}` answers an own stream the same way (a live one as a `station`, one that is not live as an `episode`), so a radio plays a non-live stream by the ID it sees in the list.
- `GET /api/radios/{id}/radio/podcasts`: the podcasts without a category, then the categories that hold podcasts → `.../category/{categoryId}?type=podcast`.
	- `GET /api/radios/{id}/radio/podcast/{podcastId}`: the episodes of the podcast (see Side effects).
- `GET /api/radios/{id}/radio/stations`: the stations without a category, then the categories that hold stations → `.../category/{categoryId}?type=station`.
	- `GET /api/radios/{id}/radio/station/{stationId}`: the full view of a station. `stationId` is the database item ID, or the 32 hex Radio-Browser UUID.
- `GET /api/radios/{id}/radio/category/{categoryId}?type=station|podcast`: the items of that kind in the category. Without `type` (the favorites) it lists stations and podcasts.
- `GET /api/radios/{id}/radio/recent`: the last streams of the radio, newest first (stations, podcasts and Radio-Browser stations).
- `GET /api/radios/{id}/radio/radio-browser`: the Radio-Browser overview:
	- Länder (countries)
	- Sprachen (languages)
	- Kategorien (tags)
	- Am meisten gehört (top click)
	- Am höchsten bewertet (top vote)
	- `GET /api/radios/{id}/radio/radio-browser/{by}`: a list by `by`.
	- `GET /api/radios/{id}/radio/radio-browser/{by}/{term}`: a list by `by` and a term. The term is URL-encoded and is one path segment. Pages are selected with the `offset` query parameter.
	- Radio-Browser stations link to `/api/radios/{id}/radio/station/{uuid}`.
- `GET /api/radios/{id}/radio/episodes/{episodeId}`: the full view of an episode. `episodeId` is `<podcastId>X<n>`, e.g. `1001X2`. An own stream ID (1 to 999) is accepted too, see the own-stream bullets below. In the OpenAPI spec it is one string path parameter with the pattern `^([0-9]+X[0-9]+|[1-9][0-9]{0,2})$`, parsed in the handler, because a path segment holds one parameter.

## Previous page (`previous`)

The `previous` value is stateless: it follows the tree, not the user's history. It is the page the legacy app goes back to, except for Radio-Browser stations (the Radio-API keeps the last browse page per radio, see Architecture).

- root: empty
- `stations`, `podcasts`, `recent`, `radio-browser`: the root
- a station from the database: `category/{id}?type=station` if it has a category, else `stations`
- a podcast: `category/{id}?type=podcast` if it has a category, else `podcasts`
- an episode: its podcast, `podcast/{podcastId}`
- a category with `type`: its section (`stations` or `podcasts`)
- a category without `type` (a favorite): the root
- a Radio-Browser station: `radio-browser`
- `radio-browser/{by}`: `radio-browser`; `radio-browser/{by}/{term}`: `radio-browser/{by}`

## Response format

A list (root, podcasts, stations, a category, recent, the Radio-Browser lists, the episodes of a podcast):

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
	"logo" : "logo: an image path on this server, or an outside url; never empty"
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
	"logo" : "logo: an image path on this server, or an outside url; never empty"
}
```

- `unread` is `true` when the episode is not finished, the same flag the legacy `*` shows. Only podcast episodes have it. The client shows the mark; the name carries no `*`. In the episode view the value is the state after the call, which marks the episode read, so it is normally `false`.
- Links are absolute paths on the same host, built the same way the Radio-API builds its URLs.
- `logo` is never empty. It is the image route of the radio, `/api/radios/{id}/utils/image/{imageId}` (with `IMAGE_CACHE` on, or for an entry without a logo), `/logo-default.png`, or the logo outside; see [Architecture.md](Architecture.md#logos-and-the-image-cache). The preview of the web UI shows the logo of what it plays.

## Stream links

`stream` is the link the Radio-API gives this radio, built by the same code:

- A proxied station: `/api/radios/{id}/utils/stream/{stationId}`. Otherwise the station's stored URL, Radio-Browser stations too.
- A Nextcloud station: `/api/radios/{id}/utils/nextcloud/{stationId}`, whatever its proxy flag. See [Nextcloud stations](Architecture.md#nextcloud-stations).
- An own stream: `/api/radios/{id}/utils/stream/{n}` when it is proxied, else its URL (an own stream has no final-URL resolution).
- A proxied episode (full view): `/api/radios/{id}/utils/stream/{podcastId}X{n}`. Otherwise the episode URL, resolved to its final URL when the podcast says so, as the legacy episode view does. If the target cannot be reached, the stored URL is given.
- The path is the stream route of [the utilities](Architecture.md#stream-route-utilities). It carries no identity here: the logged in client plays it with its login cookie (the web UI does), or with its token. The Radio-API adds the `?radio_token=` of its radio to the same links (see Architecture).

## Side effects

There is no POST. Recent and the unread state change only in these cases:

- `GET .../radio/station/{stationId}` puts the station at the front of Recent. A Radio-Browser station also records the last stream and counts the click at Radio-Browser, as the legacy station play does.
- `GET .../radio/episodes/{episodeId}` sets the listening state: the episode is marked read, its podcast goes to the front of Recent, and the episode of the same podcast that was started before goes back to unread, if its window is still open.
- `GET .../radio/podcast/{podcastId}` sets the started episode of that podcast back to unread, if its window is still open, as the legacy episode list does.
- The window is 2 minutes (`service.Window`). It is kept in memory, so a restart ends all windows.
- The web app changes the unread state with `PUT /api/radios/{id}/items/{itemId}/episodes/{episodeId}/finished`, where `episodeId` is the episode number `n`. Last streams cannot be edited.
- Fetching a stream (the stream route or a direct URL) changes nothing.

## IDs

- `1` to `999`: own streams of the server (`STREAM_JSON`), the same for all radios; see [Architecture.md](Architecture.md#own-streams)
- `1000` and up: stations and podcasts in the database
- 32 hex digits: Radio-Browser stations
- `<podcast id>X<nr>`: episodes

Favorites are categories with the favorite flag. They are listed after the root entries, as in the legacy app.
