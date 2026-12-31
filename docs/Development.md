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

This is the full build, which converts logos and can cache them (`IMAGE_CACHE`). For the minimal build, without image processing and Swagger UI, add the tag `minimal`:

```sh
go build -tags minimal -o radio-api ./cmd/radio-api
```

The minimal build does not convert or cache logos: its image route answers 501, and every logo links to the logo outside (or to the default image). `/api/` links to the OpenAPI specs instead of showing Swagger UI. For linux/amd64 it is about 16 MB, against about 25 MB for the full build.

The version of the build comes from the `VERSION` file of the repo, which is embedded in every build (the first line that is not empty and not a `#` comment). See [Architecture.md](Architecture.md#version-and-health).

## Run

```sh
./radio-api
```

Or without building a binary:

```sh
go run ./cmd/radio-api
```

Without `-config`, the app uses `radio-api.ini` in the current directory. If the config file does not exist, the app writes it with every key at its default, `ALLOWED_DOMAIN = all`, the admin user `gopher` and a random `ADMIN_PW`, and starts with it. The file is readable by its owner only.

Every key can also be set as an environment variable with the same name, which wins over the file. If any key is set in the environment, no file is written, since the environment is then the config. The keys are listed in [../README.md](../README.md#configuration).

The request log goes to `LOG_FILE`: a file path, `stdout` or `stderr`. The SQLite database is at `DB_FILE` (default `radio-api.db`).

HTTPS is off by default. To try it, set `LISTEN_ADDR_TLS` to e.g. `:8443` and use `curl -k https://localhost:8443/`: the self-signed certificate is new on each start, so `-k` is needed.

## Radio emulator

The emulator acts as a radio against a running server. How to use it, and its scripts, are described in [Emulator.md](Emulator.md). Run it from the source with:

```sh
go run ./cmd/radio-emulator http://127.0.0.1:8080            # XML radio, interactive view
go run ./cmd/radio-emulator https://127.0.0.1:8443 -run-test # JSON radio, automatic test
```

Or build it with `go build -o radio-emulator ./cmd/radio-emulator`.

`-run-test` runs the embedded script `internal/emulator/scripts/default.emu`. `go test` runs the scripts in `internal/emulator/testdata` (against fake radio servers) and in `internal/radioserver/testdata/emulator` (against the Radio-API as a whole); they are also good examples. The layers of the emulator are in [Architecture.md](Architecture.md#radio-emulator).

## Test, vet and format

Before a push, run the checks of the CI on the working tree. This takes about a minute:

```sh
sh scripts/check.sh
```

It checks the format, `go.mod` and `go.sum`, and the generated code, and runs vet and the tests of both builds and the tests with the race detector. It goes on after a failure and shows the output of each failed check. If the generated code was out of date, the script has updated it: commit it with the spec. The CI also builds for all platforms and starts the Docker images; see [Cross-compile](#cross-compile) and [Docker image](#docker-image).

To run single steps:

```sh
go test -count=1 ./...
go vet ./...
gofmt -l .
```

`gofmt -l .` must print nothing. The minimal build (tag `minimal`, see [Build](#build)) has its own tests, which run the image code only when it is part of the build. Run them too:

```sh
go test -count=1 -tags minimal ./...
go vet -tags minimal ./...
```

The tests that work in parallel (many radios at the same time) also run with the race detector:

```sh
go test -race -count=1 ./internal/api ./internal/radioserver ./internal/dnsserver ./internal/media/...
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

This writes two variants for linux/amd64, linux/arm64, linux/arm/7, linux/arm/6, darwin/arm64 and windows/amd64 to `dist/`: `radio-api-full-<os>-<arch>` (with image processing and Swagger UI) and `radio-api-minimal-<os>-<arch>` (tag `minimal`, without them). It also builds the emulator as `radio-emulator-<os>-<arch>` for linux/amd64, darwin/arm64 and windows/amd64. The builds are static (`CGO_ENABLED=0`). Edit the lists `targets` and `emulator_targets` in `scripts/build.sh` to add platforms; `OUT_DIR` sets another output directory. For a single target:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o radio-api-linux-amd64 ./cmd/radio-api
```

## Higher limits for big servers

The app has fixed limits, e.g., 30 outgoing fetches at once for all users (the table is in [Architecture.md](Architecture.md#limits)). They suit a normal server, and the releases use them. For a big server, two factors can be set when the app is compiled, whole numbers from 1 (the default) to 100:

- `SERVER_LIMIT_FACTOR`: limits for the whole server, such as fetches and logo conversions at once, DNS queries at once, and the sizes of the caches. With 2, the app runs 60 fetches and 4 logo conversions at once. It then also needs more memory: up to 256 MB for each conversion, and 64 MiB times the factor for cached feeds.
- `USER_LIMIT_FACTOR`: limits for one user or radio, such as streams and fetches at once, stations and podcasts, and heard episodes.

```sh
SERVER_LIMIT_FACTOR=2 USER_LIMIT_FACTOR=1 sh scripts/build.sh
```

The Docker image packs these binaries, so build it afterwards as below. For a single binary, set the variables with the linker:

```sh
limits=kimb-technologies.eu/radio-api/internal/utils/limit
go build -ldflags "-X $limits.serverLimitFactor=2 -X $limits.userLimitFactor=1" -o radio-api ./cmd/radio-api
```

The linker ignores a mistyped name without an error. So check the log: with a factor above 1, the app writes `this build has higher limits` at the start. A value that is not allowed stops the app at the start.

A user factor of 6 or more lets one user take all 30 fetches of the server, so raise the server factor with it. If a radio is exported from an app with a higher user factor, an app with a lower one skips the stations above its limit in the import, with a warning.

## Docker image

The image packs the binaries of `dist/`, so build them first. `VARIANT` is `full` or `minimal`:

```sh
sh scripts/build.sh
docker build --build-arg VARIANT=full -t radio-api .

# just http
docker run --rm -p 80:80 -e ALLOWED_DOMAIN=all -e ADMIN_USER=admin -e ADMIN_PW=test1234 radio-api
#   with https
docker run --rm -p 80:80 -e ALLOWED_DOMAIN=all -e ADMIN_USER=admin -e ADMIN_PW=test1234 \
  -p 443:443 -e LISTEN_ADDR_TLS=:443 radio-api
#   with dns (non default port)
docker run --rm -p 80:80 -e ALLOWED_DOMAIN=all -e ADMIN_USER=admin -e ADMIN_PW=test1234 \
  -p "5300:53/udp" -p "5300:53/tcp" -e LISTEN_ADDR_DNS=:53 -e DNS_RADIO_ADDR=127.0.0.1 \
  radio-api
# e.g., -> 'dig hama.wifiradiofrontier.com -p 5300 @127.0.0.1'
```

## Release

1. Set `VERSION` to the new version, e.g. `v0.1.0`, and commit it on `ng-golang`.
2. Tag this commit with the same version and push the branch and the tag: `git tag v0.1.0 && git push GH ng-golang v0.1.0`.

`.github/workflows/release.yml` then checks that the tag is the version in `VERSION`, runs the tests (`test.yml`), builds the binaries, pushes the Docker images to `kimbtechnologies/radio_api_go` (`latest`, `0.1.0`, `latest-minimal`, `0.1.0-minimal`) and at last creates the GitHub release with the binaries and `SHA256SUMS`. It needs the repository secrets `DOCKER_USERNAME` and `DOCKER_TOKEN`.

The Go version uses the tags `v0.y.z` and `v4` or higher, the PHP version (branch `master`) `v1` to `v3`. The workflow marks a `v0` release as a prerelease that is not the latest release: installed PHP versions ask GitHub for the latest release, and would otherwise no longer see their own updates. Do not change this by hand on GitHub. A release from `v4` on becomes the latest one, which tells the PHP users to move.

## Update the dependencies

Dependabot opens pull requests for the Go modules, the actions (pinned by commit hash in the workflows, with the version as a comment) and the base image of the Dockerfile against `ng-golang`. Its config is on `master`, because GitHub reads it only there. Its security alerts cover only the default branch, so run `govulncheck` by hand. To update by hand:

```sh
# check for vulnerabilities (go install golang.org/x/vuln/cmd/govulncheck@latest)
govulncheck ./...

# list all packages that have updates
go list -m -u all

# get all the updates
go get -u all
#	clean the dependencies up
go mod tidy

# test (the emulator scripts are part of the tests)
sh scripts/check.sh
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
- `internal/radioid/`: the form of a MAC and an R-ID, shared by the server and the emulator
- `internal/access/`: network filters for `ALLOWED_DOMAIN` and the allowed networks of a radio
- `internal/dnsserver/`: DNS server for the radios (`LISTEN_ADDR_DNS`)
- `internal/media/`: the media sources, and what is done with their audio and images:
  - `internal/media/play.go` (package `media`): the answer of a play request, streamed or redirected
  - `internal/media/podcast/`: RSS, Atom and Nextcloud feed loading
  - `internal/media/browser/`: Radio-Browser client
  - `internal/media/images/`: logo cache and conversion (the `minimal` build converts nothing)
  - `internal/media/music/`: Nextcloud stations: the MP3 and AAC layout, the shuffled sessions and the joined stream (standard library only)
  - `internal/media/ownstreams/`: the list of own streams (`STREAM_JSON`)
  - `internal/media/proxy/`: stream and final-URL proxying, playlists, HLS
- `internal/utils/`: small helpers that know nothing of radios:
  - `internal/utils/auth/`: password hashing (PBKDF2) and tokens
  - `internal/utils/outbound/`: outgoing HTTP client with the local address block (`PROXY_LOCAL_RANGE`)
  - `internal/utils/cache/`: internal cache with expiry
  - `internal/utils/limit/`: limits for outgoing fetches and streams, and the limit factors of the build
  - `internal/utils/natural/`: natural (case-insensitive) sort order
  - `internal/utils/phpurl/`: PHP's `rawurlencode`, for the legacy paths
- `internal/update/`: the update check, which reads the releases on GitHub
- `internal/config/`: INI and environment config, and writing the default `radio-api.ini`
- `internal/server/`: HTTP routing and request logging
- `internal/store/`: SQLite storage, JSON export and import
- `cmd/radio-emulator/`, `internal/emulator/`: the radio emulator (see [Emulator.md](Emulator.md))
- `scripts/build.sh`: cross-compilation into `dist/`
- `scripts/check.sh`: the checks to run before a push
- `Dockerfile`, `.github/workflows/`: the Docker image, the tests and the release
- `docs/`: documentation
