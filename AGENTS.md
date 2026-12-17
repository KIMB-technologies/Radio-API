## General

This is a GoLang rewrite of the Radio-API by KIMB-technologies, https://kimb-technologies.eu/radio-api.
The rewrite lives in the `ng-golang` branch and only in this branch. Do not change branches or commits outside of it.

## Tech decisions
- Go module: `kimb-technologies.eu/radio-api`
- SQLite driver: `modernc.org/sqlite` (pure Go, no cgo, so cross-compiling needs no C toolchain)
- INI parser: `gopkg.in/ini.v1` (used for config and translations)
- OpenAPI: spec-first. A hand-written `openapi.yaml` covers only the JSON API (`/api/`), not the Radio-API routes. Go types and the server interface are generated with `oapi-codegen`, the spec is embedded and served by the app
- Go toolchain: 1.27.5 (see `go.mod`), newest release at the time of the bump
- Password hashing: `crypto/pbkdf2` (standard library, Go 1.24+)

## Folder Layout
- `.github`: Deployment and CI
- `legacy`: The older PHP based version of Radio-API. This is there to provide a reference for you. You can run and work with it using the built-in PHP server and the `legacy/utils/router.php` file:
	- In the repo root: `php -S localhost:8080 -t ./legacy/php/ ./legacy/utils/router.php`
		- Will run at: http://localhost:8080/
		- You can use the GUI-Code: `ZdsY0` for the GUI at http://localhost:8080/gui/
		- The MAC is: `aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`
		- The RID is: `NAJJG59PI2T0K1L7L5Y8`
		- It stores the data in `legacy/php/data/` -> You will see data changes if you do something in the interface, API. We can use git to undo changes.
	- Do not use Docker to run it locally!
	- In the folder `legacy/docs` a copy of the API-Docs from the repo https://github.com/kimbtech/WiFi-RadioAPI is available
- `.gitignore`
- `AGENTS.md`
- `LICENSE`: Keep GPLv3
- `Readme.md`: Update incrementally to match the new version, but keep the top note about the rewrite and the link to the main version 
- `VERSION`: Used by the CI in `.github`

## Coding rules
- Use tabs for indentation
- Try to use as few packages/ external libraries as possible. Stick with standard library if possible. You may use relevant and big external packages if you need them for extensive tasks in multiple locations. Not one big library for something that can be solved with 50 lines and standard packages.
- Do not use big JS/ HTML/ CSS based bundling frameworks like webpack. Build on Go HTML templates and clean HTML, CSS, JS files. You can use small libraries like jQuery or Bootstrap. The files will be bundled into the go binary as single-fat-binary.
- We need the ability to compile this repo into single-fat-binaries for many different platforms (cross-compile). We will also embed those into Docker images.

## New Architecture
- Use a SQLite database for data storage. It should have a JSON import and export function. No redis or external cache, use internal caching in the go app or database tables (if pure cache, do not include in JSON dump)
- Stay with two languages, German and English as currently. Make it easily translatable into more languages. Translations are one INI file per language (e.g. `de.ini`, `en.ini`), embedded in the binary and read through an i18n function
- Relevant configuration shall be in an INI file or read from environment (e.g, values from PHP API, database file name, initial admin user credentials). Keys have no `CONF_` prefix, and INI and environment use the same names, e.g. `ALLOWED_DOMAIN`
- Initial admin: `ADMIN_USER` and `ADMIN_PW` (INI or environment). If the user does not exist, it is created; if it exists, its password is reset to `ADMIN_PW`. If both are empty and a user exists in SQLite, that user is used. If both are empty and no user exists, startup fails with an error that `ADMIN_USER` and `ADMIN_PW` are required
- We still want the network filter as in ALLOWED_DOMAIN for all web request
	- `ALLOWED_DOMAIN` (required): `all`, or a comma-separated list of domains whose resolved IPs are allowed
	- `TRUST_X_IP_PROTO` (default `false`): if `true`, the client IP is read from the `X-Real-IP` header and the scheme (http or https) from `X-Forwarded-Proto`, both set by a reverse proxy. If `false`, both headers are removed from every request: only the TCP peer address and the TLS state of the connection count, so a client cannot spoof them
- `LISTEN_ADDR` (default `:8080`): address the app listens on
- `LOG_DIR` (default `logs`): directory for `requests.log`
- `CACHE_EXPIRE` (default `1200`): cache lifetime in seconds or as a Go duration (e.g. `20m`); used for resolved domain IPs and other internal cache- Authentication (JSON API and Web UI): a login with username and password returns a token with a lifetime (`TOKEN_EXPIRE`, default `2h`, Go duration format), used as `Authorization: Bearer` in the OpenAPI. The Web UI keeps the token in an HttpOnly, Secure, SameSite=Strict cookie instead of JS storage, and the server accepts both. Tokens are stored hashed in SQLite, logout and admin password reset revoke them, and they are not part of the JSON dump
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
		- Internally it should be abstract and route to the newer 1. JSON-API `Radio:` part above
		- It should be possible to add more translation layers between Radio-specific parts and the more general Radio part of "1. JSON API" 
	
## Development plan
- See ROADMAP.md
- Mark finished steps there and list open questions until they are answered

## Deploy and CI
- The docker build and other .github files will be updated later.
- Do not push to git or tag any commits!