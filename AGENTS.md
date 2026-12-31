## General

This is a GoLang rewrite of the Radio-API by KIMB-technologies, https://kimb-technologies.eu/radio-api.
The rewrite lives in the `ng-golang` branch and only in this branch. Do not change branches or commits outside of it.

## Tech decisions
- Go module: `kimb-technologies.eu/radio-api`
- SQLite driver: `modernc.org/sqlite` (pure Go, no cgo, so cross-compiling needs no C toolchain)
- INI parser: `gopkg.in/ini.v1` (used for config and translations)
- DNS: `github.com/miekg/dns` v1 (server, client and messages; its successor on Codeberg is not at 1.0 yet), full build only
- OpenAPI: spec-first for every API. A hand-written spec for the JSON API (`openapi.yaml`, `/api/`) and for each Radio-API protocol (`radio-xml.yaml`, `radio-json.yaml`). Go types and the server interface are generated from them with `oapi-codegen` (`go generate`), and the specs are embedded and served by the app
- Go toolchain: 1.27.5 (see `go.mod`), newest release at the time of the bump
- Password hashing: `crypto/pbkdf2` (standard library, Go 1.24+); tests lower the work factor with `auth.SetTestIterations`
- Database access is serialized (one SQLite connection). If the app ever has to scale, the plan is to move to another SQL database such as MariaDB, not to tune SQLite
- SQLite errors are told apart by their result codes (`modernc.org/sqlite` `Error.Code()`), never by the text of the message

## Folder Layout
- `.github`: Deployment and CI
- The older PHP based version of Radio-API was in `legacy` and is removed from this branch. It is still the reference: read it from the last commit that has it (`git show 39bc971:legacy/php/index.php`, `git ls-tree -r --name-only 39bc971 legacy`), or check it out next to the repo. Paths like `legacy/php/...` in the docs and comments mean this commit. To run it, see docs/Development.md, Legacy PHP reference (not in Docker)
	- GUI-Code `ZdsY0`, MAC `aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`, RID `NAJJG59PI2T0K1L7L5Y8`
	- `legacy/docs` there is a copy of the API-Docs from the repo https://github.com/kimbtech/WiFi-RadioAPI
- `.gitignore`
- `AGENTS.md`
- `LICENSE`: Keep GPLv3
- `README.md`: For users. Update incrementally to match the new version, but keep the top note about the rewrite and the link to the main version
- `docs/`: All other documentation. `docs/Development.md` (contributors) and `docs/Emulator.md` (users of the radio emulator; the PHP version links to it, so keep its name and path) are for humans; the other files are for AI agents:
	- `ROADMAP.md`: the plan, one short status line per finished step, open steps and open questions
	- `History.md`: what each finished step built, and the decisions and checks behind it
	- `Architecture.md`: how the code is built now (layers, IDs, identity, storage, auth)
	- `Radio-Views.md`: the `/api/radios/{id}/radio/...` views and their JSON format
	- `Radio-Tree.md`: the menu tree of a radio, as the preview and the Radio-API show it
	- `Legacy-Comparison.md`: how to compare the Go app with the PHP app
	- `Radio-Routes.md`: the paths of the XML and JSON radios as built, what the radios decide themselves, and the decisions and open checks with real radios
	- `Code-Rules.md`: rules for changing the code (tests that must stay green, layers, radio output, data access, untrusted input, specs, docs)
- `Dockerfile`, `.dockerignore`: the Docker image, which packs a binary from `dist/`
- `VERSION`: The version of the build (embedded by `buildinfo.go`, shown at `/api/version`); also used by the CI in `.github`

## Coding rules
- Follow docs/Code-Rules.md
- Use tabs for indentation
- Try to use as few packages/ external libraries as possible. Stick with standard library if possible. You may use relevant and big external packages if you need them for extensive tasks in multiple locations. Not one big library for something that can be solved with 50 lines and standard packages.
- Do not use big JS/ HTML/ CSS based bundling frameworks like webpack. Build on Go HTML templates and clean HTML, CSS, JS files. You can use small libraries like jQuery or Bootstrap. The files will be bundled into the go binary as single-fat-binary.
- We need the ability to compile this repo into single-fat-binaries for many different platforms (cross-compile). We will also embed those into Docker images.

