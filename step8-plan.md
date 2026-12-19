# Step 8: Radio protocol (XML and JSON) in Go

Working notes for step 8 of [ROADMAP.md](ROADMAP.md). The legacy PHP app in `legacy/php/` is the source of truth.

## Decisions

- `internal/natural`: `Less` moved from `podcast.naturalLess` (case-insensitive natural order). `podcast` uses `natural.Less`.
- `store.RegisterRadio`: exactly one of MAC or RID is passed; a new radio gets that identifier and the other one stays NULL (roadmap step 8, human decision: no generated value that a real radio could collide with). SQLite's UNIQUE allows many NULLs. A radio therefore has a MAC (XML radio) or a RID (JSON radio), as on the device. Legacy radios that have both keep both.
- Stream links carry `&mac=` for radios with a MAC, and `&rid=` for JSON radios. JSON radios do not send their `Authorization` header to audio streams, so the RID must be in the link. `stream.php` accepts `rid` as a parameter besides the header.
- Categories: the root of a type lists only the items without a category; an item in a category is listed only in that category (legacy `getListOfItems`).
- Recent (`/recent`, DisplayTree): the top-level Recent directory lists `last_streams` of the radio, newest first. It holds the stations and podcasts of the radio that were played and the Radio-Browser stations; own streams (step 11) are not recorded. A station is recorded when it is played, an episode when it is opened (the moment the listening state starts). A podcast entry opens its episodes, the others play. The radio's Radio-Browser menu has no "My Last" entry any more.
- Last streams: one quota per radio, `browserLastMax` (40), shared by all kinds of entry. Every add trims the least recently played entries of the radio. The JSON API `GET /api/radios/{id}/radio-browser-latest` (renamed from `last-streams`) still lists only the Radio-Browser stations; the edit page shows those.
- `internal/radioapi` (core, independent of the format):
  - `radioapi.New(Options{Store, Tracker, Podcasts, Browser, Bundle, Client, Now})`.
  - `Serve(ctx, rd, Request{Text, Path, Query, JSON}) (Page, error)` builds the page.
  - The radio comes through `radioapi.WithRadio(ctx, rd)`, set by the radio server after authentication.
  - `Respond(w, r, Format)` maps path `/` to an empty path, returns 401 without a radio, 500 on error, and otherwise calls `Send` with the legacy headers.
  - `Format{JSON, ContentType, Lang, Write}` is the only format-specific part.
  - `Text{Msgs, Secure, Base}` cleans texts, URLs and logos.
- IDs (new scheme, human comment below): own streams 1 to 999 (step 11, not supported yet), database stations and podcasts from 1000 (the `items.id` column, `CHECK (id >= 1000)`), Radio-Browser stations their 32 hex digits, episodes `<podcast ID>X<episode number>`. Legacy IDs (`1000+i`, `3000+i`) are not used. Favorites are categories with the favorite flag (sorted with an `A` prefix), replacing `FAVORITE_ITEMS`.
- Formats: `internal/radioapi/xmlapi` and `internal/radioapi/jsonapi` each have:
  - `radio-*.yaml`: the OpenAPI spec, embedded as `Spec`.
  - `api.gen.go`: generated with `oapi-codegen` (`types,std-http-server`).
  - `api.go`: `format`, the server methods and `NewHandler(core)`.
  - `writer.go`: `Write(radioapi.Page) string`.
- JSON writer: an ordered `object` type and a PHP-compatible pretty encoder (`quote`, `encode`). `clearID` builds the directory and page IDs, `idValue` writes numeric IDs as numbers and hex IDs as strings. Checked against `legacy/php/classes/OutputJSON.php`: station Info, Full and Play; episode Info (feed), Full and Play; podcast; directory; index chain.
- Radio server (`internal/radioserver`): login stub, MAC for XML and RID for JSON, 303 to `/app/` when unauthenticated (except `yesStay`; `stream.php` answers 401 with the legacy text), `stream.php` through `ProxyStation`/`ProxyEpisode` and `playback.Play`. Errors use HTTP codes (400, 401, 404, 501, 502, 500).
- Services and adapters share one set of dependencies, built once in `cmd/radio-api`: outbound client, podcast loader, Radio-Browser client, playback tracker, service. Both `internal/api` and the radio routes get the same service.
- Radio-Browser answers are cached in memory for `CACHE_EXPIRE` (human comment below).

## Substep: internal service layer

