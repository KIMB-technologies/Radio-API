# Legacy comparison

How to check the Go app against the PHP app in `legacy/php/`, which is the source of truth for the Radio-API. Use it after a change to the Radio-API, the Radio views or the stream code. The expected differences are listed [at the end](#expected-differences).

There are two kinds of check:

- **Golden tests** (`go test ./internal/radioserver`): the Go handler runs in-process against fake feeds and a fake Radio-Browser, and each response is compared with a file in `internal/radioserver/testdata/golden/` (97 files, XML and JSON). They run with `go test`. They change only when the legacy output is meant to change: `go test ./internal/radioserver -run Golden -update`.
- **Live comparison** (this document): the same requests go to the PHP app and to the Go app, and the answers are compared by hand or with a diff.

## Setup

1. The PHP app. `legacy/` is removed from this branch, so check out the last commit that has it; all `legacy/` paths below are in that directory:

   ```sh
   git worktree add ../Radio-API-legacy 39bc971
   cd ../Radio-API-legacy
   php -S localhost:8080 -t ./legacy/php/ ./legacy/utils/router.php
   ```

   Its GUI is at http://localhost:8080/gui/ with the GUI code `ZdsY0`.

2. The Go app on another port, with its own database and log, for example in a scratch config:

   ```ini
   ALLOWED_DOMAIN = all
   LISTEN_ADDR = :8081
   DB_FILE = /path/to/scratch/compare.db
   LOG_FILE = /path/to/scratch/compare.log
   ADMIN_USER = gopher
   ADMIN_PW = a-test-password
   ```

   ```sh
   go run ./cmd/radio-api -config /path/to/scratch/compare.ini
   ```

3. The same content on both sides:
   - The JSON radio has RID `NAJJG59PI2T0K1L7L5Y8` (the RID of legacy radio 1). It owns one station (ID `1000` on the Go side) and one podcast (ID `1001`, legacy `3000`). Both use a local feed, so the feed is the same file on both sides.
   - The XML radio has MAC `aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`. It is claimed by the same user and merged into the JSON radio, so both protocols show the same content.
   - A radio has a MAC or a RID, not both, so one radio cannot answer both protocols. The merge is what connects them.

   Create this in the Go app through the JSON API (claim by code, add the items, merge), not by editing the database.

4. Reset before every run. The legacy listening state is the cache file `legacy/php/data/cache/unread_podcasts.1`, and a run that plays episodes changes it. Delete that file: the cache folder is not tracked by git. The JSON files in `legacy/php/data/` are tracked, so `git checkout -- legacy/php/data/*.json` restores them if a run changed them. On the Go side, start with a fresh `DB_FILE`.

## Requests

The XML radio starts with its MAC in the query. The legacy start page is `/`, the Go one is `/xml` (see [Radio-Routes.md](Radio-Routes.md)):

```sh
curl -s "http://localhost:8080/?mac=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
curl -s "http://localhost:8081/xml?mac=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
```

The JSON radio sends its RID in the `Authorization` header. The golden test (`internal/radioserver/golden_test.go`) lists the requests of each protocol with their paths on the Go side. Since step 12 the paths differ from the legacy ones on purpose, so the comparison is of the content of the answers, not of the paths.

Compare the answers after replacing the host and the GUI code, and normalise the podcast ID (`3000` legacy, `1001` Go). Nothing else should differ.

## Cases

Step 8 ran these cases on both sides:

- **XML and JSON, 16 cases:** start page, index, the lists (radios, podcasts, no `tid`, bad `tid`), station play, the Radio-Browser menus, and the JSON start page, lists and play. Result: 12 identical; 4 differ only in the podcast ID.
- **Podcasts and episodes, 13 cases:** the episode list, an episode, play, play after the list, the unknown episode, the category, and the JSON episodes. Result: 13 of 13 identical, after resetting both sides.
- **Radio views after the Stage B change:** the same 26 requests for an XML radio and for a JSON radio, each on a fresh store. Seven differences, all intended (see below).

Other checks from step 8:

- The login stub `/setupapp/1/asp/BrowseXML/loginXML.asp` gives the same body.
- An unknown MAC on `/` gives the same XML start page; the radio is registered on first contact, as in the legacy app.
- A request without identity: the legacy app answers 303 to `/gui/view.php?redirFromIndex`, the Go app 303 to `/app/` (intended).
- The stream path (step 8, before the utilities change): `stream.php` without an identity answers 200 with the legacy text in the legacy app and 401 in the Go app.
- The stream path (before the utilities change): `stream.php` without `id` or with an unknown or non-numeric `id` answers 200 with an `<Error>` body in the legacy app, and 400 with plain text in the Go app.
- Since the utilities change, the Go app has no `stream.php`: `/stream.php` answers the XML start page with a MAC and a redirect to `/app/` without identity. Streams are `/api/radios/{id}/utils/stream/{streamId}`, with the errors as JSON (intended).
- Stream proxy, station: both return `200 audio/mpeg` (the stream never ends, so curl stops at its timeout).
- Stream proxy, episode: both return `200 audio/mpeg`, and the bytes are identical to the feed file. The legacy request is `/stream.php?id=3000&eid=1`, the Go request `/api/radios/1/utils/stream/1001X1?radio_token=…` (after the utilities change; before it, `/stream.php?id=1001&eid=1`).
- Stream proxy, upstream unreachable: the Go app answers `502 Bad Gateway` with `stream could not be loaded`, and sends no `200` first.

## Own streams (step 11)

Both apps read the same list (`CONF_STREAM_JSON` and `STREAM_JSON`, a local file) with the local proxy on. An XML radio with the same MAC:

- The start page has the `Stream` directory in both. The legacy `list?tid=2` (since step 12 `/xml/own-streams` in the Go app) has the same entries in the same order in both: the episodes without a number (IDs 2 and 4), then the stations (IDs 3 and 1). The IDs differ on purpose: the Go app uses 1 to 999, the legacy app 2000 to 2999 (2000 plus the place in its list, so the two episodes are 2001 and 2003). The legacy app is not changed for this.
- Play by number (`sSearchtype` 3 and 5) gives a station for a live stream and an episode without a number for the other, in each app with its own IDs. The other app's IDs are "No item found" (the legacy app for 1 to 999, the Go app for 2000). An unknown or zero-padded number is "No item found" in both.
- A proxied stream plays the same bytes from the same file, through `stream.php` (legacy) and `/api/radios/{id}/utils/stream/{n}` (Go). A direct stream is a redirect in Go and its URL in the XML of the legacy app.
- Not compared: the JSON radio pages with the legacy app. The Go app's JSON radio pages were checked alone (the Stream directory and its entries).

## Expected differences

These are deliberate and are not to be "fixed" to match the legacy output:

- The podcast ID: `1001` in Go (the new ID scheme) and `3000` in the legacy app.
- The Recent directory on the start page and the `/recent` route (since step 12 `/xml/recent` and `/frontiersmart/recent`). The legacy `/recent` answered the start page.
- The paths. The routes are `/xml/…` and `/frontiersmart/…` (see [Radio-Routes.md](Radio-Routes.md)). The legacy paths `/list?tid=…`, `/list?cat=…`, `/recent`, `/index`, `?go=initial`, `/radio-browser?by=…`, the `sSearchtype` query on `/`, and `&play` are removed. They answer the start page of their protocol (on JSON, `/` with a search answers the index), so a radio that keeps an old path (in a preset or a favorite) stops working on it.
- An XML search (`Search.asp`) records the item as played, in Recent. The XML radio sends no `play` flag and plays by the search. The Go app before step 12 did not record a search without `play`.
- Zero-padded IDs: the Go app reads them as numbers, so `01002X1`, `1002X01` and `1002X1` are the same episode (episode 1 of podcast 1002), and it answers the canonical ID `1002X1`. A station ID `0001000` is station 1000. The legacy router does not accept a zero-padded podcast ID or number: it matches `^(3\d\d\d)X(\d+)$` and `^(1|2)\d\d\d$`, so it answers "No item found". This difference is decided (see [Radio-Routes.md](Radio-Routes.md)).
- "My Last" is dropped from the Radio-Browser overview.
- Stream errors use HTTP status codes with a JSON body; the legacy `<Error>` bodies are not sent.
- Stream links point to `/api/radios/{id}/utils/stream/{streamId}` with `?radio_token=`, not to `/stream.php?id=&eid=`.
- Nextcloud stations: `m3u.php?id=…&mac=…` gave a playlist of track links (proxied through `stream.php` when the proxy was on). The Go app gives one URL, `/api/radios/{id}/utils/nextcloud/{streamId}?radio_token=…`, which is one live stream of the shuffled files (see [Architecture.md](Architecture.md#nextcloud-stations)). The shuffle is always on (`CONF_SHUFFLE_MUSIC` is not read), and `CONF_LEGACY_NEXTCLOUD` is dropped, so Nextcloud servers below version 31 are not supported.
- The proxy opens M3U and PLS playlists and streams the audio in them; `stream.php` passes the playlist on. A Radio-Browser station whose address is a playlist is played at `url_resolved`, not at `url`.
- The proxy joins the segments of an HLS station to one stream; `stream.php` passes the playlist on.
- A podcast whose feed has no logo shows the logo entered for it; the PHP app shows its default image.
- A request without identity redirects to `/app/`, not to `/gui/`.
- An unknown station ID in a list or search gives the error directory, not an empty page.
- XML radios get every episode with the full field set; the play status is ignored, as in the legacy XML output.
- Own streams: the Go app reads `STREAM_JSON` and takes only `http` and `https` URLs (an entry with another scheme, such as `ftp://`, is `(url invalid!)`); the legacy app accepts any URL that PHP's `FILTER_VALIDATE_URL` accepts. A failed list fetch is kept for `CACHE_EXPIRE` in the Go app and retried in the legacy app on the next request.
- A category is opened by its ID (`/…/category/{id}`), not by its name. Category names may contain any characters (up to 200).
- An entry without a logo gets the default image (`/logo-default.png`, or the image route `/api/radios/{id}/utils/image/{imageId}`), not `media/default.png`. With `IMAGE_CACHE` on, every logo links to the image route.
- Not served: `stream.php`, `m3u.php`, `image.php` and `proxy.php`. Their jobs are done by `/api/radios/{id}/utils/` (streams, Nextcloud stations, images).
- The unread state is per radio, not per user.
- Atom feeds are read as well as RSS.
- Radio-Browser answers are cached in memory for `CACHE_EXPIRE`, and the last Radio-Browser page of a radio is kept in memory, not in the database. Neither is part of the JSON export.
- There is no separate log of unknown requests; the request log covers them.

This is the full list. [../README.md](../README.md#differences-from-the-php-version) names only the differences that matter to users.
