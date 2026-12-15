# Development plan for the GO rewrite

Steps run in order. Mark a step `[x]` when done.

1. [x] Check the documents, especially AGENTS.md and ROADMAP.md. Refine them, clarify open questions, add missing steps.
2. [x] Set up the repo
	- `go mod init github.com/KIMB-technologies/Radio-API`, Go toolchain only (no Makefile unless needed)
	- Source layout: `cmd/radio-api/` for the entry point, `internal/` for packages
	- INI config via `gopkg.in/ini.v1`, `.gitignore` entries for built binaries
	- Cross-build script for the target platforms with `CGO_ENABLED=0`
	- Docker and CI come later (step 9)
3. [x] Web server layout and config
	- Route groups `/api/`, `/app/` and the Radio-API routes, placeholder handlers first
	- Config from INI file and environment, keys without `CONF_` prefix (e.g. `ALLOWED_DOMAIN`, `CACHE_EXPIRE`)
	- Network filter middleware for all web requests (`ALLOWED_DOMAIN`)
	- Logging to a log directory (`LOG_DIR`)
	- Internal cache with expiry (`CACHE_EXPIRE`) replaces Redis and the file cache
	- No cron job: the UnRead and RadioBrowser data from `legacy/utils/cron.php` is stored in SQLite instead of JSON dumps
4. [ ] SQLite database
	- Schema for users, radios (including MAC, RID and claim code as used by the legacy PHP app), podcasts and stations
	- Versioned migrations
	- JSON export and import, keeping the requirements for im/export in mind
	- Pure cache tables (e.g. RadioBrowser API responses) are excluded from the dump; tokens are excluded too
	- Tables for UnRead (per-user podcast episode state) and RadioBrowser station data
	- Tests for the schema and an export/import round trip
5. [ ] JSON API (`/api/`), user and admin part
	- Admin: list and edit radios and users, delete, export and import
	- User: register, log in, list own radios, claim a radio by code
	- Authentication: login with username and password issues a token with a lifetime (`TOKEN_EXPIRE`, default `2h`), stored hashed; logout revokes it (rules in AGENTS.md)
	- Initial admin from `ADMIN_USER` and `ADMIN_PW`, rules in AGENTS.md
	- OpenAPI spec-first: write `openapi.yaml`, generate types and the server interface with `oapi-codegen`, embed and serve the spec
	- Tests for each endpoint
6. [ ] Web interface (`/app/`), user and admin views
	- Go HTML templates with clean HTML, CSS and JS that only use the JSON API
	- German and English texts as one INI file per language, read through the i18n function (see AGENTS.md)
	- Token kept in an HttpOnly cookie after login (see AGENTS.md)
7. [ ] Radio parts in JSON API and web interface
	- Radio endpoints for stations, podcasts, show preview, and the edit and update calls of the old `/gui` POST routes
	- Radio view in the web interface
8. [ ] Radio-API compatibility (`/` routes, XML and JSON)
	- Exact responses and routes of the PHP API; keeps its own radio authentication (MAC, RID, code)
	- Translation layer between the Radio-specific parts and the Radio part of the JSON API
	- Verify by sending the same requests to the Go app and the legacy PHP server (`localhost:8080`) and comparing responses
9. [ ] Release preparation (after 8)
	- Update `Readme.md` and `VERSION` for the new version
	- Docker image and CI workflow in `.github`

## Open questions
- None