Goal: one internal Go layer between the external routes and the internal packages. Adding a fourth API (e.g. "Radio xyz") must only need a new adapter on top of this layer. Rules in AGENTS.md ("Internal service layer").

Layers, from outside in:

1. Adapters (one per external route): `internal/api` (OpenAPI JSON, `/api/`), `internal/radioapi/xmlapi`, `internal/radioapi/jsonapi`, later more. They authenticate, parse, call the service and write their format.
2. Legacy radio protocol (`internal/radioapi` core): the page and directory logic of the PHP Radio-API (dispatch, legacy texts, `Page`/`Entry`), shared by the XML and JSON radio formats. It uses only the service. A new radio API with a different navigation may skip it and use the service directly.
3. Service (`internal/service`): all radio tasks as Go methods on domain types, no `net/http` request or format types.
4. Internal packages: `store`, `podcast`, `browser`, `playback`, `proxy`, `outbound`, `cache`.

Plan:

- Create `internal/service` with `service.New(Options{Store, Client, Podcasts, Browser, Tracker, Now})`; `cmd/radio-api` creates the dependencies once and passes the same service to all adapters (today `api.New` and `radioapi.New` each build their own loader, Radio-Browser client and tracker).
- Move into the service what both sides have today:
  - content radio of a radio (`api.stateRadioID`, `store.ContentRadioID`) and merges
  - stations, podcasts, categories (list, get, create, update, delete), with the ownership check for users (today `api.ownRadio`)
  - podcast feeds and episodes (`api.episodeAt`, `radioapi.episodeNumber`, the `nextcloudType` constants of both)
  - playback state (touch, start, forget, finished)
  - Radio-Browser search, station lookup, last streams, click counting, and the in-memory cache of Radio-Browser answers (human comment below)
  - play decisions: return a description of what to play (URL, redirect, final URL, proxy), the adapter does the HTTP part with `playback.Play`
- Introduce the new ID scheme there (human comment below), so all adapters use the same IDs.
- `internal/api` handlers then only authenticate, map API types to service types and map service errors to status codes.
- `radioapi.Core` gets the service instead of `Store`, `Tracker`, `Podcasts`, `Browser`.
- Tests: service tests for the logic; adapter tests keep checking the wire formats.

Progress:

- [x] `internal/service` package with options and shared dependencies
- [x] move shared logic (content radio, items, categories, podcasts, playback, Radio-Browser, play decisions)
- [x] new ID scheme in the service
- [x] `internal/api` uses the service
- [x] `radioapi` core uses the service
- [x] one set of dependencies created in `cmd/radio-api`

## Deviations (documented in Readme.md, section "Differences from the PHP version")

- No logo cache (step 9).
- No track parameter (music).
- Category names may contain any characters (up to 200).
- No separate unknown-request log (the access log covers it).
- Last-browse state is kept in memory.
- `m3u.php` is not served.
- Own streams are not supported (step 11).
- Nextcloud `nc` stations are listed, but play fails with 501 (human comment below).
- `image.php` is skipped.
- `media/default.png` is not served yet; `media/` URLs return 404 (step 9; human comment below).
- Radio-Browser answers are cached in memory (`CACHE_EXPIRE`); the cache is not part of the JSON dump.
- Per-radio unread state replaces the per-user `UnRead`.
- XML writes every episode with the full field set; the play status is ignored, as in OutputXML::addEpisode.
- Query parameters are read raw, not through the generated typed params.
- Station, podcast and episode IDs are the new scheme (human comment below), not the legacy `1000+i` and `3000+i`.
- Unidentified requests to `/` redirect to `/app/`, not to `/gui/`.
- Stream errors have HTTP status codes (400 no or invalid ID, 401 no identity, 404 unknown item, 501 not playable, 502 upstream) and plain text; the legacy `<Error>` bodies are not sent (human comment below).
- Unknown station IDs in the list or search give the error directory, not an empty page.

## Progress

