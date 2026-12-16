# Development

This guide covers building, running and testing the Go rewrite (branch `ng-golang`). Project rules are in [AGENTS.md](AGENTS.md), the plan is in [ROADMAP.md](ROADMAP.md).

## Requirements

- Go 1.27.5 (see `go.mod`)
- Git
- A POSIX shell for `scripts/build.sh`
- Internet access for the first build (module download) and for `go generate` (fetches `oapi-codegen`)
- Optional: PHP, only to run the legacy reference server in `legacy/`

No C compiler is needed. The SQLite driver `modernc.org/sqlite` is pure Go, so builds use `CGO_ENABLED=0`.

## Build

From the repo root:

```sh
go build -o radio-api ./cmd/radio-api
```

## Run

Without a config file, the app writes `radio-api.ini` (or the `-config` path) on the first start, with all keys at their defaults, the admin user `gopher` and a random `ADMIN_PW`. Nothing is written if a setting is given in the environment. Set `ALLOWED_DOMAIN` in it (it is written as `all`), or copy and adjust a `config.ini` yourself (at least `ALLOWED_DOMAIN`, and `ADMIN_USER` and `ADMIN_PW` on first start), then:

```sh
./radio-api -config config.ini
```

Or without building a binary:

```sh
go run ./cmd/radio-api -config config.ini
```

The app creates `logs/requests.log` and the SQLite file (`DB_FILE`) on start. The default config path is `radio-api.ini` if `-config` is not given.

## Test, vet and format

```sh
go test -count=1 ./...
go vet ./...
gofmt -l .
```

`gofmt -l .` must print nothing.

## Cross-compile

```sh
sh scripts/build.sh
```

This writes binaries to `dist/` for linux/amd64, linux/arm64, linux/armv7, darwin/arm64 and windows/amd64. The builds are static and use `CGO_ENABLED=0`. Edit the `targets` list in `scripts/build.sh` to add platforms. For a single target:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o radio-api-linux-amd64 ./cmd/radio-api
```

## Change the JSON API

The spec `internal/api/openapi.yaml` is the source of truth. After editing it, regenerate the Go types and server interface:

```sh
go generate ./internal/api/
```

Do not edit `internal/api/api.gen.go` by hand. Commit the spec and the generated file together.

## API docs (RapiDoc)

The preview at `/api/` loads `internal/api/docs/rapidoc-min.js`, RapiDoc 15.0.0 (MIT), which is embedded in the binary. To update it, download the new `dist/rapidoc-min.js` and its `.LICENSE.txt` from unpkg into `internal/api/docs/`, and update the version noted here.

## Legacy PHP reference

The PHP version in `legacy/` is the reference for the Radio-API routes. From the repo root:

```sh
php -S localhost:8080 -t ./legacy/php/ ./legacy/utils/router.php
```

The Go app also listens on `:8080` by default. To run both, set `LISTEN_ADDR` to another port, e.g. `:8081`, in `config.ini` or the environment. Run the apps directly, not in Docker.

## Layout

- `cmd/radio-api/`: entry point, config loading and wiring
- `internal/api/`: JSON API handlers, OpenAPI spec and generated code
- `internal/api/docs/`: RapiDoc page and its embedded script
- `internal/web/`: Web UI under `/app/`: Go templates, `static/app.js` and `static/app.css` (the JS only calls the JSON API)
- `internal/i18n/`: UI texts, one INI file per language in `locales/` (`en.ini` is the reference; all languages need the same keys)
- `internal/auth/`: password hashing (PBKDF2) and tokens
- `internal/access/`: network filter for `ALLOWED_DOMAIN`
- `internal/outbound/`: outgoing requests with the local address block (`PROXY_LOCAL_RANGE`)
- `internal/podcast/`: RSS, Atom and Nextcloud feed loading
- `internal/proxy/`: stream and final-URL proxying for `proxy` and `final_url` items
- `internal/config/`: INI and environment config, and writing the default `radio-api.ini` on first start
- `internal/server/`: HTTP routing and request logging
- `internal/store/`: SQLite storage and JSON export and import
- `internal/cache/`: internal cache with expiry
- `legacy/`: PHP reference implementation and API docs
- `scripts/build.sh`: cross-compilation into `dist/`
