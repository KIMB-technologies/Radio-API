# Radio routes (plan for step 12)

The routes of the Radio-API for the XML and JSON radios, as they will be after step 12: the paths the radios call, what the radios decide themselves, and the rules of the server. Status: decided, not built; waiting for the final go. The views and the JSON format of the routes are described in [Radio-Views.md](Radio-Views.md); the legacy paths are only the reference in [Legacy-Comparison.md](Legacy-Comparison.md).

When the change is built, this file describes the routes as they are, and what was built and decided goes to [History.md](History.md).

## What the radios decide

The radio firmware fixes some paths and parameters. The server cannot change them, so the routes are built around them.

### XML radios

Sources: `legacy/docs/HamaAPI.md`, `legacy/docs/HamaData.md` (captures).

- The first call is `loginXML.asp?token=0` with no parameters. It must answer `<EncryptedToken>`. The next call is `loginXML.asp?gofile=&mac=…`, the start page.
- The radio appends its parameters to every API URL: `mac`, `dlang`, `fver`, `ven`. Streams and logos get none. The server uses `mac` (identity) and `dlang` (language). It ignores `fver` and `ven`.
- The radio opens every directory (`Dir`) link and appends the `mac` to it. For the form of the appended parameter, see the open check below.
- A station or an episode is not opened by a link. The radio calls its own fixed path `BrowseXML/Search.asp?sSearchtype=3&Search=<id>` (type 5 for an episode), built from the ID of the item. The IDs are sent back to the server, so they cannot change.
- No `play` is sent. The captures show none (`HamaData.md`).
- On long lists the radio may add `startItems` and `endItems`. The server ignores them.

### JSON radios

Sources: `legacy/docs/MajorityAPI.md`.

- The RID is in the `Authorization` header on API calls, not on streams or logos.
- The first call is `/` with the RID. It answers the airable index.
- The radio opens a directory, a service (the two index entries) and a podcast's episode list by their `url`.
- The radio opens a station and an episode by joining the values of `id` with `/`. The entry `["frontiersmart","radio","1000"]` is requested as `/frontiersmart/radio/1000`. The second value is the type the radio understands (`radio`, `episode`, `feed`, `redirect`, `directory`, `service`), and it is a path segment too.
- Play: the radio requests `streams[0].url` of the station (or episode) info. That URL is a `redirect` whose `url` is the audio. The docs say the radio "seems to follow" the link of an episode, which is not verified on a radio.

## Identity and the unauthorized case

- The XML radio is identified by `mac`, the JSON radio by the RID in the header. A valid identity is registered on first contact, as now. A new radio needs this: it shows its GUI-Code and is claimed from there. "Existing" in the header means "present and in the right format", not "already known".
- A request with no identity (no valid `mac` and no valid RID) redirects with 303 to `/app/`. The `yesStay` parameter goes away with the legacy routes; the plain text "Unauthorized, no valid Mac or RadioID given!" is no longer sent. Only a person in a browser used it (`legacy/php/classes/Auth.php`).
- The identity chooses the adapter. The prefix of the path does not: a `mac` on a `/frontiersmart/…` path goes to the XML adapter, and a RID on a `/xml/…` path goes to the JSON adapter. An adapter answers a path it does not know with its start page (the catch-all). So a mismatched prefix gets the start page of the adapter the identity chose.

## Routes: XML (`/xml`)

The root is `/xml`. The start page is the fixed `loginXML.asp` (answered by the XML adapter), and any unknown path also gets the start page.

| Route | Entry | Notes |
| --- | --- | --- |
| `/xml` | root | The GUI-Code entry links here. |
| `/xml/podcasts` | podcast section | Podcasts without a category, then the categories that hold podcasts |
| `/xml/stations` | station section | Stations without a category, then the categories that hold stations |
| `/xml/recent` | Recent | |
| `/xml/own-streams` | Stream (own streams) | Only with `STREAM_JSON`. |
| `/xml/radio-browser` | Radio-Browser overview | |
| `/xml/radio-browser/{by}` | a Radio-Browser list | `by` as in [Radio-Tree.md](Radio-Tree.md): `countries`, `country-all`, `states`, `languages`, `tags`, `topclick`, `topvote` |
| `/xml/radio-browser/{by}/{term}?offset=N` | a Radio-Browser list with a term | `term` is URL-encoded as one path segment. The page is the `offset` query, as in the modern API. |
| `/xml/category/{id}?type=station` | a category | Category by ID. `?type=podcast` for podcasts. No `type` for favorites (both kinds). |
| `/xml/podcast/{id}` | episodes of a podcast | A `ShowOnDemand` item. The radio follows its `ShowOnDemandURL`. |
| any path ending in `Search.asp` | station or episode details | `sSearchtype=3` (station) or `5` (episode), `Search=<id>`. The radio calls `BrowseXML/Search.asp`, so the suffix is what counts. |