- [x] `natural` package
- [x] `identify.go` with tests
- [x] `radioapi` core (browse, text, respond; tests pass)
- [x] i18n move (`radio.*` keys)
- [x] `xmlapi` (spec, generated code, `api.go`, `writer.go`, tests)
- [x] `jsonapi` (spec, generated code, `api.go`, `writer.go`, tests)
- [x] gofmt, vet and `go test ./...` are green
- [x] internal service layer (see the substep above)
- [x] radio server (authentication, routing to XML or JSON)
- [x] wiring: `internal/server`, `cmd/radio-api`, `internal/api` (serves `/api/radio-xml.yaml` and `/api/radio-json.yaml`), Swagger dropdown with the three specs
- [x] legacy comparison on `localhost:8080` (XML and JSON), see Verification below
- [x] `Readme.md` (radio routes, IDs, specs)
- [x] Clear modern API for radio access (details: [api_optim.md](api_optim.md))
  - Status: done. Stage A (service views, `/api/radios/{id}/radio/...` handlers, spec, web UI) and Stage B (radioapi on the views) are in. Gate: `gofmt`, `go vet ./...` and `go test ./...` pass; the 106 golden files of the legacy output (`internal/radioserver/testdata/golden`) are byte-identical to the output before Stage B; live comparison with the PHP app: the same 26 requests for an XML radio and for a JSON radio, each run on a fresh Go store and with the PHP listening state reset. Podcast and station IDs are normalized (they follow the new ID scheme). Seven differences remain, all intended (see DisplayTree.md): the Recent directory on the start page and the `/recent` route (PHP has neither: `/recent` answers the start page), and My Last dropped from the Radio-Browser overview. Everything else is identical, including station and episode play, the listing state and the unknown-ID cases. The `?toggleUnRead` request was removed afterwards (the web app uses `PUT .../finished`), so its golden cases are gone too.
  - Main JSON API `/api/radios/{id}/radio/...`: all views and directories of a radio. Only GET, no POST. The user must own the radio, or be an admin (admins may call every path).
  - The service holds the views (typed, no URLs). The new JSON API, the Radio XML and the Radio JSON adapters all use them, so the navigation exists once.
  - Spec: a top-level `tags:` list (`app`, `app_radios`, `app_radios_items`, `app_admin`, `radio`) with every operation tagged.
  - Decisions (answered by the user):
    - Paths: every radio path is under `/api/radios/{id}/radio/`; no POST and no `/start` routes.
    - Side effects are accepted (the legacy radios cannot change, and the new API is no smarter): `GET .../station/{stationId}` puts the station in Recent (a Radio-Browser station also records the last stream); `GET .../episodes/{episodeId}` sets the listening state (read, podcast in Recent, the earlier started episode back to unread within its window); `GET .../podcast/{podcastId}` reverts a started episode within its window. The window is 2 minutes, in memory.
    - The web app changes the unread status only with `PUT /api/radios/{id}/items/{itemId}/episodes/{episodeId}/finished` (`episodeId` = number `n`). Last streams cannot be edited.
    - `stream` exposes the radio's MAC or RID (`/stream.php?id=...&mac=...` or `&rid=...`) until streams take headers or cookies (later stage).
    - `GET /api/radios/{id}/last-streams` is renamed to `GET /api/radios/{id}/radio-browser-latest`. It keeps the Radio-Browser items the edit page shows.
    - Episodes carry a boolean `unread`, not a `*` in the name.
    - Typos fixed: `radio-browser`; own streams at `/api/radios/{id}/radio/own-streams` (step 11, not in this substep).
    - Episode detail: `GET /api/radios/{id}/radio/episodes/{episodeId}`, with `episodeId` = `<podcastId>X<n>`.
    - Root: the legacy start-page order, with the GUI code as a dir entry `GUI-Code: <code>` to the root. DisplayTree.md shows favorites first and the code last; the legacy order is kept so the legacy output does not change.
    - Categories: the view takes `type` (station or podcast); a typed category goes back to its section, a favorite (no `type`, both kinds) goes back to the root. A station or podcast in a category goes back to its typed category page.
  - Checked against the code (what the views must reproduce):
    - Route: `episodeId` is one path parameter (`^[0-9]+X[0-9]+$`), because ServeMux allows one wildcard per segment. The URL is unchanged.
    - `unread` = not finished. Starting an episode marks it finished (legacy `playback.Tracker.Start`), so the edit page checkbox and `unread` agree.
    - Stream links: the same code as the Radio-API (`stationURL`; `episodeLink` with sloppy off for the episode view).
  - Stage A (additive):
    - Service `views.go`: stateless views for the root, favorites, podcasts, podcast, stations, station, category (with `type`), recent, Radio-Browser overview, lists and pages, and episode. The station and episode views call the existing play logic (`PlayItem`, `PlayEpisode`, `PlayBrowserStation`), so the side effects sit in one place.
    - `internal/api/radio_views.go`: handlers that only authenticate, call the service and write JSON.
    - Spec: the `/api/radios/{id}/radio/...` GET paths (episode id as one string parameter), `radio-browser-latest`, `/api/radio-browser/stations` renamed to `/api/radio-browser/search`, tags on every operation; regenerate `api.gen.go`.
    - Removals: the four endpoints in api_optim.md (HTTP handlers only), plus the rename of `last-streams`. The service play methods stay, because `radioapi` core calls `PlayItem`, `PlayEpisode` and `PlayBrowserStation`. Grep the callers before each deletion.
    - Web UI, same step: the edit page has no `/play` audio source any more. A play button calls the detail GET (`radio/station/{id}` or `radio/episodes/{episodeId}`) and sets the audio `src` to the returned `stream`. Also `internal/web/static/app.js`: the episode list (lines 139 to 188, from `radio/podcast/{podcastId}`), the browser station (275), the search path (299), last streams (308, path changed to `radio-browser-latest`; `edit.html` line 67 stays). The episode id `<podcastId>X<n>` maps to `n` for `PUT .../finished`.
    - Tests: wire format per entry type; `previous` per rule; a Radio-Browser term with `/`, spaces and umlauts as one path segment; de and en by Accept-Language; access (owner, admin, other user refused as the other `/api/radios` routes do); station GET puts it in Recent; episode GET sets the state (unread false in its view) and puts the podcast in Recent; podcast GET reverts a started episode within the window; the finished checkbox and `unread` agree; fetching a stream changes nothing.
  - Stage B (done): the radioapi core maps the views to the legacy pages. Its own directory logic (catalog, categories, sections, Radio-Browser menus and paging) is removed, not copied; what stays is the legacy part: URLs, page titles and previous pages, the legacy messages, and the last Radio-Browser page per radio. The adapter keeps its own `Prev` for Radio-Browser stations (the last browse page, per radio, in memory, as today) and builds the legacy URLs. Gate (as run): `go test ./...`, the xmlapi and jsonapi tests, the golden files and the live comparison above; the only differences are the intended ones named in the status.
  - Docs to update with the change: this file, `ROADMAP.md` step 8, `AGENTS.md` (one line on the views in the service layer, already added), the `Readme.md` endpoint list, and `api_optim.md` where a decision changes. The step 7 note in `ROADMAP.md` about the cookie on the play endpoints stays as history.
  - Decided: a Radio-Browser station GET counts the click at Radio-Browser, as the legacy station play does (approved with the plan).
  - Out of scope (at the time): the preview UI (done later, see below), own streams (step 11), stream headers and cookies (later stage).
