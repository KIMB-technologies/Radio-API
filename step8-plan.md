# Step 8: Radio protocol (XML and JSON) in Go

Working notes for step 8 of [ROADMAP.md](ROADMAP.md). The legacy PHP app in `legacy/php/` is the source of truth.

## Decisions

- `internal/natural`: `Less` moved from `podcast.naturalLess` (case-insensitive natural order). `podcast` uses `natural.Less`.
- `store.RegisterRadio`: exactly one of MAC or RID is passed; a new radio gets that identifier and the other one stays NULL (roadmap step 8, human decision: no generated value that a real radio could collide with). SQLite's UNIQUE allows many NULLs. A radio therefore has a MAC (XML radio) or a RID (JSON radio), as on the device. Legacy radios that have both keep both.
- Stream links carry `&mac=` for radios with a MAC, and `&rid=` for JSON radios. JSON radios do not send their `Authorization` header to audio streams, so the RID must be in the link. `stream.php` accepts `rid` as a parameter besides the header.
- Categories: the root of a type lists only the items without a category; an item in a category is listed only in that category (legacy `getListOfItems`).
- Recent (`/recent`, DisplayTree): the top-level Recent directory lists `last_streams` of the radio, newest first. It holds the stations and podcasts of the radio that were played and the Radio-Browser stations; own streams (step 11) are not recorded. A station is recorded when it is played, an episode when it is opened (the moment the listening state starts). A podcast entry opens its episodes, the others play. The radio's Radio-Browser menu has no "My Last" entry any more.
- Last streams: one quota per radio, `browserLastMax` (40), shared by all kinds of entry. Every add trims the least recently played entries of the radio. The JSON API `GET /api/radios/{id}/last-streams` still lists only the Radio-Browser stations (the edit page shows those).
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

## Deviations (to document at the end)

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
- [ ] Clear modern API for radio access
  - Build the API under /api/... It shall model all the views/ directories of the radio. This is all read only/ GET (except a the play start for episodes)
  - Wire between modern JSON and Radio APIs in a more clean way, tailored to modern API
  - Preview (next checkbox below) will use the modern JSON 
  - Clean up all not used API endpoints, group backend, user, ... in OpenAPI swagger
  - All details in api_optim.md
- [ ] Preview interface (second substep of step 8, see `DisplayTree.md`): not started. Step 8 stays `[ ]` in `ROADMAP.md` until it is done.
  - Change some paths of the two Radio APIs to use cleaner forms (like proxy with "stream.php")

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
