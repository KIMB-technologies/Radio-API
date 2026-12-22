# Roadmap

The plan for the Go rewrite. Steps run in order, and the numbers are referred to elsewhere, so keep them. Mark a step `[x]` when it is done and keep its status to one line. What was built and decided for a finished step is in [History.md](History.md). The current design is in [Architecture.md](Architecture.md).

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
	- Open: the update check, which fills `latest` and `checked`, is not built; both are null.
	- Open: `/api/healthz` from a loopback address skips `ALLOWED_DOMAIN`, so the local healthcheck works. This departs from "the filter applies to all web requests" in AGENTS.md; confirm or change it.

12. [x] Testing approaches: the radio emulator for the XML and JSON radio (`cmd/radio-emulator/`, terminal view, checks, scripts, tests against the Radio-API) and the routes as `/xml/...` and `/frontiersmart/...`. Both real radios work (the owner's report). Windows is not checked. See [Radio-Routes.md](Radio-Routes.md) and [History.md](History.md).

## Open

13. [ ] Code quality
	- Optimize code layout, structure and quality
	- With the emulator from step 12 we can script it and build more real tests
	- The Radio-API reads its query parameters raw, not through the generated typed params. Done with the Radio-API generated code again (see [History.md](History.md), "Generated radio routes"): the typed params are used, and the values the legacy answers depend on (`offset`, `sSearchtype`, `type`) stay strings.
	- Done: review and refactors R1 to R5 and R7, proxy media types with `nosniff`, 8-character claim codes, `ALLOWED_DOMAIN` lookup errors cached. See [History.md](History.md), "Code quality (step 13)".
	- Done: security review of the logins, the data each user reaches, malicious images and streams, `ALLOWED_DOMAIN` on the public internet (see [History.md](History.md)).
	- Open: the code rules in the docs, and the fixes in `legacy/docs`.
	- Done: unclaimed radios without content are removed after 10 days unseen; unclaim and an admin owner change release the merges and renew the `radio_token`; reserved ranges in the local address block; images at most 10 megapixels, 5 conversions at a time; outside `http://` logos stay `http://` on HTTPS; own password change in the JSON API; the local health check exception filters proxied remote clients.

14. [ ] Data migration and import/export
	- Admins: import a JSON export of the legacy PHP app into the Go app (users, radios with MAC/RID/code, stations, podcasts, categories, finished episodes, last streams), so existing installations can switch. The PHP export is based on its `im-export.php` feature. Stations and podcasts get new IDs when imported (RID, MAC and GUI code are kept); radio merges can be dropped
	- Users: export and import the stations, podcasts and categories of one radio as JSON (backup, moving to another radio or server). Not part of the admin dump format; tokens, MAC, RID and code are not included

15. [ ] Web interface polish
	- Make the GUI a bit nicer (layout, styling)
	- A form for users to change their own password (`PUT /api/me/password`, done in the JSON API in step 13)
	- Optional imprint and privacy policy links (URLs from the config, e.g. `IMPRINT_URL`), shown in the footer of `/app/`

16. [ ] Release preparation
	- Update `README.md` and `VERSION` for the new version
	- Docker image and CI workflow in `.github`
	- Do GitHub tags with v.0.x.x-alpha etc.?
	- We will need a way to have the version of the running build; bundle VERSION? (Done in step 11a: `VERSION` is embedded, and `/api/version` shows it)
	- Update check: look on GitHub whether a newer release exists and show a note in `/app/` (admins only, or all visitors via config value). Needs the release tags of this step
		- How often to check (every three days?). Cache the result in memory: the first check after a day of running, so frequent restarts do not cause many requests. A config key turns it off, so the server does not contact GitHub
		- Make sure this does not break the update check of the older PHP version, which uses the GitHub tags
	- Done: a real JSON radio connects to the HTTPS listener (`LISTEN_ADDR_TLS`) with Go's default cipher suites, reported by the user. So RSA key exchange is not offered: a radio whose TLS stack needs it does not connect (a security trade-off, not taken). The radio does not check certificates (`legacy/docs/MajorityAPI.md`), so the self-signed certificate is accepted.

17. [ ] DNS integration
	- Integrate the Radio-DNS features: https://github.com/KIMB-technologies/Radio-DNS-Server
	- Use a Go-based DNS implementation, large version compile
	- The Go app gets its own DNS server, which does the DNS for the radios
	- Problem: DNS uses UDP, and in Docker the source IP of a UDP packet is only kept in host network mode. So the DNS server cannot use the `ALLOWED_DOMAIN` check, which looks at the source IP
	- Instead, the DNS server limits what it answers, not who asks:
		- `wifiradiofrontier.com` and `internetradiofrontier.com` are always answered with the one IP of the Radio-API server (always including all subdomains of a domain)
		- Other domains are answered (through an upstream resolver) only if they are known, i.e. a URL in the database (stations, podcasts) has this domain
		- URLs from the database may redirect to other domains, so a radio must also resolve "unknown" domains: after every request to the Radio-API over HTTP, the DNS server answers all domains for a short time (e.g. 30 seconds). As the source IP is unknown, this window is open for every client, not only for the radio that made the request
	- To decide: config keys for the server IP, the upstream resolver and the window length

18. [ ] More features
	- Logos: ICO favicons (common on Radio-Browser) are not decoded yet and show the default image. Open: a small ICO reader on top of the PNG and BMP decoders
	- Open: the XML radio shows no logos since the `Content-Length` header was added in step 9; it fetches one logo and does not show it. The JSON radio shows them. A large logo converted by both apps looks the same (256x256 PNG, about 100 KB each), so size alone does not explain it. Not yet checked on the radio; see [History.md](History.md), section "Logos on the XML radio".
		- Open: should the database logo of a podcast be a fallback when its feed has no logo? Today it is not used at all (the form and the spec say so; see [Architecture.md](Architecture.md#item-fields-by-kind)). Legacy shows the feed logo only, so a fallback is a deliberate difference from the PHP app.
	- Check the info from https://github.com/kimbtech/WiFi-RadioAPI/issues/1
	- Update the `r_id` parsing and the docs at https://github.com/kimbtech/WiFi-RadioAPI