- [x] Preview interface (third substep of step 8, after the clear modern API, see `DisplayTree.md`)
  - Status: done. The preview is at `/app/radios/{id}/preview` for the owner of a radio and for admins (the user's radio list has a Preview button next to Edit; the admin radio list links to the edit and preview pages of every radio).
  - It uses only the GET views of `/api/radios/{id}/radio/...` and `PUT .../items/{itemId}/episodes/{episodeId}/finished`. Views are followed by the URLs the server gives; a station or episode is played from the stream of its detail view (the same play call as the edit page, so the play is recorded). The episode mark takes `unread` from the view, and it is set locally after a change instead of reloading the podcast, because the podcast view reverts a started episode.
  - Accept-Language follows the page language, so the directory names are German on a German page (`Radiosender`, `Podcast`, `Vorschau`...). `Recent` has no German text yet, as in the API.
  - Decided by the user: the preview keeps the `stream.php` links as they are (no change of the stream paths in the two Radio APIs). The step 8 list item "cleaner forms of the paths" is therefore closed.
  - Checked: web tests (page, IDs, every text key in both languages), an API test that an admin reads the views of other users' radios and of unclaimed radios, and a headless Chrome run against a live server: login, the user list, the start page, podcast list and episodes, play, the finished mark and its reload, Up, station play, German page, admin links and the preview of an unclaimed radio. The final browser run logged no errors. An earlier run found a bug, fixed since: a stream that could not play (the audio promise rejected) undid the finished mark, which then disagreed with the server. The mark is now set from the server's answer, and playback runs without awaiting it. The run checks both cases: the stream failing (the mark is still set) and the stream playing (`paused` false, `readyState` 4). The test episodes were WAV files served locally, because the feed names them with a port.
  - Out of scope: own streams (step 11), stream headers and cookies (later stage).

## Verification (legacy comparison)

Legacy PHP on `localhost:8080` and the Go app on `localhost:8081`, same content (one station, one podcast; see the setup below). Responses were compared after replacing host and GUI code. The XML cases use the legacy station ID 1000 and podcast ID 3000, the Go side 1000 and 1001; only the podcast ID differs in the output.

- Setup (`setup_go.sh` in the scratchpad): the JSON radio (RID `NAJJG59PI2T0K1L7L5Y8`, the RID of legacy radio 1) owns the station (ID 1000) and the podcast (ID 1001). The XML radio (MAC `aaaa…`) is claimed by the same user and merged into the JSON radio, so both protocols see the same content. A radio now has a MAC or a RID, so one radio cannot serve both.
- XML and JSON, 16 cases: start, index, lists (radios, podcasts, no `tid`, bad `tid`), station play, radio-browser menus, JSON start, lists and play. 12 identical. The 4 differences are the podcast ID only (legacy `3000`, Go `1001`), which is the new ID scheme.
- Podcast and episode cases, 13 cases (list, episode, play, after-play, toggle, unknown episode, category, JSON episodes): 13 of 13 identical, after resetting both sides. The legacy listening state is a cache file (`legacy/php/data/cache/` for `unread_podcasts.1`); a run that plays episodes changes it, so both sides must be reset before a rerun.
- Login stub `/setupapp/1/asp/BrowseXML/loginXML.asp`: same body.
- Unknown MAC on `/`: same XML start page, as in legacy (the radio is registered on first contact).
- No identity: legacy 303 to `/gui/view.php?redirFromIndex`, Go 303 to `/app/` (deliberate, see Deviations).
- `stream.php` without `id`, with an unknown or non-numeric `id`: legacy 200 with `<Error>…</Error>`, Go 400 with a plain text message (deviation).
- `stream.php` without identity: legacy 200, Go 401, same text.
- Stream proxy, station (ID 1000, NDR live stream): legacy and Go both return `200 audio/mpeg`, MPEG ADTS 128 kbps. The stream never ends, so both curl runs stop at the timeout.
- Stream proxy, episode (legacy `id=3000&eid=1`, Go `id=1001&eid=1`, local feed): both return `200 audio/mpeg`, and the bytes are identical to the feed file.
- Stream proxy, upstream unreachable (Go only, a proxied station at `127.0.0.1:9`): `502 Bad Gateway` with `stream could not be loaded`; no `200` is sent first.
- Specs: `/api/radio-xml.yaml` and `/api/radio-json.yaml` return `200 application/yaml`. The Swagger dropdown on `/api/`  is defined via Swagger urls

## Notes

- Store: `store.RegisterRadio` needs exactly one of MAC or RID. Station items need `Type` `"radio"`.
- Browser cache and last-stream key: `browser.StationID(uuid)` (32 hex characters).
- Directory default sort: name (natural order), as in the legacy app.


## Human Comments, need be considered!
- Station ID format of the API:
  - The old uses -> IDs: stations `1000+i` (`i < 1000`, in `ListItems` order), podcasts `3000+i`, episodes `3000+iX<episode>`. Favorites are categories with the favorite flag (sorted with an `A` prefix), replacing `FAVORITE_ITEMS`.
    - Yes, we now have the new format of IDs, this should be used in the new API (also with XML and JSON radios)
      - 1 to 999 is for Own Streams (later step 11)
      - 1000 to end of SQLite INT type is for stations/ podcasts in the database
      - 32char UUIDs are for RadioBrowser
      - Use this new concept, episodes will have a `<id of podcast from database>X<episode nr.>`
- The file `DisplayTree.md` is in the repo root, it is a helper for you to better understand the rooting
- I would include the Nextcloud `nc` stations in the outputs, but the play will fail; this is fine in the current state of the project and makes visible that the logic listing them works
- Yes, `media/default.png` would be cool as fallback for images, use go file embed; may postpone serving and implementation to image.php in step 9; you may change the serving url from `media/default.png`
- The radio browser API responses should be cached in memory with a TTL, s.t., if a user opens the same view 10 times, the go server does not call the Radio-Browser API 10 times.
- "Query parameters are read raw, not through the generated typed params." Whatever makes more sense, you may use the types if possible
- You can ignore legacy stream errors: `<Error>No ID given!</Error>` and `<Error>Invalid ID</Error>`, stay with proper HTTP codes in the proxy
