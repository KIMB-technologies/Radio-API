
# API Optim.
> A sub step of step 8

This focusses on the OpenAPI API under /api/

- The current structure for the /app/ is good.
- Swagger allows to group endpoints as via tags, would be great to have those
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
		- PUT /api/radios/{id}/items/{itemId}/episodes/{episodeId}/finished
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
		- GET /api/radio/<....>
		- Described in detail below
- Endpoints to be removed
	- GET /api/radios/{id}/items/{itemId}/play
		- For the new/ unread status, but this status changes when a radio plays, not the backend/ app)
		- The current /play also provides the proxy, but this is done by stream.php and if we to get proxy link, we can use `/api/radio/station/{id}`
	- GET /api/radios/{id}/items/{itemId}/episodes/{episodeId}/play (same as item play)
	- GET /api/radios/{id}/last-streams (radio browser focus, we do not need it for the app backend)
	- GET /api/radios/{id}/browser-stations/{stationId}/play (same a the two other /play above)
	- GET /api/radios/{id}/items/{itemId}/episodes 
		- We will use `/api/radio/podcast/{id}` to list all episodes, but need `/api/radios/{id}/items/{itemId}/episodes/{episodeId}/finished` to change the status.


## New JSON Radio-API for preview
This api endpoints will be used by the web preview. The API models the views, paths of the two JSON and XML real Radio-APIs.
This new JSON API defines the internal methods and processed in Go and the XML, JSON radio apis map via Go interally to the same function. Hence, when implementing more functions, the mapping/ transaction layer need to be updated to match this new JSON API.

- All lives `GET /api/radio/<....>` is documented in the main Swagger yaml and has the tag/ group `radio`.
- The authentication is the same als the other /api/ endpoints, cookie or auth header with token. Language builds on the accept-lang header
- All responses are JSON
- Directories, paths are inspired by the APIs documented in  legacy/docs and the two JSON, XML radio APIs.


### Response format (JSON)

A standard simple list format, lists of stations, podcasts, episodes list and navigation directories:
```json

{
	"previous" : "url to previous url in the typical tree (not a user history needed); like episode to podcast, stations to station list, a category to all categories, if in doubt to go to main root view", 
	"items" : [ // list of times, one example per types
		{
			"type" : "dir",
			"url" : "the url to open/ view the dir",
			"name" : "the name to show as link"
		},
		{
			"type" : "station",
			"url" : "the url to open the station details",
			"id" : "station id (item id)",
			"name" : "name to show"
		},
		{
			"type" : "podcast",
			"url" : "the url to the list of episodes",
			"id" : "podcast id (item id)",
			"name" : "name to show "
		},
		{
			"type" : "episode",
			"url" : "the url to open the episode details",
			"id" : "episode id (<podcast item id>X<nr>)",
			"name" : "episode name to show (with the * to indicate new/ unread)"
		},

	]
}

```

The full lists for a station
```json
{
	"previous" : "url to previous url in the typical tree (not a user history needed); station to stations list", 
	"type" : "station",
	"id" : "station id (item id)",
	"name" : "station name",
	"stream" : "stream url (direct or to proxy currently /stream.php ..., use the radio's mac or rid in url)", 
	"description" : "station description",
	"logo" : "logo url",

}
```

The full lists for a podcast episode
```json
{
	"previous" : "url to previous url in the typical tree (not a user history needed); episode to podcast list", 
	"type" : "episode",
	"id" : "episode id (<podcast item id>X<nr>)",
	"podcast_name" : "podcast name",
	"episode_name" :  "episode name to show (with the * to indicate new/ unread)",
	"stream" : "stream url (direct or to proxy currently /stream.php ..., use the radio's mac or rid in url)", 
	"description" : "podcast episode description",
	"logo" : "logo url",

}
```
  
### URL/ Path scheme
- `GET  /api/radio/`
	- Root view with directories
		- Podcast (url to `/api/radio/podcasts`)
		- Radiosender (url to `/api/radio/stations`)
		- Recent (url to `/api/radio/recent`)
		- Radio-Browser (`/api/radio/radio-browsers`)
		- Own Stream (later, url to `/api/own-streams`) 
		- GUI-Code: xxx (url to `/api/radio/`)
	- Remember to include favorite categories
		- e.g, "My Fav" (url to `/api/radio/category/{id}`)
- `GET  /api/radio/podcasts`
	- List of all podcasts without category
		- `GET /api/radio/podcast/{id}`
			- The full view of a podcast (lists all episodes)
	- the categories having podcasts
		- `GET /api/radio/category/{id}`
			- The items in this category (it may show radio stations and podcasts, of they are in the same category)
			- Stations, podcasts link to (`/api/radio/station/{id}, /api/radio/podcast/{id}`)
- `GET  /api/radio/stations`
	- List of all stations without category 
		- `GET /api/radio/station/{id}`
			- The full view of a station 
	- and the categories having stations
		- `GET /api/radio/category/{id}` (same as above)
			- The items in this category (it may show radio stations and podcasts, of they are in the same category)
			- Stations, podcasts link to (`/api/radio/station/{id}, /api/radio/podcast/{id}`)
- `GET  /api/radio/recent`
	- List the items from recent and link to `/api/radio/station/{id}, /api/radio/podcast/{id}`
- `GET  /api/radio/radio-browser`
	- Shows the radio browser overview
		- Länder
		- Sprachen
		- Kategorien
		- Am meisten gehört
		- Am höchsten bewertet
	- Urls in `/api/radio/radio-browser` follow the by/ term system as below:
		- Only By: /api/radio/radio-browser/{by value}
		- By and Term: /api/radio/radio-browser/{by value}/{term value} (make sure to properly url encode term values)
		- Pages are via offset get param
	- Pages with stations will then link to `/api/radio/station/{id}` with the UUID station id format
- `GET /api/own-streams` (later, nothing special, just a list of items)