## New Architecture
- Use a SQLite database for data storage. It should have a JSON import and export function. No redis or external cache, use internal caching in the go app or database tables (if pure cache, do not include in JSON dump)
- Stay with two languages, German and English as currently. Make it easily translatable into more languages. Translations are one INI file per language (e.g. `de.ini`, `en.ini`), embedded in the binary and read through an i18n function
- Relevant configuration shall be in an INI file or read from environment (e.g, values from PHP API, database file name, initial admin user credentials). Keys have no `CONF_` prefix, and INI and environment use the same names, e.g. `ALLOWED_DOMAIN`
- Initial admin: `ADMIN_USER` and `ADMIN_PW` (INI or environment). If the user does not exist, it is created; if it exists, its password is reset to `ADMIN_PW`. If both are empty and a user exists in SQLite, that user is used. If both are empty and no user exists, startup fails with an error that `ADMIN_USER` and `ADMIN_PW` are required
- We still want the network filter as in ALLOWED_DOMAIN for all web request, except `/api/healthz` from a loopback TCP peer, which the local healthcheck (`radio-api healthz`) needs (see docs/Architecture.md, Version and health)
	- `ALLOWED_DOMAIN` (required): `all`, or a comma-separated list of domains (their resolved IPs are allowed), IP addresses and IP ranges in CIDR notation (IPv4 and IPv6, allowed without a DNS lookup)
	- Each radio can have a list of its own in the same format (`allowed_domain`, set by its user), which counts for the XML and JSON radio routes only, on top of `ALLOWED_DOMAIN`
	- `TRUST_X_IP_PROTO` (default `false`): if `true`, the client IP is read from the `X-Real-IP` header and the scheme (http or https) from `X-Forwarded-Proto`, both set by a reverse proxy. If `false`, both headers are removed from every request: only the TCP peer address and the TLS state of the connection count, so a client cannot spoof them
- `LISTEN_ADDR` (default `:8080`): address the app listens on for HTTP
- `LISTEN_ADDR_TLS` (default `off`): address for HTTPS (e.g. `:8443`), serving the same routes; `off` turns it off. With HTTPS on, `CERT_FILE` and `KEY_FILE` (both default `self`) either are both `self` (a self-signed certificate is generated in memory on each start, never written to disk) or both PEM file paths; a mix is an error
- `LOG_FILE` (default `stdout`): request log, a file path, `stdout` or `stderr`
- `CACHE_EXPIRE` (default `1200`): cache lifetime in seconds or as a Go duration (e.g. `20m`); used for resolved domain IPs and other internal cache
- `IMAGE_CACHE` (default `off`): `off`, or a directory for the logo cache. With a directory, logos are downloaded once, converted to 256x256 PNG and served by `/api/radios/{id}/utils/image/{imageId}`; with `off`, logos stay the outside URLs (empty ones get the default image through the same route). Full build only: the minimal build (tag `minimal`) has no image processing and ignores the directory with a warning
- `UPDATE_CHECK` (default `true`): looks on GitHub for a newer release of the Go version, first a day after the start, then every three days (`internal/update`). `false` turns it off
- `LISTEN_ADDR_DNS` (default `off`): address of the DNS server for the radios (UDP and TCP, `internal/dnsserver`). Full build only: the minimal build does not import the DNS library and does not start with it. It answers the radio domains (`wifiradiofrontier.com`, `internetradiofrontier.com` and all below them) and forwards all other names. It uses `ALLOWED_DOMAIN` with the source IP; with `all`, clients outside of local networks get the radio domains only, so it is never an open resolver
	- `DNS_RADIO_ADDR` (required when on): comma-separated domains, IPv4 and IPv6 addresses of Radio-API, given for A and AAAA queries
	- `DNS_UPSTREAM` (default `8.8.8.8`): IP address (with optional port) of the resolver for all other names
	- `DNS_TIME_SERVER` (default `ntp0.fau.de`): given for `time.*` of the radio domains
	- `DNS_ENABLE_UPDATE` (default `false`): `true` gives the real addresses for `update.*` of the radio domains
