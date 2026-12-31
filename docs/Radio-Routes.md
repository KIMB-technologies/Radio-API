# Radio routes

The routes of the Radio-API for the XML and JSON radios: the paths the radios call, what the radios decide themselves, and the rules of the server. Status: built in step 12. The views and the JSON format are described in [Radio-Views.md](Radio-Views.md); the legacy paths are only the reference in [Legacy-Comparison.md](Legacy-Comparison.md). What was built and decided, and the checks behind it, are in [History.md](History.md).

The specs are `internal/radioapi/xmlapi/radio-xml.yaml` and `internal/radioapi/jsonapi/radio-json.yaml`: they are generated into the routes with `go generate`, and the app serves them (see Architecture.md, Radio protocols).

## What the radios decide

The radio firmware fixes some paths and parameters. The server cannot change them, so the routes are built around them.

### XML radios

Sources: `legacy/docs/HamaAPI.md`, `legacy/docs/HamaData.md` (captures).

- The first call is `loginXML.asp?token=0` with no parameters. It answers `<EncryptedToken>`. The next call is the start page.
- The radio appends its parameters to every API URL: `mac`, `dlang`, `fver`, `ven`. Streams and logos get none. The server reads `mac` (identity) and `dlang` (language). It ignores `fver` and `ven`.
- The radio opens every directory (`Dir`) link and appends its `mac` to it. The Dir links the server gives are plain paths (`/xml/stations`).
- A station or an episode is not opened by a link. The radio calls its fixed path `BrowseXML/Search.asp?sSearchtype=3&Search=<id>` (type 5 for an episode). Any path that ends in `Search.asp` (any case) is that search.
- No `play` is sent. Every search plays the item.
- On long lists the radio may add `startItems` and `endItems`. The server ignores them.

### JSON radios

Sources: `legacy/docs/MajorityAPI.md`.

- The RID is in the `Authorization` header (base64 of `RID:token`) on API calls, not on streams or logos.
- The first call is `/` with the RID. It answers the airable index.
- The radio opens a directory, a service (the two index entries) and a podcast's episode list by their `url`.
- The radio opens a station and an episode by joining the values of `id` with `/`. The entry `["frontiersmart","radio",1000]` is requested as `/frontiersmart/radio/1000`.
- Play: the radio requests `streams[0].url` of the station (or episode) info, which is the same path with `/play`. That URL answers a `redirect` whose `url` is the audio.

## Identity

- The XML radio is identified by `mac`, the JSON radio by the RID in the header. A valid identity is registered on first contact. "Existing" in the header means "present and in the right format".
- A request with no identity (no valid `mac` and no valid RID) redirects with 303 to `/app/`. The plain text "Unauthorized, no valid Mac or RadioID given!" is gone, and so is the `yesStay` parameter.
- A radio with allowed networks (`allowed_domain`, set on its edit page) gets 403 `Not Allowed!` on all its routes from any other network. The login stub has no identity, so it is answered for everyone.
- The identity chooses the protocol, not the path. A `mac` on a `/frontiersmart/…` path goes to the XML protocol, and a RID on a `/xml/…` path goes to the JSON protocol. A path the protocol does not know answers its start page, so a mismatched prefix gets the start page of the protocol the identity chose.

The OpenAPI specs describe the identity as security schemes, so the generated docs show it:

- XML (`radio-xml.yaml`): `mac` is an API key in the query (`?mac=`). It is a global requirement of the spec.
- JSON (`radio-json.yaml`): `rid` is an API key in the `Authorization` header. The header value is the base64 of `RID:token`, with no scheme word in front. It is not the HTTP Basic scheme: Basic expects a `Basic ` prefix in the header, which the radio does not send, and the legacy app reads the whole value as base64. The spec therefore uses `apiKey` in the header.

The generated code does not check these schemes; the core reads the identity as before.

## Routes: XML (`/xml`)

The root is `/xml`. Every path the XML protocol does not know answers the start page.

| Route | Entry | Notes |
| --- | --- | --- |
| `/xml` | start page | The GUI-Code entry links here. |
| `/xml/stations` | station section | |
| `/xml/podcasts` | podcast section | |
| `/xml/podcast/{id}` | episodes of a podcast | A `ShowOnDemand` item per podcast; the radio follows its `ShowOnDemandURL`. An unknown ID lists nothing. |
| `/xml/category/{id}?type=station` | the stations of a category | `?type=podcast` lists its podcasts. Without `type`, the favorites. An unknown category is the legacy "No item found" message. |
| `/xml/recent` | Recent | The streams played, newest first, with the Radio-Browser stations. |
| `/xml/own-streams` | own streams | Lists the own streams (IDs 1 to 999); off on the server, it lists the legacy message. |
| `/xml/radio-browser` | Radio-Browser overview | |
| `/xml/radio-browser/{by}` | a browse list | `by`: `countries`, `country-all`, `states`, `languages`, `tags`, `topclick`, `topvote` (see [Radio-Tree.md](Radio-Tree.md)). |
| `/xml/radio-browser/{by}/{term}` | a browse list with a term | `term` is one path segment (a slash in it is `%2F`). `?offset=N` pages it. |
| any path ending in `Search.asp` | a station or an episode | `sSearchtype=3` (station) or `5` (episode), `Search=<id>`. Without a valid search, the start page. |

