# Step 8: Radio protocol (XML and JSON) in Go

Working notes for step 8 of [ROADMAP.md](ROADMAP.md). The legacy PHP app in `legacy/php/` is the source of truth.

## Decisions

- `internal/natural`: `Less` moved from `podcast.naturalLess` (case-insensitive natural order). `podcast` uses `natural.Less`.
- `store.RegisterRadio`: generates the missing counterpart (RID: 20 characters base36 upper case, MAC: 40 hex lower case) and completes legacy radios without RID. Exactly one of MAC or RID is passed.
- `internal/radioapi` (core, independent of the format):
  - `radioapi.New(Options{Store, Tracker, Podcasts, Browser, Bundle, Client, Now})`.
  - `Serve(ctx, rd, Request{Text, Path, Query, JSON}) (Page, error)` builds the page.
  - The radio comes through `radioapi.WithRadio(ctx, rd)`, set by the radio server after authentication.
  - `Respond(w, r, Format)` maps path `/` to an empty path, returns 401 without a radio, 500 on error, and otherwise calls `Send` with the legacy headers.
  - `Format{JSON, ContentType, Lang, Write}` is the only format-specific part.
  - `Text{Msgs, Secure, Base}` cleans texts, URLs and logos.
- IDs: stations `1000+i` (`i < 1000`, in `ListItems` order), podcasts `3000+i`, episodes `3000+iX<episode>`. Favorites are categories with the favorite flag (sorted with an `A` prefix), replacing `FAVORITE_ITEMS`.
- Formats: `internal/radioapi/xmlapi` and `internal/radioapi/jsonapi` each have:
  - `radio-*.yaml`: the OpenAPI spec, embedded as `Spec`.
  - `api.gen.go`: generated with `oapi-codegen` (`types,std-http-server`).
  - `api.go`: `format`, the server methods and `NewHandler(core)`.
  - `writer.go`: `Write(radioapi.Page) string`.
- JSON writer: an ordered `object` type and a PHP-compatible pretty encoder (`quote`, `encode`). `clearID` builds the directory and page IDs, `idValue` writes numeric IDs as numbers and hex IDs as strings. Checked against `legacy/php/classes/OutputJSON.php`: station Info, Full and Play; episode Info (feed), Full and Play; podcast; directory; index chain.
- Radio server (next step): login special case, MAC for XML and RID for JSON, 303 to `/app/` when unauthenticated (except `yesStay` and `stream`), plain text for unauthenticated `stream`.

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

- [ ] `internal/service` package with options and shared dependencies
- [ ] move shared logic (content radio, items, categories, podcasts, playback, Radio-Browser, play decisions)
- [ ] new ID scheme in the service
- [ ] `internal/api` uses the service
- [ ] `radioapi` core uses the service
- [ ] one set of dependencies created in `cmd/radio-api`

## Deviations (to document at the end)

- No logo cache (step 9).
- No track parameter (music).
- Category names may contain any characters (up to 200).
- No separate unknown-request log (the access log covers it).
- Last-browse state is kept in memory.
- `m3u.php` is not served.
- `DisplayTree.md` is missing; the real preview is at `/app/`.
- Own streams are not supported.
- Nextcloud `nc` stations are not output.
- `image.php` is skipped.
- `media/default.png` must be served (step 9 or later).
- No cache for Radio-Browser lists.
- Per-radio unread state replaces the per-user `UnRead`.
- XML writes every episode with the full field set; the play status is ignored, as in OutputXML::addEpisode.
- Query parameters are read raw, not through the generated typed params.
- Legacy stream errors: `<Error>No ID given!</Error>` and `<Error>Invalid ID</Error>`.

## Progress

- [x] `natural` package
- [x] `identify.go` with tests
- [x] `radioapi` core (browse, text, respond; tests pass)
- [x] i18n move (`radio.*` keys)
- [x] `xmlapi` (spec, generated code, `api.go`, `writer.go`, tests)
- [x] `jsonapi` (spec, generated code, `api.go`, `writer.go`, tests)
- [x] gofmt, vet and `go test ./...` are green
- [ ] internal service layer (see the substep above)
- [ ] radio server (authentication, routing to XML or JSON)
- [ ] wiring: `internal/server`, `cmd/radio-api`, `internal/api` (serve the two specs), RapiDoc
- [ ] legacy comparison on `localhost:8080` (XML and JSON)
- [ ] `Readme.md` and `ROADMAP.md` (step 8 `[x]` only after verification)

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