- `FOOTER_HTML` (default empty): HTML added as it is to the footer of `/app/`, one value for all languages. In the INI file it is written between backticks
- Authentication (JSON API and Web UI): a login with username and password returns a token with a lifetime (`TOKEN_EXPIRE`, default `2h`, Go duration format), used as `Authorization: Bearer` in the OpenAPI. The Web UI keeps the token in an HttpOnly, SameSite=Strict cookie (not Secure, so it also works over plain HTTP) instead of JS storage, and the server accepts both. Tokens are stored hashed in SQLite, logout and admin password reset revoke them, and they are not part of the JSON dump. `POST /api/login?expire=<duration>` sets a longer or shorter lifetime (at most a year, `8760h`), for tools that manage users. `GET /api/users/{id}/tokens` lists the unexpired tokens of a user (its own or, for admins, anyone's) as `created_at` and `expires_at` only (tag `app`)
- Provide the following services via HTTP:
	- The services are divided into three "routes"
	1. JSON API: A JSON (e.g., openAPI) based API for all tasks of the system (route /api/)
		- Admin: Show all radios, users; Register and update radios, users; Delete radios, users; Export and import database dumps as JSON; 
		- User: Register and log in; List all user's radios; Claim a radio by Code from radio screen.
		- Radio: Clean and well defined api endpoints for everything the old Radio-API provides. Included edit and update calls, e.g., the ones used in POST based old `/gui`. Add radio stations, podcast, show preview, ...
	2. Web interface (route /app/):
		- The webinterface builds JS/ HTML/ CSS, it entirely uses the JSON API from 1.
		- Admin and User view, then the Radio view (1. JSON API, all three subparts)
	3. actual Radio-API (all other routes as needed)
		- Has to implement the Radio-API for XML and JSON. It keeps its own radio-dependent authentication (MAC, RID, code as in PHP), JSON API tokens are not used there 
		- An exact copy in terms of responses and routes of the old php Radio-API. The PHP code in `legacy/php/` is the source of truth, `legacy/docs` covers only part of it
		- Internally it does not call the JSON API over HTTP, but uses the internal service layer below, the same one the JSON API uses
		- It should be possible to add more radio APIs (e.g. a fourth "Radio xyz API") by writing only a new adapter on top of the service layer
- Internal service layer (`internal/service`): one Go API for all radio tasks, used by every external route
	- Routes are adapters: the JSON API (`internal/api`), the Radio XML API (`internal/radioapi/xmlapi`), the Radio JSON API (`internal/radioapi/jsonapi`), and any later one. An adapter only authenticates (token, or MAC/RID/code), parses the request, calls the service and writes its own format
	- The service holds the logic and the shared state: store access, IDs (own streams 1-999, items 1000+, Radio-Browser 32 hex digits, episodes `<podcast id>X<episode nr>`), radio ownership and merges, podcasts and episodes, playback state, Radio-Browser with its cache, play decisions (redirect, final URL, proxy)
	- It knows nothing about HTTP requests or wire formats; it gets the already authenticated user or radio and returns Go types and errors
	- Shared dependencies (store, outbound HTTP client, podcast loader, Radio-Browser client, playback tracker) are created once in `cmd/radio-api` and passed to the service, so all routes use the same caches and state
	- Logic needed by more than one adapter belongs in the service, never copied into an adapter
	- Radio views: the service returns the views of a radio (directories, lists, station and episode details) as typed values without URLs. `/api/radios/{id}/radio/...` is their main JSON form; the Radio XML and JSON adapters map the same views to their own paths and formats (see docs/Radio-Views.md)
	
- Utilities for all radios live under `/api/radios/{id}/utils/` (tag `utils`), not in the Radio-API paths. The stream route `/api/radios/{id}/utils/stream/{streamId}` and the image route `/api/radios/{id}/utils/image/{imageId}` are done, and so is the Nextcloud route (`m3u.php`, `/api/radios/{id}/utils/nextcloud/{streamId}`). They accept a token (Bearer or cookie) of the owner or an admin, or the `radio_token` of the radio as `radio_token` in the query, which must belong to the radio `{id}`. Each radio has one `radio_token`: random when it is created, renewed by unclaim (which revokes the links). The Radio-API adds it to the stream and logo links it gives, for XML and JSON radios alike, because neither sends an identity to the utilities (an XML radio adds its `mac` to its XML calls only, a JSON radio sends its header on its API calls only). `mac` and `rid` are ignored on the utilities. The stream links have no `stream.php` name any more: the radios just follow the URL they get. The logo route `/api/radios/{id}/utils/image/{imageId}` takes the same authentication as the streams, because a logo outside may carry a secret link. The image libraries (`golang.org/x/image`, `github.com/tdewolff/canvas`) are used by the full build only; the minimal build (tag `minimal`) must not import them

## Development plan
- See docs/ROADMAP.md
- Mark finished steps there and list open questions until they are answered. Keep the roadmap to one status line per finished step; record what was built and decided in docs/History.md
- Keep docs/Architecture.md and the other design notes in docs/ current with the code

## Deploy and CI
- Versions: the Go version has the tags `v0.y.z` and `v4` or higher, the PHP version (branch `master`) `v1` to `v3`. A `v0` release must never become the "latest" release on GitHub, because the PHP version reads `releases/latest` for its update check
- `.github/workflows/test.yml` runs on pull requests and pushes to `ng-golang`, `release.yml` on the tags of the Go version. See docs/Development.md, Release
- `.github/dependabot.yml` and `.github/ISSUE_TEMPLATE` are on `master` only, because GitHub reads them from the default branch
- Do not push to git or tag any commits!