The spec gives the search as `/setupapp/{vendor}/asp/BrowseXML/Search.asp`. `{vendor}` is a path parameter, a string the server does not read: the firmware sends `hama`, and any other vendor name is answered the same way (the login regex in `internal/radioserver` accepts any vendor name too).

Links are absolute, built from the request's scheme and host, with the utility `radio_token` on stream and logo links.

## Routes: JSON (`/frontiersmart`)

The index is `/`, which the radio asks for first. The root of the JSON routes is `/frontiersmart`. Every path the JSON protocol does not know answers the start page.

| Route | Entry | Notes |
| --- | --- | --- |
| `/` | airable index | Two services, `feed` (podcasts) and `radio`. Both link to `/frontiersmart`. |
| `/frontiersmart` | start page | The GUI-Code entry links here. |
| `/frontiersmart/stations`, `/frontiersmart/podcasts` | sections | As for XML. |
| `/frontiersmart/podcast/{id}` | episode list (type `feed`) | Opened by its `url`. |
| `/frontiersmart/category/{id}?type=station` | a category | As for XML. |
| `/frontiersmart/recent`, `/frontiersmart/own-streams` | Recent, own streams | As for XML. |
| `/frontiersmart/radio-browser`, `…/{by}`, `…/{by}/{term}?offset=N` | Radio-Browser | As for XML. |
| `/frontiersmart/radio/{id}` | station info | `id` `["frontiersmart","radio",<id>]` and `url` `/frontiersmart/radio/<id>` are the same path. |
| `/frontiersmart/radio/{id}/play` | play of a station | Answers a `redirect` to the audio. |
| `/frontiersmart/episode/{id}` | episode info | `id` `["frontiersmart","episode","<podcast>X<nr>"]` and `url` are the same path. |
| `/frontiersmart/episode/{id}/play` | play of an episode | Answers a `redirect` to the audio. |

The `{id}` of a station is the item ID (1000 and up), the 32 hex Radio-Browser ID, or the number of an own stream (1 to 999). The `{id}` of an episode is `<podcast ID>X<number>`, or an own stream's number. The radio sends these back, so they are kept.

Directories, services and episode lists are opened by their `url`, which is their readable page (`/frontiersmart/podcasts`, and so on); their `id` keeps the type the radio shows. The emulator checks that the `url` of every station and episode is the path of its `id`.

## Rules of the server

- Each protocol maps its routes to the service views (`internal/service`) and writes its own format. There is no adapter to the legacy paths: the legacy dispatch (`tid`, `cat`, `sSearchtype` on `/`, `go=initial`, `/recent`, `/index`, `/radio-browser?by=…`, and the JSON `…/radio/?sSearchtype=…` path) is removed. The old forms answer the start page of their protocol (on JSON, `/` answers the airable index, as the radio asks for it).
- The path of each item is built by one function per protocol (the `Item` function of each protocol's `Format` in its `api.go`), so `url`, `id`, and the links of a page cannot differ.
- Messages keep their legacy texts ("No item found for this ID!", "No Stream Items found or error on JSON parse.") and are answered as entries of the page.
- Radio-Browser: the last browse page of a radio is kept in the service. A station played from a browse list links back to that page.
- Old presets and favorites on the radios stop working, because their paths are gone. The owner accepts this; the radios are updated.

## Decisions and open points

Decided by the owner:

- Roots `/xml` and `/frontiersmart`, one per protocol. The JSON index stays at `/`.
- Readable directory paths (`/frontiersmart/podcasts`, `/xml/recent`). The XML radio adds its `mac` to the Dir links.
- Categories by ID. A valid RID or MAC is registered on first contact.
- No identity: 303 to `/app/`. `yesStay` is removed.
- A mismatched prefix gets the start page, as unknown paths do.
- Own streams at `/xml/own-streams` and `/frontiersmart/own-streams`.
- `&play` is not needed on XML; the server ignores `fver` and `ven`.
- The XML search is answered on any path that ends in `Search.asp`.

Chosen while building (not in the owner's list; each can be changed in the code):

- A category path with an unknown `type` (not `station` or `podcast`) answers the start page.
- An XML search always records the item as played (Recent), because the radio plays by search. The legacy XML search without `play` did not.
- Zero-padded IDs are read as numbers: `01002X1`, `1002X01` and `1002X1` are the same episode, and the answer uses the canonical form (`1002X1`). A station ID `0001000` answers station 1000. The legacy router does not accept zero-padded podcast IDs or numbers ("No item found"); the owner decided that the Go app does not copy this.
- A podcast ID that is unknown lists nothing (no "No item found" message).

## The XML parameter form

The radio appends its parameters with `?` after a bare path and with `&` after a path that has a query. Confirmed by the owner with the real XML radio: the bare links (`/xml/recent`) and the links with a query (`/xml/category/1?type=station`) both work, so no fallback is needed.

## Checks with real radios

The owner reports that both real radios work with these routes. The access-log lines of the individual checks were not recorded here, so none of them is ticked off in detail.

- XML radio: the parameter is appended with `?` to a bare link and with `&` to a link with a query (the owner's report, see above).
- Open: the XML radio shows no logos since the `Content-Length` header was added. It fetches one logo (status 200 in the log) and does not show it. See [History.md](History.md), section "Logos on the XML radio", and [ROADMAP.md](ROADMAP.md), section "(Current) Versions".
- JSON radio: the presets and favorites stored before the change stop working, as decided.
