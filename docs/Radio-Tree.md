# Radio tree

The tree of a radio as the preview (`/app/radios/{id}/preview`) and the radio protocols (XML and JSON) show it. The source of truth is the JSON API `/api/radios/{id}/radio/...` (described in [Radio-Views.md](Radio-Views.md)): each level names its path, and the names are the ones the API returns (German when the page is German, the German name in brackets below). The preview uses only these GET views and the finished route `PUT /api/radios/{id}/items/{itemId}/episodes/{episodeId}/finished`, which changes the unread state of an episode.

The paths the Radio-API gives for these entries are in [Radio-Routes.md](Radio-Routes.md). The order in this tree is for reading. The API returns the root in the legacy order (see [Radio-Views.md](Radio-Views.md)).

Tree syntax: children are indented with a tab, a parent ends with →, leaves (no →) are items to play or listen to. Hints are in [].

ROOT → [GET /api/radios/{id}/radio, the start page]
	Favorite Category → [one entry per favorite category, listed first; GET .../radio/category/{categoryId}]
		Item [station: plays; podcast: opens its episodes; both kinds of the category]
		Item [station, podcast of the category]
	Podcast → [GET .../radio/podcasts] [German: Podcast; every category that holds podcasts is listed here, favorites too]
		Category One → [GET .../radio/category/{categoryId}?type=podcast; only podcasts]
			Podcast Three → [GET .../radio/podcast/{podcastId}]
				Episode One [GET .../radio/episodes/{podcastId}X1; plays and marks it read]
				Episode Two [GET .../radio/episodes/{podcastId}X2]
				...
		Podcast One → [GET .../radio/podcast/{podcastId}; unread episodes first, each with its unread flag]
			Episode One [unread: the flag is true]
			Episode Two [read: the flag is false]
			...
		Podcast Two → [a podcast without a category]
			...
	Radio stations → [GET .../radio/stations] [German: Radiosender; every category that holds stations is listed here, favorites too]
		Category One → [GET .../radio/category/{categoryId}?type=station; only stations]
			Station One [GET .../radio/station/{stationId}; plays]
			Station Two
		Station Three [a station without a category]
		Category Two →
			Station Four
	Radio-Browser → [GET .../radio/radio-browser; the overview]
		Countries → [GET .../radio-browser/countries] [German: Länder; the names carry the ISO code, e.g. "AD - Andorra"]
			Germany → [GET .../radio-browser/countries/{country}; the first entry "Alle Bundesländer" lists the stations of the whole country, then the states]
				Alle Bundesländer → [GET .../radio-browser/country-all/{country}; stations]
				Bayern → [GET .../radio-browser/states/{state}; stations]
					Station [Radio-Browser station: plays and counts the click]
					...
				Nordrhein-Westfalen → ...
				...
			AD - Andorra → ...
			...
			Nächste Seite → [GET .../radio-browser/countries?offset=50; more countries]
		Languages → [GET .../radio-browser/languages] [German: Sprachen]
			english → [GET .../radio-browser/languages/english; stations]
				Classic Vinyl HD
				Radio Armisa
				...
				Nächste Seite → [GET .../radio-browser/languages/english?offset=50]
			spanish →
			german →
			french →
			...
		Tags → [GET .../radio-browser/tags] [German: Kategorien; the Radio-Browser tags, not the categories of this radio]
			pop → [GET .../radio-browser/tags/{tag}; stations]
			usa →
			...
		Top Click → [GET .../radio-browser/topclick; stations, most clicked first] [German: Am meisten gehört]
			Station
			...
			Nächste Seite → [GET .../radio-browser/topclick?offset=50]
		Top Vote → [GET .../radio-browser/topvote; stations, most voted first] [German: Am höchsten bewertet]
			Station
			...
	Recent → [GET .../radio/recent; the last streams of the radio, newest first; German name not translated yet]
		Station [a station of the radio that was played; GET .../radio/station/{stationId}]
		Podcast [a podcast of the radio that was opened; GET .../radio/podcast/{podcastId}]
		Station [Radio-Browser station that was played]
		...
	Stream → [only with STREAM_JSON; GET .../radio/own-streams; the own streams of the server, the same for all radios]
		Station [a live own stream; GET .../radio/station/{n}]
		Episode [an own stream that is not live, with no number; GET .../radio/station/{n} or .../radio/episodes/{n}, answered as an episode]
		...
	GUI-Code: Z9JU9 [the code to claim the radio; the entry links to the root, where the code is shown; it is listed last]
