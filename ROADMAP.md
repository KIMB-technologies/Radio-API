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
4. [x] SQLite database
	- Versioned migrations via `PRAGMA user_version`; migration 1 is unreleased and was rewritten in place
	- Tables: `users`, `tokens`, `radios` (`user_id`, `r_id`, `mac`, `code`, `own_state`), `radio_merges`, `categories` (with `favorite`), `items`, `finished_episodes`, `last_streams`, `radio_browser_known`
	- `items` holds stations and podcasts (`kind`), with ids from 1000 (`AUTOINCREMENT`); ids 1-999 are own streams, kept server-wide in memory, not in SQL
	- `last_streams` refers to a local item (`item_id`) or a Radio-Browser station (`browser_uuid`); each has its own foreign key with `ON DELETE CASCADE`
	- Booleans are `BOOLEAN` with `CHECK (col IN (0, 1))`; all columns are snake_case
	- Merges are radio to radio (`radio_merges`); stations and podcasts always come from the merge target; `finished_episodes` and `last_streams` use the target id unless `own_state` is set
	- A user manages many radios (`radios.user_id`); a radio has one user, `NULL` if unclaimed; deleting the user deletes the radio
	- Deleting a radio deletes its items, categories, finished episodes and last streams, since they may hold private links
	- `radio_browser_known` is not a pure cache: rows are kept, refetched when `fetched_at` is older than `CACHE_EXPIRE`; a row is removed only when the table grows too big, and its `last_streams` rows go with it
	- JSON export and import (`format_version` 1); tokens are excluded from the dump, `radio_browser_known` is included because `last_streams` refers to it
	- Deleting a merge target unmerges the radios that use it; they fall back to their own stations and podcasts. The GUI must warn before this
	- Tests for the schema, foreign keys, cascades, and an export/import round trip
5. [x] JSON API (`/api/`), user and admin part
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