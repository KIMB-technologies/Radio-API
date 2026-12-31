# History

What each finished step of the [roadmap](ROADMAP.md) built, the decisions taken, and the checks run. The current design is in [Architecture.md](Architecture.md); this file is the record of how it got there.

## Step 1: check the documents

- AGENTS.md and the roadmap were reviewed and refined; the rules that came out of it are in AGENTS.md.

## Step 2: repo setup

- Module `kimb-technologies.eu/radio-api`, Go toolchain only, no Makefile.
- Layout: `cmd/radio-api/` for the entry point, `internal/` for packages.
- INI config with `gopkg.in/ini.v1`; `.gitignore` entries for built binaries.
- Cross-build script for the target platforms with `CGO_ENABLED=0`.
- Docker and CI were moved to step 16.

## Step 3: web server layout, config and logging

- Route groups `/api/`, `/app/` and the Radio-API routes.
- Config from an INI file and the environment, with the same key names and no `CONF_` prefix.
- Network filter (`ALLOWED_DOMAIN`) for all web requests.
- Logging to `LOG_FILE`. A fix in the documentation clean-up: the file branch of `cmd/radio-api` wrote to a shadowed variable, so file logging never wrote anything, and `stdout` and `stderr` were matched as substrings. Now `LOG_FILE` is a file path, `stdout` or `stderr`, matched exactly. Checked by starting the app with a file `LOG_FILE` and a request.
- Without a config file, `radio-api.ini` is written on start: every key at its default, the admin `gopher` and a random `ADMIN_PW`, file mode 0600. An existing file is never changed. Nothing is written when settings come from the environment.
- The internal cache (`CACHE_EXPIRE`) replaces Redis and the file cache.
- No cron job: the UnRead and Radio-Browser data of `legacy/utils/cron.php` is kept in SQLite instead of JSON dumps.

## Step 4: SQLite database

