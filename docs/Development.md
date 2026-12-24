# Development

For people who work on the code. The user-facing information is in [../README.md](../README.md). Rules for AI agents are in [../AGENTS.md](../AGENTS.md), the plan in [ROADMAP.md](ROADMAP.md), and the design in [Architecture.md](Architecture.md).

## Requirements

- Go 1.27.5 (see `go.mod`)
- Git
- A POSIX shell for `scripts/build.sh`
- Internet access for the first build (module download) and for `go generate` (fetches `oapi-codegen`)
- Optional: PHP, only for the legacy reference server

No C compiler is needed. The SQLite driver `modernc.org/sqlite` is pure Go, so builds use `CGO_ENABLED=0`.

## Build

From the repo root:

```sh
go build -o radio-api ./cmd/radio-api
```

The version of the build comes from the `VERSION` file of the repo, which is embedded in every build (the first line that is not empty and not a `#` comment). See [Architecture.md](Architecture.md#version-and-health).

## Run

On the first start without a config file, the app writes `radio-api.ini` (or the `-config` path) with all keys at their defaults, the admin user `gopher` and a random `ADMIN_PW`. Nothing is written if a setting is given in the environment. Set `ALLOWED_DOMAIN` in the file (it is written as `all`), or copy and adjust a `config.ini` yourself. The keys are listed in [../README.md](../README.md).

```sh
./radio-api 
```

Or without building a binary:

```sh
go run ./cmd/radio-api
```

The request log goes to `LOG_FILE`: a file path, `stdout` or `stderr`. The SQLite database is at `DB_FILE` (default `radio-api.db`).

## Radio emulator

`cmd/radio-emulator` acts as a radio against a running server, to test a setup or the API itself:

```sh
go run ./cmd/radio-emulator http://127.0.0.1:8080 -run-test -v
go run ./cmd/radio-emulator https://127.0.0.1:8443 -run-test   # the JSON radio, certificates are not checked
go run ./cmd/radio-emulator 192.168.1.1 -run-test
```

The first argument is the server: `http://` for the XML radio, `https://` for the JSON radio, or a bare IP for a DNS server (with `-radio xml|json`, XML by default). The flags can come before or after it (`-h` lists them). In a terminal the interactive view opens; `-run-test` prints the walk as text instead. The identity of the emulator is kept in the user config directory. See [History.md](History.md) for the checks and [Architecture.md](Architecture.md#radio-emulator) for its layers.

Before anything is sent, the emulator checks whether the radio's names reach the real Silicon Frontier servers. For the radio's own names (`wifiradiofrontier.com`), it asks the target's resolver (your DNS server, the URL's IP, or the system) and 8.8.8.8. Any other name, such as a server of your own domain, is never the real server and is not checked. If the address is public and the same, it asks `Do you really want to run against the real server? [y/N]`. Without a terminal it stops, and `-allow-real` runs it anyway. A DNS server on your own network (such as a router) usually gives the real addresses, so `192.168.1.1` in the example above is the case the check is for. Only DNS queries are sent for the check. If 8.8.8.8 cannot be asked, the emulator says so and goes on.

### Emulator scripts

A script is a text file with one command per line. It drives the emulator the way a user does and checks what the radio shows. `-run-test` runs the built-in default script (`internal/emulator/scripts/default.emu`, a `walk`); `-script file` runs your own:

```sh
go run ./cmd/radio-emulator https://127.0.0.1:8443 -script my-test.emu
```

```
# comments start with #
start                       the start page (walk starts by itself)
walk                        the default walk
open "Radio"                the item with this title in the current view
open 3                      the third item (from 1)
open first station          the first dir, station, episode or play (station or episode)
back                        from a station to its list (no request), else to the previous list
refresh                     the current list again
expect no errors            no error in the view, its stream or its logo
expect no warnings         no error and no warning
expect listing | detail
expect title "Start"
expect item "Radio"
expect item 2 "Jazz"        the second item (from 1) has this title
expect items 3
expect previous | expect no previous
expect stream "audio/mpeg"
```

The script names items by title or position, never by URL, so the same script runs for the XML and the JSON radio. Titles of unread episodes start with `*` (`open "*Episode A"`). A script with a wrong line does not run: the error names the lines. A failed step skips the checks after it until the next step. Examples are in `internal/emulator/testdata` (fake radios) and `internal/radioserver/testdata/emulator` (the Radio-API as a whole, run by `go test`).

## Test, vet and format

```sh
go test -count=1 ./...
go vet ./...
gofmt -l .
```

`gofmt -l .` must print nothing. The minimal build (tag `minimal`, see [../README.md](../README.md)) has its own tests, which run the image code only when it is part of the build. Run them too:

```sh
go test -count=1 -tags minimal ./...
go vet -tags minimal ./...
```

The golden files in `internal/radioserver/testdata/golden` hold the output of the legacy PHP app. Rewrite them only for an intended change of that output:

```sh
go test ./internal/radioserver -run Golden -update
```

To compare the Go app with the PHP app request by request, see [Legacy-Comparison.md](Legacy-Comparison.md).

## Cross-compile

```sh
sh scripts/build.sh
```

This writes two variants for linux/amd64, linux/arm64, linux/arm/7, linux/arm/6, darwin/arm64 and windows/amd64 to `dist/`: `radio-api-full-<os>-<arch>` (with image processing and Swagger UI) and `radio-api-minimal-<os>-<arch>` (tag `minimal`, without them). The builds are static (`CGO_ENABLED=0`). Edit the `targets` list in `scripts/build.sh` to add platforms; `OUT_DIR` sets another output directory. For a single target:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o radio-api-linux-amd64 ./cmd/radio-api
```

## Docker image

The image packs the binaries of `dist/`, so build them first. `VARIANT` is `full` or `minimal`:

```sh
sh scripts/build.sh
docker build --build-arg VARIANT=full -t radio-api .
docker run --rm -p 8080:80 -e ALLOWED_DOMAIN=all -e ADMIN_USER=admin -e ADMIN_PW=test1234 radio-api
```

## Release

1. Set `VERSION` to the new version, e.g. `v0.1.0`, and commit it on `ng-golang`.
2. Tag this commit with the same version and push the branch and the tag: `git tag v0.1.0 && git push GH ng-golang v0.1.0`.

`.github/workflows/release.yml` then checks that the tag is the version in `VERSION`, runs the tests (`test.yml`), builds the binaries, pushes the Docker images to `kimbtechnologies/radio_api_go` (`latest`, `0.1.0`, `latest-minimal`, `0.1.0-minimal`) and at last creates the GitHub release with the binaries and `SHA256SUMS`. It needs the repository secrets `DOCKER_USERNAME` and `DOCKER_TOKEN`.

The Go version uses the tags `v0.y.z` and `v4` or higher, the PHP version (branch `master`) `v1` to `v3`. The workflow marks a `v0` release as a prerelease that is not the latest release: installed PHP versions ask GitHub for the latest release, and would otherwise no longer see their own updates. Do not change this by hand on GitHub. A release from `v4` on becomes the latest one, which tells the PHP users to move.

## Update the dependencies

Dependabot opens pull requests for the Go modules, the actions and the base image of the Dockerfile against `ng-golang`. Its config is on `master`, because GitHub reads it only there. Its security alerts cover only the default branch, so run `govulncheck` by hand. To update by hand:

```sh
# check for vulnerabilities
govulncheck ./... 

# list all packages that have updates
go list -m -u all

# get all the updates
go get -u all 
# 	clean the dependencies up
go mod tidy

# test
go test -count=1 ./...
#	.. see all tests above; vet, gofmt, ... (emulator is run by test)
```

## Change the APIs

Each API is spec-first. After editing a spec, regenerate its Go types and server interface, and commit the spec and the generated file together. Do not edit an `api.gen.go` by hand. The specs are embedded and served by the app. Do not change `info.version` in them: it is a placeholder, and the app serves the specs with its own version from `VERSION`. A release that breaks clients of an API says so in its release notes.

| Spec | Generate |
| --- | --- |
| `internal/api/openapi.yaml` (JSON API) | `go generate ./internal/api/` |
| `internal/radioapi/xmlapi/radio-xml.yaml` (Radio-API, XML) | `go generate ./internal/radioapi/xmlapi/` |
| `internal/radioapi/jsonapi/radio-json.yaml` (Radio-API, JSON) | `go generate ./internal/radioapi/jsonapi/` |

When a route changes, change its spec and [Radio-Routes.md](Radio-Routes.md) with it, then `go generate`. The search of the XML radio on any path that ends in `Search.asp`, and the start page for unknown paths, are in `api.go`, not in the spec.

The docs page at `/api/` is embedded from `internal/api/docs/`: Swagger UI (`index.html`) in the full build, a plain page with links to the three specs (`index-minimal.html`) in the minimal build.

## Web UI

The UI is in `internal/web/`: Go templates, `static/app.css` and ES modules in `static/` (`app.js` starts, `common.js` is shared, one file per page; no bundler). The JavaScript only calls the JSON API. Texts are in `internal/i18n/locales/`, one INI file per language. `en.ini` is the reference, and every language needs the same keys; the tests in `internal/web` check the template keys.

## Legacy PHP reference

The PHP version is the reference for the Radio-API routes. It was in `legacy/` and is removed from this branch; commit `39bc971` is the last one with it, including its sample data. Check it out next to the repo and run it there:

```sh
git worktree add ../Radio-API-legacy 39bc971
cd ../Radio-API-legacy
php -S localhost:8080 -t ./legacy/php/ ./legacy/utils/router.php
```

It stores its data in `legacy/php/data/`, which changes when you use it, so git can show or undo the changes. Run the apps directly, not in Docker.

The Go app also listens on `:8080` by default. To run both, set `LISTEN_ADDR` to another port, e.g. `:8081`.

HTTPS is off by default. To try it, set `LISTEN_ADDR_TLS` to e.g. `:8443` and use `curl -k https://localhost:8443/`: the self-signed certificate is new on each start, so `-k` is needed.

## Layout

- `cmd/radio-api/`: entry point, config loading, and the creation of the shared dependencies
- `internal/service/`: all radio tasks (views, items, categories, podcasts, listening state in `playback.go`, Radio-Browser), without HTTP
- `internal/api/`: JSON API adapter, OpenAPI spec, generated code, Swagger UI, and the utilities of the radios (`utils.go`: the stream route)
- `internal/links/`: the paths of the view places and the stream and image links, used by the JSON views and the Radio-API
- `internal/radioapi/`: the Radio-API protocol core (pages, texts, legacy messages)
- `internal/radioapi/xmlapi/`, `internal/radioapi/jsonapi/`: the two Radio-API protocols (spec, generated code, handler, writer)
- `internal/radioserver/`: the Radio-API routes: login stub, radio identity, golden tests
- `internal/web/`: Web UI under `/app/`
- `internal/i18n/`: UI texts, one INI file per language in `locales/`
- `internal/access/`: network filter for `ALLOWED_DOMAIN`
- `internal/media/`: the media sources, and what is done with their audio and images:
  - `internal/media/play.go` (package `media`): the answer of a play request, streamed, resolved or redirected
  - `internal/media/podcast/`: RSS, Atom and Nextcloud feed loading
  - `internal/media/browser/`: Radio-Browser client
  - `internal/media/images/`: logo cache and conversion (the `minimal` build converts nothing)
  - `internal/media/music/`: Nextcloud stations: the MP3 and AAC layout, the shuffled sessions and the joined stream (standard library only)
  - `internal/media/ownstreams/`: the list of own streams (`STREAM_JSON`)
  - `internal/media/proxy/`: stream and final-URL proxying
- `internal/utils/`: small helpers that know nothing of radios:
  - `internal/utils/auth/`: password hashing (PBKDF2) and tokens
  - `internal/utils/outbound/`: outgoing HTTP client with the local address block (`PROXY_LOCAL_RANGE`)
  - `internal/utils/cache/`: internal cache with expiry
  - `internal/utils/natural/`: natural (case-insensitive) sort order
  - `internal/utils/phpurl/`: PHP's `rawurlencode`, for the legacy paths
- `internal/update/`: the update check, which reads the releases on GitHub
- `internal/config/`: INI and environment config, and writing the default `radio-api.ini`
- `internal/server/`: HTTP routing and request logging
- `internal/store/`: SQLite storage, JSON export and import
- `cmd/radio-emulator/`, `internal/emulator/`: the radio emulator (see the Radio emulator section of Architecture.md)
- `scripts/build.sh`: cross-compilation into `dist/`
- `Dockerfile`, `.github/workflows/`: the Docker image, the tests and the release
- `docs/`: documentation
