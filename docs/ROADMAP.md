# Roadmap

The plan for the Go rewrite. Steps run in order, and the numbers are referred to elsewhere, so keep them. Mark a step `[x]` when it is done and keep its status to one line. What was built and decided for a finished step is in [History.md](History.md). The current design is in [Architecture.md](Architecture.md).

## (Current) Versions `>=v0.1.0`
*Radio-API* Go is feature complete and should work for most users.
It can still have bugs and there will be work going on to make it stable.
I am using *Radio-API* Go for my radios!

Topics to consider and open tasks before we can make a stable version (`v4.0.0`):

- [ ] General bugfixes along daily usage.
- [ ] Logos XML radios:
	- The XML radio shows no logos, they work fine with the JSON radio and the preview.
	- The logs show that the radio is requesting the logo and gets a 200 status code.
	- Checks of Go's png files compares the png files by the PHP image.php do not show any relevant differences.
	- The `Content-Length` header is set correctly.
	- Checks so far and the next one: [History.md](History.md), section "Logos on the XML radio".
- [x] More information on `R_ID`s:
	- See [`WiFi-RadioAPI#1`](https://github.com/kimbtech/WiFi-RadioAPI/issues/1) and update the [documentation](https://github.com/kimbtech/WiFi-RadioAPI). &rarr; Added section [`WiFi-RadioAPI#Authorization Details`](https://github.com/kimbtech/WiFi-RadioAPI/blob/master/MajorityAPI.md#authorization-details) 
	- Can we use the information to make the `R_ID`-based authentication more secure? &rarr; Unfortunately not, the `R_ID` is the only identifier and secret specific to an individual device. 

## Final Version
The first stable version of the Go rewrite will be `v4.0.0`. 
Before we can publish it, we need some time to assure that *Radio-API* Go is stable and runs reliably. 

When it is time to call *Radio-API* Go *stable* (presumably late 2027), the branch of *Radio-API* PHP will be renamed to `lg-php` and `ng-golang` will become the repository's main branch.
(Need to update links in PHP branch, release notes, and PHP version's update check. By that day, the PHP version will go into maintenance mode, meaning no new features, but bugfixes and security updates.)

## Done

1. [x] Check the documents (AGENTS.md, roadmap), refine them, clarify open questions.
2. [x] Repo setup: module `kimb-technologies.eu/radio-api`, `cmd/radio-api/` and `internal/`, INI config, cross-build script with `CGO_ENABLED=0`.
3. [x] Web server, config and logging: route groups, config from INI file and environment, network filter, `LOG_FILE`, default `radio-api.ini`, internal cache with expiry. There is no cron job: the data the PHP cron job kept is in SQLite.
4. [x] SQLite database: versioned migrations, tables, JSON export and import. Rules: [Architecture.md](Architecture.md).
5. [x] JSON API (`/api/`), user and admin part, spec-first with OpenAPI, tokens, tests for each endpoint.
6. [x] Web interface (`/app/`), user and admin views: Go templates, German and English, login in an HttpOnly cookie.
7. [x] Radio parts in the JSON API and the Web UI: stations, podcasts, categories, merges, Radio-Browser, proxying, edit page.
8. [x] Radio-API compatibility (`/` routes, XML and JSON): service layer, radio views at `/api/radios/{id}/radio/...`, preview at `/app/radios/{id}/preview`, comparison with the PHP app. See [Radio-Views.md](Radio-Views.md), [Radio-Tree.md](Radio-Tree.md) and [Legacy-Comparison.md](Legacy-Comparison.md).
9. [x] Image route `/api/radios/{id}/utils/image/{imageId}` (`image.php`): 256x256 PNG logos, the `IMAGE_CACHE` directory and its admin clear, the default image embedded. Full build (image processing) and minimal build (tag `minimal`). See [History.md](History.md).
9a. [x] Radio tokens: a `radio_token` per radio for the streams and logos of the radio's links, the only identity the utilities take from a radio; unclaim renews it. See [History.md](History.md).
10. [x] Nextcloud stations as one live stream, replacing `m3u.php`: `/api/radios/{id}/utils/nextcloud/{streamId}` with the `radio_token`. Standard library only (MP3 and AAC), in both builds. See [Architecture.md](Architecture.md#nextcloud-stations) and [History.md](History.md).
	- Open: how real radios reconnect (a `Range` request, or one long connection) and whether they play files that change sample rate or channel count. Both are handled in the code and not yet tested on a radio.
	- Open: the radio must follow the 302 that starts a stream again. A radio that does not follow redirects cannot restart a stream from the middle.
11. [x] Own streams: `STREAM_JSON` names a JSON list of audio URLs, shared by all radios, with the IDs 1 to 999; live entries are stations, the others episodes without a number. The PHP app keeps its IDs (2000 to 2999). See [Architecture.md](Architecture.md#own-streams) and [History.md](History.md).
	- Open: a radio with a list that mixes live and not live entries (the known issue in `legacy/Setup.md`) is not tried on a real radio. The XML answers match the PHP app in the pages checked. The JSON radio pages were checked on the Go side only.
11a. [x] Version and health: `/api/version` (from the embedded `VERSION` file), `/api/healthz` (database and, with `IMAGE_CACHE` on, the cache directory; 200 or 503) and `radio-api healthz` for the Docker healthcheck. See [Architecture.md](Architecture.md#version-and-health) and [History.md](History.md).
	- Decided: `/api/healthz` from a loopback address skips `ALLOWED_DOMAIN`, so the local healthcheck works (AGENTS.md).

12. [x] Testing approaches: the radio emulator for the XML and JSON radio (`cmd/radio-emulator/`, terminal view, checks, scripts, tests against the Radio-API) and the routes as `/xml/...` and `/frontiersmart/...`. Both real radios work (the owner's report). Windows is not checked. See [Radio-Routes.md](Radio-Routes.md) and [History.md](History.md).
13. [x] Code quality: review with refactors (shared links, one stream ID parser, dead code removed), emulator scripts for favorites, categories, Recent and own streams, security fixes (proxy media types, claim codes, `ALLOWED_DOMAIN` caching, owner changes, unused radios, image limits, own password change), code rules in [Code-Rules.md](Code-Rules.md), fixes of `legacy/docs`. See [History.md](History.md).
14. [x] Data migration and import/export: `POST /api/admin/import-legacy` (radios of the PHP app), `GET /api/radios/{id}/export` and `POST /api/radios/{id}/import` (content of one radio). JSON API only. See [History.md](History.md).
14a. [x] `ALLOWED_DOMAIN` also takes IP addresses and ranges (IPv4 and IPv6), without a DNS lookup. See [History.md](History.md).
14b. [x] Swagger UI is part of the full build only; `/api/` of the minimal build links to the three specs. See [History.md](History.md).

15. [x] Web interface polish: tabs, dialogs, a new edit page, the help texts of the PHP app, forms for all API routes of step 13 and 14, a footer with `FOOTER_HTML`, and the update message (view and API field only). See [History.md](History.md).
15a. [x] Build type (`full` or `minimal`) in `/api/version`, the footer and the admin page. See [History.md](History.md).
16. [x] Release preparation: the update check (`UPDATE_CHECK`), the Docker image, the workflows for tests and releases, and the first release `v0.0.1`. The work left on the PHP version is done on `master`. See [History.md](History.md).
16a. [x] Renamed `radio-browser-latest` of the JSON API to `radio-browser-recent`. See [History.md](History.md).
16b. [x] `last_seen` of a radio in the JSON API and in the radio lists of `/app/`. See [History.md](History.md).
16c. [x] The preview shows the logo of the station or episode it plays. See [History.md](History.md).
16d. [x] Fixed: logos of Wikimedia were refused (403), now every outgoing request names the app. See [History.md](History.md).
16e. [x] The OpenAPI specs are served with the version of the app. See [History.md](History.md).
16f. [x] `app_version` in the admin dump and the export of a radio, and the schema of the admin dump in the spec. See [History.md](History.md).
16g. [x] Limits for memory and outbound connections: cache sizes, streams per radio, fetches per user, items per radio. See [Architecture.md](Architecture.md#limits) and [History.md](History.md).
16h. [x] Test with many radios at the same time on one server, also in the CI with the race detector. Fixed: a radio that hung up could hide the own streams from all radios. See [History.md](History.md).
16i. [x] The proxy opens M3U and PLS playlists and streams the audio in them, for radios that play no playlists. Radio-Browser stations with a playlist use the address Radio-Browser found in it. See [Architecture.md](Architecture.md#feeds-streams-and-i18n) and [History.md](History.md).
16j. [x] Error analysis (security, memory, many users) and fixes: logo conversion in a process of its own, limits for imports, categories, heard episodes and claims, database indexes, origin check, feed charsets, Shoutcast. See [History.md](History.md).
17. [x] DNS server for the radios (`LISTEN_ADDR_DNS`, `internal/dnsserver`), which replaces Radio-DNS, in the full build only. It uses `ALLOWED_DOMAIN` with the source IP. See [Architecture.md](Architecture.md#dns-server) and [History.md](History.md).
18. [x] More features: HLS through the proxy as one endless stream, ICO logos, the logo a user enters for a podcast as a fallback, and a checkbox to stay logged in. See [Architecture.md](Architecture.md#feeds-streams-and-i18n) and [History.md](History.md).
18a. [x] Factors for the limits, set when the app is compiled (`SERVER_LIMIT_FACTOR`, `USER_LIMIT_FACTOR`, default 1), for big servers. See [Architecture.md](Architecture.md#limits) and [History.md](History.md).
18b. [x] Allowed networks per radio, in the format of `ALLOWED_DOMAIN`, for the XML and JSON radio routes, set on the edit page. See [Architecture.md](Architecture.md#network) and [History.md](History.md).
18c. [x] Buttons in the preview that mark all episodes of a podcast as heard or not heard. See [History.md](History.md).
18d. [x] Review of the whole code: limits for playlists, 429 instead of a queue for password hashes, an age limit for resolved domains, more reserved IPv6 ranges, 416 through the proxy, duplicates merged, dead code removed, docs corrected. See [History.md](History.md).
