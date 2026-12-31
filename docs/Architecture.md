# Architecture

How the code is built now. The rules that must hold are in [../AGENTS.md](../AGENTS.md); how the design was reached is in [History.md](History.md).

## Layers

Every external route is an adapter. An adapter only authenticates, parses the request, calls the service and writes its own format.

```
internal/api          JSON API (/api/): OpenAPI, handlers; radio_views.go maps the views to JSON
internal/radioserver  Radio-API routes: radio identity, the XML login stub
internal/radioapi     Radio-API core: builds the pages (paths, previous pages, messages); no wire format
  xmlapi, jsonapi     the two Radio-API protocols: spec, generated code, handler, writer
internal/web          Web UI (/app/): templates and static files; it only calls the JSON API
        |
internal/service      all radio tasks: views, items, categories, podcasts, listening state, Radio-Browser, play decisions
        |
internal/links        the paths of the view places, stream and image links, shared by api and radioapi
        |
internal/media        podcast feeds, browser (Radio-Browser), images, music (Nextcloud), ownstreams, proxy, play
internal/utils        auth, cache, limit, natural, outbound, phpurl
        |
internal/store, access, config, i18n, radioid (the form of a MAC and an R-ID)
```

- `cmd/radio-api` creates the shared dependencies once and passes them on: the store, the outbound HTTP client, the podcast loader, the Radio-Browser client, the playback tracker and the service. All adapters use the same instances, so the caches and the listening state are shared.
- The service knows nothing about HTTP or wire formats. It gets an already authenticated user or radio, and returns Go types and errors.
- Logic that more than one adapter needs belongs in the service.
- `internal/media` holds the media sources and what is done with their audio and images; `internal/utils` holds the small helpers that know nothing of radios. Neither imports the service or an adapter.
- `internal/links` turns a service `Place` into a path (`links.Tree`: the prefix, the escape function and the station and episode paths are set by the adapter) and builds the stream and image links (`links.Stream`, `links.Image`). The JSON views (`/api/radios/{id}/radio/...`, `url.PathEscape`) and the Radio-API (`format.Item`, `phpurl.RawURLEncode` as PHP's `rawurlencode`) share it, so the directory paths exist once. Stream IDs are read only by `service.ParseStreamID` (a Radio-Browser UUID is accepted in upper or lower case and stored lower case).
- A new radio API needs only a new adapter on top of the service. An adapter whose navigation differs can skip `radioapi` and call the service directly.

## Radio views

The service returns the views of a radio as typed values without URLs: directories, lists, station and episode details. A list entry has a typed target (section, category with its type, podcast, station, episode, Radio-Browser list with its term and offset) and the flags the formats need (unread, last entry, service). Each adapter maps the targets to its own paths. The JSON form is described in [Radio-Views.md](Radio-Views.md), the menu tree in [Radio-Tree.md](Radio-Tree.md).

The Radio-API core (`internal/radioapi`) turns the views into pages: the paths of the items, the page titles, the previous page and the messages. It is created with `radioapi.New(Options{Service, Bundle})`. The radio comes from the request context (`radioapi.WithRadio`), which the radio server sets after authentication. A `Builder` (`build.go`) builds a `Page` from the service views, and `Core.Answer` writes it with a `Format`:

- `Format{Prefix, Item, ContentType, Lang, Write}` is the only protocol-specific part. `Item` builds the path of a station or an episode (for the JSON protocol the path of its `id`, with `/play` for the stream); `Write` turns the page into the body; `Lang` picks `en` or `de`.
- A request without a radio gets 401; an error gets 500. Otherwise the legacy headers are sent.
- Each protocol has `radio-*.yaml` (embedded as `Spec`, served as documentation), `api.gen.go` (generated from the spec with `go generate`), `api.go` (the handler on the generated interface, `NewHandler(core)`) and `writer.go`. The JSON writer is an ordered object type with a pretty encoder that matches the PHP output (`legacy/php/classes/OutputJSON.php`).

## Radio protocols

- The XML protocol lives under `/xml`, the JSON protocol under `/frontiersmart` (plus the airable index at `/`). The routes are in [Radio-Routes.md](Radio-Routes.md).
- Each protocol is spec-first, as the JSON API: `radio-xml.yaml` and `radio-json.yaml` describe the routes, and `go generate` makes `api.gen.go` from them with `oapi-codegen` (the server interface, the parameter binding and the routing on the standard `ServeMux`). The specs are embedded and served by the app. A change of a route means a change of its spec, then `go generate`, then the handler in `api.go`.
- The generated routes cover the paths of the spec. Two things the spec does not express are in `api.go`: the search of the radio on any path that ends in `Search.asp`, and the start page for every other path. The JSON index is the exact path `/`, which `api.go` registers with `{$}` so that the start page can catch the rest.
- Query values that the legacy answers depend on are read as strings in the spec (`offset`, `sSearchtype`, `type`), so a value that is not a number or a known word gets the legacy answer, not a 400.
- The protocol is chosen by the identity of the request (a MAC for XML, a RID for JSON), not by the path. A path the protocol does not know answers its start page; a request without identity is sent to `/app/`.

## Radio identity and stream links

- A radio has one identifier: a MAC (an XML radio) or a RID (a JSON radio). A new radio gets the identifier it was registered with, and the other one stays `NULL`. Legacy radios may have both. `store.RegisterRadio` takes exactly one.
- An XML radio sends `?mac=` on its XML calls. A JSON radio sends its RID in the `Authorization` header on its calls. Radio routes read that identity. Neither sends an identity to the utilities (streams and logos): an XML radio adds its `mac` to its XML calls only, and a JSON radio sends its header on its API calls only.
- An unknown MAC on `/` registers the radio on first contact, as the legacy app does. A token on the utilities is only looked up, never registered.
- The specs describe the identity as security schemes: XML `mac` as an API key in the query, JSON `rid` as an API key in the `Authorization` header. Not HTTP Basic: the header value is the base64 of `RID:token` with no `Basic ` prefix, as the legacy app reads it (see [Radio-Routes.md](Radio-Routes.md#identity)).
- A request without identity redirects to `/app/`.
- The stream route is `/api/radios/{id}/utils/stream/{streamId}` (see below). The Radio-API adds the `radio_token` of the radio to its stream links (a proxied station or episode) and to its logo links (see [Logos](#logos-and-the-image-cache)). The JSON views do not add it: the logged in client plays and shows the links with its cookie.
- Claim codes (`radios.code`): 8 characters, a letter and then 7 of `crypto/rand.Text` (base32, about 40 bits), made when the radio is created. The import accepts a letter and 4 to 7 more characters, so the 5-character codes of the legacy app (`Z` and 4) stay valid.
- Radio tokens: each radio has one `radio_token` (`radios.radio_token`, unique, 26 characters of `crypto/rand.Text`, 130 bits). It is made when the radio is created (on its first connect, or by an admin), and unclaim makes a new one, which revokes the links with the old one. It has no lifetime otherwise. It is not part of the JSON dump: an import gives every radio a new one. The JSON views do not show it.
- The utilities accept only the `radio_token` of the radio and the token of its owner or an admin. `mac` and `rid` are ignored there: they are permanent, so accepting them would keep the links alive after unclaim.

## Stream route (utilities)

`/api/radios/{id}/utils/stream/{streamId}` (tag `utils`) plays an item of the radio `{id}`:

- `streamId` is a station (its ID, from 1000), an own stream (its ID, 1 to 999, see [Own streams](#own-streams)), an episode `<podcast ID>X<n>`, or the 32 hex digits of a Radio-Browser station.
- Authentication: the `radio_token` of the radio, in the query, which must belong to radio `{id}`; with it no other token is read. Or a token (`Authorization: Bearer`, or the login cookie) of the owner of the radio or of an admin. A token that is unknown or malformed is 401 and creates nothing; the token of another radio is 404. Other query parameters, such as the `mac` an XML radio adds, are ignored.
- The decision is in the service (`StreamOf`), from the item: a proxied item is streamed by the server (`media.Play`), an episode with a final URL is followed to its address, any other item gets a redirect (302) to its URL. A Nextcloud station is redirected to its own route (see [Nextcloud stations](#nextcloud-stations)).
- Fetching a stream changes nothing: no Recent entry, no listening state, no Radio-Browser click.
- Errors are JSON, as on the rest of `/api/`. An upstream that cannot be reached is 502 (nothing is sent before that).
- The utilities of all radios live under `/api/radios/{id}/utils/`; the image route is done too (see [Logos and the image cache](#logos-and-the-image-cache)), the Nextcloud route (`m3u.php`) is there too (see [Nextcloud stations](#nextcloud-stations)).

## Nextcloud stations

`/api/radios/{id}/utils/nextcloud/{streamId}` (tag `utils`) plays a Nextcloud station (`nc`) as one live stream: the audio files of its share, shuffled, one after another. It replaces `m3u.php`, which gave the radio a playlist; newer radios cannot play a playlist (issue #78). The Radio-API gives this URL, with the `radio_token`, as the URL of the station. The stream route redirects a Nextcloud station here. The proxy flag of such a station is not used.

- Authentication: as for the stream route (the `radio_token` of the radio, or the token of its owner or an admin). `streamId` is the station ID. An episode or a Radio-Browser UUID is 400, another station 404.
- Files: the share is listed through the podcast loader (`KindNextcloud`), which uses the download links of Nextcloud 31 and later. `LEGACY_NEXTCLOUD` is not read. Only `.mp3` and `.aac` files with a known size are played. A stream has one format, the one of most of the files (MP3 on a tie); the other files are left out.
- Layout (`internal/media/music`): the files are shuffled and laid out at their own sizes, one pass after another. The pass is repeated as often as fits under 2^31-2 bytes, the length some radio firmware can read, so the stream does not end after one pass. A file that would go past that length is left out.
- Bytes: nothing is decoded or encoded. The payload of an ID3v2 tag, the Xing/Info header frame and an ID3v1 tag are sent as zeros, so the offsets of the stream are the offsets in the files, and `Content-Length` and `Content-Range` are exact. The ID3v2 header stays, so the first bytes still show a tag. A file that cannot be read, or is no MP3 or AAC, is sent as zeros for its whole length, so the offsets after it do not move. A file that ends early is padded with zeros, made part by part, so a wrong size in the listing takes no memory. A file that fails 3 times in a row is not asked for again for a minute (`maxFailures`, `failPause` in `session.go`) and is zeros meanwhile; when this is so for all files, the stream ends. An `ID3v2` tag that ends near the end of the head that is read (16 KB) is taken to be followed by audio, as a larger one.
- Sessions: one per radio, station and share link, so two radios on one station have their own order, and a station with a new link starts a new session. They are kept in memory (`music.Cache`) and are not in the JSON dump. A session lives 6 hours from its creation.
  - First bytes (no `Range`, or `bytes=0-`): a session younger than 3 hours keeps its order and starts again at its first file. An older one is replaced by a new shuffle.
  - Later bytes (`Range: bytes=N-` or `bytes=N-M`), as a radio asks after a broken connection: the current session continues at byte N (206). Past the end is 416.
  - No current session (it expired, or there was none): the new session is made now, and the answer is a 302 to the same URL with `restart=<session id>`. A request with that marker starts the session at byte 0 and ignores its `Range` header, so the redirect cannot loop. An unknown marker starts a new session at byte 0.
  - A range with a suffix or several parts is read as no range: 200 from byte 0.
- Reading: the files come from Nextcloud through the outbound client, so `PROXY_LOCAL_RANGE` applies. A file is opened at the offset the radio asked for (`Range: bytes=k-`), so a resumed stream reads only what it sends. A server that answers 200 to a range request is read, and the bytes before the offset are dropped. A segment that starts inside a file first reads the head of the file (16 KB) and, if it starts within the last 128 bytes, the ID3v1 tag, to know where the tags are. The answer is flushed after each part, and reading stops when the radio disconnects.
- Formats: MP3 (MPEG-1, 2 and 2.5 Layer III) and AAC in ADTS frames (`.aac`) are joined the same way, as every frame starts with a sync word. Ogg, FLAC, M4A and WAV need a container and are not played.
- Libraries: the standard library only (`internal/media/music`), so the route is part of the minimal build too. Nothing is converted: files with another sample rate or channel count are joined as they are.

## Own streams

The own streams are audio URLs that the admin lists in a JSON file at `STREAM_JSON` (see the [README](../README.md#own-streams)). They are the same for all radios. Code: `internal/media/ownstreams` (the list), `internal/service/own_streams.go` (the views and the play decisions).

- The entry at place `n` of the list has the ID `n+1`, so the IDs are 1 to 999; entries past 999 are not read. The list is read as the legacy app reads `CONF_STREAM_JSON`: a wrong type gives the default (`live` true, `proxy` false, no logo), and an invalid `url` (not an absolute http or https URL) keeps its entry, named `(url invalid!)…` with no URL, so the IDs of the other entries do not move.
- The list is fetched through its own client, which allows local addresses, because the admin sets the URL. The streams in it follow `PROXY_LOCAL_RANGE` when they are played. The list is kept in memory for `CACHE_EXPIRE`. A failed fetch (or a list that is not an array) keeps the last list that was read, and is not retried before the lifetime ends; the legacy app asks again on the next request.
- Views: with `STREAM_JSON` set, the start page has a `Stream` directory, which is `/xml/own-streams` or `/frontiersmart/own-streams` in the Radio-API and `/api/radios/{id}/radio/own-streams` in the JSON views (`PlaceOwnStreams`). A live stream is a station. A stream that is not live is an episode with no number (its ID is the stream ID alone), so that a radio can fast forward it. The order is the legacy one: the episodes by ID, then the stations by name.
- The detail of an own stream (`/radio/station/{n}`) is answered as an episode when it is not live. The episode route `/radio/episodes/{n}` answers an own stream ID the same way, so a radio can play a non-live stream by the ID it sees in the list. Own streams are not recorded in Recent, and fetching one changes nothing.
- Play: the stream route `/api/radios/{id}/utils/stream/{n}` streams a proxied stream through the server and redirects any other to its URL. The image route `/api/radios/{id}/utils/image/{n}` serves the logo like the other logos (the cache when `IMAGE_CACHE` is on, else the outside logo). The Radio-API adds the `radio_token` of the radio to these links, as it does for the stations.
- Not supported: Nextcloud shares and podcast feeds. Every entry is a stream address (mp3 or similar).

## Logos and the image cache

- The image route is `/api/radios/{id}/utils/image/{imageId}` (tag `utils`). It takes the same authentication as the streams: the `radio_token` of the radio, or the token of its owner or an admin. A logo outside may carry a secret link (for example a Nextcloud share), so the redirect below is for these callers only. `imageId` is a station ID, a podcast ID (all its episodes share its logo), or the UUID of a Radio-Browser station. An episode ID is 400. The route answers a PNG, or 303 to the logo outside when the cache is off. An unknown item, an empty logo and a logo that cannot be loaded answer the default image (`Cache-Control: no-cache`, so it is not kept); a logo is `private, max-age=86400`, since the route needs a token. The authentication is checked before the item. A missing or unknown token is 401; an unknown radio or another radio's token is 404. In the minimal build the route is 501.
- The service decides the links (`logo` in `internal/service/images.go`): an `Image` is named by radio and image ID when the image route is used, else it holds the outside URL. With `IMAGE_CACHE` on, all logos use the route. With it off, an entry without an outside logo uses the route (the default image), and an entry with one uses its URL. The minimal build always uses the URL. The adapters only build the URLs, both with `links.Image`: `radioapi.Text.Image` for the Radio-API (absolute, with the radio's base and its `radio_token`), `api.imageURL` for the JSON views (a path). The raw `logo` fields of the items and of the Radio-Browser search stay the stored URL, since the edit page writes them back.
- A Radio-Browser UUID is looked up in `radio_browser_known`, the stations the app has seen. An unknown UUID is the default image and never causes a request to Radio-Browser.
- `internal/media/images` (`cache.go`): the cache is one directory, shared by all radios and users, with files named `<sha1 of the logo URL>.png`. The first request downloads the logo through the outbound client (so `PROXY_LOCAL_RANGE` applies), at most 5 MiB and 20 s, and converts it; a file is written to a temporary name and renamed. One download per logo runs at a time. A failed download or conversion is remembered in memory for `CACHE_EXPIRE`, so a broken logo is not fetched on every request, also not by the requests that waited for it. The cache is a pure cache: it is not part of the JSON dump. `DELETE /api/admin/image-cache` (admin) deletes the `<sha1>.png` files and the temporary files, and forgets the failures; other files in the directory stay.
- Conversion (`convert_full.go`, build without tag `minimal`): the format is sniffed, not taken from the Content-Type. Decoders: `image/png`, `image/jpeg`, `image/gif` (the first frame) from the standard library; `golang.org/x/image` for WebP, TIFF and BMP; own code for ICO (`ico.go`, the largest picture of the file, as PNG or BMP with 1 to 32 bits); SVG with `github.com/tdewolff/canvas` (`ParseSVG` and the rasterizer). Images over 10 megapixels are refused before decoding (the size is read from the header). The result is a 256×256 PNG: the image is scaled to fit, keeping its aspect ratio, centred on white, so it has no transparency; smaller images are scaled up. A panic in a decoder is caught.
- Process (`process.go`): every logo is converted in a process of its own, since a small file can make the libraries take endless memory (an SVG of 100 bytes, or a PNG that is 1 pixel wide and 10 million high), which ends a process and cannot be recovered from. The app starts itself again, with `RADIO_API_CONVERT_LOGO` set and nothing else in the environment; the logo goes in and the PNG comes out through the standard streams. The process ends itself above 256 MB (it looks every 2 ms) and is killed after 10 s, and the logo is remembered as failed. Two run at a time; a logo that gets no place within 5 s, or whose process cannot be started, shows the default image and is tried again with the next request. The switch is an environment variable read by an `init` of the package, so it works in the test binaries too.
- The minimal build (`convert_minimal.go`, tag `minimal`) has `images.Available` false and `Convert` returns `ErrUnavailable`. Its import list has no `golang.org/x/image` and no `tdewolff`: check with `go list -deps -tags minimal ./cmd/radio-api`.
- The default image is the legacy `media/default.png`, embedded (`internal/media/images/default.png`) and served at `/logo-default.png` in both builds.

## IDs

| ID | Meaning |
| --- | --- |
| `1` to `999` | own streams of the server (`STREAM_JSON`), the same for all radios; read from the list and cached in memory, not in SQL |
| `1000` and up | stations and podcasts in the database (`items.id`, `CHECK (id >= 1000)`) |
| 32 hex digits | Radio-Browser station (its UUID without the dashes; the cache key and the image ID are `browser.StationID`, so the logo URLs have no dashes) |
| `<podcast ID>X<n>` | episode number `n` of a podcast, e.g. `1001X2` |

Favorites are categories with the `favorite` flag. They are listed before the other root entries, sorted with an `A` prefix (this replaces `FAVORITE_ITEMS`).

## Storage

- SQLite, one connection, and access to it is serialized. If the app ever has to scale, the plan is another SQL database such as MariaDB, not tuning SQLite.
- Errors are told apart by their result code (`modernc.org/sqlite` `Error.Code()`), never by the message text.
- Versioned migrations via `PRAGMA user_version`. Migration 1 was never released, so it was rewritten in place. Migration 2 adds `radios.last_seen`. Migration 3 adds the indexes for the lists of a radio and for the foreign keys. Migration 4 makes `radios.id` `AUTOINCREMENT`, as `items.id` is: the ID of a deleted radio is not used again, since state in memory (started episodes, streams, Nextcloud sessions) is kept by it. Migration 5 adds `radios.allowed_domain`. Foreign keys are off while migrations run, on one connection (`migrate` in `store.go`), because dropping a table with them on deletes the rows that refer to it; `apply` refuses to run otherwise.
- A new database file is created with the mode 0600 (`Open`), and so is a new `LOG_FILE`. The mode of existing files is not changed.
- Tables: `users`, `tokens`, `radios` (`user_id`, `r_id`, `mac`, `code`, `radio_token`, `last_seen`, `allowed_domain`), `radio_merges`, `categories` (with `favorite`), `items` (stations and podcasts, `kind`), `finished_episodes`, `last_streams`, `radio_browser_known`. A station item has the `Type` `radio`; a podcast item has the feed type (e.g. `rss`). Booleans are `BOOLEAN` with `CHECK (col IN (0, 1))`; all columns are snake_case.
- A user has many radios. A radio has one user, or `NULL` if it is unclaimed. Deleting a user deletes its radios.
- Unclaim, and an admin's change of the user of a radio (`UpdateRadio`), release the radio (`releaseRadio`): its merge and the merges of other radios into it are removed, so are its allowed networks, and it gets a new `radio_token`. So after the change no radio of the old user shows its content, and it shows none of theirs. A user can merge its own radios only; an admin can merge radios of different users on purpose (e.g. for a child who shall not edit the content). The GUI code and the content stay on an unclaim, which hands a radio to another user; deleting the radio removes the content, and it gets a new code when it calls again. A change to another user is an unclaim and a claim in one transaction; an update with the same user keeps them all. The allowed networks go because they are those of the old user: in another network, the radio could not even show its GUI code to the next one.
- `last_seen` (Unix seconds) is set when a radio is created or imported, and when a known radio calls the Radio-API, at most once an hour (`seenPrecision`). If it cannot be saved (a full disk), that is logged and the radio works on. It is not part of the JSON dump. The JSON API returns it as `last_seen` of a radio, and the radio lists of the user and the admin page show it. `cmd/radio-api` removes, at start and then every hour, the radios that are unclaimed, have no categories, items or radios merged into them, and were not seen for 3 days (`DeleteUnusedRadios`). Such a radio holds no data (at most its recently played Radio-Browser stations); if it calls again, it is registered again with a new code.
- Deleting a radio deletes its items, categories, finished episodes and last streams, since they may hold private links.
- A merge is radio to radio (`radio_merges`). Stations, podcasts, finished episodes and last streams come from the merge target. A merged radio has no state of its own. Deleting the target unmerges the radios that use it, and they fall back to their own items. The web UI warns before this.
- `last_streams` refers to a local item (`item_id`) or to a Radio-Browser station (`browser_uuid`), each with its own foreign key and `ON DELETE CASCADE`. Per radio there is one quota of 40 entries (`browserLastMax`), shared by all kinds. Every add trims the least recently played entries.
- `radio_browser_known` is not a pure cache. Rows are kept and refetched when `fetched_at` is older than `CACHE_EXPIRE`. A row is removed only when the table grows too big, and its `last_streams` rows go with it.
- JSON export and import use `format_version` 1. The import of a whole database takes the schema versions from `minDumpSchema` on: the migrations after it change nothing that is in a dump, or only add a value that may be missing (`allowed_domain`). A migration that changes more has to raise it. Tokens are excluded. `radio_browser_known` is included, because `last_streams` refers to it. Pure caches are never part of the dump. The other imports and exports are in [Import and export](#import-and-export).
- Default sort of directories: by name, in natural order (`internal/utils/natural`), as the legacy app.

## Import and export

Three kinds of JSON files, all in `internal/store`, called by the JSON API directly (dumps are not radio tasks, see [Code-Rules.md](Code-Rules.md)). Each import runs in one transaction: on an error nothing is changed. Bodies are capped at 64 MiB (`maxImportBody`, 413 above). The file names tell the kinds apart and carry the time of the export in UTC: `Radio-API_admin-export_<date>_<time>.json` and `Radio-API_user-export_radio-<id>_<date>_<time>.json` (the legacy app wrote `Radio-API_export_<date>_<time>.json`). The admin dump and the export of a radio carry the version of the app that wrote them (`app_version`), for the user only: an import ignores it and checks `format_version` (and `schema_version` in the admin dump).

- The admin dump (`GET /api/admin/export`, `POST /api/admin/import`, `dump.go`): the whole database, replaced on import; see [Storage](#storage).
- The export of a radio (`GET /api/radios/{id}/export`, `POST /api/radios/{id}/import?mode=replace|append`, `radiodump.go`, format `radio-api-radio-export` version 1): categories, stations, podcasts, finished episodes and last streams of the radio. Owner or admin, like the other radio routes. The radio itself (MAC, R-ID, code, user, `radio_token`) and merges are not in it. The IDs in the file only link its entries (`category_id`, `item_id`); the import gives new ones.
	- Export reads the content radio, so a merged radio exports its target's content. Import writes the radio itself; the store answers 409 for a merged radio, checked in its transaction (as `ownItems` in the service).
	- `replace` deletes the radio's items, categories, finished episodes and last streams first; the radio row with its user, code, token and the merges into it stays. `append` keeps them.
	- Categories are matched by name. An item with the same kind, name, URL and category as one the radio has (or one added before in the same import) is not added again, and references go to the existing one, so importing a file twice adds nothing. Finished episodes are added (`INSERT OR IGNORE`). Last streams of items are mapped to the new IDs and keep the newer time; the quota is trimmed after.
	- A Radio-Browser last stream carries its name, URL and logo in the file. The import does not make it a last stream again (that needs the station in `radio_browser_known`, so a request to Radio-Browser per station on another server); it becomes a station in the category `Radio-Browser latest` (`store.BrowserLatestCategory`).
	- Entries that are not valid (failed `validateItem`, unknown category or item reference, bad episode URL) are skipped and listed in `warnings`; a wrong format, version or unknown field rejects the file (400).
	- The file is read entry by entry (`decodeRadioDump`). Of each list, twice as many entries are kept as a radio can have (see [Limits](#limits)); the others are skipped, with one warning per list. So the memory does not grow with the number of entries. The finished episodes are exported oldest first, so the limit drops the same ones after an import.
- The legacy import (`POST /api/admin/import-legacy`, admin, `legacy.go`): the file of the legacy "Import & Export" page (`ImExport.php`), an object with the files of its data directory as keys.
	- The radios come from `table.json` `ids` only (`[mac, code]` or `[mac, code, rid]`); its `macs`, `rids` and `codes` are lookups that merges change, so they are not read, and merges are not imported. Other keys: `radios_<id>.json`, `podcasts_<id>.json`, `unread.json`, `radiobrowser.json`; `env.json`, `__version__` and `__date__` are ignored; an unknown key rejects the file. PHP writes empty objects as `[]`, so every object is also read as a list (`phpMap`).
	- A radio without stations and podcasts is skipped (also if it has finished episodes or Radio-Browser stations). For each other radio, every radio here with its MAC or R-ID is deleted first with all its data and its user (radios merged into a deleted one fall back to their own content). It is created without user, with its MAC, R-ID and GUI code, a new `radio_token` and `last_seen` now; the user claims it with the code. A code that another radio has already is replaced by a new one (`code_changed`).
	- An invalid MAC or R-ID is left out with a warning (a radio with neither is skipped), an invalid code is replaced; a MAC, R-ID or code used twice in the table rejects the file, since one radio of the import would delete another.
	- The items go through the same path as the import of a radio: categories from the `category` names of the items (none is a favorite, since legacy favorites were a setting of the whole app), `desc` as description. The logo `invalid` is what the legacy app saves for an empty one (`Inner::filterURL`), so it is imported as no logo, and the `desc` `empty` (`Inner::filterName`) as no description; a station or podcast with the `url` `invalid` is still skipped with a warning. `unread.json` lists the episodes the radio has started (shown without `*`), so they become `finished_episodes`; the old form `<podcast id>-<url>` loses its prefix. The Radio-Browser stations of `radiobrowser.json` become stations in `Radio-Browser latest`, newest first.
	- The answer lists per radio its legacy ID, new ID, code, `code_changed`, the number of radios replaced and what was imported, and the legacy IDs skipped.

## Item fields by kind

The JSON API stores every field of an item for both kinds and returns them all, but the radio views and the streams use only some of them. The web form shows only the fields its kind uses, and a note where a flag has no effect; the OpenAPI spec says the same in the descriptions of `Item` and `ItemInput`. A stored value is kept: the form sends it back unchanged on save, so editing an item never clears a field the kind does not use.

| Field | Station | Podcast |
|---|---|---|
| `name` | Lists and detail | Lists and episodes |
| `url` | The stream (type `nc`: the Nextcloud route) | The feed (type `nc`: the share) |
| `type` | `radio` or `nc` | `rss` or `nc` |
| `description` | Detail only | Not used (the episodes have their own) |
| `logo` | Detail only, not in lists | Only if the feed has no logo (type `nc`: no image file named `logo...` in the share) |
| `proxy` | Streams through the server; not used for type `nc` | Streams all episodes through the server |
| `final_url` | Not allowed | Resolves the redirects of the episodes once; not used while `proxy` is on |
| `category_id` | Category | Category |

The logo of a podcast is `Podcast.Logo` in the service: that of the feed, else the database logo, else the default image. The PHP app shows the logo of the feed only.

## Listening state and Recent

- The listening state (the `Tracker` in `internal/service/playback.go`) tracks the started episodes. An episode that was started can be set back to unread within a window of 2 minutes (`service.Window`). The state is in memory, as in the legacy app, so a restart ends all windows.
- A station GET puts the station at the front of Recent. A Radio-Browser station also records the last stream and counts the click at Radio-Browser.
- An episode GET marks the episode read, puts its podcast at the front of Recent, and sets the episode started before it back to unread, if that is still in its window.
- A podcast GET sets a started episode back to unread, if it is within its window.
- Fetching a stream changes nothing.
- Own streams are not recorded in Recent.
- The root of a type lists only items without a category, and an item in a category is listed only there (as `getListOfItems` in the legacy code).

## Radio-Browser and caches

- `internal/media/browser` is the Radio-Browser client. Its answers are cached in memory for `CACHE_EXPIRE`, so opening the same view again does not call Radio-Browser again. The cache is not in the dump.
- The last Radio-Browser page of each radio (for the `previous` link of a station) is kept in memory in the service, for 24 hours.
- `internal/utils/cache` is the general cache with expiry. It is used for feeds, Radio-Browser answers, own streams and failed logos. With `NewLimited` it has a maximum size and removes the oldest entries above it (see [Limits](#limits)). No Redis, no external cache.

## Limits

The limits are fixed in the build, not config. They keep one user, or many, from taking all memory or connections.

Two factors, set by the linker (`internal/utils/limit/factor.go`, default 1, also for the releases), raise them for big servers: `limit.Server(n)` for limits of the whole server, `limit.User(n)` for limits of one user or radio. The column Factor names the one that counts; the table shows the values for 1. Limits without a factor protect the radios (long lists crash them) or against guessing, or depend on the CPUs already. How to build with factors is in [Development.md](Development.md#higher-limits-for-big-servers).

| What | Limit | Above it | Where | Factor |
| --- | --- | --- | --- | --- |
| Streams through the server (proxied and Nextcloud) | 3 per radio | the oldest is stopped | `internal/service/limits.go` | user |
| Fetches at once: feeds, share listings, logos, Radio-Browser, final URLs | 5 per user (per radio without a user), 30 in all | waits up to 5 s, then fails | `cmd/radio-api/main.go` | user, and server for all |
| Cached feeds and share listings | 64 MiB | the oldest is removed | `internal/media/podcast` | server |
| Cached Radio-Browser answers | 1000 lists of stations, 1000 of names | the oldest is removed | `internal/service/limits.go` | server |
| Last Radio-Browser pages | 4 MiB, 24 hours | the oldest is removed | `internal/service/limits.go` | server |
| Nextcloud sessions | 50,000 files in all (about 10 MB), 6 hours | the oldest is removed; its radio starts again with a 302 | `internal/media/music/session.go` | server |
| Remembered failed logos | 4 MiB | the oldest is removed | `internal/media/images` | server |
| Stations and podcasts | 5000 per radio | 400; an import skips them with a warning | `internal/store/items.go` | user |
| Allowed networks of a radio | 10 entries | 400; the import of a whole database takes more | `internal/store/radios.go` | user |
| Domains whose addresses are remembered | 10,000, a day after the last good lookup | the oldest is forgotten and looked up again; those of `ALLOWED_DOMAIN` are always kept | `internal/access` | server |
| Categories | 200 per radio | 400; an import skips them with a warning | `internal/store/categories.go` | - |
| Finished episodes | 10,000 per radio | the ones finished first are removed, so they are unread again | `internal/store/merges.go` | user |
| Wrong codes when claiming a radio | 10 per user, until an hour without one | 429 | `internal/api/radios.go` | - |
| Password hashes at once | half of the CPUs | 429 with `Retry-After` (`auth.ErrBusy`) | `internal/utils/auth` | - |
| Logo conversions | 2 at once, each 256 MB and 10 s | waits up to 5 s for a place, then the default logo; a logo that takes too much memory or time counts as broken | `internal/media/images/process.go` | server |
| DNS queries at once | 200 | dropped, the clients ask again | `internal/dnsserver` | server |
| Users whose wrong claim codes are remembered | 10,000 | the oldest is forgotten | `internal/api/radios.go` | server |
| Offset of a Radio-Browser page on a radio | 1,000,000 | the limit is used | `internal/radioapi/respond.go` | - |
| Entries of one list on a radio | 200 | the entries after them are left out | `MaxDisplayItems` in `internal/radioapi/model.go` | - |
| Bandwidth of a stream (proxied and Nextcloud) | 512 KiB/s, after 1 MiB at once | sent slower | `internal/media/proxy/proxy.go` | - |
| Known Radio-Browser stations (`radio_browser_known`) | 10,000 | the oldest are removed | `internal/store/browser.go` | - |
| Playlists of the proxy | 8 addresses or variants, 50,000 segments, 8 KiB per address | the others are not tried; more segments or a longer address are an error | `internal/media/proxy` | - |

- Fetches (`limit.Fetches`): the outbound client of these fetches takes a slot per request, from before the connection until the body is closed. A logo is converted after that, without a slot, so conversions that wait do not block feeds and Radio-Browser. An answer from a cache takes none. The service names the user in the context (`forRadio`, `forUser`). A load that several requests share counts for the first one. A fetch that got no slot (`limit.ErrBusy`) acts like a source that cannot be reached: 502, or the default logo. It is not remembered as a failed logo. The click that is counted at Radio-Browser does not wait (`limit.WithoutWait`): without a free slot it is left out.
- Streams (`limit.Streams`, `Service.StartStream`) use the client without slots, since they run for hours. A new stream is never refused, because a radio reconnects before the server notices that its old connection is dead. Stopping one ends its context and sets a write deadline, which also ends a write that is blocked by a dead client. The handler waits until the deadline is set (`startStream` in `internal/api/utils.go`), so the client sees a cut stream and not a complete one, and the writer is never used after the handler returned, which ends the app with HTTP/2. Streams that are only redirected do not count. Proxied and Nextcloud audio is limited to 512 KiB/s per stream, with a 1 MiB initial burst.
- Lists on a radio: longer ones crash the radios, so `Page.finish` cuts every page to 200 entries after sorting and before the XML or JSON writer, as the legacy app does. Each category is its own list, so a radio reaches all its items when they are sorted into categories. The JSON views and the preview are not cut.
- Not limited by record count: the size of the logo directory (`IMAGE_CACHE`), the number of radios of a user, and the import of a whole database, which restores a backup in full. A client that sends its request slowly is not cut off by the app either; NGINX in front does this.

## Authentication

- Passwords are hashed with PBKDF2 (`crypto/pbkdf2`), at most as many at once as half of the CPUs. More are refused with 429 and do not wait, so a flood of logins makes no queue. An unknown username is checked against `auth.DummyHash`, so it takes as long as a known one. The app has no limit per IP or username: NGINX does this (`limit_req` in the README), and a public server creates its accounts through the JSON API after a check of its own. Tests lower the work factor with `auth.SetTestIterations`.
- A login returns a random token with a lifetime (`TOKEN_EXPIRE`, or the `expire` parameter of the login, at most a year). It is stored hashed. Logout, a password change, an admin password reset and an import revoke tokens. A user changes its own password with `PUT /api/me/password` and the current password (a wrong one is 403, not 401, so the session stays); its other tokens are revoked, the one of the request stays.
- `GET /api/users/{id}/tokens` lists the unexpired tokens of a user: `created_at` and `expires_at` only. The user itself or an admin may ask; others get 403, also for a user that does not exist. Expired rows are removed at the next login, and the list leaves them out anyway.
- The Web UI keeps the token in the HttpOnly, SameSite=Strict cookie `radio_api_token`. It is not Secure: the server runs with or without HTTPS, and a Secure cookie would not come back over plain HTTP. The JSON API accepts this cookie and the `Authorization: Bearer` header; the OpenAPI spec lists both as alternatives on every protected operation. The stream route accepts the cookie too, because audio elements cannot send a Bearer header; it also accepts the radio's `radio_token`.
- A request that changes something and comes from a page of another origin is 403 (`sameOrigin` in `internal/api/api.go`, `http.CrossOriginProtection`). SameSite=Strict does not cover this: a page on another port of the same host is the same site. Browsers send `Sec-Fetch-Site` over HTTPS and on localhost; over plain HTTP the `Origin` is compared with `Host`, so a reverse proxy has to pass `Host` on, with the port if it is not the default one. Clients that are no browsers send neither header and are not affected.
- The Radio-API does not use tokens. It uses the MAC, the RID and the code, as above.
- Caveats: with SameSite=Strict, a first navigation from another site may ask for a login again; API error messages are English only. The Web UI texts are German and English.

## Network

- `internal/access` implements `ALLOWED_DOMAIN`: `all`, or a mixed list of domains, IP addresses and CIDR ranges. Addresses and ranges are parsed at the start (an entry with `:` or `/`, or of digits and dots only, must be valid, else the app does not start) and checked before the domains, so their clients never wait for DNS. A client's IPv6 zone (`fe80::1%eth0`) is ignored. For a domain, its resolved IPs are allowed. Each domain is resolved on its own, with a 5 s timeout, and kept for `CACHE_EXPIRE`. A failed lookup is logged, keeps the last good addresses for 24 hours (`maxStale`) and is tried again after one minute at most, so a DNS outage neither lets everyone in nor sends a lookup per request; a domain that never resolved lets no one in. The lookup asks for A and AAAA records; addresses are compared with `net.IP.Equal`, so an IPv4 client on a dual-stack listener (`::ffff:a.b.c.d`) matches its A record, and an IPv6 client of a domain with only A records is refused unless its address or range is listed. It applies to all web requests, with one exception: `/api/healthz` asked from a loopback address (the local healthcheck, see [Version and health](#version-and-health)).
- Allowed networks of a radio (`radios.allowed_domain`, `NULL` for no limit): a list in the format of `ALLOWED_DOMAIN`, since a MAC or RID is a weak secret and `ALLOWED_DOMAIN` of a big server allows many networks.
	- `internal/radioserver` asks `Service.RadioAllows` for every call of an identified radio, XML and JSON, and answers 403 `Not Allowed!` as the filter of the server does. `ALLOWED_DOMAIN` is checked before, so the list can only narrow it. The JSON API, the preview and the utilities (`radio_token`) do not use it. The list of a merged radio is its own, not that of its target. A refused call still renews `last_seen`.
	- The owner or an admin sets it with `/api/radios/{id}/allowed-domain` (GET, PUT, DELETE). `access.Normalize` checks it more strictly than `ALLOWED_DOMAIN` (a domain that cannot exist is an error) and writes it in one form; `all` is stored as `NULL`. A stored list that cannot be read refuses everyone.
	- `GET /api/me/ip` answers the address the filters see (`access.ClientIP`). The edit page shows it, with a note for IPv6, since the radios use IPv4.
	- One `access.Resolver` keeps the resolved domains for `ALLOWED_DOMAIN` and all radios, so a domain is looked up once per `CACHE_EXPIRE`, whoever lists it. The filter of a radio is made for each call, from the radio read from the database, so a change counts at once.
- `TRUST_X_IP_PROTO`: only when `true` are `X-Real-IP` and `X-Forwarded-Proto` read. They are then trusted from any peer, by design: in the intended setup (internet → nginx, which sets both → Docker → the app) the peer is the Docker host, and the app's port is not reachable from outside. With `false`, both headers are removed from every request, so the client IP is the TCP peer address and the scheme is the TLS state of the connection.
- HTTPS is optional (`LISTEN_ADDR_TLS`, default `off`). `cmd/radio-api` binds the HTTP address and, if on, the HTTPS address before any server starts, then serves both with the same handler, so the filter, the request log and the proxy-header rules apply to both. A failed bind, or a certificate file that cannot be read, stops the app before it listens. SIGINT or SIGTERM shuts both down; a server that fails stops the other one too, and both results are reported.
- `internal/server/tls.go` (`TLSConfig`): with `CERT_FILE` and `KEY_FILE` both `self`, it makes an RSA 2048 certificate for `localhost`, `*.wifiradiofrontier.com`, `*.internetradiofrontier.com`, the host name and the loopback addresses, valid for ten years, in memory only; it is new on each start and never written to disk. Otherwise the PEM pair is loaded. The minimum is TLS 1.2 with Go's default cipher suites. Checked with `openssl s_client`: TLS 1.2 with `TLS_RSA_WITH_AES_128_CBC_SHA` fails the handshake, so RSA key exchange is not offered (a real JSON radio connects with Go's default suites; see [ROADMAP.md](ROADMAP.md), step 16).
- The base URL of the radio links follows the request: `https://` when the connection is TLS (`textFor` in `internal/radioapi`), or when `X-Forwarded-Proto` says so behind a trusted proxy. The writers clean the URLs as legacy `cleanUrl`: links of this server get the scheme of the request. An outside logo keeps `http://` for a radio on HTTPS (`CleanURL(..., false)`), because its server may have no HTTPS; an outside `https://` logo becomes `http://` for a radio on plain HTTP, which may not speak HTTPS. Legacy turned outside `http://` logos into `https://` too.
- `internal/utils/outbound` is the outgoing client. Every request names the app (`outbound.UserAgent`), because some hosts refuse the default User-Agent of Go. Old Shoutcast servers answer `ICY 200 OK`, which `net/http` refuses, so the connection replaces `ICY` with `HTTP/1.0` (`icy.go`). Feeds and streams at a local address are refused unless `PROXY_LOCAL_RANGE = true`. Local means loopback, private, link-local, multicast and unspecified, and the ranges in `reserved` (`outbound.go`): `0.0.0.0/8`, `100.64.0.0/10` (carrier-grade NAT, Tailscale), `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4` with the broadcast address, the prefixes that hold an IPv4 address in IPv6 (NAT64 `64:ff9b::/96` and `64:ff9b:1::/48`, 6to4 `2002::/16`, Teredo `2001::/32`, `::/96`), and the old site-local `fec0::/10`. The check runs when the connection is opened, so DNS names and redirects are covered.
- Pages send a strict Content-Security-Policy and have no inline script. `media-src` allows any http or https host, because the preview plays a station from its stream URL. `img-src` is this server only, except on the preview page when the logo cache is off (`policy` in `internal/web/web.go`): the logo it shows next to the player is then an address outside. A logo that does not load (e.g. `http://` on an HTTPS page) stays hidden. The policy also covers `FOOTER_HTML`, which the footer shows unescaped (it comes from the config of the server, never from a user).

## DNS server

- `internal/dnsserver` is off by default (`LISTEN_ADDR_DNS`). It is in the full build only, because of the DNS library: in the minimal build, `New` returns an error, so the app does not start with `LISTEN_ADDR_DNS` set. It is not an adapter: it uses only the filter of `internal/access`, not the service or the store. `cmd/radio-api` binds its UDP and TCP port together with the HTTP listeners; a failed bind stops the start, and a failed listener stops the app.
- Order of the checks in `answer`: the client must be in `ALLOWED_DOMAIN` (else `REFUSED`), then radio domains are answered here, then other names are forwarded. With `ALLOWED_DOMAIN = all`, names are forwarded only for loopback, private and link-local clients (`isLocal`), so a server on the internet is no open resolver.
- Radio domains (`radioDomains`, with all subdomains) get A and AAAA records only, every other type gets an empty answer. They are never forwarded, since the real records would lead the radio to the manufacturer. The first label decides: `time` is `DNS_TIME_SERVER`, `update` with `DNS_ENABLE_UPDATE` is looked up in the upstream, all others are `DNS_RADIO_ADDR`.
- `hosts.go`: `DNS_RADIO_ADDR` and `DNS_TIME_SERVER` are lists of addresses and domains. Domains are looked up through `DNS_UPSTREAM` when a radio asks, not at the start, and kept for a minute; a failed lookup keeps the last known addresses. The upstream is used and not the system resolver, because the system may use this server. (`internal/access` does use the system resolver: if that is this server, a lookup of a domain in `ALLOWED_DOMAIN` waits for itself until its timeout.)
- `upstream.go`: a query is sent twice at most (3 s each), with a new ID and port, and the answer must match the question. An answer that is too long for UDP is asked again over TCP and then cut to the size of the client. There is no cache for forwarded names. `Listen` refuses an upstream that is this server itself (`isListener`); inside a container it knows only the addresses of the container.
- Limits: 200 queries at once, more are dropped. Refused queries are logged once a minute at most. A panic in a query is caught, because it would end the running streams.

## Web UI

- `internal/web/templates`: one template per page (`login`, `user`, `edit`, `preview`, `admin`) in `layout.html`, which has the header, the update message, the footer and the dialog for questions. `internal/web/static`: ES modules without a bundler. `app.js` starts the page and loads its module (`user.js`, `edit.js`, ...); `common.js` has the shared parts. No CSS or JS framework.
- Tabs: a link `#name` with `role="tab"` shows the panel `tab-name` (`initTabs`). The tab is in the address, so reload, back and links work.
- Dialogs are `<dialog>` elements. `ask` replaces `confirm()`, `tell` replaces `alert()`. Forms use `onSubmit`, which shows an error inside the dialog (`.form-error`), since the page behind it is covered.
- The edit page has no audio and starts nothing. The preview is the only page that plays, because a play changes the listening state.
- After a change of the finished mark, the preview loads its list again. It does not after a play: showing the list of a podcast sets an episode started within the last two minutes back to unread.
- The buttons for all episodes of a podcast (`markAll` in `preview.js`) call the finished route once per episode that changes, one after the other; there is no route for a whole podcast.
- `internal/web/web_test.go` checks the scripts against the templates (element IDs), the language files (text keys) and the OpenAPI spec (every `api('METHOD', ...)` call), so calls and keys are written as literals.

## Feeds, streams and i18n

- `internal/media/podcast` loads RSS, Atom and Nextcloud feeds. Feeds in another charset than UTF-8 are converted (`golang.org/x/net/html/charset`). Atom is new compared with the PHP app.
- `internal/media/proxy` proxies streams and final URLs for proxied items, through the stream route. Only media is passed on: `audio/*`, `video/*`, `image/*` except SVG, Ogg, octet-stream and the HLS playlist types; a missing Content-Type counts as octet-stream. Anything else (an HTML page, a script) is refused with 502 before a byte is sent. A 416 of the source (a `Range` past the end) is passed on with its `Content-Range`, but without its body. A proxied answer has `X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none'; sandbox`, and every `/api/` answer has `nosniff`, so the browser never runs proxied content as a page of this origin. `stream.php` and `proxy.php` are not served.
- Playlists: if the address of a proxied item is an M3U or PLS playlist (by its type, or by `.m3u` or `.pls` if the type says nothing), the proxy streams the first address in it that works (`internal/media/proxy/playlist.go`). Addresses may be relative, and may be playlists again (up to 3 deep, 8 requests in all, 64 KiB per playlist). They go through the same outbound client and the same media check as any address. The `Range` of the radio goes to the audio, not to the playlist. Without the proxy the radio gets the address of the playlist.
- HLS (a playlist with `#EXT-X-` tags): the proxy joins the segments to one endless stream without `Content-Length` or ranges (`hls.go`), AAC in ADTS frames or MP3. Nothing is decoded or encoded. The addresses of its segments are kept as the playlist has them and resolved when they are loaded, since a small playlist can name very many.
  - Segments are AAC or MP3 as they are (ID3 tags are removed) or MPEG-TS (`mpegts.go` takes the first AAC or MP3 track). Only whole frames are sent (`music.WholeFrames`); a frame may go on in the next segment.
  - Of several variants, the one with audio only and the highest rate up to 400 kbit/s is taken, one with video only if there is no other. If it fails, the next one is tried, within the 8 requests above.
  - A live stream starts 3 segments before the end of its playlist. The playlist is asked for again after its target duration, or half of it if it had no news. A list with an end is played from its start to its end.
  - A segment is loaded into memory when the radio has taken the one before (at most 4 MiB of audio, 32 MiB in all, 30 s), and is tried twice. The stream ends after 5 failed segments in a row, or after 90 s without a new one.
  - MP4 fragments, encrypted segments, parts of files and other codecs cannot be joined: that playlist is passed on as it is, since an older radio may play it.
- A `HEAD` request of a proxied stream gets the headers only, as a live stream has no end.
- A Radio-Browser station whose `url` is a playlist by its name is played at `url_resolved` (`browser.streamURL`, set once in `browser.Client.Stations`, so lists, details and the stream route agree). Opening or playing a station asks Radio-Browser again, except within `CACHE_EXPIRE`. A station that a user added as an own station keeps the address it had then. All others keep `url`, since `url_resolved` has followed the redirects too.
- Nextcloud (`nc`) stations are listed and played through their own route (see [Nextcloud stations](#nextcloud-stations)). `internal/media/music` joins their files into one stream, with the standard library only.
- Texts: one INI file per language in `internal/i18n/locales/` (`en.ini` is the reference), read through the i18n function. The Radio-API picks its language from `Accept-Language` (`de` or `en`).
- Config: `internal/config` reads the INI file and the environment with the same key names, and writes the default file on first start. The key list is in [../README.md](../README.md).

## JSON API routes

The route groups are the Swagger tags of `internal/api/openapi.yaml`. The spec is the source of truth.

The docs page at `/api/` depends on the build: `docs_full.go` embeds Swagger UI, `docs_minimal.go` (tag `minimal`) a plain page with links to the three specs, which both builds serve.

- `app`: register, login, logout, `me`, the own IP address (`/api/me/ip`), the own password change (`PUT /api/me/password`), Radio-Browser search (`/api/radio-browser/search`)
- `app_radios`: list, claim, delete, unclaim, merge and unmerge radios, and their allowed networks
- `app_radios_items`: categories, stations and podcasts (`/api/radios/{id}/items`), episodes and the `finished` mark, export and import of a radio (`/api/radios/{id}/export`, `/api/radios/{id}/import`), the recently played Radio-Browser stations (`/api/radios/{id}/radio-browser-recent`, the last streams without the own stations and podcasts, for the Radio-Browser dialog of the edit page)
- `app_admin`: users, radios, export and import, the import of the legacy app (`/api/admin/import-legacy`)
- `radio`: the views of a radio, `/api/radios/{id}/radio/...`, GET only (see [Radio-Views.md](Radio-Views.md))
- `general`: `/api/version` and `/api/healthz`, without a login (see below)

## Version and health

- `buildinfo.go` (the repo root, package `buildinfo`) embeds the `VERSION` file with `go:embed`, so every build has it. The version is the first line that is not empty and not a `#` comment, trimmed. `Development` is false only for `vX.Y.Z`; anything else, such as `ng-golang-dev`, is a development build. The file is parsed once at start, and a file without a version line makes the app panic; `TestEmbeddedVersion` checks the repo's file.
- The build type is the constant `buildinfo.Type`, `full` or `minimal`, set by the build tag (`build_full.go`, `build_minimal.go`). The footer of `/app/` shows it to everyone, next to the version, and the admin page in its version section. The logo cache section of the minimal build says that this build has no cache, instead of naming `IMAGE_CACHE`.
- `GET /api/version` answers `version`, `build` (the build type) and `development`. `latest` (the newest release), `checked` (when it was checked) and `update_available` come from the update check; before the first check, and with `UPDATE_CHECK = false`, they are null, null and false. The check decides whether `latest` is newer, so clients do not compare versions. `/app/` shows its update message to admins when `update_available` is true.
- The three OpenAPI specs are served with the version of the build as `info.version`, the same as `/api/version`. The files hold a placeholder line (`specVersion` in `internal/api/api.go`), which `withVersion` replaces once at start. There is no separate version of the API; `TestSpecVersion` checks the three served specs.
- The update check (`internal/update`) reads one page of the GitHub releases (the 100 newest) and takes the highest `vX.Y.Z` that belongs to the Go version: major 0, or 4 and higher; 1 to 3 is the PHP version. Drafts do not count, and prereleases only for v0, since every v0 release is marked as one. The first check is a day after the start, so restarts cause no requests, then every three days, or a day after a failed one, which keeps the last result. The result is only in memory. A development build learns `latest`, but `update_available` stays false. The banner of `/app/` links to the tag of the release, never to `releases/latest`, which is the PHP version.
- `GET /api/healthz` runs the checks and answers 200 with `status: ok`, or 503 with `status: error`; `checks` has one result per check. The checks are in `service.Health`: the database (`Store.Ping`, `SELECT 1`, a read-only query, within two seconds, `healthTimeout` in `internal/api/general.go`) and, when `IMAGE_CACHE` is a directory, the cache directory (`images.Cache.Check` asks the OS with access(2) whether it is writable; on Windows it only checks that it is a directory). Nothing is written by the checks. Outside services are not checked. A failing check is logged on stderr.
- `radio-api healthz [-config file]` (`cmd/radio-api/healthz.go`) is the Docker healthcheck: it reads the config (`config.Load`, nothing is written), asks `/api/healthz` on `LISTEN_ADDR` (the loopback address when the listener is on all addresses) and exits 0 if the answer is 200, 1 otherwise. `main` dispatches it before the server's own flags are parsed.
- The filter lets `/api/healthz` through without `ALLOWED_DOMAIN` when the TCP peer is loopback (`isLocalHealthCheck` in `internal/server/server.go`). Only that path counts. `X-Real-IP` never makes a request local, but with `TRUST_X_IP_PROTO = true` it must be empty or loopback too: a reverse proxy on the same machine is a loopback peer for every client, so a proxied health check of a remote client is filtered as usual.
- The subcommand asks the address of `LISTEN_ADDR`. Only a listener on all addresses (`:8080`, `0.0.0.0`, `[::]`) or on the loopback address makes the request come from loopback. If `LISTEN_ADDR` names another address of the machine, such as `192.168.1.5:8080`, the peer is not loopback, so with a domain list in `ALLOWED_DOMAIN` the check gets 403 and reports unhealthy. The Docker image sets `LISTEN_ADDR=:80`, which is all addresses too.
- Requests of `/api/healthz` are not written to `LOG_FILE`.

## Radio emulator

`cmd/radio-emulator` and `internal/emulator` act as a radio against a server, for setup checks and for tests of the Radio-API. How to use it is in [Emulator.md](Emulator.md).

- The emulator does not import the server packages (`internal/service`, `store`, `radioapi`). It parses the wire format itself, so it is an independent check of the server. The MAC and R-ID patterns are copies.
- `target.go` reads the argument: a URL names the server (a host name is sent as `Host`; an IP address gets the radio's own names as `Host` and every radio name is connected to that address), a bare IP is a DNS server for the radio names.
- `client.go` sends the requests like a radio: no compression, no cookies, each connection recorded with its address. The resolver of DNS mode asks only the given server.
- `session.go` does what the radio does for each user action (start, open, back, play). `xmlparse.go` reads the XML answers leniently; `checks.go` and `media.go` turn the answers and the streams into findings.
- The JSON radio is in `session_json.go` (headers, the id path of a station and of an episode, the back history, the two requests of a play), `jsonparse.go` (the answers, numbers kept as digits) and `checks_json.go` (the `url` of a station or an episode must be the path of its `id`). The session's methods dispatch on the radio, so the views and the walk are the same for both.
- The views are on this model, not on URLs. `runtest.go` is the default walk. `internal/emulator/tui` is the terminal view (Bubble Tea): its model only holds the state and calls the session in the background; `view.go` draws the radio's display on the left and the checks and the request on the right. Scripts: `script.go` reads a script (one command per line, its errors with their lines) and runs it on the session, naming items by title or position. `scripts/default.emu` is the embedded default (`-run-test`), `walk` is the built-in walk of `runtest.go`. The emulator's tests run it against the fake radios; `internal/radioserver/emulator_test.go` runs it against the Radio-API as a whole (the radio routes and the JSON API on one server, both radios, over HTTP and HTTPS), so the server's own tests can use the emulator. Its fake host serves two more feeds, a `STREAM_JSON` list and a logo, and its content has favorite categories, a normal category, a proxied station and a finished episode, so the scripts in `internal/radioserver/testdata/emulator` check the order of favorites, categories, unread episodes, Recent and the own streams, with `expect item N "Title"`.

