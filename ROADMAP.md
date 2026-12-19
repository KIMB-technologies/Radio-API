# Development plan for the GO rewrite

Steps run in order. Mark a step `[x]` when done.

1. [x] Check the documents, especially AGENTS.md and ROADMAP.md. Refine them, clarify open questions, add missing steps.
2. [x] Set up the repo
	- `go mod init kimb-technologies.eu/radio-api`, Go toolchain only (no Makefile unless needed)
	- Source layout: `cmd/radio-api/` for the entry point, `internal/` for packages
	- INI config via `gopkg.in/ini.v1`, `.gitignore` entries for built binaries
	- Cross-build script for the target platforms with `CGO_ENABLED=0`
	- Docker and CI come later (step 9)
3. [x] Web server layout and config
	- Route groups `/api/`, `/app/` and the Radio-API routes, placeholder handlers first
	- Config from INI file and environment, keys without `CONF_` prefix (e.g. `ALLOWED_DOMAIN`, `CACHE_EXPIRE`)
	- Network filter middleware for all web requests (`ALLOWED_DOMAIN`)
	- Logging to a log directory (`LOG_DIR`)
	- Without a config file, `radio-api.ini` is written on start with all keys at their defaults, admin user `gopher` and a random `ADMIN_PW` (file mode 0600, an existing file is never changed)
	- Internal cache with expiry (`CACHE_EXPIRE`) replaces Redis and the file cache
	- No cron job: the UnRead and RadioBrowser data from `legacy/utils/cron.php` is stored in SQLite instead of JSON dumps
4. [x] SQLite database
	- Versioned migrations via `PRAGMA user_version`; migration 1 is unreleased and was rewritten in place
	- Tables: `users`, `tokens`, `radios` (`user_id`, `r_id`, `mac`, `code`), `radio_merges`, `categories` (with `favorite`), `items`, `finished_episodes`, `last_streams`, `radio_browser_known`
	- `items` holds stations and podcasts (`kind`), with ids from 1000 (`AUTOINCREMENT`); ids 1-999 are own streams, kept server-wide in memory, not in SQL
	- `last_streams` refers to a local item (`item_id`) or a Radio-Browser station (`browser_uuid`); each has its own foreign key with `ON DELETE CASCADE`
	- Booleans are `BOOLEAN` with `CHECK (col IN (0, 1))`; all columns are snake_case
	- Merges are radio to radio (`radio_merges`); stations, podcasts, `finished_episodes` and `last_streams` all come from the merge target; a radio that is merged has no state of its own
	- A user manages many radios (`radios.user_id`); a radio has one user, `NULL` if unclaimed; deleting the user deletes the radio
	- Deleting a radio deletes its items, categories, finished episodes and last streams, since they may hold private links
	- `radio_browser_known` is not a pure cache: rows are kept, refetched when `fetched_at` is older than `CACHE_EXPIRE`; a row is removed only when the table grows too big, and its `last_streams` rows go with it
	- JSON export and import (`format_version` 1); tokens are excluded from the dump, `radio_browser_known` is included because `last_streams` refers to it
	- Deleting a merge target unmerges the radios that use it; they fall back to their own stations and podcasts. The GUI must warn before this
	- Tests for the schema, foreign keys, cascades, and an export/import round trip
5. [x] JSON OpenAPI API (`/api/`), user and admin part
	- Admin: list and edit radios and users, delete, export and import
	- User: register, log in, list own radios, claim a radio by code
	- Authentication: login with username and password issues a token with a lifetime (`TOKEN_EXPIRE`, default `2h`), stored hashed; logout revokes it (rules in AGENTS.md)
	- Initial admin from `ADMIN_USER` and `ADMIN_PW`, rules in AGENTS.md
	- OpenAPI spec-first: write `openapi.yaml`, generate types and the server interface with `oapi-codegen`, embed and serve the spec
	- Tests for each endpoint
	- Decisions: self-delete and self-demote of an admin return 409; password change and import revoke tokens; request bodies are limited to 1 MiB (import 64 MiB); `DB_FILE` (default `radio-api.db`) is the SQLite file
6. [x] Web interface (`/app/`), user and admin views
	- Go HTML templates with clean HTML, CSS and JS that only use the JSON API
	- German and English texts as one INI file per language, read through the i18n function (see AGENTS.md)
	- Token kept in an HttpOnly cookie after login (see AGENTS.md)
	- Decisions: `POST /api/login` sets the cookie `radio_api_token` (HttpOnly, Secure, SameSite=Strict), logout clears it, and the API accepts both Bearer and cookie; pages send a strict Content-Security-Policy and have no inline script (translations in a JSON block); language from `?lang=`, saved cookie, then Accept-Language; import revokes all tokens, so the UI sends the user back to login
	- Caveats: the Secure cookie is not sent over plain HTTP except on localhost; SameSite=Strict means the first navigation from another site may ask for a login again; API error messages are English only
	- Checked by unit tests and curl; the browser UI itself has not been tested in a browser yet