Links are absolute, built from the request's scheme and host (`Text.Base`), with the utility `radio_token` on stream and logo links, as today.

There is no `play` on XML. The `Search.asp` answer is the same for the station (its stream is in `StationUrl`).

## Routes: JSON (`/frontiersmart`)

The index is `/`, as the radio asks for it. The root of the JSON routes is `/frontiersmart`.

| Route | Entry | Notes |
| --- | --- | --- |
| `/` | airable index | Two services, `feed` and `radio`. Their `url` is `/frontiersmart`. |
| `/frontiersmart` | root | The GUI-Code entry links here. |
| `/frontiersmart/podcasts` | podcast section | |
| `/frontiersmart/stations` | station section | |
| `/frontiersmart/recent` | Recent | |
| `/frontiersmart/own-streams` | Stream (own streams) | Only with `STREAM_JSON`. |
| `/frontiersmart/radio-browser`, `…/{by}`, `…/{by}/{term}?offset=N` | Radio-Browser | As for XML |
| `/frontiersmart/category/{id}?type=station` | a category | As for XML |
| `/frontiersmart/podcast/{id}` | episode list (type `feed`) | Opened by its `url`. |
| `/frontiersmart/radio/{id}` | station info | `id` `["frontiersmart","radio",<id>]` and `url` `/frontiersmart/radio/<id>` are the same path. |
| `/frontiersmart/radio/{id}/play` | play of a station | The `streams[0].url`, answered as a `redirect`. |
| `/frontiersmart/episode/{id}` | episode info | `id` `["frontiersmart","episode","<podcast>X<nr>"]` and `url` are the same path. The `id` of an own stream that is not live is its number alone. |
| `/frontiersmart/episode/{id}/play` | play of an episode | The `streams[0].url`, a `redirect` |

The `{id}` of a station is the item ID (1000 and up), the 32 hex Radio-Browser ID, or the number of an own stream (1 to 999). The `{id}` of an episode is `<podcast ID>X<nr>`, or an own stream's number. These IDs stay as they are: the radio sends them back.

### The rule for `url` and `id`

For every item the radio opens by its `id` (stations and episodes), the `url` and the joined `id` are the same path: `/frontiersmart/<type>/<third>`. The writer builds both from one function, so they cannot differ, and the emulator checks it.

Directories, services and the episode lists (`feed`) are opened by their `url`, so their `url` is their own page (`/frontiersmart/podcasts`, and so on). Their `id` keeps the type that the radio shows. See open question 1.

## Responses: the adapters

- Each adapter (`internal/radioapi/xmlapi`, `internal/radioapi/jsonapi`) maps its routes straight to the views of the service and writes its own format. There is no adapter to the legacy paths.
- The legacy dispatch goes: `dispatch`, the `tid` and `cat` handling, `placeURL`, `tidOf`, `kindOf` and the legacy query parsing in the core. The core keeps only what both adapters share: the page text helpers (`Clean`, `CleanURL`, the logo URL), the entry and page types, the `MaxItems` cut, and the message texts (i18n).
- The last Radio-Browser page of a radio (the previous page of a station that was played from a Radio-Browser list) is radio state, so it moves from the adapter (`browse.go`) into the service.
- Messages keep their texts (for example "No item found for this ID!"). They are answered as entries of the page, as today.
- The XML radio reads no `fver` and no `ven`. The JSON radio reads the RID and `Accept-Language`.

## Decisions