- Versioned migrations via `PRAGMA user_version`. Migration 1 was never released and was rewritten in place.
- Tables: `users`, `tokens`, `radios`, `radio_merges`, `categories` (with `favorite`), `items`, `finished_episodes`, `last_streams`, `radio_browser_known`.
- `items` holds stations and podcasts, with IDs from 1000 (`AUTOINCREMENT`). IDs 1 to 999 are for own streams and are kept in memory, not in SQL.
- The rules of the store (merges, cascades, the remaining `radio_browser_known` table, JSON dump) are in [Architecture.md](Architecture.md#storage).
- Tests for the schema, foreign keys, cascades and an export and import round trip.

## Step 5: JSON API, user and admin part

- Admin: list and edit radios and users, delete them, export and import the database.
- User: register, log in, list own radios, claim a radio by its code.
- Login with username and password issues a token (`TOKEN_EXPIRE`, default `2h`), stored hashed. Logout revokes it.
- The initial admin comes from `ADMIN_USER` and `ADMIN_PW`.
- OpenAPI spec-first: the spec is written by hand, the types and server interface are generated with `oapi-codegen`, and the spec is embedded and served.
- Decisions: self-delete and self-demotion of an admin answer 409. A password change and an import revoke the user's tokens. Request bodies are limited to 1 MiB (import 64 MiB). `DB_FILE` defaults to `radio-api.db`.
- Tests for each endpoint.

## Step 6: web interface, user and admin views

- Go HTML templates with clean HTML, CSS and JS. The pages only use the JSON API.
- Texts are one INI file per language, read through the i18n function.
- Decisions: `POST /api/login` sets the cookie `radio_api_token` (HttpOnly, Secure, SameSite=Strict), logout clears it, and the API accepts both the Bearer header and the cookie. Pages send a strict Content-Security-Policy and have no inline script; translations are in a JSON block. The language comes from `?lang=`, a saved cookie, then `Accept-Language`. An import revokes all tokens, so the UI sends the user back to the login.
- Caveats that still hold: with SameSite=Strict, a first navigation from another site may ask for a login again; API error messages are English only.
- The browser UI was first checked in a browser in step 8.

## Step 7: radio parts in the JSON API and the Web UI

- Stations and podcasts at `/api/radios/{id}/items` (the forms of the old `/gui`). Merges have their own `/merge` endpoint, since `Radio` is shared with the dump format.
- The merge target must belong to the same user; admins may use any radio. A radio of another user answers like an unknown code, since its items may hold private links.
- Play endpoints accept the login cookie, because audio elements cannot send a Bearer header.
- Finished episodes are keyed by the radio whose content is served: the merge target, or the radio itself.
- A feed or stream at a local address is refused unless `PROXY_LOCAL_RANGE = true`. The check runs when the connection is opened, so DNS names and redirects are covered.
- Web edit page `/app/radios/{id}/edit`: stations with audio, podcasts with episodes and a finished toggle. The CSP allows `media-src` from any http or https host, because play redirects to the stream. Logos are not shown, so no third-party images are loaded.
- User management UI: unclaim on the user's radio list; MAC and RID masked there (admins see full values); categories (add, favorite, remove); merge and unmerge on the edit page; Radio-Browser search, add and last streams.
- Atom feeds are new (not in PHP).
- Checks: unit tests, a curl smoke test (station play redirect, local proxy block, edit page and CSP), the i18n key check and a curl smoke test of login, static assets and the radio routes.
- Deferred: logo cache, Nextcloud music (`getMusicById`), `image.php`, `m3u.php`, and the legacy `/` routes (done in step 8).

## Step 8: Radio-API compatibility

### Layers and the service

- `internal/natural`: `Less` (case-insensitive natural order), moved from `podcast`.
- `store.RegisterRadio` takes exactly one of MAC or RID. The new radio gets that identifier and the other stays `NULL`. Human decision: no generated value that a real radio could collide with. Legacy radios that have both keep both.
- Introduced `internal/service`: `service.New(Options{...})`. `cmd/radio-api` creates the shared dependencies once (outbound client, podcast loader, Radio-Browser client, playback tracker, service), and the JSON API and the Radio-API both use the same service. Before, each built its own, so the caches and the listening state were not shared.
- Moved into the service: content radio and merges, stations, podcasts, categories, podcast feeds and episodes, playback state, Radio-Browser with its cache, play decisions.
- The new ID scheme is in the service, so every adapter uses the same IDs.
- `internal/api` handlers only authenticate, map types and map errors to status codes.

### Radio views `/api/radios/{id}/radio/...` (see [Radio-Views.md](Radio-Views.md))

- Stage A (additive): the service views (typed, without URLs), the handlers in `internal/api/radio_views.go`, the spec, and the web UI on the new paths. The four play and episode endpoints were removed, and `last-streams` was renamed to `radio-browser-latest`. The play methods of the service stayed, because the Radio-API core calls them.
- Stage B: the Radio-API core maps the views to the legacy pages. Its own directory and navigation code was removed rather than copied. What stays is the legacy part: URLs, page titles, the previous page and the legacy messages, plus the last Radio-Browser page per radio (in memory).
- Decisions answered by the user:
  - Every radio path is under `/api/radios/{id}/radio/`. There is no POST and no `/start` route.
  - The side effects are accepted: a station GET puts the station in Recent (a Radio-Browser station also records the last stream and counts the click, as the legacy play does); an episode GET sets the listening state; a podcast GET reverts a started episode within its window.
  - The web app changes the unread state only with `PUT .../items/{itemId}/episodes/{episodeId}/finished`. Last streams cannot be edited.
  - `stream` exposes the radio's MAC or RID until streams use headers or cookies (open, roadmap step 10).
  - Episodes carry a boolean `unread`, not a `*` in the name.
  - Typos fixed: `radio-browser`. Own streams are planned at `.../radio/own-streams` (step 11).
  - The root keeps the legacy start-page order, with the GUI code as the entry `GUI-Code: <code>`. The tree in [Radio-Tree.md](Radio-Tree.md) shows favorites first and the code last; the legacy order was kept so the legacy output does not change.
- Renames and removals of the JSON API in this step:
  - `GET /api/radios/{id}/items/{itemId}/play`: replaced by `GET /api/radios/{id}/radio/station/{stationId}`.
  - `GET /api/radios/{id}/items/{itemId}/episodes/{episodeId}/play`: replaced by `GET /api/radios/{id}/radio/episodes/{episodeId}`.
  - `GET /api/radios/{id}/browser-stations/{stationId}/play`: replaced by `GET /api/radios/{id}/radio/station/{uuid}`.
  - `GET /api/radios/{id}/items/{itemId}/episodes`: replaced by `GET /api/radios/{id}/radio/podcast/{podcastId}`.
  - `GET /api/radios/{id}/last-streams` renamed to `GET /api/radios/{id}/radio-browser-latest`.
  - `GET /api/radio-browser/stations` renamed to `GET /api/radio-browser/search`.
- Checked while building the views: the episode ID is one path parameter (`^[0-9]+X[0-9]+$`), since ServeMux allows one wildcard per segment; `unread` is "not finished", and starting an episode marks it finished (as the legacy `playback.Tracker.Start`), so the checkbox and `unread` agree; stream links are built by the same code as the Radio-API.

### Preview `/app/radios/{id}/preview` (see [Radio-Tree.md](Radio-Tree.md))

- Done. The preview uses only the GET views and the `finished` PUT. A station or episode is played from the stream of its detail view, so the play is recorded.
- The episode mark takes `unread` from the view and is set locally after a change. The podcast view is not reloaded, since it reverts a started episode.
- Accept-Language follows the page language, so the directory names are German on a German page.
- Decided by the user: the preview keeps the `stream.php` links as they are, so the roadmap item "cleaner forms of the paths" is closed.
- Checks: web tests (page, IDs, every text key in both languages), an API test that an admin reads the views of other users' radios and of unclaimed radios, and a headless Chrome run against a live server: login, the user list, the start page, podcast list and episodes, play, the finished mark and its reload, Up, station play, German page, admin links, and the preview of an unclaimed radio. The WAV test episodes were served locally.
- A bug found by that run and fixed: a stream that could not play (the audio promise rejected) undid the finished mark, which then disagreed with the server. The mark is now set from the server's answer, and playback runs without awaiting it. The run checks both cases: the stream failing (the mark is still set) and the stream playing (`paused` false, `readyState` 4).

### Radio-API formats (XML and JSON)

- Each format has `radio-*.yaml` (embedded as `Spec`), `api.gen.go` (generated with `types,std-http-server`), `api.go` (the handler and `NewHandler(core)`) and `writer.go`.
- The JSON writer is an ordered object type with a PHP-compatible pretty encoder, checked against `legacy/php/classes/OutputJSON.php`.
- The radio server (`internal/radioserver`): a login stub, MAC for XML and RID for JSON, 303 to `/app/` when unauthenticated (`stream.php` answers 401 with the legacy text), `stream.php` through `ProxyStation`, `ProxyEpisode` and `playback.Play`. Errors use HTTP codes.
- Human decisions in this step: the IDs of the new scheme; Nextcloud stations are listed but fail on play; stream errors use HTTP codes instead of the legacy `<Error>` bodies (the legacy `No ID given!` and `Invalid ID` texts are not needed); `media/default.png` is wanted as the fallback image (embedded with go embed). Serving it is postponed to step 9, so `media/` answers 404 for now.
- Recent: one quota per radio (`browserLastMax`, 40), shared by all kinds of entries. Every add trims the least recently played entries of the radio. A station is recorded when played, an episode when opened, and a podcast entry opens its episodes.
- Categories: the root of a type lists only the items without a category; an item in a category is listed only there (as `getListOfItems` in the legacy code).

### Legacy comparison (results)

Method and setup: [Legacy-Comparison.md](Legacy-Comparison.md).

- First comparison, 16 cases over XML and JSON: 12 identical, 4 differing only in the podcast ID (legacy `3000`, Go `1001`, the new scheme).
- Podcasts and episodes, 13 cases: 13 identical, after resetting the legacy listening state on both sides.
- Stage B gate: the 106 golden files of the legacy output stayed byte-identical; a live run of 26 requests for an XML radio and for a JSON radio, each on a fresh store, gave seven differences, all intended: the Recent directory on the start page, the `/recent` route, and "My Last" dropped from the Radio-Browser overview.
- Stream proxy: a station and an episode returned `200 audio/mpeg`, the episode with bytes identical to the feed file. An unreachable upstream gives `502` with no `200` sent first.
- Specs at `/api/radio-xml.yaml` and `/api/radio-json.yaml` return `200 application/yaml`.

### Deviations

The list of deliberate differences from the PHP app is in [../README.md](../README.md#differences-from-the-php-version). It replaces the list that was kept in this step.

## Docs clean-up (2026-12-19)

- `docs/` restructured: `DisplayTree.md` became `Radio-Tree.md`, `api_optim.md` became `Radio-Views.md`, and `step8-plan.md` was split into [Architecture.md](Architecture.md), [Legacy-Comparison.md](Legacy-Comparison.md) and this file.
- The README is for users; the roadmap has one line per finished step; the rules stay in AGENTS.md.

## Utilities: the stream route (after step 8)

- The stream path was `/stream.php`, from the PHP proxy. The radios only follow the URL they get, so the name was dropped. Streams are now `/api/radios/{id}/utils/stream/{streamId}`, the first route of the utilities of all radios (tag `utils`). `image.php` and `m3u.php` will go there too.
- `streamId` is a station ID, an episode `<podcast ID>X<n>`, or a Radio-Browser UUID. Only proxied stations and episodes link to the route; other items keep their direct URLs, as before. The route still answers for all three forms: a proxied item is streamed, an item with a final URL is followed, and any other item is redirected.
- Auth: a token (Bearer or the login cookie) of the owner or an admin, for the web UI and the JSON API; or the radio's own identity, `mac` or `rid` in the query, for the Radio-API links. A radio identity is only looked up, never registered (a test checks that the radio count is unchanged). A `mac` or `rid` of another radio is 404.
- The Radio-API adds `?mac=` or `?rid=` to its stream links. The JSON views give the path without identity, so the logged in client plays it with its cookie. The Radio-API's `?rid=` query on the radio routes is gone: it only existed for the old stream links, and JSON radios send their RID in the header.
- The decision is in the service (`StreamOf`), with `ParseStreamID` for the ID forms. A `Link` is typed (radio, stream ID, URL) and each adapter builds its URL. The Radio-API's `keepTypedID` string rewrite is gone: a zero-padded episode ID is built with its padding.
- `/stream.php` is removed without a redirect. A radio that still has an old stream URL gets the XML start page (with a MAC) or a redirect to `/app/`; it fetches the list again on its next play.
- Errors of the route are JSON, as on the rest of `/api/`.
- Checks: API tests for the three auth paths, the identity rules, the status codes, the redirects and the side effects; service tests for the ID forms; the golden files changed only in their stream URLs (six `stream.php` lines out, six `utils/stream` lines in, nothing else); a live run against a scratch server with a local audio host: the XML radio followed its own station link and got `200 audio/mpeg` with the bytes of the file, a wrong radio ID gave 404, an unknown or malformed MAC gave 401 and created no radio, a JSON radio's `rid` link gave 200, and the cookie alone played the link of a view, while no cookie gave 401.

## HTTPS listener (after the stream route)

- Built: `LISTEN_ADDR_TLS` (default `off`), `CERT_FILE` and `KEY_FILE` (default `self`). With HTTPS on, the same handler serves a second address. `internal/server/tls.go` makes the certificate, `cmd/radio-api` binds and serves both (`listen`, `newServer`), and `internal/config` validates the settings.
- Decisions: with `self`, an RSA 2048 certificate for `localhost`, the host name and the loopback addresses, valid ten years, held in memory only and new on each start, so nothing is written to disk. RSA rather than ECDSA or Ed25519, because the TLS stacks of embedded radios support RSA certificates most widely. With files, both `CERT_FILE` and `KEY_FILE` are read at start, so a wrong path fails before anything listens. A mix of `self` and a file is an error. The TLS port must differ from `LISTEN_ADDR` (by port number, since two addresses on one port collide). The port must be a number from 1 to 65535. Minimum TLS 1.2, Go's default cipher suites.
- Decisions: both addresses are bound before either server starts, so an address in use fails the start and nothing stays up. SIGINT or SIGTERM shuts down both servers, and a failing server stops the other one; the results of both are collected. No redirect from HTTP to HTTPS, because the XML radios speak only plain HTTP. No HSTS, because a self-signed certificate would then lock browsers out of HTTP for a long time.
- The radio links need no change: `textFor` already takes the scheme from the request (`r.TLS`, or `X-Forwarded-Proto` behind a trusted proxy). It has a test now for the four cases.
- Checks: unit tests for the config (defaults, quoted values from the INI, environment, rejected combinations), the certificate (RSA 2048, SANs, a new serial each time, no files written), file pairs (loading, missing files), a real TLS handshake, and the scheme of the links. `gofmt`, `go vet ./...` and `go test -count=1 ./...` pass.
- Live check against a scratch build with both listeners: HTTP and HTTPS answer at the same time; the XML start page over HTTPS links to `https://127.0.0.1:18443/...`, over HTTP to `http://...`; the self-signed certificate changes on restart; SIGINT gives one "shutting down" and exit 0 with no listener left; `off` binds no HTTPS port; a missing certificate file and a taken HTTPS port both stop the start before HTTP is bound; `LISTEN_ADDR_TLS = 8443` (no colon) and a port equal to `LISTEN_ADDR` are refused; a PEM pair is served with its fingerprint.
- Open, answered later: with TLS 1.2 and `TLS_RSA_WITH_AES_128_CBC_SHA` the handshake fails with `openssl s_client`. A real JSON radio connects with Go's default suites, so RSA key exchange is not offered; a radio that needs it cannot connect (a security trade-off, not taken).

## Image route and logo cache (step 9)

- Built: `GET /api/radios/{id}/utils/image/{imageId}` (no login), the `IMAGE_CACHE` directory with a download once, convert and keep, `DELETE /api/admin/image-cache` and its button on `/app/admin`, the embedded `media/default.png` also served at `/logo-default.png`. Package `internal/images`; the service decides the links (`Image` in `internal/service/images.go`), the adapters build the URLs.
- Decisions:
  - Image IDs: a station ID, a podcast ID (its episodes share the podcast's logo, so no `X` form), or a Radio-Browser UUID. Stations and podcasts are looked up in the radio's content, as the stream route does; a UUID only in `radio_browser_known`, so no unauthenticated request reaches Radio-Browser.
  - Formats: `image/png`, `image/jpeg` and `image/gif` from the standard library; WebP, TIFF and BMP from `golang.org/x/image`; SVG from `github.com/tdewolff/canvas`. Sniffed, not trusted by the server's type. Images over 25 megapixels are refused before decoding; downloads are capped at 5 MiB and 20 s.
  - 256x256: the image is scaled to fit inside (aspect ratio kept), centred on white, and encoded as an opaque PNG (checked: the PNG color type is RGB). Smaller images are scaled up, so every logo has the same size.
  - Failures: a download, decode or conversion error, a 404, and a non-image are the default image. A failure is remembered in memory for `CACHE_EXPIRE`, then tried again; the failure markers are not files, so a restart forgets them.
  - Shared cache: files are named by the SHA-1 of the logo URL, so radios and users with the same logo share one file. Clear deletes only `<sha1>.png` and temporary files.
  - Links: with the cache on, every logo links to the route. With it off, only entries without a logo do (they get the default image), others keep the outside URL, as in the legacy app. Empty logos get the route in every full build, so the golden files changed only in their logo URLs: 36 `media/default.png` lines became image route links (checked with `git diff`). The minimal build gives the legacy default URL; the golden test maps the route links back for it.
  - Builds: the default build is full; `-tags minimal` leaves out the image libraries (checked with `go list -deps -tags minimal`). `scripts/build.sh` writes both variants. Sizes (darwin/arm64 build): full 23.6 MB, minimal 16.9 MB; before this step the app was 16.8 MB, most of it SQLite.
  - Lists: the station entries of the XML and JSON lists carry no logo, as the goldens of the legacy app show (`Info` status). Only the detail and episode views carry one.
- Checks: unit tests for the converter (all formats, transparency, letterboxing, no alpha, SVG, rejects), the cache (one download, concurrent requests, remembered failures and their expiry, the SSRF guard with `PROXY_LOCAL_RANGE` off, clear), the route (no login, default, 303 with the cache off, cache on, UUIDs, 400/404, admin rights, 501 in the minimal build), the links, the config, the Radio-API URLs. `gofmt`, `go vet`, `go test` pass for the full and the minimal build.
- Live check (scratch server, full build with `IMAGE_CACHE` set to a directory): PNG, WebP, SVG, BMP and GIF logos were converted to 256x256 PNG; the SVG was checked by eye (aspect ratio kept, white around it). ICO, a non-image and a missing logo gave the default image; an empty logo too. The podcast's feed logo was served on its episodes' image route. The cache held one file per converted logo and none for failures; a second round made no requests to the logo servers; `DELETE /api/admin/image-cache` as admin removed all files (401 without login, 403 for a user); the admin page showed the button. The XML radio's station link is `http://…/api/radios/1/utils/image/1002`, the JSON view gives the same path. The minimal build with the same database and `IMAGE_CACHE` set logged a warning, answered 501 for the route and for the clear, gave the outside URLs, `/logo-default.png` for empty logos, and no button.
- Open: ICO favicons are not decoded (the default image is shown); the SVG renderer is a subset (no `<image>` elements, no text fonts beyond what canvas supports); cached failures are kept in memory only.

## Radio tokens (step 9a)

- Built: one `radio_token` per radio (`radios.radio_token`, unique). It is made when the radio is created, which is its first connect (`RegisterRadio`) or an admin's create, and `UnclaimRadio` makes a new one in the same statement. The stream and logo routes accept it as `radio_token` in the query; the Radio-API puts it into the stream links (XML and JSON radios) and the logo links (XML and JSON radios). `store.RadioByToken` and `service.RadioByToken` find the radio.
- Decisions (set by the user):
  - No lifetime and no refresh: a token lives until its radio is unclaimed. The earlier idea of a short-lived token kept in memory is dropped.
  - The utilities take only `radio_token` and the token of the owner or an admin. `mac` and `rid` are ignored there, not refused, because an XML radio adds its `mac` to its requests. A permanent identity would keep the links alive after unclaim, so it is not a way in.
  - The radios send no identity to the utilities: an XML radio adds `mac` to its XML calls only, a JSON radio sends its header on its API calls only. So the token is in the links the Radio-API gives, for both kinds of radio.
  - The logo route takes the same authentication as the streams. A logo outside may carry a secret link, and the 303 redirect would give it to anyone who asked. The JSON views keep the path without a token: the logged in client shows and plays them with its cookie.
- Token: 26 characters of `crypto/rand.Text`, base32 (130 bits). Stored as it is, like the MAC and the RID, since the lookup compares it. A malformed token is refused before the query.
- The JSON dump does not contain the token (`json:"-"`). An import makes a new token for each radio, so the radios take their new links at their next fetch of a list.
- The schema change went into migration 1, which is not released; `user_version` stays 1. A database made before this step has no `radio_token` column: export it, delete the file and import the export again.
- OpenAPI: the stream and image routes take `radio_token` (`radioTokenAuth`) and no longer `mac` or `rid`. `api.gen.go` was regenerated with oapi-codegen v2.9.0 (the version the spec and `go:generate` name).
- Caveat: the request log writes the whole request URI (`LOG_FILE`), so the token is in the log, as the `mac` already was. Anyone who reads the log can play the streams and fetch the logos of that radio until it is unclaimed. Accepted for now; the log is the server's, and an unclaim is the revocation.
- Checks: store tests (creation, lookup, renewal on unclaim, the format); API tests (the token alone is a way in, `mac` and `rid` alone are 401, a malformed or unknown token is 401 and creates no radio, another radio's token is 404, the owner and admin tokens work, a token beats an invalid bearer, the old token fails after unclaim, the image route refuses without a token and answers with one); the golden files changed only in their stream and logo URLs (the token is written as `RADIO-TOKEN` in them, the test replaces it); `gofmt`, `go vet` and `go test ./...` pass for the full and the minimal build.
- Open: the m3u route (roadmap step 10) takes the same `radio_token`.

## Login lifetime and token list (after step 9a)

- Built: `POST /api/login?expire=<duration>` gives the new token that lifetime instead of `TOKEN_EXPIRE` (a Go duration, as `TOKEN_EXPIRE` is written). `GET /api/users/{id}/tokens` lists the tokens of a user that have not expired, as `created_at` and `expires_at` (tag `app`). Both are in the OpenAPI spec; `api.gen.go` was regenerated with oapi-codegen v2.9.0.
- Decisions:
  - The lifetime is a query parameter, so the login body stays the credentials. Without it the login is as before. The value must be above zero and at most a year (`8760h`); anything else, including an empty or unitless value, is 400 and no token is made. The cap is in code (`maxLongLifetime`), not in the config: a longer-lived token is a password that does not expire, so the number should be a decision, not a setting. A shorter `expire` is allowed.
  - Any user with the password may ask for a long token, not only admins. The tools that manage users are admins, so the admin rule would only add a check, not a limit. If the admin tool should be the only one, this is a one-line change in `loginLifetime`.
  - The listing is `/api/users/{id}/tokens`, not an admin path, because a user may also want to see its own tokens. Anyone else gets 403, even for a user id that does not exist, so ids are not revealed. An admin asking for an unknown user gets 404.
  - The list has times only and never the token. It leaves out expired tokens, which are removed at the next login. It is oldest first, and an empty list is `[]`.
  - No endpoint revokes one token yet: the list has no handle, since the tokens are stored hashed. Logout revokes the token of the request, and a password change or an admin's password reset revokes all of a user's tokens. If a tool needs to revoke a listed token, the listing would need an id per token.
- Checks: login lifetime (the default, `expire` of 720h and its expiry, the long token after 3h, the end at the expiry, the bounds 8760h accepted and 8761h, zero, negative, unitless, empty refused without a token); the listing (the user's own, an admin's, 403 for another user and for an unknown id, 404 for an unknown user by an admin, 401 without a token, no expired tokens, the empty list). `gofmt`, `go vet`, and `go test ./...` pass for the full and the minimal build.

## Nextcloud stations (step 10)

- Built: `/api/radios/{id}/utils/nextcloud/{streamId}` (tag `utils`) plays a Nextcloud station as one live stream of its share's audio files, in shuffled order. It replaces `m3u.php`. The Radio-API gives this URL, with the `radio_token`, as the station's URL, and the stream route redirects a Nextcloud station here. The code is `internal/music` (the layout, the sessions, the joined body; standard library only), `internal/service/nextcloud.go` (the decisions and the share listing) and `internal/api/utils_nextcloud.go` (the HTTP answer). The podcast loader keeps the file size from the WebDAV listing (`Episode.Size`). `PlayItem` records a Nextcloud station in Recent, as the other stations.
- Issue #78 (newer JSON radios have no M3U/HLS support, so `m3u.php` cannot work for them) is the reason for a plain HTTP stream instead of a playlist.
- Decisions (set by the user, then refined in review):
  - MP3 first. AAC in ADTS frames is joined the same way and is played too. Ogg, FLAC, M4A and WAV need a container, so they are not played.
  - No audio library, no decoding, no encoding: the stream is joined, not converted. So the route is in both builds. A file with another sample rate or channel count is joined as it is; if a radio glitches there, a decoder would be needed (not in this step).
  - The bytes keep their offsets: the ID3v2 payload, the Xing/Info frame and an ID3v1 tag are overwritten with zeros, not removed. So `Content-Length` and `Content-Range` are exact, and a radio that resumes at byte N gets the same bytes as the full stream. The ID3v2 header stays, so the start still shows a tag.
  - The stream loops: the order repeats until 2^31-2 bytes (a length some radio firmware can read). A pass ending is not the end of the stream.
  - Sessions are per radio and station, held in memory and not in the JSON dump. A session lives 6 hours from its creation. A first-bytes request (no `Range`, or `bytes=0-`) reuses a session younger than 3 hours (same order, from its first file), and shuffles again otherwise.
  - A `Range` request with no current session is answered with a 302 to the same URL and a `restart` marker. The session is made before the redirect. The request with the marker ignores its `Range` and plays from byte 0, so a client that keeps the `Range` header on the redirect does not loop.
  - A file that cannot be read, or is no MP3 or AAC, is sent as zeros for its whole length. The response is not ended, so the radio stays connected and the offsets stay right. A file that ends early is padded with zeros.
  - `LEGACY_NEXTCLOUD` is not read (the download links of Nextcloud 31 and later are used, as the podcast loader already did). `CONF_SHUFFLE_MUSIC` is not read; the shuffle is always on.
  - A Nextcloud station's proxy flag is not used, and `PlayItem` for it returns no stream and no error (it is recorded). `StreamOf` returns `ErrOtherRoute`, which the stream route turns into the redirect.
  - A resumed segment reads the head of its file again (one extra request), so the tags are zeroed at any offset. The ID3v1 tag is held back until the end of the file is read, so it is zeroed even when the stream does not start at the file's beginning.
- Checks:
  - `internal/music`: the ID3v2 size with and without footer; the MPEG-1 and MPEG-2 Layer III headers (frame lengths), other layers, bad bitrates and sample rates; the Xing and VBRI detection; the ADTS header; the analysis of a head; the layout (the order, the lengths, the cap under `MaxLength`, the files of another kind left out, the majority kind); the body: the bytes from any offset equal the full stream at that offset (every 97th offset of a pass and the tag edges), the tags and the Xing frame are zeros, the ID3v1 tag is zeros, a failed file and a short file keep the length, the lifetime is 6 hours from creation.
  - `internal/service` (fake clock, fake share with WebDAV listing and range files): the first bytes keep the session under 3 hours and shuffle again at 3 hours from its creation; a reconnect continues the session; the lifetime ends at 6 hours; the restart marker starts at byte 0 and an unknown marker does not loop; the range end and 416 with the session; a normal station is not a Nextcloud station; the stream route gives `ErrOtherRoute`; the body is the stream.
  - `internal/api` (real HTTP server and a client that follows redirects and keeps `Range`, as a radio does): the first request is 200 with the exact `Content-Length`; a reconnect at byte 1000 is 206 with the same bytes from there; a range past the end is 416; a reconnect to a station without a session is redirected and plays from byte 0 with no loop; HEAD has the headers and no body; the stream route redirects a Nextcloud station with the token; a proxied station is 404 and an episode 400 on the Nextcloud route.
  - `internal/podcast`: the size from `getcontentlength` is kept per file.
  - Golden files: only the URL of the three Nextcloud station lines changed (XML and JSON), now `…/utils/nextcloud/{id}?radio_token=RADIO-TOKEN`.
  - `gofmt`, `go vet`, `go test ./...` pass for the full and the minimal build.
- Open:
  - `api/api.gen.go` was extended by hand, copying the generated code of `StreamItem`, because oapi-codegen v2.9.0 could not be downloaded in the sandbox (the module proxy's TLS certificate was refused). Run `go generate ./internal/api` and check that it makes no change.
  - Not tried with a real radio: whether radios send `Range` or keep one connection, whether they follow the 302 that starts a stream again, and how they take a file change of sample rate or channel count.
  - Not tried with a real Nextcloud server: the code uses the WebDAV listing with `getcontentlength`, as Nextcloud sends it for files of a public share; the tests use a fake listing.
  - The stream is about 2 GB long, which is roughly 14 to 35 hours of audio at 320 to 128 kbit/s. A radio that reads the length stops there; one that reconnects before that gets its bytes from its own byte count. The end itself is not tested.
  - The request log holds the `radio_token` (the caveat of step 9a) for this route too.

## Own streams (step 11)

- Built: `STREAM_JSON` (`off`, or the URL of a JSON list of audio URLs). Its entries are the own streams of the server, shared by all radios, with the IDs 1 to 999. A live entry is a station; an entry that is not live is an episode with no number. `proxy` plays it through the stream route, `logo` goes through the logo cache when it is on. The start page has a `Stream` directory (`list?tid=2` in the Radio-API, `/api/radios/{id}/radio/own-streams` in the JSON views). The legacy app keeps its own streams at 2000 to 2999 (2000 plus the place in its list); this step does not change it.
- Code: `internal/ownstreams` (parsing, the loader with the cache), `internal/service/own_streams.go` (views, play decisions, detail, logo), the stream and image routes take IDs below 1000 as own streams (`ParseStreamID`), `internal/radioapi/core.go` (`list?tid=2`, play by number), the writers (an episode with no number is its stream ID alone), `internal/api/radio_views.go` and the OpenAPI spec (`/radio/own-streams`, the station route answers an episode for a stream that is not live), `internal/web/static/app.js` (the preview plays such an episode without the finished mark). `docs/Architecture.md#own-streams` describes the design; the README has the format.
- Decisions:
  - The key is `STREAM_JSON`, without `CONF_`, as all keys. `off`, `false` and empty turn it off, as the PHP `false` did. A value that is not an http or https URL is an error at start.
  - The list is read with a client that allows local addresses, because the admin sets it and a list on the LAN is likely. The streams in it still follow `PROXY_LOCAL_RANGE` when they are played.
  - The list is cached for `CACHE_EXPIRE`, as in PHP. A failed fetch keeps the last list read and is cached too, so an unreachable list is not fetched on every request. PHP asks again on the next request.
  - A wrong type in an entry gives its default, as in PHP (a string `live` is `true`). An invalid `url` keeps its entry, named `(url invalid!)` with no URL, so the IDs of the entries after it do not move. Go accepts only http and https; PHP also accepts `ftp://`. This is written in the README and the comparison.
  - The IDs are the list positions plus one, so an entry keeps its ID when another one changes. Entries past the 999th are not read.
  - A non-live stream is an episode with no number (`epZ==<id>==` in PHP, the same sort key here). It is sorted by ID among the episodes; stations sort by name after them, as PHP sorts them.
  - Own streams are not recorded in Recent, as in PHP (`listPlayItem` records nothing).
  - In the JSON views the station route answers a non-live stream as an `episode`, so the detail matches the list entry. The spec says so with a `oneOf`.
  - The preview plays such an episode as a button without the finished mark, since there is no podcast to mark.
  - The generator is oapi-codegen v2.9.0. It reproduces the three committed `api.gen.go` files byte for byte before any change, then it generated the new ones. The sandbox refused Go's TLS check against the module proxy, so the module was fetched through a local relay that uses curl's trust store; no verification was turned off.
- Checks:
  - `go vet` and `gofmt` for the full and the minimal build. `go test ./...` passes for both builds.
  - `internal/config`: the default, the off values, a URL, the refused values, the INI writer.
  - `internal/ownstreams`: the entry fields and their defaults, wrong types, invalid URLs keep their slot, the cut at 999, the refused forms, the loader's cache, its refetch after the lifetime, the last list kept after a failure, a failure without a list.
  - `internal/service`: the Stream directory only with the list on, the list order and the fields of each entry, the play decisions (proxied, direct, unknown, invalid), the detail (not recorded in Recent), the logo source, a failed list.
  - `internal/radioapi` and the writers: the Stream directory, `list?tid=2`, play by number for both `sSearchtype` values, the unknown number, the empty list message, the off case, the episode without a number in XML and JSON.
  - `internal/api` (HTTP): the views, the station detail, the stream route (redirect, 404 for 0, 3, 999), the image route (303 to the outside logo), off.
  - End to end, with a scratch Radio-API and a local list and audio files: the XML start page and list, play by number, proxied bytes for a live and a file stream, the redirect of a direct stream, 404 for the invalid and unknown ids, 401 without a token, the image route, the JSON views with an admin login, the JSON radio with an R-ID. The PHP app on the same list: its list before the change was at 2000 to 2003, after it at 1 to 4 with the same order (2, 4, 3, 1) as the Go app; its play by number and its `stream.php` proxy give the same bytes. (That PHP check ran with a PHP change that was reverted afterwards; see After review.)
- Open:
  - A real radio has not been tried. The mixed list (live and not live) is the known issue in `legacy/Setup.md`; it is not reproduced here.
  - Whether a radio plays a non-live episode with no number, and how it fast forwards it, needs a test on a radio.
  - Own stream logos are fetched like other logos; the logo cache is not tested with a real logo server beyond the tests.
- After review:
  - The episode route `/radio/episodes/{n}` takes an own stream ID as the station route does (a live stream is a station, one that is not live an episode). A radio plays the ID it sees in the list, `sSearchtype=5&Search={n}`, so the plain ID is the episode ID; the `<n>X1` form suggested in review was not used.
  - The episode route pattern is `^([0-9]+X[0-9]+|[1-9][0-9]{0,2})$`. The handlers share one writer for station and episode details.
  - The OpenAPI spec lists `cookieAuth` next to `bearerAuth` on every protected operation. The server already accepted the login cookie without an Authorization header (`requestToken`); the spec did not say so. `TestCookieAuthOnAPI` checks `/api/me` with the cookie alone.
  - The web preview shows the finished mark for IDs of the form `<podcast ID>X<number>` only, which is the ID grammar: own streams never contain an X.
  - The legacy app change was reverted: it keeps its own streams at 2000 to 2999, and the legacy code is unchanged. Checked again with its committed code: the two non-live streams are episodes 2001 and 2003 in the same order as the Go list (episodes, then stations); `sSearchtype=5&Search=2001` plays the first, and `Search=2` and `Search=1` are "No item found". The Go app is the reverse: 1 to 999 play, 2000 is "No item found".

## First real radio test (after step 11)

- Built: three fixes from the first test with one XML and one JSON radio.
  - The login cookie `radio_api_token` is no longer `Secure`. The server runs with or without HTTPS, and browsers would not send a Secure cookie over plain HTTP. It stays HttpOnly and SameSite=Strict. The test `TestLoginCookie` checks that it is not Secure.
  - A Radio-Browser station's logo ID is its UUID without the dashes (`browser.StationID`), as the station ID is. The logo URL `/api/radios/{id}/utils/image/{imageId}` had the dashes, which the image route does not accept, so the radios got the default image. The golden files of the legacy output had the dashed URL; they now have the 32 hex digits. Only that changed.
  - The image route sends `Content-Length` with the PNG, for the cached logo and the default image, as the legacy `image.php` does. The radios check the length. Tests: `TestImageRoute`.
- Decisions: the cookie is not Secure, so the token is in clear text over plain HTTP. The README says to use HTTPS for remote access. AGENTS.md describes the cookie the same way.
- The default logo and the favicon (`serveImage` in `internal/server`) send `Content-Length` too. Tests: `TestDefaultImageIsServed`.

## Radio emulator, XML part (step 12)

- Built: `cmd/radio-emulator` and `internal/emulator`, a second program that acts as an XML radio against a Radio-API server. It is the first part of step 12, with the terminal view. The JSON radio was added after it (see the JSON part below); the scripts are still open.
  - Target: `http://host[:port]` is the server (XML radio). A bare IP address is a DNS server, through which the radio names are resolved, as the radio's own DNS does. `-radio json` in that mode selects the JSON radio (see the JSON part below).
  - Hosts: a URL with a host name sends that name as `Host` and connects to it normally. A URL with an IP address sends the radio's own name (`hama.wifiradiofrontier.com`) and connects every radio name to that address. Other names (outside streams and logos) are resolved normally. With this, "is it the name or the address?" can be tested: the same walk with `http://localhost:8080` and `http://127.0.0.1:8080` gives the same results against the server.
  - The radio's requests: `loginXML.asp?token=0` first, without parameters; then the list with `mac`, `dlang`, `fver=8` and `ven=hama7` on every XML call, never on streams or logos. A station or an episode is looked up with `Search.asp` (type 3 or 5) before it plays, as the legacy captures show. Back fetches the `UrlPrevious` of the answer, not a local history.
  - Checks on each answer: the Content-Length header (the radio does not read an answer without it), a redirect to `/app/` (an unknown radio), the XML itself (the server's bare `&` is read as the radio reads it), the ItemCount, the Previous item (first, and present on every list but the start page), the required fields of each item and of the Search answer (all fields, as the radio reads them), https URLs (the XML radio has no HTTPS), and navigation URLs that point to a host other than the one the radio asked for (one warning per host and list, with the number of items, not one per item). The stream and logo checks send HEAD and fall back to a GET that reads only the headers, when HEAD is refused (405, 501) or fails. The content type is compared with the announced MIME (MP3, AAC), and a web page is an error.
  - Identity: an XML radio has a MAC and a JSON radio an R-ID. They are created once, stored in the user config directory (`radio-emulator/identity.json`, or `-identity`), and printed on start, so repeated runs use the same radio. `-mac` and `-rid` override them for one run.
  - The server argument and the flags can be given in any order (`-h` lists the flags): `radio-emulator URL|IP [-lang en|de] [-radio xml|json] [-mac] [-rid] [-identity file] [-run-test] [-script file] [-v]`. The language defaults to English (`dlang=eng`); `de` sends `dlang=ger`.
  - `-run-test` walks the server: the start page, the first ten directories with their first two stations or episodes played, the first sub-directory of each with one played, and back. It writes one line per step with the warnings and failures, and exits with 1 if a check failed. `-v` adds each request with the Host it was sent with, the address it connected to, and the status and headers of the answer.
  - Without `-run-test`, in a terminal, the interactive view opens: the radio's display on the left (the start page, a directory, a station or an episode with its fields); on the right the checks of the view and the request selected, with the Host it was sent with, the address it connected to, the headers sent and received, the redirects and the body. Keys: up/down move, enter opens, backspace or esc goes back (a listing follows the server's Previous item, a station or an episode returns to its listing), tab switches the pane, `n` and `p` (or `]` and `[`) choose the request, PgUp and PgDn scroll, `r` refreshes, `q` quits. Requests run in the background. When stdout is not a terminal, the start page is printed once.
  - `scripts/build.sh` also builds the emulator for `linux/amd64`, `darwin/arm64` and `windows/amd64`, without cgo.
- Decisions:
  - The emulator does not import the server packages. It parses the wire format itself (`encoding/xml`, `encoding/json`), so it is an independent check of the server, and it does not pull in SQLite. Its MAC and R-ID patterns are copies of the service's.
  - The default run follows the walk of the radio, not the URLs of the server. The server's URLs are followed as given, so a host the server builds wrongly shows up as a finding.
  - The walk limits are in `internal/emulator/runtest.go`, so a big list (Radio-Browser) stays short.
  - Bubble Tea v1.3.11 and Lipgloss v1.1.1 for the terminal view, as the user chose. Bubbles is not used. The modules were fetched by the user with `go get`, outside the sandbox, because the sandbox refuses Go's TLS check against the module proxy.
- Checks:
  - `internal/emulator` unit tests: the target forms (URL with IP or name, DNS server with port, the radio flag against the scheme), the identity (created, kept, rejected, overridden), the XML parser on the Go writer's output (bare `&`) and on a capture of the Hama (`&amp;`, octal umlaut), the rules for items and content types, a DNS resolver answered by a test DNS server (through the resolver constructor the emulator uses).
  - Fake radio server (in the tests) with the walk, the back step, the parameters of each request (the stream without `mac`), the Host header in both modes, HEAD refused and the GET fallback, a failing stream reported once, the errors for a missing Content-Length, an https URL and the redirect to `/app/`, and a podcast (its directory, show, episode and the `sSearchtype=5` lookup).
  - End to end against a local Radio-API (the Go build, a scratch database, `ALLOWED_DOMAIN=all`), with own streams from a local HTTP server (an MP3 and a PNG). `-run-test` passes with the start page, the directories, the sub-directories, the play flow of an own stream and a logo, and back, both with `http://127.0.0.1:8080` and with `http://localhost:8080`.
  - Also end to end: one stream proxied (`proxy: true`) and the logo cache on (`IMAGE_CACHE` in a temp directory). The stream and logo URLs are the server's utility routes with `radio_token` and no `mac`; HEAD answers `audio/mpeg` and `image/png`, so no GET fallback was needed. With the server's default `PROXY_LOCAL_RANGE=false` a proxied stream on a loopback address answers 502, which the emulator reports once, with the reason; with `PROXY_LOCAL_RANGE=true` the walk passes.
- Checks (terminal view): `internal/emulator/tui` tests drive the model with keys (cursor, tab and scroll, request cycling, back on the start page, back from a detail to its listing, the screen fits the terminal, also with tabs, wide characters, control characters and a long Host, errors and media checks). Text is cut and wrapped by terminal columns, and tabs and control characters are removed before drawing, so a long or odd line from the radio cannot add rows to the screen. The screen was drawn once to a file and read. A live run with Bubble Tea over pipes against the test server: the start page loaded, Enter opened a directory, backspace went back. A pseudo-terminal could not be opened in the sandbox; the user then ran it in a real terminal and it looked good.
- Open:
    - The scripts (phase 3): built, see the scripts part below.
    - The JSON radio: built, see the JSON part below.
    - Windows: the emulator is cross-compiled, not run there. The user has no Windows machine; problems will come in as issues.
    - The TLS question is answered: a real JSON radio connected with Go's default suites (see ROADMAP step 16).

## Radio emulator, JSON part (step 12, phase 2)

- Built: the JSON radio of `internal/emulator`, in `session_json.go` (the wire rules and the navigation), `jsonparse.go` (the answers, read leniently) and `checks_json.go` (the checks). `Start`, `Open`, `Back` and `Refresh` of the session dispatch on the radio. An `https://` URL, or a DNS server with `-radio json`, selects it.
  - Authorization: base64 of `RID:token`, with padding, since the PHP app decodes it strictly (`legacy/php/classes/Auth.php`). The token is 32 hex digits and new for each call, as the radio's is. `Accept-Language` is `en-US` or `de-DE` after `-lang`, and `Accept` is `audio/aac;mp3;dash`. These headers go on API calls only: streams and logos carry none, and no XML parameter (mac, dlang, fver, ven) is added.
  - Start: `GET /` without a query is the airable index. The checks need the id `airable/directory/index` and the `feed` and `radio` services. The radio then opens the entries of the services.
  - Navigation: a directory, a service and an episode are followed by their `url`. A station is requested by its id chain joined with `/`, for example `/frontiersmart/radio/?sSearchtype=3&Search=1000`, not by its `url`, as the docs describe; the server answers the joined path and the plain query the same way (checked). The docs say the radio follows the `url` of an episode, which is not verified with a radio.
  - Play: two requests. The info of the station or episode must name a stream (`streams[0].url`). The play link answers with a redirect whose `url` is the audio: it is checked as a stream (HEAD, then GET), and the cover (`images[0]`) as a logo.
  - Back: the JSON answers have no Previous item. Each view carries `History` (the URLs above it, nearest last), and Back fetches the last one. The index has no back.
  - The items are mapped to the XML types (`Dir`, `Station`, `ShowEpisode`), so the views, the terminal view and the walk do not depend on the radio. The limits of the walk (`runtest.go`) apply to both.
  - The walk now tries up to six sub-directories of a directory, in order, until one has a station or an episode to play. Each back is reported, with its checks and request. A new radio has empty podcast and station lists before its own streams in the Stream directory, so the walk played nothing before. This changes the XML walk too: it used to open only the first sub-directory.
- Decisions:
  - The JSON items reuse the XML types instead of new ones, so the checks, the views and the walk share one model. The protocol differences stay in the session.
  - Checks: an `http://` directory URL is a warning, since the docs say the radio uses HTTPS for its API. An HLS or M3U stream is an error for the JSON radio, where the XML radio follows playlists. A play answer that is not of type `redirect` is information only, since the docs show redirect but the server's answers are the reference.
  - Episodes are followed by their `url`, as the docs say. Stations are requested by their id path, as the docs say. The episode rule is the docs' only evidence and is not verified with a radio; it is marked so in the code.
  - As for XML, streams and logos are requested without the radio's headers.
- Checks:
  - `session_json_test.go` with an HTTPS fake radio (`jsonfake_test.go`, `httptest.NewTLSServer`): the walk through the index, the stations and a station; a station is requested by its id path and not by its url (the regression test); the headers on API calls only, with the token form, and no XML parameter; Back up to the index, and the failure at the top; Refresh keeps the history; a podcast and its episode; the walk without failures; the faults (wrong index id, no feed service, `http` directory URL, station without stream, HLS stream); numeric ids keep their digits (`1000000`); text that is not JSON is refused.
  - End to end against the Go server with `LISTEN_ADDR_TLS` (self-signed certificate): `-run-test` by IP (`https://127.0.0.1:8443`) and by name (`https://localhost:8443`), 0 failed checks each. The walk played an own stream (audio HEAD and the logo HEAD with `radio_token`). The warnings are the empty lists of a new radio (Podcast and Radio stations).
  - Not run against the real JSON radio by the emulator: the user reported that the radio connects to the Go TLS stack, see ROADMAP step 16.
- Open:
  - The episode request and the play redirect are not checked against a real radio (see the decision above).
  - The DNS mode of the JSON radio needs port 443 on the DNS target: only the routing that the XML DNS tests cover is checked.
    - The scripts (phase 3): see the scripts part below.

## Radio emulator, scripts (step 12, phase 3)

- Built: scripts, plain text, one command per line, read by `internal/emulator/script.go` and run on the session. `-script file` runs a file, `-run-test` runs the embedded default script (`scripts/default.emu`, the built-in `walk`). The commands are in [Emulator.md](Emulator.md#scripts): `start`, `walk`, `open` (a title, a position, or `first` and a kind), `back`, `refresh`, and `expect` (no errors, no warnings, listing, detail, title, item, items, previous, no previous, stream).
  - The walk is still a built-in command (`runtest.go`), not script lines: its steps depend on what the radio lists (which directories exist, which hold stations), so a script cannot name them in advance.
  - `runtest.go` has the reporter and the walk; the walk's limits are unchanged.
- Decisions:
  - A text file with no loops, variables or conditions. A script names items by title or position, never by URL, so it runs for both radios. Anything data-dependent is left to `walk`, so the reader stays small.
  - Errors of a script are all reported with their line numbers, and a script with an error runs nothing: no request is made for a half-read file.
  - `back` on a station or an episode returns to its list from a stack, without a request, as the terminal view does. From a list it uses the radio's own back (Previous for XML, the history for JSON).
  - After a step that failed, the checks that follow are skipped and marked `skip`, since they would test the view before that step. Otherwise one wrong title gives a dozen failures.
  - Titles of unread episodes start with `*` (the server's marker, as in the golden files); the scripts name them so.
  - The emulator does not import the server; the server's tests import the emulator. So a server test can run scripts against the Radio-API as a whole without a cycle.
- Checks:
  - `script_test.go`: the forms (comments, quoted titles with `#`, positions, kinds, checks); twelve kinds of wrong line with their numbers, all reported at once; the embedded default script parses; four script files against the fake radios (`testdata/*.emu`, the prefix names the radio); a failing script gives a FAIL line per failed check and the skip lines after a failed open; `expect` before `start`; a script with a syntax error makes no request.
  - `internal/radioserver/emulator_test.go`: the Radio-API as a whole on a store of its own (the radio routes and the JSON API, which has the utility routes of streams and logos), one XML radio over HTTP and one JSON radio over HTTPS, with a category, two stations, a podcast and a proxied podcast. The Radio-Browser answers and the audio are on a test host, so no request leaves the machine. The default walk passes for both radios with no warning. Five scripts (`testdata/emulator`) pass: the category and its station, the radio stations with back, a podcast and its episodes, a proxied podcast episode through the Radio-API's stream route, and the JSON history back to the index.
  - Found by these tests, and not server faults: a test host that sends audio without a Content-Type gives the stream warning `text/plain, not audio` (the check works); a fixture that mounts only the radio routes and the JSON API sends `/logo-default.png` to the `/app/` redirect (the default logo is served by `server.New`, so the test now uses that mux, as the app does).
  - The same emulator tests pass with `-tags minimal`. There the empty logos get the legacy default URL `/logo-default.png` (no image route), which is the path the fixture had to serve.
  - The e2e run: `-script` against the TLS test server (self-signed, `LISTEN_ADDR_TLS`): the Radio service, its Stream directory, its first own stream played, back, 15 steps ok.
- Open:
  - Windows: not checked (no Windows machine; the user will report problems as issues).
  - The walk opens directories (`Dir`) only. An XML podcast is a `ShowOnDemand` item, so the walk does not open podcasts; the scripts do.
  - No script yet for a proxied podcast on the JSON radio; the walk does not cover podcasts of the JSON radio either.

## Radio emulator, real-server guard (step 12)

- Built: before any request, `radio-emulator` checks whether the radio names reach the real Silicon Frontier servers (`internal/emulator/realcheck.go`, `askReal` in `cmd/radio-emulator`). The address is the one the target gives: the DNS server's answer (`192.168.1.1`), the system's answer for a radio name, or the IP of a URL. A URL with a name that is not one of the radio's own names (`wifiradiofrontier.com`, `internetradiofrontier.com`) is never the real server, so nothing is asked for it. If the address is public and 8.8.8.8 gives the same address for the radio name, the run asks `Do you really want to run against the real server? [y/N]`. Only y or yes goes on. Without a terminal the run stops with exit 2, unless `-allow-real` is given. A private, loopback or link-local address skips the 8.8.8.8 query, since the real service is never there.
  - Found by the user: with the default DNS server (a router), the emulator ran against the real Silicon Frontier servers. The first version of the check then gave a false warning: a URL with a name of the user's own domain, which is not a radio name, resolved to the user's own public server, and 8.8.8.8 gave the same address for that name. The check now compares only the radio's names; the regression test uses a placeholder name.
- Decisions:
  - The question is asked before the start page, the walk and the terminal view, since all of them send requests.
  - The only traffic of the check is DNS queries (the radio name through the target's resolver and through 8.8.8.8). No request goes to the radio server.
  - If 8.8.8.8 cannot be asked, the check reports that it could not decide and the run goes on. A refusal on every offline run was judged worse than the note; the note is on stderr.
  - A declined run and a refused run exit 2, the code of a run that was not started.
- Checks:
  - `realcheck_test.go` with a fake resolver (no network): the same address as 8.8.8.8 is the real server; a different one is not; a private address (the DNS server of a test network) is not, and 8.8.8.8 is not asked; an IP URL with a public address is checked against 8.8.8.8 for the radio name; a local URL is not; a radio name uses the system resolver; a name that is not a radio name is not checked at all, and 8.8.8.8 is not asked for it (the regression test); no answer from 8.8.8.8 is an error; `isPublic` for IPv4 and IPv6.
  - `main_test.go`: `askReal` for each case: not real, check failed (note, run goes on), real with `-allow-real`, real without a terminal (refused, with the hint), terminal with yes, YES, enter, no, closed input.
  - Not run end to end: the one run that would show it (`radio-emulator 8.8.8.8 -run-test`, without a terminal) was refused by the auto-mode classifier in this session, since it would send requests to the real servers if the check did not stop it. Please run it once yourself: it should print the two lines and exit 2 without sending any request.

## Version and health (step 11a)

- Built:
  - `buildinfo.go` at the repo root embeds `VERSION` with `go:embed`, so every build has it: `go build`, `go test`, `scripts/build.sh`. The version is the first line of the file that is not empty and not a comment (a line starting with `#`), with surrounding whitespace removed. `Development` is false only for a release of the form `vX.Y.Z`; anything else is a development build. The file is parsed once at start.
  - `GET /api/version` (tag `general`, no login): `version`, `development`, and `latest` and `checked`, which are null until the update check exists.
  - `GET /api/healthz` (tag `general`, no login): runs the checks and answers 200 with `status: ok`, or 503 with `status: error`. The `checks` object has one entry per check. The only check is the database (`Store.Ping`, a `SELECT 1` within two seconds). A failing check is logged on stderr with the error, not in the response.
  - The health checks are in `service.Health`: the database always, and `image_cache` only when `IMAGE_CACHE` is a directory. The cache check (`images.Cache.Check`) asks the OS whether the directory is writable (`writable`: `os.Stat` for existence, then `syscall.Access` with W_OK on Unix). A directory that is gone or read-only fails with 503. Nothing is written: the first version created and removed a temporary file, which the health check should not do every 30 seconds. `images.New` uses the same check at start.
  - `radio-api healthz [-config file]` (`cmd/radio-api/healthz.go`): asks the app on `LISTEN_ADDR` for `/api/healthz` and exits 0 when it answers 200, 1 otherwise, 2 for a wrong command line. An address that listens on all interfaces (`:8080`, `0.0.0.0`, `[::]`) is asked on `127.0.0.1`. It reads the config with `config.Load` only: it writes no default file and opens no database.
  - Filter: `internal/server` lets `/api/healthz` through when the TCP peer is a loopback address, even if `ALLOWED_DOMAIN` does not include it. Without this the healthcheck of a server with a domain list would get 403. Only that route and only the TCP peer count, so `X-Real-IP` cannot make a remote client local.
- Decisions:
  - The version is embedded, not set with `-ldflags -X`, so builds without `scripts/build.sh` have it too. `scripts/build.sh` did not need a change.
  - A version of the form `v1.2.3-rc1`, `1.2.3` or `ng-golang-dev` is a development build. The current `VERSION` file says `ng-golang-dev`, so `/api/version` reports `development: true` until the file has a release line.
  - Health checks cover the database and, with `IMAGE_CACHE` on, the cache directory. Radio-Browser, podcasts and the other outside services are left out, because an outage there would make Docker restart a healthy app.
  - Neither check writes. The database check is the read-only `SELECT 1`, not a `Ping` of the driver, which would test nothing. The cache check uses access(2), which also sees a read-only mount (`EROFS`) and the ACLs; a check of the permission bits would miss both. On Windows, which has no access(2) here, only the existence of the directory is checked. A hung connection (the single SQLite connection is busy) fails it within two seconds. A corrupt file that still answers a query passes; a full integrity check on every probe is too costly.
  - The loopback exception of the filter is the one place where a route skips `ALLOWED_DOMAIN`. Chosen by the user. It is narrow (one path, the TCP peer). Behind a local reverse proxy with `TRUST_X_IP_PROTO = true`, a proxied request to `/api/healthz` also comes from loopback and passes; that only shows the health status. Everything else is still filtered. Open question in [ROADMAP.md](ROADMAP.md).
  - No `version` flag or subcommand: the version is in `/api/version`, and the subcommand is the healthcheck only.
- Checks:
  - `buildinfo_test.go`: parsing (comments, blank lines, CRLF, indentation, `v1.2.3`, `v1.2.3-rc1`, `1.2.3`, `v1.2`, `v1.2.3.4`, a branch name, no version line) and the embedded file of the repo.
  - `internal/api/general_test.go`: `/api/version` answers without a token (even a wrong one), the keys are all there with `latest` and `checked` as raw `null`, and the values match the build; `/api/healthz` answers 200 with the database `ok`, and 503 with `error` after the store is closed.
  - `internal/store`: no new test (`Ping` is covered by the health tests).
  - `internal/images/cache_test.go`: `TestCheckWritable` (writable, a second check leaves no file, missing directory, read-only directory unless running as root, disabled cache).
  - `internal/api/general_test.go`: with `IMAGE_CACHE` off only the database is in `checks`; with a cache, 200 and both `ok`; after the directory is removed, 503 with `image_cache` error and the database still `ok`.
  - `internal/server/server_test.go`: `TestHealthzFromLoopbackSkipsFilter`: with `ALLOWED_DOMAIN` set to another address, loopback on `/api/healthz` (IPv4 and IPv6) passes; loopback on other routes is still 403; a remote peer is 403, also when it sends `X-Real-IP` with a loopback or allowed address.
  - `cmd/radio-api/healthz_test.go`: the URL for each kind of listen address, the HTTP check with 200, 503 and no listener, the subcommand through a config file (healthy and unhealthy, exit 2 for a wrong flag), and no config file created when the file is missing.
  - `gofmt`, `go vet ./...` and `go test ./...` pass. The OpenAPI code was regenerated with oapi-codegen v2.9.0 (`go generate ./internal/api`, offline from the module cache).
  - Run by hand: the full binary with `ALLOWED_DOMAIN` excluding loopback answered 403 on `/api/version` and 200 on `/api/healthz` from loopback; the subcommand exited 0 on a running app, 1 on a closed port and on a bad `LISTEN_ADDR`. `scripts/build.sh` builds all 13 targets (full and minimal) with the embedded version.
- Open:
  - The update check (`latest`, `checked`), roadmap step 16.
  - Each healthcheck writes one line to `LOG_FILE`. With Docker's default interval of about 30 seconds that is about 2,900 lines a day. Not changed here; a quieter log for the loopback healthcheck is a choice for later.
  - The Docker healthcheck itself (`HEALTHCHECK` with `radio-api healthz`) is for the image step, roadmap step 16, which is not changed here.

## Radio routes (step 12, the route change)

The routes of the XML and JSON radios were changed as decided with the owner (plan and decisions in [Radio-Routes.md](Radio-Routes.md)). The legacy paths are removed, not translated.

- Built:
  - Routes: `/xml` (XML start page), `/xml/stations`, `/xml/podcasts`, `/xml/podcast/{id}`, `/xml/category/{id}?type=station|podcast`, `/xml/recent`, `/xml/own-streams`, `/xml/radio-browser[/{by}[/{term}]]?offset=N`, and any path ending in `Search.asp` (`sSearchtype` 3 or 5, `Search`). JSON: the airable index at `/`, and `/frontiersmart`, `/stations`, `/podcasts`, `/podcast/{id}`, `/category/{id}?type=`, `/recent`, `/own-streams`, `/radio-browser…`, `/radio/{id}` and `/radio/{id}/play`, `/episode/{id}` and `/episode/{id}/play`. A path the protocol does not know answers its start page.
  - The protocol is chosen by the identity (MAC for XML, RID for JSON). A request without identity is a 303 to `/app/`. `yesStay` is gone.
  - `internal/radioapi`: `Core` (`New`), a `Builder` (`build.go`) that builds the pages from the service views for both protocols, and `Core.Answer` with a `Format{Prefix, Item, ContentType, Lang, Write}`. `Item` builds the path of a station or an episode: one function per protocol, so `url`, `id` and the page links cannot differ. The legacy dispatch, `browse.go` and the legacy URL functions are removed. `Entry` has `Page`, `Play` and `EpisodeText`.
  - The routes of each protocol (`api.go`) are written by hand on the standard library mux (`net/http`, method patterns, `r.PathValue`). The `radio-xml.yaml` and `radio-json.yaml` specs describe the new paths; they are served as documents only.
  - The service: the legacy name lookup (`CategoryNamed`) and the `"none"` browse term are removed. The last Radio-Browser page of a radio is kept in the service (`SetLastBrowse`, `LastBrowse`), so a station played from a browse list links back to it. `IsOwnStreamID` is exported.
  - The JSON writer takes the station and episode `id` and `url` from the one path function (`id` `["frontiersmart","radio",<id>]`, the Radio-Browser ID as a plain string, the episode ID as text).
  - The emulator: the XML and JSON fakes answer the new paths. A JSON station is requested by the path of its `id`, its play by `/play`, and an episode by its `url`. A new check: the `url` of every station and episode is the path of its `id` (`checks_json.go`). `searchValue` is gone.
  - Golden files: 97 files (100 before), regenerated with `-update` after the diff was read (see below). The golden test masks the random GUI-Code also in lower case, where the JSON start page uses it in an ID.
- Decisions:
  - Generated code for the radio protocols is removed (`api.gen.go` of both, and their `go:generate` lines). Reverted in the section "Generated radio routes" below. The radio routes are few and fixed by the firmware, so the generator added nothing. AGENTS.md's spec-first rule with `oapi-codegen` stays for the JSON API under `/api/`. The generator could not be run in this sandbox (the module proxy failed its TLS check), so the radio packages could not be regenerated here either.
  - Chosen while building, not in the owner's list (each can be changed in the code):
    - A category path with an unknown `type` answers the start page.
    - An XML search always records the item as played (Recent). The XML radio sends no `play` flag and plays by search. Before, a search without `play` did not record it.
    - An episode kept the ID text as it was sent (`01002X1`), with the zeros. The follow-up section at the end changed this: the episode is always the canonical number form (`1002X1`). A station ID is the canonical item ID.
    - A podcast ID that is unknown lists nothing, as before.
    - Own streams off: `/xml/own-streams` and `/frontiersmart/own-streams` answer the legacy "No Stream Items found" message.
  - The XML Dir links are plain paths (`/xml/stations`). The radio appends its `mac` itself. The fallback for a radio that always writes `&mac=` is not built (see Radio-Routes.md).
- Bugs found and fixed while building:
  - The stream and logo links of the Radio-API lost the `radio_token` in the first version of the core (`Text.Token` was not set). The emulator walk (`TestEmulatorWalkPasses`) showed it as a 401 on the logo. Restored in `Answer` with `tokenQuery`.
  - The golden start page for JSON had a random GUI-Code in an ID (lower case), so the golden test failed on each run. Masked now.
- Golden diff, reviewed before `-update` (old and new files compared with the URLs taken out):
  - URLs only, in every file: the legacy `list?tid=…`, `radio-browser?by=…&term=…`, `recent`, `?go=initial`, `?sSearchtype=…&Search=…` and `&play` forms became the new paths.
  - Dropped cases, because their paths are gone or they are the same request in the new form: the `list` cases without `tid`, with an unknown `tid`, and with a category by name; the `&play` search cases (replaced by `/play` on JSON and by the search on XML); the `by=none` and bogus-menu cases. New cases: categories by ID (stations, podcasts, favorites, unknown, bad type, empty ID), the own streams, unknown paths, the old root search (answers the index), the escaped term `a%2Fb`, the search with the wrong type and the empty search, a zero-padded episode (kept), and Recent for an XML search.
  - Content changes beyond the URLs: the JSON `id` of a station or episode is now `["frontiersmart","radio",<id>]` (the bare number, or the bare 32 hex Radio-Browser ID), not the query string; the XML search records a play, so `xml-recent` and `json-recent` list the station `Share` (1004 and 1009 in the golden runs). The Recent count of the XML start page follows.
  - No change in the item data, the IDs, the logos, the stream routes, the messages or the Radio-Browser answers beyond their paths.
- Checks:
  - `go vet ./...`, `gofmt`, `go test ./...` and `go test -tags minimal ./...` pass.
  - The adapter tests (`xmlapi`, `jsonapi`) use a fake Radio-Browser (`browser.DefaultURL`), so no test leaves the machine. They cover the routes, the Search.asp suffix in any case, the plain Dir links, the mismatched prefix, the escaped term, the old forms, and the 401 without identity.
  - `internal/radioapi` builder tests cover the paths, the pagination, the escaped terms, the message for an invalid browse and an unknown category, the own streams, and the last-browse link.
- Open:
  - The checks with a real radio (Radio-Routes.md, last section). The XML radio's form of the appended parameter on a bare link is the one to look at first. Step 12 stays open until they are done.
  - Presets and favorites with the old paths stop working; the owner accepted this.

## Generated radio routes (after step 12)

The owner asked for `go:generate` with oapi-codegen for all APIs, so the radio protocols are generated again, as the JSON API is. This reverts the removal in the step 12 section above.

- Built:
  - `radio-xml.yaml` and `radio-json.yaml` describe the routes as built (operation IDs, path and query parameters). `api.gen.go` of both is generated from them with `oapi-codegen` v2.9.0, `-generate types,std-http-server`, the same flags as `internal/api`. Each `api.go` has the `go:generate` line.
  - `api.go` of each protocol implements the generated `ServerInterface` (one method per operation) and calls the core. The search of the XML radio is in the spec as `/setupapp/{vendor}/asp/BrowseXML/Search.asp` (changed in the follow-up section at the end); the catch-all answers any path that ends in `Search.asp` and the start page for the rest.
  - JSON: the index is the exact path `/`. The generated router would register `GET /` as a catch-all, so its base router registers it as `GET /{$}` (`exactRoot` in `api.go`). The start page is the catch-all.
  - Query values that the legacy answers depend on are strings in the spec: `offset` (not a number is 0), `sSearchtype`, `type`, `mac`, `dlang`. The generated binding therefore cannot answer 400 on them, as the legacy app does not.
  - The AGENTS.md line on spec-first now covers every API.
- Checks:
  - The generated files are reproducible: regenerating from the specs with the same generator gives the committed files (the header of the generated files says `v2.9.0`).
  - All tests pass with the generated routing and without changing the golden files, so the answers are the same.
- How it was generated here: `go run ...@v2.9.0` needs the module proxy, which the sandbox does not reach. The generator was built from the copy of v2.9.0 in the module cache (`go build` in that directory with `GOPROXY=off`) and run with the same arguments as the `go:generate` lines. The version line in the header was then set to `v2.9.0` by hand, because the built binary reports `(devel)`. On a machine with network access, `go generate ./internal/radioapi/...` gives the same result; check with `git diff` that only the header differs, if anything.
- Corrections to earlier sections (the statements were wrong):
  - Zero-padded IDs: the legacy router does not accept them. Its episode regex is `^(3\d\d\d)X(\d+)$` and its station regex is `^(1|2)\d\d\d$`, so `01002X1` and `01000` answer "No item found for this ID!". The earlier sections said the legacy app keeps the zeros; that was a misreading of the legacy code, and the comment on the test was wrong.
  - The Go app reads zero-padded IDs as numbers (as the old Go code did too): `01002X1`, `1002X01` and `1002X1` are the same episode, episode 1 of podcast 1002. This differs from the legacy app, and the owner decided to keep it (see the follow-up section at the end).

## Follow-up to the generated radio routes (after step 12)

Three requests from the owner, all in the radio specs and the episode IDs.

- Built:
  - Zero-padded episode IDs are numbers, and the answer is always the canonical form. `01002X1`, `1002X01` and `1002X1` are the same episode, and it is shown and linked as `1002X1`. The owner decided this; the legacy app's "No item found" for padded IDs is not copied. In `model.go` the `EpisodeText` field is gone; `build.go` builds the episode's `id`, page and stream link from the numbers. A station ID is already canonical.
  - The XML search is in the spec as `/setupapp/{vendor}/asp/BrowseXML/Search.asp`. `{vendor}` is a path parameter of type string that the server does not read. The generated `RadioSearch` takes it as `vendor PathVendor`; `api.go` ignores it. The login regex in `internal/radioserver` already accepts any vendor name.
  - The identity is in the specs as security schemes. XML: `mac` as an API key in the query, a global requirement; the `Mac` parameter is gone from its operations. JSON: `rid` as an API key in the `Authorization` header, a global requirement. The header value is base64 of `RID:token` with no scheme word, so the scheme is not `http: basic`, which expects `Basic ` in front. The legacy app reads the whole value as base64 (strict decode), takes the part before `:`, and validates it. The server code is unchanged: it still reads the identity itself, and the generated code does not check the schemes.
- Changed in tests and goldens:
  - `TestZeroPaddedEpisodeIsTheCanonicalEpisode` (`internal/radioserver/server_test.go`): a padded `00<show>X01` gives the stream link `<show>X1` and the padded text is not in the answer.
  - The golden files for the padded episode changed (XML `ShowEpisodeID` `1002X1`; JSON `id` `1007X1`, `url` and `play` with `1007X1`). A diff against the previous goldens showed no other change. Golden test: `-update` run once, reviewed.
  - The XML search test (`internal/radioapi/xmlapi/handler_test.go`) now also sends a second vendor (`medion2`) and gets the same station.
- Checks:
  - `gofmt -l internal cmd` is empty; `go vet ./...` and `go test -count=1 ./...` pass; `go test -count=1 -tags minimal ./...` passes.
  - Both `api.gen.go` files regenerate exactly from the current specs with the same generator (the built v2.9.0 copy, with the header line set to `v2.9.0`), so `go generate` gives the committed files.
- Open:
  - The real-radio check for the `mac` form (`?mac=` or `&mac=` on a bare link) is still open; see Radio-Routes.md.
  - Whether the server should also accept a `Basic ` prefix on the JSON header: a behaviour change, not made. The owner has not asked for it.

## Item fields by kind (after the follow-up)

Request from the owner: mark the item fields that a kind or type does not use, in the web app and in the API docs. The owner does not need a logo for podcasts.

- Built:
  - The edit page (`internal/web/templates/edit.html`, `internal/web/static/app.js`) disables the logo and the description of a podcast, and the proxy flag of a Nextcloud station, since those are not used. It shows a note under the logo, description, proxy and final URL fields when the kind, the type or the proxy flag makes them unused. The disabled fields keep their values, and `saveItem` still sends them. The texts are the `edit.note.*` keys in `en.ini` and `de.ini`.
  - `openapi.yaml`: the descriptions of `logo`, `description`, `proxy` and `final_url` in `Item` and `ItemInput` say when they are not used. `final_url` says "Podcasts only" in both schemas now, since the store rejects it for stations.
  - [Architecture.md](Architecture.md#item-fields-by-kind) has the table of the fields by kind, checked against the code (`views_detail.go`, `views_catalog.go`, `links.go`, `streams.go`, `images.go`).
- Decisions:
  - The stored values are not removed and the JSON API still returns them, so the fields are marked, not dropped.
  - A podcast's database logo is not used, and there is no fallback to it. The fallback is an open question in ROADMAP.md, since it changes the legacy behaviour.
- Checks:
  - `gofmt -l internal cmd` is empty and `go build ./...` passes. `api.gen.go` was regenerated with the pinned oapi-codegen v2.9.0 (built from the module cache) and only the comments of the item structs changed; the header says `v2.9.0`.
  - `go test` passes for `web`, `i18n`, `store` and `server`. Not run in a browser: the new notes and disabled fields in `app.js` are untested in the UI.
  - Before the owner's fixes, three tests failed in the working tree, not because of this change: `TestLegacyOutputGolden` (the uncommitted `writer.go` added `images` to podcast directories), `TestOwnStreamsListingAndTheRoot` and `TestOwnStreamsInTheViews` (the own stream ordering in `own_streams.go`). After the owner's fixes, `go test ./...` and `go test -tags minimal ./...` both pass.

## Package layout (after the item fields)

The owner moved the packages in two commits (`6c1e799`, `2ac0738`). The docs follow the new layout.

- Built, moves only, no logic change:
  - `internal/media/` holds the media sources: `podcast`, `browser`, `images`, `music`, `ownstreams` and `proxy`. `media/play.go` (package `media`) has `Stream` and `Play`, the answer of a play request.
  - `internal/utils/` holds `auth`, `cache`, `natural` and `outbound`.
  - `internal/playback` is gone. The `Tracker` (the listening state) and `Window` are in `internal/service/playback.go`, next to the service's play decisions (`PlayItem`, `FinalURL`). The answer of a play request is `media.Play`.
  - `internal/media` and `internal/utils` do not import the service or an adapter. `media/browser` imports `store`, which is below both.
- Code comments that named the old packages (`playback.Stream`, the floating package comment in `service/playback.go`) now name the new ones.
- Architecture.md, Development.md and Radio-Views.md name the new paths. Older History entries keep the paths they had when they were written.
- Checks: `gofmt -l internal cmd` is empty, `go build ./...` and `go vet ./internal/service/` pass, and `go test ./...` and `go test -tags minimal ./...` pass after the comment and doc edits.

## Step 12 closed (after the second real radio test)

- Built: no code change. The owner reports that both real radios work with the routes as built, so step 12 is closed in ROADMAP.md.
- Open, moved to ROADMAP step 18: the XML radio shows no logos since the `Content-Length` header was added in step 9. The JSON radio shows them. The check is below.
- Radio-Routes.md: the real-radio checks are marked as the owner's report. The access-log details (for example the form of the parameter on a bare XML link) were not recorded, so the `&mac=` fallback stays unbuilt and is not needed.
- Open: Windows is not checked (no Windows machine).

## Logos on the XML radio (open, after step 12)

The XML radio fetches a logo once after the `Content-Length` fix and does not show it. The JSON radio shows the same logos. Checked without the radio:

- PNG layout: Go's encoder writes 8-bit RGB, not interlaced, the same layout as the embedded default image (`internal/media/images/default.png`, 200x200). The layout does not explain the failure.
- One large logo, converted by legacy and by Go (example files `php_image.png` and `go_image.png` in the repo root, untracked, not committed): both are 256x256 RGB PNGs. Legacy is 97,160 bytes with a `bKGD` chunk and 12 IDAT chunks; Go is 101,466 bytes without `bKGD` and with 4 IDAT chunks. They look the same. The PHP capture `php_image.txt` shows `Content-Type: image/png` and `Content-Length: 97160`. So a size limit between 97 KB and 101 KB is not a likely cause.
- Sizes of small logos, from a temporary test of `images.Convert` (removed afterwards). Small originals grow a lot; legacy keeps them unchanged, while Go upscales them to 256x256:

| Source | Original | Converted (256x256 PNG) |
| --- | --- | --- |
| 64 px PNG, flat colours | 299 B | 6.7 KB |
| 64 px JPEG | 1.6 KB | 56.7 KB |
| 200 px PNG (the default image) | 20.5 KB | 38.6 KB (the route serves the 20.5 KB original) |
| 300x225 PNG (legacy `metal.png`) | 37.0 KB | 21.6 KB |
| 40x20 WebP | 132 B | 1.8 KB |

- Headers, from the code: legacy `image.php` sends the type of the stored file, `Content-Disposition: inline` and `Content-Length`. The Go route sends `image/png`, `Content-Length` and `Cache-Control` (`public, max-age=86400`, or `no-cache` for the default image). No middleware in `internal/server` changes the answer.
- URL: the Go URL is about 15 characters longer than legacy's (`radio_token`, 26 characters, against the 40-hex `hash`). The owner reports that the request reaches the server, so the length is an unlikely cause.
- Not changed: upscaling small logos is the step 9 rule ("every logo has the same size"). Keeping small originals as legacy does is a change for the owner to decide after the test below.

Test that splits the problem (needs the XML radio):

1. Serve the two example files from a plain static server (for example `python3 -m http.server` in a folder with copies of `php_image.png` and `go_image.png`), and set a station's logo to each URL with `IMAGE_CACHE` off. If the radio shows the PHP file but not the Go file, the bytes differ. If it shows both or neither, the Go route's headers or URL are the cause.
2. The default image through the Go route (a station without a logo, `IMAGE_CACHE` on): does it show? If not, the route's answer (headers or URL) is the cause, whatever the logo.
3. The access-log line of the logo request: status and bytes sent.

Result of the first try (owner): the static server test showed no image, for the Go file, the PHP file and a direct link to the PHP server. So the test setup (the radio reaching that server, or the fetch itself) is in doubt and the test is inconclusive. Skipped for now at the owner's request. The owner reports the logos on the JSON radio are valid, and that the XML radio sometimes does not show images, without a pattern found yet.

Concurrency, for the question whether the server answers requests in parallel: each connection is served in its own goroutine (`http.Server` in `cmd/radio-api`). The database has one connection (`SetMaxOpenConns(1)`), so database queries run one at a time. The image cache locks per logo: one download of a logo runs at a time, and other logos download in parallel. An uncached logo is fetched and converted while its request waits (up to 20 s for the download), so the first request for a logo can be slow, and later ones are fast. Ruled out for the owner's later run: the JSON radio downloaded the logos first, so they were all in the cache when the XML radio asked, and the XML radio still showed no image. The owner also reports that without the `Content-Length` header the XML radio polls the server, so with the header it fetches the logo once. So the radio gets the logo and the failure is in the display, not in the fetch.

Later report (owner, December 2026): the log shows that the XML radio requests the logo and gets status 200, with a correct `Content-Length`. Comparing the PNG files of Go with those of the PHP `image.php` showed no relevant differences. The cause is still open; it is now listed in [ROADMAP.md](ROADMAP.md) under "(Current) Versions", no longer in step 18.

Next check, to find what the XML radio does not display (it uses the same server for every file, so the server is not the variable): serve a set of files from a static server, one per case, and see which the radio shows: a small original (a JPEG of 64 px, a PNG of 64 px), a 256x256 PNG of a small logo, and a 256x256 PNG of a large logo (`php_image.png`). A file that fails in every case points to the radio's decoder or the link. A file that works in the small cases and fails in the large ones points to the size (dimensions or decoded memory).

## Code quality (step 13)

Review of the architecture and the code, with the owner's decisions. The emulator scripts and the golden files are the tests that must not break; both stayed green in the full and the minimal build.

Decisions on the architecture (owner):

- The service is for radio tasks only. Account and admin tasks (claim, users, dumps) are never done by a radio, so the JSON API calls the store for them, and the service is not widened.
- The JSON API and the Radio-API stay separate adapters (R6 rejected): more radio APIs may come with their own mappings to the service, while the app's management has one API. The three OpenAPI specs stay three files.
- The Radio-API output must match the radios exactly, so the legacy quirks in `internal/radioapi` stay, and so does the text cleaning. The legacy messages may be simplified later.
- The order may change, except: favorites on top, and unread episodes before read ones.
- Size: the app code is about 8.5k lines without comments and blank lines (the PHP app about 3.6k); the rest are tests, specs and generated code. Not judged over-engineered.

Refactors:

- R1: `internal/links` builds the paths of the view places and the stream and image links once, for the JSON views and the Radio-API. `internal/utils/phpurl` has PHP's `rawurlencode`. The regexes that read IDs back out of paths are gone.
- R2: one parser for stream IDs, `service.ParseStreamID`. A Radio-Browser UUID is accepted in upper case too and stored lower case; leading zeros of a number do not matter.
- R3: removed code without a caller: `service.PlayItem`, `Playing.Stream`, `media.Stream.Resolve`, `radioapi.Core.Service`, `BrowserEntries`; `EpisodeAt` is unexported.
- R4: the catalog resolves the content radio (the merge target) once, and the podcast view and the played record use it; the Radio-Browser station lookup (`browserStation`) and the final-URL resolution of an episode (`episodeURL`) exist once.
- R5: the outbound client is passed to the service only; the JSON API takes it from there (`Service.HTTPClient`). The Web UI gets the loaded texts from `cmd/radio-api`.
- R7: emulator scripts for favorites, categories, Recent and the own streams, for both radios, with the new check `expect item N "Title"`. The emulator test serves the needed feeds, the own streams and a logo. The empty Recent list has a translated message (`radio.no_recent`).

Security fixes:

- The stream proxy passes media types only and sets `nosniff` and a sandbox policy; all `/api/` answers have `nosniff`. Before, a proxied station URL could serve an HTML page with a script in the app's origin.
- Claim codes have 8 characters instead of 5, without the `Z` rule, still starting with a letter; legacy codes still import.
- `ALLOWED_DOMAIN`: a failed lookup used to be retried on every request, which a client could use to slow the server, and it dropped the known addresses. Now each domain is cached on its own, failures keep the last good addresses and are retried after a minute at most.
- Not changed (owner): no rate limit on the login (the server is meant for a private network or behind `ALLOWED_DOMAIN`); the `radio_token` in the request log is by design.

Second round (owner's decisions):

- Legacy messages: the wording of the texts the radios show may change, but they stay plain text messages (JSON would be acceptable too). The text cleaning stays.
- Unclaimed radios: `radios.last_seen` (migration 2), renewed at most once an hour when a radio calls. Radios that are unclaimed, without categories, items or merges into them and not seen for 10 days are removed hourly. They hold no data, so removing them early loses nothing; the radio is registered again when it calls.
- Owner change by an admin: it acts as unclaim and claim. Before, the radio kept its merge into a radio of the old user, and radios of the old user merged into it showed the new user's content. Unclaim had the same gap: it removed the radio's own merge but not the merges into it, so after a claim by someone else the old user's radios showed that user's stations. Both now remove the merges in both directions and renew the `radio_token`.
- `PROXY_LOCAL_RANGE`: the reserved ranges (`0.0.0.0/8`, `100.64.0.0/10`, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, NAT64) count as local.
- Images: free memory cannot be read portably with the standard library, so the memory is bounded instead: at most 10 megapixels (about 40 MB decoded) and 5 conversions at a time. The pixel check uses `int64`, since the product of two sides overflowed `int` on 32-bit builds (`linux/arm/7`).
- Logos outside: an `http://` logo stays `http://` for a radio on HTTPS, since its server may have no HTTPS; an `https://` logo still becomes `http://` for a radio on plain HTTP, which may not speak HTTPS. Legacy rewrote both ways. The JSON emulator script now opens the station with the outside logo over HTTPS too.

Security review (step 4 of the step), with the owner's decisions:

- Checked and kept: login tokens are hashed, their expiry is checked in the query, and logout, a password change, an admin reset, the deletion of the user and an import revoke them; admin rights are read on each request; an unknown user takes as long as a wrong password. Item and category writes are scoped to the radio (and the category to the item's radio); a merged radio cannot edit. The utilities reach only the content of the radio in the path. Downloads are capped (feeds 10 MiB, logos 5 MiB, Radio-Browser 5 MiB); `encoding/xml` expands no entities. The Web UI uses `html/template` and no HTML from data; SameSite=Strict blocks cross-site requests.
- Admin merges across users stay (shared radios on admin level). They work on every route, since all of them use the content radio: views, streams, logos, Nextcloud (`TestAdminMergeAcrossUsers`). Only the user of the target edits; the listening state is the target's.
- `TRUST_X_IP_PROTO = true` trusts the headers from any peer, as described: behind nginx in Docker the peer is the Docker host, and the port is not open to the outside. Documented in the README.
- The local health check exception: with trusted headers, `X-Real-IP` must be empty or loopback, so a proxy on the same machine does not open `/api/healthz` to every client.
- `PUT /api/me/password`: users change their own password with the current one; the other tokens of the user are revoked. The Web UI form is in step 15.
- `ALLOWED_DOMAIN` on the public internet: fine for a static IPv4 or a DynDNS name. The radios use IPv4 only; an IPv6 client of a domain with only A records is refused. Shared IPv4 addresses (carrier-grade NAT) and the delay after a DynDNS change are documented.
- No rate limit in the app (owner): with `ALLOWED_DOMAIN = all` it belongs in the reverse proxy or firewall. Login and radio tokens cannot be guessed; MACs and RIDs come from the radio hardware and are the legacy identity; an unknown one registers a radio, which the 10-day cleanup removes.

`legacy/docs` (the last part of the step): the radio docs, which the owner copies to the WiFi-RadioAPI repo, were checked against the PHP code, the Go app and the reports from the real radios.

- Fixed: the "Single Episode" example of `MajorityAPI.md` had the type `redirect`; the episode info is `episode` (as `OutputJSON.php` sends it), only the play answer is `redirect`. That the radio follows the `url` of an episode is marked as not confirmed.
- The JSON examples are now answers of the Go app (`/frontiersmart/radio/1000`, `/frontiersmart/radio/1000/play`, `/frontiersmart/episode/3000X1`), taken from the golden files, instead of the legacy `?sSearchtype=` paths.
- Added from what was learned: TLS 1.2 with ECDHE suites works for the JSON radio; the `Authorization` value has no `Basic ` prefix; neither radio sends its identity with streams and logos; the XML radio uses the fixed `Search.asp` path to play and sends no `play`; `Content-Length` matters for logos too; the XML radio appends its parameters with `?` to a bare url and with `&` to one with a query (confirmed by the owner, so the fallback in Radio-Routes.md is dropped); directory urls can be any path.
- Not added: that a radio follows a 302 from a stream url (a plain station gets its outside url directly, so this is not confirmed), why the XML radio sometimes shows no logos, the meaning of the token after the RID (ROADMAP step 18, WiFi-RadioAPI issue 1).
- Typos fixed in the four files.
- Step 13 is closed.

## Data migration and import/export (step 14)

Three routes, JSON API only; the forms in the Web UI are part of step 15. How they work is in [Architecture.md](Architecture.md#import-and-export).

- `POST /api/admin/import-legacy` imports the radios of an export of the PHP app. Owner's decisions: a radio with the same MAC or R-ID is replaced (deleted, then imported); GUI codes stay, so users claim their radios after the import; merges are not imported; radios without stations and podcasts are skipped; the unread state is imported (`unread.json` becomes `finished_episodes`); the last Radio-Browser stations become stations in a category `Radio-Browser latest` instead of last streams, which would need a Radio-Browser request per station.
- `GET /api/radios/{id}/export` and `POST /api/radios/{id}/import?mode=replace|append` move the content of one radio (stations, podcasts, categories, finished episodes, last streams), without the radio itself and its merges. Radio-Browser last streams import as in the legacy import.
- Decisions taken while building it:
	- The legacy table is read from `ids` only, since merges rewrite `macs` and `rids`. Legacy and Go store the `mac` parameter as the radio sends it, so imported XML radios are recognized.
	- An invalid MAC or R-ID in the legacy table is left out with a warning instead of rejecting the file (the sample export of the owner had mixed-case R-IDs, which neither app accepts); invalid stations, podcasts and episode URLs are skipped with warnings in both imports.
	- A legacy radio with only finished episodes or Radio-Browser stations counts as empty and is skipped.
	- The append import skips an item with the same kind, name, URL and category, so importing a file twice adds nothing.
	- Last streams of items are kept on import (with the new IDs), since they need no outside request.
	- The JSON API calls the store for both, as for the admin dump; the store resolves nothing itself, so the handler reads the content radio (`ContentRadioID`) for the export, and the import checks the merge in its transaction.
	- The file names are `Radio-API_admin-export_<date>_<time>.json` (the admin dump, before `radio-api-export.json`) and `Radio-API_user-export_radio-<id>_<date>_<time>.json` (the owner asked for names by type, admin and user), in UTC, where the PHP app used local time.
- Tests: `internal/store/legacy_test.go` and `radiodump_test.go` (made-up identifiers, round trip, append twice, replace, invalid entries, merged radio, rejected files leave the data unchanged), `internal/api/radio_dump_test.go` (access, file names, mode, 409, 413, the export matches `RadioExport` of the spec). The sample export of the owner was imported in a scratch database: radios 1 and 9 imported, 2 to 8 skipped.

## IP addresses and ranges in ALLOWED_DOMAIN (after step 14)

- `ALLOWED_DOMAIN` takes IP addresses and CIDR ranges (IPv4 and IPv6) next to domains, for a static IPv4 address or an own IPv6 prefix (owner's request). They need no DNS lookup and are checked before the domains. The key keeps its name.
- An entry that looks like an address but is not valid stops the start, instead of becoming a domain that never resolves. An IPv4 range written as IPv6 (`::ffff:a.b.c.d/n`) is rejected, because clients are compared as IPv4.
- Fixed with it: a link-local IPv6 client has a zone in its peer address, which `net.ParseIP` does not read, so it was always refused. The zone is now removed for the filter.
- Tests: `internal/access/access_test.go` (no lookup for ranges, mixed lists, invalid entries), `internal/server/server_test.go` (`TestFilterIPv6Clients`), and the config round trip with a mixed list.

## Swagger UI in the full build only (after step 14)

- The minimal build leaves out Swagger UI (owner's decision). `/api/` is a plain page there, with links to the three specs and a note that Swagger UI is in the full build; `/api/docs/...` answers 404. The specs are served by both builds.
- Why: Swagger UI is 2.3 MB of embedded JS and CSS. The minimal build shrinks from 17.3 to 15.0 MB (darwin/arm64) and from 18.0 to 15.8 MB (linux/amd64); the full build keeps its size.
- Built as `docs_full.go` and `docs_minimal.go` in `internal/api`, like the image conversion. Tests: `TestDocsPage` in each build, and `TestRadioSpecsServed` in both.
- Size of the full build, measured on darwin/arm64 (24.0 MB): rendering SVG logos (`tdewolff/canvas` and what it imports) is 6.1 MB, the other image formats and the scaling about 0.7 MB. Not changed.

## Web interface polish (step 15)

The owner's wishes: a footer, an update message, the API routes that had no form, an edit page with less scrolling and more details, the help texts of the PHP GUI, HTML dialogs instead of `confirm()`, tabs, and a preview that reloads when an episode is marked as heard.

- No CSS or JS framework: `<dialog>`, CSS variables and ES modules are enough. `app.js` was split into one module per page. How it works is in [Architecture.md](Architecture.md#web-ui).
- Owner's decisions: the update check stays in step 16, and only the API field (`update_available`, always false) and the view are built; the update message is for admins only, the version in the footer for everyone; one `FOOTER_HTML` for all languages.
- `FOOTER_HTML` replaces the planned `IMPRINT_URL`. `gopkg.in/ini.v1` cuts a value at `#` and `;`, so the generated config puts it between backticks and the README says so.
- Edit page: stations and podcasts are listed with their category, type, flags and address; new and edit share one dialog; a category can be made in it. Audio and episodes were removed, since the preview has them. Choosing a Radio-Browser station fills the form of a new station (as in the PHP GUI) instead of saving at once. Categories can be renamed.
- New forms: own password, active logins (own, and per user for admins), export and import of a radio, unclaim and delete on the edit page (deleting for users was added on request, it was in the API only), legacy import with its result, version and health checks.
- Help texts: taken from the PHP GUI and changed where this app differs (a Nextcloud station is one shuffled stream and not an M3U playlist, favorites are a flag of a category and not a name, the logo cache also serves logos to radios without SSL).
- Fixed: deleting a radio on the admin page called `DELETE /api/admin/radios/{id}`, which does not exist. `TestAPICallsAreInSpec` now checks every call of the scripts against the spec. The admin form of a radio required a MAC and an RID, so a radio with only one of them could not be saved.
- Checked in headless Chrome against a scratch database, both languages: all forms and dialogs, tabs, the preview order, a phone width. Radio-Browser and the update message were checked with stubbed answers.

## Build type in the version (after step 15)

- `GET /api/version` has `build` (`full` or `minimal`), and `/app/` shows it in the footer and in the version section of the admin page (owner's request).
- Why: the admin page of the minimal build advised to turn the logo cache on with `IMAGE_CACHE`, which that build ignores. It now says that the minimal build has no logo cache.
- Tests: `TestVersionNeedsNoLogin` and `TestBuildType`, each in both builds.

## Release preparation (step 16)

- Tags: `v0.y.z` and `v4` or higher are the Go version, `v1` to `v3` the PHP version (owner's decision). If the Go version becomes the main one, it starts at `v4.0.0`.
- Update check: one request for the list of releases, filtered by the major version. A JSON file on GitHub Pages was considered and not built: the list of all 31 releases since 2019 is 83 KB in one request, and a second place for the version could get out of step with the releases.
- The PHP version needs no change: it reads `releases/latest`, and the release workflow marks each v0 release as a prerelease and not as the latest one. This also covers the installed PHP versions, which a change on `master` would not reach. A `v4` release becomes the latest one on purpose.
- The banner in `/app/` linked to `releases/latest`, which is a PHP release; it now links to the tag of the new release.
- `docker-build.yml` was removed from `ng-golang`: it runs on every tag and would have pushed a Go tag as the PHP image `radio_api`. A tag uses the workflows of its own commit, so the PHP build on `master` is not affected.
- The image is `scratch` with the binary and the CA certificates, for the platforms of the PHP image (linux/arm/6 was added to `scripts/build.sh`). It has no base image that needs updates, so there is no scheduled build. It runs as user 1000.
- The release is created after the images are pushed, because the update check finds it from then on.
- Tests: `internal/update/update_test.go` (choice of the release, comparison, failures, the schedule with a fake clock), `TestVersionUpdate`. The parsing was also run on the real list of releases, which has no Go release yet. The workflows were checked with `actionlint` only; the Docker image was not built, since no Docker was running.
- The first CI runs showed that the Docker image works. The image listens on 80 and 443 and sets its defaults in the environment, so no config file is written in Docker; its update check is off, because Docker users update in other ways (owner's decisions).
- `legacy/` was removed from the branch (owner's decision); the last commit with it is `39bc971`. The test that compared the favicon with the legacy file went with it.
- First release: `v0.0.1`, a prerelease with the binaries, `SHA256SUMS` and the four Docker tags. `releases/latest` was checked after it and is still the PHP release `v3.0.0`. `master` has the Dependabot config, the issue templates and the tag filter `v[1-3].*`.

## Route `radio-browser-recent` (after step 16)

- `GET /api/radios/{id}/radio-browser-latest` renamed to `GET /api/radios/{id}/radio-browser-recent` and moved from the tag `app_radios` to `app_radios_items` (owner's decision). The old path is gone, which breaks clients of `v0.0.1` that used it.
- Why: "latest" sounded like the newest stations of Radio-Browser. The route has the data of `/api/radios/{id}/radio/recent`, but only the Radio-Browser stations, with the values the form of a new station needs.
- `radio_browser_latest` in the result of a radio import stays: it counts the stations added to the category "Radio-Browser latest".

## Last seen of a radio (after step 16)

- `Radio` in the JSON API has `last_seen` (owner's request), so every route that returns a radio has it. The radio lists of the user page and the admin page show it.
- The stored time is not changed: it is renewed at most once an hour, and a radio that was created or imported has that time until its first call. The spec and a hint below the lists say so.

## Logo in the preview (after step 16)

- The player of the preview shows the `logo` of the station or episode (owner's request). The lists stay without logos, since their entries carry none.
- With `IMAGE_CACHE` on, every logo comes from this server and the Content-Security-Policy stays strict. With it off (the default) and in the minimal build, `img-src` of the preview page allows any http or https host. Hiding the logos there was the other choice; it was not taken, because this page already allows audio from any host and most logos would be missing with the default config.
- The browser then loads the logo from its host, which sees the address of the user, as it does for the audio. No referrer is sent.
- Test: `TestImagePolicy`.

## User-Agent of outgoing requests (after step 16)

- Logos from `upload.wikimedia.org` failed with 403: the logo cache sent `Go-http-client`, which Wikimedia refuses. `curl` and browsers got the logos, so the links looked fine.
- `outbound.Fetch` now sends `KIMB-technologies/Radio-API/Go` with every request (logos, feeds, proxied streams, Nextcloud, own streams). Before, only Radio-Browser and the update check sent it, each with its own copy.
- Test: `TestFetchSendsUserAgent`.

## Version of the OpenAPI specs (after step 16)

- The three specs are served with the version of the app as `info.version` (owner's decision). Before, all said `1.0.0`, which nothing used or raised.
- Why: OpenAPI requires the key, the specs are embedded and describe exactly their build, and the API has no releases of its own. The version changes with every release, so breaking changes of an API belong in the release notes.
- Test: `TestSpecVersion`.

## App version in the exports (after step 16)

- The admin dump and the export of a radio have `app_version`, the version of the app that wrote the file (owner's request). An import ignores it, and it may be missing, as in the files of `v0.0.1`; `format_version` and `schema_version` stay the only checks. `format_version` stays 1.
- `v0.0.1` rejects the new files, because an import refuses unknown fields.
- The spec describes the admin dump as `DatabaseExport`, for the export and the import. Before, it was only `type: object`.
- Tests: `TestImportIgnoresAppVersion`, and `TestExportImport` checks the dump against `DatabaseExport`.

## Empty logos and descriptions in the legacy import (after step 16)

- The legacy app saves an empty or invalid URL as the text `invalid`, so the import skipped every station without a logo. The logo `invalid` is now imported as no logo (reported by the owner). A `url` of `invalid` is still skipped, since the item cannot be played.
- An empty description is saved as `empty` there, and is now imported as no description (owner's decision). Names and categories called `empty` stay as they are.
- Test: `TestImportLegacy` (station B).

## Limits for memory and connections (after step 16)

- Why: every cache had a lifetime but no size, and a user could start any number of fetches and proxied streams (the owner's question about many users). The limits are in [Architecture.md](Architecture.md#limits).
- Fixed: a file of a Nextcloud share that ended before its claimed size was padded with zeros in one allocation, up to 2 GiB. A share made for this could stop the server. The zeros are now made part by part.
- Fixed: every request with an unknown `restart` marker makes a new Nextcloud session that lives 6 hours. The cache of the sessions now has a limit.
- Decided: separate limits instead of one of 5 connections per user, because running streams would block logos and feeds. A stream above the limit stops the oldest instead of being refused, since a radio that reconnects would be locked out.
- A logo gives its fetch slot back before it is converted (`TestConversionHoldsNoFetchSlot`). A conversion that hangs cannot be stopped in Go, a context does not help. So a request stops waiting after 10 s, a logo is never converted twice at once, and `/api/healthz` has the check `image_conversion`, which fails when all 5 places are stuck (owner's decision).
- Not done: conversions in a process of their own, which could be killed. It is the way to go if a logo ever hangs. The app does not exit by itself either: only new logos are missing then, and an exit would cut all streams.
- Tests: `TestStuckConversion`, `TestStuckLogoIsNotStartedTwice`.
- Decided: no time limit for writes to a client, because a radio may pause for long. A station that sends nothing is not cut off either; both are bounded by the 3 streams per radio.
- Decided: at most 5000 stations and podcasts per radio. This replaces the earlier rule of no limit (`TestNoItemLimitPerKind`). A radio that has more keeps them.
- The lists of the radios were already cut to 200 entries (step 8), as in the legacy app. This now has a test for both protocols, `TestLongListsAreCut`.
- Tests: `TestStreamLimitStopsTheOldest`, `TestFetches`, `TestStreamsStopTheOldest`, `TestLimitedRemovesOldest`, `TestCacheIsLimited`, `TestShortFileIsPaddedInParts`, `TestBusyIsNotAFailure`, `TestItemLimit`, `TestImportItemLimit`.

## Docs for users (2026-12-25)

- The owner rewrote the README for users. Build and run moved to [Development.md](Development.md), and the README lists only the differences from the PHP version that matter to users. The full list is now in [Legacy-Comparison.md](Legacy-Comparison.md#expected-differences).
- [Emulator.md](Emulator.md) is new: the guide to the radio emulator, for users of both versions (the PHP version links to it). Its section on the PHP version comes from runs against the PHP app of `39bc971`, as XML and as JSON radio: the menus work, with warnings about the host and the scheme of the links, and on JSON an error for each station, whose `url` is not the path of its `id`.
- The nginx example in the README has no slash at the end of `proxy_pass`. With one, nginx decodes the path, so a `%2F` in a Radio-Browser term would become a path separator.

## Many radios at the same time (step 16h)

- Built: `internal/radioserver/parallel_test.go`, which runs many emulators against one Radio-API at the same time, started 3 ms apart. Before, the parallel requests were only judged by reading the code (see the note on concurrency in "Logos on the XML radio").
	- `TestEmulatorsInParallel`: 57 radios of both kinds, each with its own identity: every script of `testdata/emulator`, the default walk, a station only this radio has, and new radios that register themselves. Each must see what it would see alone.
	- `TestNewRadioRegistersOnce`: ten first requests of one new radio at the same time give one radio.
	- `TestSlowFeedBlocksNoOtherRadio`: while one radio waits for a podcast server that does not answer, another walks through the whole menu.
- The fixture of the emulator tests now has the limits of outgoing fetches of `cmd/radio-api`.
- Not covered: long streams through the proxy, the logo cache (it has its own test for parallel requests) and the Web UI.
- Fixed: `ownstreams.Loader.List` fetched with the context of the request. If the radio that triggered the fetch hung up, the failure was kept for `CACHE_EXPIRE`, so all radios saw an empty (or the last) own streams list until then. The fetch is now detached from the request, as in the podcast loader, and `fetchTimeout` ends it (`TestLoaderFinishesForAGoneCaller`).
- CI: `test.yml` runs `internal/radioserver` and `internal/media` with `-race` too, the packages whose tests work in parallel. The whole suite with `-race` is slower and gains little, as the other tests are mostly sequential.

## Playlists through the proxy (step 16i)

- The owner's question: the newer radios play no M3U and HLS (for example `ndrinfo_sh.m3u` of the NDR, a text file with one MP3 address), so the proxy should open such files. Built for M3U and PLS, for proxied stations, episodes and own streams, in `internal/media/proxy/playlist.go`. The Nextcloud code (`internal/media/music`) is not used: it joins files of a known size, and a station has no size.
- Radio-Browser: `url_resolved` is used for stations whose `url` is a playlist. Checked on the 5000 most clicked stations (December 2026): 300 of the 4447 without HLS have a playlist as `url`, and 9 after resolving. Of the other 4147, `url_resolved` differs for 7 and is empty for 14, so they keep `url`. Radio-Browser had checked the 299 of these playlists at most 2 days before (median 34 hours), so an address with a session token may be old.
- Decisions: HLS is passed on unchanged as before, since the older radios may play it; as one stream it is an idea in the roadmap. Stations without the proxy are not changed: the radio gets the address as the user entered it. XSPF and ASX are not read (one station of the 5000).
- Checks: unit tests (formats, relative and nested addresses, fallback, loops, limits, local addresses, range, HLS), `TestEmulatorPlaysPlaylists` with both radios, and `TestRadioBrowserStationOfAPlaylist` for the address a radio gets.

## Error analysis and fixes (step 16j, 2026-12-25)

- A review of the whole code for bugs, security and memory, with tests of each finding. In normal use there is no leak: after 150,000 requests of 300 radios and 300 proxied streams, the memory and the goroutines were back at the start. The owner decided per finding.
- Fixed: a tiny logo took all memory and ended the app: an SVG with a circle of a huge radius or a line with tiny dashes, and a PNG of 20 KB that is 1 pixel wide and 10 million high (924 MiB to scale it). Every logo is now converted in a process of its own, the way out named in "Limits for memory and connections". The first version did this for SVG only; the owner asked for all formats, since the others could hang too. This replaces the queue of 5 places with its stuck conversions, and the health check `image_conversion`, which cannot fail any more. Not done: filtering harmful files, since there are too many ways to write one. Of ten large test files, one is refused that was converted before: a progressive CMYK JPEG of 10 megapixels. Tests: `TestConvertLimitsMemory`, `TestConvertLimitsTime`, `TestConvertLargestImages`, `TestNoPlaceIsNotAFailure`.
- Fixed: the import of a radio kept every entry of the file in memory, some 180 bytes for each byte sent (11 GB at the 64 MiB limit, projected). It now reads entry by entry; 62 MiB of empty stations take 14 MiB. One entry as large as the whole file still takes about four times its size. The admin import has no such limit (owner's decision). Tests: `TestImportRadioReadsLimitedLists`.
- Decided: 200 categories and 10,000 heard episodes per radio; the episodes heard first are dropped (`TestCategoryLimit`, `TestFinishedLimit`).
- Added: indexes (migration 3). With 1000 radios and a full `radio_browser_known`, storing a search result took 2.9 s, in which no other request reached the database; now 5 ms (`TestIndexes`). The admin import accepted only its own schema version, so this migration alone would have made all backups useless: it now takes older versions with the same data (`TestImportOlderSchema`).
- Added: a user can try 10 wrong claim codes, then has to wait an hour without one. The codes imported from the PHP version have about 24 bits (`TestClaimLimit`).
- Added: requests of pages of another origin are refused (`TestOtherOriginIsRefused`). Checked by unit tests only, not in a browser.
- Added: at most half of the CPUs hash passwords. 200 logins at once take longer (2.8 s instead of 1.8 s), but other requests are not slowed down any more.
- Fixed: a click for Radio-Browser took fetch slots without counting for its user (`TestWithoutWait`); requests that waited for a broken logo downloaded it again (`TestParallelRequestsShareAFailure`); a Nextcloud station with a new link played the old share for up to 3 hours (`TestNextcloudNewLinkStartsANewSession`); a share with broken small files got thousands of requests per second (`TestFailingFileIsSkipped`, `TestStreamOfFailingFilesEnds`); MP3 files with an ID3v2 tag that ends within the last bytes of the head were silent (`TestAnalyzeTagAtTheEndOfTheHead`); a huge `offset` of a radio became negative (`TestOffsetOf`); a `DB_FILE` with `#`, `?` or `%` opened another file (`TestOpenEscapesTheFileName`).
- Added: feeds in ISO-8859-1 and other charsets (`TestFeedCharsets`, 0.85 MB more in the binary), and answers of old Shoutcast servers (`TestShoutcastAnswer`).
- Changed: a new database and a new log file have the mode 0600 (`TestOpenCreatesAPrivateFile`). Existing files keep theirs, since a backup may read them as another user.
- Changed: the ID of a deleted radio is not used again (migration 4, `TestRadioIDsAreNotReused`, `TestMigrationsKeepTheData`). SQLite needs a new table for this, and dropping the old one with foreign keys on would delete all stations, so migrations run without them now. Checked with a database written by v0.0.3: 30 radios with 150 stations are unchanged after the start.
- Changed: logos are `Cache-Control: private` instead of `public`; a known radio works when its last-seen time cannot be saved (`TestRegisterRadioWithoutWrites`).
- Added: `scripts/check.sh`, the checks of the CI to run before a push.
- Decided, not changed: slow requests, and many large imports at once, are left to NGINX, whose example config stays as it is; `ADMIN_PW` in the INI file ends at `#` or `;` unless it is quoted; a login that runs while the password is changed may still get a token.
- Fixed (found by the CI, so it was never in a release): a proxied or Nextcloud stream that was stopped, or whose client left, set its write deadline in a goroutine that the handler did not wait for. With HTTPS (HTTP/2) the late call used a writer that was gone and ended the app; with HTTP the client could take a stopped stream as complete. Tests: `TestStoppedStreamHasItsDeadline`, `TestStreamLimitStopsTheOldest` (now also with a client that reads).

## DNS server (step 17, 2026-12-26)

- Built: `internal/dnsserver`, which replaces the separate Radio-DNS server (Python), and the keys `LISTEN_ADDR_DNS`, `DNS_RADIO_ADDR`, `DNS_UPSTREAM`, `DNS_TIME_SERVER` and `DNS_ENABLE_UPDATE`.
- Decided: clients are checked by source IP with `ALLOWED_DOMAIN`. The first plan assumed that Docker hides the source IP of UDP outside of host network mode, and wanted to answer only domains of the database, and all domains for some seconds after an HTTP request. The owner tested a published UDP port on the server: the container sees the real client IP. This holds for IPv4 only: after the deployment, IPv6 queries were answered for everyone. The likely cause is that Docker passes them on over IPv4 with its own address when the container has no IPv6, so the compose example publishes the port on IPv4 only. The first plan also had gaps (hosts of episodes are not in the database, redirects depend on the time, and the server is open to everyone in between).
- Decided: with `ALLOWED_DOMAIN = all`, clients outside of local networks get the radio domains only. If Docker hides the addresses, all clients look local; the README warns about it.
- Decided: `github.com/miekg/dns` v1 instead of own network code on `golang.org/x/net/dns/dnsmessage`, for stability (owner's request). It adds about 0.9 MB. The owner wants the dependency in the full build only; the minimal build stops at the start if `LISTEN_ADDR_DNS` is set, instead of a warning as for `IMAGE_CACHE`, because the radios would find no server.
- Different from Radio-DNS: AAAA and other types of the radio domains are not forwarded; TCP works too; refused clients get `REFUSED` instead of an empty answer; the loopback address is not always allowed; `DNS_RADIO_ADDR` takes a list with IPv6; the addresses of domains are cached for a minute.
- Checks: tests with a fake upstream on loopback (radio domains, address lists, clients, forwarding, lost and wrong answers, truncation, garbage, shutdown, an upstream that is the server itself), also with the race detector in the CI. The radio emulator (XML and JSON) in DNS mode against the built app: no failed check. Deployed with Docker by the owner, and a real radio works with it (2026-12-27).

## More features (step 18, 2026-12-27)

- HLS through the proxy (`internal/media/proxy/hls.go`, `mpegts.go`), standard library only, so in both builds. How it works is in [Architecture.md](Architecture.md#feeds-streams-and-i18n).
	- Condition checked first: both real radios play an endless AAC stream (owner's test with a station plays aac). Mime is `audio/aacp`, HE-AACv2 in ADTS frames, without a length.
	- Segments of five real stations were looked at: one sends ADTS, four MPEG-TS, all with AAC. So these two came first, as the roadmap said.
	- Decided: HLS that cannot be joined is still passed on unchanged, since an older radio may play it.
	- Decided by the owner: no support for MP4 fragments, AES-128 and segments that are parts of a file, and no proxy for the HLS stations of Radio-Browser. A radio without HLS plays such a station when the user adds it as an own one with the proxy on.
	- Decided: a segment is loaded whole before it is sent. A segment that breaks off can then be tried again, and the radio never gets half of it.
	- Checks: unit tests with made-up segments, a fuzz test for broken ones, `TestEmulatorPlaysHLS` with both radios, and the five real stations for 25 to 40 s each, decoded by ffmpeg. Not yet played on a real radio.
	- The emulator warns that the stream is AAC while the item announces MP3. This is so for every AAC station, as in the PHP app.
- Fixed: a `HEAD` request of a proxied live stream loaded the stream without end, because Go drops the body of the answer without an error. It now ends after the headers (`TestHeadOfALiveStream`).
- ICO logos (`internal/media/images/ico.go`): own reader, since the BMP decoder of `golang.org/x/image` reads neither the mask nor files without their header.
- The logo a user enters for a podcast is shown if the feed has none (`TestPodcastLogo`, `TestEpisodeShowsOwnLogo`), a deliberate difference from the PHP app. The form shows the field for podcasts now.
- The login has a checkbox to stay logged in for 30 days (`expire=720h`). Without it, `TOKEN_EXPIRE` counts as before.

## Limit factors of the build (step 18a, 2026-12-31)

- Why: the limits suit normal servers, but a big one may need more than 30 fetches at once. The owner asked for factors at compile time with the default 1, which all releases use.
- Built: `limit.Server` and `limit.User` (`internal/utils/limit/factor.go`), with the factors set by `-ldflags -X`; `scripts/build.sh` reads them from `SERVER_LIMIT_FACTOR` and `USER_LIMIT_FACTOR`. The app logs factors above 1 at the start, since the linker ignores a wrong name.
- Decided: whole numbers from 1 to 100; another value stops the app at the start. On 32-bit builds a scaled limit ends at the largest `int`.
- Decided: no factor for the 200 entries of a list and the 200 categories (longer lists crash the radios), the wrong claim codes (protection against guessing), the password hashes (they follow the CPUs), and the limits of one single thing, which do not depend on the number of users: the size of one logo, feed, playlist or Radio-Browser answer, the memory and time of one logo conversion, and the bandwidth of one stream.

## Allowed networks per radio (step 18b, 2026-12-31)

- Why: a MAC or RID is all that a radio sends, and the RID is short. `ALLOWED_DOMAIN` protects the radios of a small server well, but not those of a big one, which allows many networks. The owner asked for the same list per radio, set by the user, for the XML and JSON radio routes only (the utilities have the `radio_token`).
- Built: the column `allowed_domain` (migration 5), `/api/radios/{id}/allowed-domain`, `/api/me/ip`, and a section in the tab "Manage radio" of the edit page. `internal/access` got a `Resolver`, which all filters share.
- Decided: a PUT needs a value and a DELETE removes the list, as for a merge, so an empty body cannot remove the protection by mistake.
- Decided: a refused radio gets the plain 403 of `ALLOWED_DOMAIN`, not a message as a page of the radio.
- Decided: unclaim and a new user remove the list. Otherwise the radio of the next user, in another network, could not show its GUI code.
- Decided: the list is in the export of the whole database, else a restored backup would silently open the radios. It is not in the export of one radio, which has only the content. Backups of older versions can still be imported.
- Decided: at most 10 entries per radio, since a call may wait for a lookup of each domain.
- Checks: tests for the filters, the store, both APIs and both radio protocols. Not yet tried with a real radio.

## Mark all episodes of a podcast (step 18c, 2026-12-31)

- Built: two buttons above the episodes in the preview, "Mark all as heard" and "Mark all as not heard".
- Decided by the owner: JS only. The page calls the finished route for each episode that changes, so the JSON API has no new route. If a call fails, the page stops there and shows the error; the marks set before stay.

## Review of the whole code (step 18d, 2026-12-31)

- Fixed: a small HLS playlist could take the server down. Each line became a full address, so 512 KiB of short lines took 296 MiB, and the search for duplicate variants was quadratic: 2 MiB ran for more than 100 s, also after the radio had left. Now segments are resolved when they are loaded, and segments, variants, addresses and their lengths are limited (`TestLargePlaylists`).
- Fixed: a 416 of the source was answered with 502. If an address of a playlist answers 416, the next ones are tried first, since a short page may be before the audio (`TestStreamRangePastTheEnd`, `TestStreamOpensPlaylists`).
- Fixed: a share with a file of an absurd size could overflow the length of the stream (`TestNewSessionSkipsOversizedFile`). Such a file is skipped, and the files after it are played.
- Changed: a password that finds no free place for its hash is answered with 429 at once; before, it waited in a queue without end (`TestBusy`, `TestBusyLoginIs429`).
- Decided by the owner: no limit per IP or username in the app. The NGINX example limits logins and registrations, and sends HSTS for the real name. A public server checks its users in a tool of its own, which creates the accounts through the JSON API and watches the number of radios; so `ALLOW_REGISTER` stays on by default, for servers at home.
- Changed: the addresses of a domain that cannot be resolved stay allowed for 24 hours, not until the restart. Radios that nobody claimed are removed after 3 days instead of 10. More IPv6 ranges that can hold a local IPv4 address are refused.
- Changed: addresses may have 2000 characters instead of 1000, also those of Radio-Browser and in the forms. Nextcloud streams have the bandwidth limit of proxied ones.
- Changed: the actions of the workflows are pinned by commit hash.
- Decided by the owner: radios still register themselves; unclaim keeps the GUI code and the content, since it hands the radio to another user (delete removes both); admins may merge radios of different users; `ADMIN_PW` still resets the password at each start; episodes are still marked by their number, since the feed comes from the cache and the mark is stored by the address.
- Merged: the check for http and https addresses (`outbound.IsHTTPURL`), the form of a MAC and an R-ID (`internal/radioid`), the limits of the item fields (`store`), the insert of an item (`insertItem`), the sorting by key (`natural.SortBy`). The limit of a list on a radio is `radioapi.MaxDisplayItems` now, since `store.MaxItems` is another one.
- Removed: `Service.Podcast`, `Service.Finished`, `Playing.Number`, `Entry.Order`, `Entry.Favorite`, `cache.Len`, `Session.Files` and three texts of the radio tree without use.