7. [x] Radio parts in JSON OpenAPI API and web interface
	- Radio endpoints for stations, podcasts, show preview, and the edit and update calls of the old `/gui` POST routes
		- Focus on what the old /gui does and implement all this with new clear JSON OpenAPI API route to the new database setup
		- Parts like merging radios were already partly implemented in step 6
	- Radio preview in the web interface: done in step 8, at `/app/radios/{id}/preview`
		- The radio preview does what the older XML radios do. It lives mostly in /legacy/php/gui/viewer.js. This js is uses as preview in view.php and index.pgp
		- The new preview should use the new JSON API, but follow the radios's features
	- Skip m3u.php, image.php
	- Implement proxy.php and end_url/ final_url (add a flag in config: proxy proxy_local_range to prevent proxying local ip ranges)
        - Decisions: stations and podcasts are at `/api/radios/{id}/items` (the old `/gui` forms); merges have their own `/merge` endpoint, since `Radio` is shared with the dump format; the merge target must belong to the same user (admins may use any radio), a radio of another user answers like an unknown code, since its items may hold private links; play endpoints accept the login cookie, because audio elements cannot send a Bearer header; finished episodes are keyed by the radio whose content is served (the merge target, or the radio itself); a feed or stream at a local address is refused unless `PROXY_LOCAL_RANGE = true`, checked when the connection is opened, so DNS names and redirects are covered
        - Web edit page at `/app/radios/{id}/edit` (named edit, not preview; the real preview is postponed): stations with audio, podcasts with episodes and a finished toggle; the CSP allows `media-src` from any http or https host, because play redirects to the stream; logos are not shown, so no third-party images are loaded
        - Checked by unit tests, a curl smoke test (station play redirect, local proxy block, edit page and CSP) and the i18n key check; the edit page has not been tested in a browser yet
        - User management UI: unclaim on the user's radio list, MAC and RID masked there (admins see full values), categories (add, favorite, remove) and merge/unmerge on the edit page; uses the existing API endpoints; the merge and unmerge actions reload the page
        - Checked by unit tests, the i18n key check and a curl smoke test of login, static assets and the radio API routes; the new UI parts have not been tested in a browser yet
		- Caveats: Nextcloud stations return 501 on play; Atom feeds are new (not in PHP); `LEGACY_NEXTCLOUD` is not implemented
        - Radio-Browser search, add and last streams are on the edit page (station IDs as in the legacy API, 32 hex digits); logos are stored but not shown
        - Deferred: logo cache, Nextcloud music (`getMusicById`), `image.php`, `m3u.php`, legacy `/` routes (step 8)
8. [x] Radio-API compatibility (`/` routes, XML and JSON)
	- Exact responses and routes of the PHP API; keeps its own radio authentication (MAC, RID); GUI code is displayed to "claim" radio
	- A new radio will get a "claim" code assigned and a user can claim it
	- Translation layer (in go) between the Radio-specific parts API and the Radio part of the JSON OpenAPI from step 7
	- The Radio XML/ JSON APIs are not part of the OpenAPI part, they have each their own openapi style .yaml file (if possible to model API in OpenAPI); The three YAML files can be selected selected in the the swagger interface's dropdown
	- Verify e.g. by sending the same requests to the Go app and the legacy PHP server (`localhost:8080`) and comparing responses
	- Skip m3u.php, image.php
	- The proxy.php (or Docker approach) does not not need to be exactly the same, just use proxy urls for streams
	- First substep: internal service layer (`internal/service`, see AGENTS.md and step8-plan.md) — done
		- Radio server (`internal/radioserver`), specs at `/api/radio-xml.yaml` and `/api/radio-json.yaml`, Swagger dropdown: done, legacy comparison in step8-plan.md
		- One Go API for all radio tasks; the JSON API, the Radio XML API and the Radio JSON API become adapters on top of it
		- A new radio API (e.g. "Radio xyz") needs only a new adapter, no change in the other routes
		- Move the shared logic out of `internal/api` and `internal/radioapi` into it, together with the new ID scheme
	- As second substep: clear modern API `/api/radios/{id}/radio/...`, see step8-plan.md and api_optim.md. Done.
	- As third substep: the real preview interface at `/app/radios/{id}/preview`, see DisplayTree.md. Done: it follows the views of `/api/radios/{id}/radio/...`, plays stations and episodes through their stream links (`stream.php` unchanged), and sets the finished state with `PUT .../finished`. The user's radio list and the admin radio list link to it.
	- Currently `store.RegisterRadio` fills the missing identifier (MAC for JSON radios, RID for XML radios) with a random value, as the legacy app does. This could cause a conflict if a radio with this value connect later, thus is should instead be a value that no real radio can have. `NULL` should work — done: the missing identifier stays NULL (`internal/store/identify.go`), stream links of JSON radios carry no `mac`