- Roots: `/xml` and `/frontiersmart`. One root per protocol. The forms `/`, `?go=initial`, `index?go=initial` and `/index` are dropped (the JSON `/` stays as the index, which the radio asks for).
- Categories by ID, not by name.
- Old forms are dropped: `/list?tid=…`, `/recent`, `/index`, `?go=initial`, `/radio-browser?by=…`, the `?sSearchtype=` on `/` and the JSON `…/radio/?sSearchtype=…` id path. A JSON radio that keeps an old form (for example in a preset) stops working on it; the real-radio check below finds out what that affects.
- A prefix that does not match the identity gets the start page of the adapter the identity chose, as an unknown path does.
- `&play` goes. Play is `/play` on JSON only.
- `yesStay` goes.
- Registration on first contact stays.
- Not changed: the IDs, the `offset` query, the `Search.asp` search, the utility routes with `radio_token`, and the identity checks.

## The XML parameter form (unlucky case)

The radio appends its parameters with `?` after a bare path and with `&` after a path that has a query. If the radio always uses `&`, a bare link such as `/xml/recent` would arrive as `/xml/recent&mac=…`, and the identity would not be found. That case has a fallback: the XML writer adds a harmless query (`?go=initial`) to its links, and the server ignores that key. Only the XML output changes. Nothing else in the design changes.

## Implementation (after the final go)

1. The specs `internal/radioapi/xmlapi/radio-xml.yaml` and `internal/radioapi/jsonapi/radio-json.yaml`: the new paths; the XML search is the catch-all path with the suffix `Search.asp`. Regenerate `api.gen.go` with `go generate` (it fetches `oapi-codegen`, so it needs network access).
2. Service: the last Radio-Browser page per radio (from `browse.go`).
3. XML adapter: its handlers call the service views directly and write the XML (`writer.go`). It reads `mac` and `dlang`, and it ignores `fver` and `ven`.
4. JSON adapter: the same, writing the JSON. The id and url of items come from one path function.
5. Core (`internal/radioapi`): the legacy dispatch and the legacy URL functions go. The shared helpers stay.
6. `internal/radioserver/server.go`: the `yesStay` branch goes. The identity rules stay.
7. Tests: `internal/radioapi` tests that test the legacy dispatch are rewritten or removed. `internal/radioserver/server_test.go` (line 216) tests `yesStay`; it changes. The golden files (106, `internal/radioserver/testdata/golden/`) change because the paths change. Review each diff, then `go test ./internal/radioserver -run Golden -update`. The emulator scripts (`testdata/emulator/*.emu`) name items by title, so they stay.
8. Emulator (`internal/emulator`): a new JSON check that the `url` of each station and episode is its `id` path. The XML search follows the `Search.asp` suffix. The emulator keeps sending `fver` and `ven`, as the radio does.
9. Docs: [Radio-Views.md](Radio-Views.md) (paths, the `id` and `url` rule), [Radio-Tree.md](Radio-Tree.md) (paths in the tree), [Architecture.md](Architecture.md) (radio routes, the adapters and the core), [Legacy-Comparison.md](Legacy-Comparison.md) (the paths are a deliberate difference now; the comparison is of the content only), the differences list in `README.md`, [History.md](History.md), and [ROADMAP.md](ROADMAP.md). Step 13 has an open item on the raw query parameters of the Radio-API. This change removes the legacy query parsing, so that item is answered here, and step 13 gets the rest of its scope.

## Checks with real radios (the user)

These need a radio; the emulator cannot answer them.

- XML radio: the access log of the server shows the path with the appended parameter. For a bare link such as `/xml/recent`, is the parameter `?mac=` or `&mac=`? If `&mac=`, the fallback above applies. You reported that the XML radio opens all directories with the `mac` added. Please confirm the form on a bare link.
- XML radio: a station (`Search.asp`), an episode, an own stream and a podcast still play with the new links.
- JSON radio: a station and an episode play. The access log shows the requested paths, `/frontiersmart/radio/<id>` and `/frontiersmart/episode/<id>`.
- JSON radio: the presets and favorites stored before the change. The old paths are dropped, so these will stop working; this check finds out which ones.

## Open questions

1. The `url` and `id` rule for directories, services and episode lists. I read "always" as "for every station and episode, which the radio opens by its `id`". Directories are opened by `url`, so their `id` could also be `/frontiersmart/directory/<name>`, which would make the rule hold for every entry, but that gives paths like `/frontiersmart/directory/podcasts`. Proposal: keep the readable paths for directories. Confirm, or tell me to use the `directory` form.
