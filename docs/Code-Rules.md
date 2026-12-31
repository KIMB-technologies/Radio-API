# Code rules

Rules for changing the Go code, learned in the steps so far (mostly step 13, see [History.md](History.md)). The general rules (tabs, few dependencies, no bundler, the architecture) are in [../AGENTS.md](../AGENTS.md); how the code is built is in [Architecture.md](Architecture.md). Commands are in [Development.md](Development.md).

## Tests that must stay green

- The emulator scripts (`internal/radioserver/testdata/emulator/*.emu`, run by `go test`) and the golden files (`internal/radioserver/testdata/golden`) check what the real radios get. A change that breaks them breaks the radios. Rewrite a golden file only for an intended change of the output, and say why.
- Run every check in both builds: `sh scripts/check.sh`, or `go test ./...`, `go test -tags minimal ./...`, `go vet` (both builds) and `gofmt -l internal cmd`. A new check of the CI goes into the script and into `.github/workflows/test.yml`.
- A behaviour a radio sees gets an emulator script (both radios, one `.emu` each), checked by title and position (`expect item N "Title"`), never by URL. A fixed bug gets a test that failed before the fix.
- Tests use fakes on `httptest` servers; no test reaches the internet. The emulator scripts need no Radio-Browser fake server.

## Layers

- An adapter (`internal/api`, `internal/radioapi`, `internal/radioserver`, `internal/web`) only authenticates, parses the request, calls the service or the store and writes its format. Logic that two adapters need goes into the service or into `internal/links`; never copy it.
- The service is for what a radio does. Accounts, claims, admin tasks and dumps are not radio tasks: the JSON API calls the store for them. The JSON API and the Radio-API stay separate adapters, and the three OpenAPI specs stay three files.
- Paths of view places and the stream and image links are built by `internal/links` only. Stream IDs (own streams, items, episodes, Radio-Browser UUIDs) are read by `service.ParseStreamID` only; an adapter does not parse IDs out of paths with its own regex.
- Shared dependencies (store, outbound client, loaders, tracker, texts) are made once in `cmd/radio-api` and passed in. A package does not make its own HTTP client, and does not load the texts a second time.
- Remove code that has no caller; do not keep it for later.

## Radio output

- The radios need the exact legacy output, so the legacy quirks in `internal/radioapi` stay: the paths, the sort keys, the text cleaning (`Text.Clean`), the URL cleaning (`Text.CleanURL`). The PHP code in `legacy/php` is the reference.
- The order may change, except: favorites first, unread episodes before read ones.
- The wording of the messages a radio shows may change, but they stay plain text messages. Every new text goes into both `en.ini` and `de.ini`.
- Links of this server take the scheme of the request. Outside `http://` URLs (logos) stay `http://` on HTTPS; outside `https://` URLs become `http://` for a radio on plain HTTP.

## Data and access

- Every read of stations, podcasts, finished episodes and last streams uses the content radio (`contentKey`, the merge target or the radio itself). Every write checks first that the radio uses its own items (`ownItems`).
- A user reaches a radio through `Service.UserRadio`: the owner or an admin. A radio of someone else answers like a missing one (404 or "unknown code"), so its existence is not shown.
- Store queries that take an item or category also take its radio (`WHERE id = ? AND radio_id = ?`). A category given with an item must belong to the same radio.
- A change of a radio's owner (unclaim, an admin update) goes through `releaseRadio`: merges in both directions and the allowed networks are removed, and the `radio_token` is renewed.
- Secrets come from `crypto/rand`. Login tokens are stored hashed; tokens and the `radio_token` are never part of the JSON dump.
- A schema change is a new migration at the end of `migrations.go`; a released migration is never edited. A column the dump does not carry gets its value on import too. If a migration changes what is in a dump, raise `minDumpSchema`, unless it only adds a value that may be missing; else older backups stay importable. A new foreign key gets an index. Foreign keys are off in a migration, so a `DELETE` there does not cascade.
- SQLite errors are told apart by their result code, never by the message.

## Untrusted input from outside

- Outgoing requests use the outbound client, which refuses local and reserved addresses (unless `PROXY_LOCAL_RANGE`). Only `http` and `https` URLs are fetched.
- Every body that is read whole is capped with `io.LimitReader` (feeds 10 MiB, logos 5 MiB, Radio-Browser 5 MiB, own streams list). Streams are not read whole.
- Every cache in memory has a maximum size (`cache.NewLimited`). A size in bytes only holds if the texts are copies, not parts of a larger one (`strings.Clone`).
- A new limit for the whole server goes through `limit.Server`, one for a user or radio through `limit.User`, unless a higher value harms the radios or the security (see [Architecture.md](Architecture.md#limits)).
- Never allocate a size that an outside source claims; read or fill in parts.
- A new kind of fetch uses the client with slots (`limit.Fetches`) and names its user in the context (`forRadio`, `forUser`). Only streams use the client without slots, after `StartStream`.
- A proxied answer passes only media types (`proxy.isMedia`) and carries `nosniff` and the sandbox policy. Nothing that may be HTML or a script is served from this origin.
- Images: the size is read from the header and checked before decoding (with `int64`, so 32-bit builds do not overflow), and every conversion runs in a process of its own with a memory and a time limit (`process.go`), since a small file can take endless memory. Do not decode an image of a user in the server. The image libraries are imported by the full build only (`//go:build !minimal`).
- Pages use `html/template`; scripts set text, never HTML from data.

## Specs and generated code

- A route change is spec first: change the YAML, then `go generate` in its package, then the handler. Never edit `api.gen.go` by hand.
- In YAML plain scalars (summaries), avoid `: `; use a comma or quote the text.
- Without network access, `go generate` can use the module cache: `GOPROXY=file://$HOME/.go/pkg/mod/cache/download GOSUMDB=off GOFLAGS=-mod=mod go generate ./...`.

## Comments and docs

- Exported names have a doc comment. Comments say why, and are updated with the code; a stale comment is a bug.
- With a change, update [Architecture.md](Architecture.md) (how it works now), [History.md](History.md) (what was done and decided) and one status line in [ROADMAP.md](ROADMAP.md). The README is for users only.