9. [ ] Implement the image proxy: image.php
	- To decide: go image processing library (convert and resize of JPG, PNG, SVG)
	- Is is possible to build it in a way that the image processing is not always part of the compiled binary, i.e., have a small and large version?
10. [ ] Implement the audiofiles as stream: m3u.php (enable nextcloud radio stations)
	- Consider to change the way of streaming, i.e., see https://github.com/KIMB-technologies/Radio-API/issues/78
	- Do we need a audio library?!, audio should also be reserved for the large version compile
11. [ ] Implement own streams
	- See the heading "### Own Streams" in legacy/Setup.md, the streams are global for the server and url to be defined in INI
	- Cache the values in memory and use the ids 1-999
12. [ ] Testing approaches
	- Real tests and more radio-like test cases; to be defined in detail
	- Radio emulator: a small tool that behaves like a radio and talks to the API (XML and JSON), e.g. as a terminal app
		- Lives in the same repo as its own command (e.g. `cmd/radio-emulator/`), so it can reuse the internal packages
13. [ ] Code quality
	- Optimize code layout, structure and quality
	- If we have the tool from 12. we can script it and build more real tests
14. [ ] Data migration and import/export
	- Admins: import a JSON export of the legacy PHP app into the Go app (users, radios with MAC/RID/code, stations, podcasts, categories, finished episodes, last streams), so existing installations can switch
		- The PHP export will be based in the im-export.php feature of the PHP code. Stations, podcasts will will get new IDs when importing here (RID, MAC, GUI Code are kept), radio merges can be dropped
	- Users: export and import the stations, podcasts and categories of one radio as JSON (backup, moving to another radio or server)
		- Not part of the admin dump format; tokens, MAC, RID and code are not included
15. [ ] Web interface polish
	- Make the GUI a bit nicer (layout, styling)
	- Optional imprint and privacy policy links (URLs from the config, e.g. `IMPRINT_URL`), shown in the footer of `/app/`
16. [ ] Release preparation 
	- Update `Readme.md` and `VERSION` for the new version
	- Docker image and CI workflow in `.github`
	- Do github tags with v.0.x.x-alpha etc.??
	- We will need a way to have the version of the currently running build, bundle VERSION?? 
	- Update check: look on GitHub? whether a newer release exists and show a note in `/app/` (admins only or all visitors via config value); needs the release tags of step 16
		- how often to check (every three days), cache the result in memory (first check after running for a day, so not to many request by frequent restarts), a config key to turn it off (s.t. server does not contact GitHub)
		- Assure that this does not break the older PHP version update check (uses GH tags)
17. [ ] DNS integration
	- Integrate the Radio-DNS features: https://github.com/KIMB-technologies/Radio-DNS-Server
	- Use a go-based DNS implementation, large version compile
	- The Go app gets its own DNS server, which does the DNS for the radios
	- Problem: DNS uses UDP, and in Docker the source IP of a UDP packet is only kept in host network mode. So the DNS server cannot use the `ALLOWED_DOMAIN` check, which looks at the source IP
	- Instead, the DNS server limits what it answers, not who asks:
		- `wifiradiofrontier.com` and `internetradiofrontier.com` are always answered with the one IP of the Radio-API server (always incl. all subdomains of a domain)
		- Other domains are answered (through an upstream resolver) only if they are known, i.e. a URL in the database (stations, podcasts) has this domain
		- URLs from the database may redirect to other domains, so a radio must also resolve "unknown" domains: after every request to the Radio-API over HTTP, the DNS server answers all domains for a short time (e.g. 30 seconds). As the source IP is unknown, this window is open for every client, not only for the radio that made the request
		- To decide: config keys for the server IP, the upstream resolver and the window length
18. [ ] More features
	- Check the info from https://github.com/kimbtech/WiFi-RadioAPI/issues/1
	- Update r_id parsing and update docs at https://github.com/kimbtech/WiFi-RadioAPI
