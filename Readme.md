
> [!NOTE]
> This branch of the repository contains a rewrite of Radio-API in go. The idea is to provide a single binary
> for all platforms with low resource requirements.
> This code is to a large extend created by an LLM and made to comply with the older PHP implementation.  
> At the moment there is not plan to deprecate or discontinue the PHP version! This is more a try that a real
> project!

# Radio-API (NG)

> Silicon Frontier, Frontier Silicon, or Frontier Nuvola (Smart) Internet Radio alternative API

see https://github.com/kimbtech/WiFi-RadioAPI for information about the (XML) API used by the radios  
see https://hub.docker.com/r/kimbtechnologies/radio_api for the Docker Image



&rarr; Always use the main version for setting up Radio-API: [here](https://github.com/KIMB-technologies/Radio-API)!

## Quick start (NG rewrite)

Requires Go 1.27.5 (see `go.mod`). Build the binary:

```sh
go build -o radio-api ./cmd/radio-api
```

Without a config file, the app writes `radio-api.ini` on the first start, with every key at its default value, the admin user `gopher` and a random admin password. The file is readable by its owner only. If any setting is given in the environment, no file is written, since the environment is then the config. Edit the file to set `ALLOWED_DOMAIN` (it is written as `all`), then run:

```sh
./radio-api -config config.ini
```

Every key in the config file can also be set as an environment variable with the same name. The variable wins over the file. Note that a set `ADMIN_PW` in the environment replaces the generated password for the admin user.

The JSON API is at `/api/`, and its OpenAPI spec is at `/api/openapi.yaml`. The Swagger preview of the spec is at `/api/`; its dropdown also shows the two Radio-API protocols, whose specs are at `/api/radio-xml.yaml` and `/api/radio-json.yaml`. Log in with `POST /api/login` to get a token, then send it as `Authorization: Bearer <token>`. Set `ALLOW_REGISTER = false` to turn off `POST /api/register`; admins then create accounts with `POST /api/admin/users`. Stations and podcasts of a radio are at `/api/radios/{id}/items`. The views of a radio, as the Radio-API shows them (start page, stations, podcasts, episodes, Recent, Radio-Browser), are GET-only at `/api/radios/{id}/radio/...`. Radio-Browser stations are searched at `/api/radio-browser/search?name=` and the recently played ones of a radio are at `/api/radios/{id}/radio-browser-latest`. Set `PROXY_LOCAL_RANGE = true` only if streams or feeds from local addresses must be proxied; it is `false` by default.

The Radio-API for radios is served on all other paths, as the PHP version did. A radio identifies itself with `?mac=` (XML radios) or with the `Authorization` header carrying its RID (JSON radios). Stream links of JSON radios carry `?rid=` instead of `?mac=`, since JSON radios do not send their header to audio streams. Stations and podcasts have IDs from the database (from 1000), episodes are `<podcast ID>X<episode number>`, and Radio-Browser stations keep their 32-digit IDs. Streams are at `/stream.php?id=` (a station) or `/stream.php?id=&eid=` (an episode). Errors use HTTP status codes; the legacy XML error bodies are not sent.

The Web UI is at `/app/` (login, radios for users, users, radios, export and import for admins). On the user's radio list, the MAC and RID are shown masked (first characters, then `***`), the code is shown in full, and a radio can be unclaimed. Admins always see the full values. Users can open a radio's edit page at `/app/radios/{id}/edit` to listen to its stations and podcast episodes, and manage its stations, podcasts and categories there (add, favorite, remove). Radios can be merged into another radio by its code and unmerged again. The same page searches Radio-Browser and adds stations from it; audio is played from the stream address, so the page allows media from any http or https host. A merged radio shows an empty edit page with a link to its target. Each radio on the user's list also links to its preview at `/app/radios/{id}/preview`: the views of the radio as its own menu shows them (the same as `/api/radios/{id}/radio/...`), where a station or episode plays and an episode is marked as finished or unread. The administration page lists every radio of every user, with links to its edit and preview pages. Masking is only in the UI; the API returns the full values to the owner. The UI is German or English, chosen by `?lang=`, a saved language cookie, or the browser language. Its login is kept in the HttpOnly cookie `radio_api_token`, which is marked Secure: browsers send it over HTTP only to `localhost`, so use HTTPS (e.g. a reverse proxy) for remote access.

## Differences from the PHP version

The routes and responses of the Radio-API follow the PHP version (`legacy/php`), except for these deliberate differences:

- Requests without a radio identity (no `mac`, no `Authorization`) redirect to `/app/`, not to `/gui/`.
- Stream errors use HTTP status codes (400 no or invalid ID, 401 no identity, 404 unknown item, 501 not playable, 502 upstream) with a plain text message; the legacy `<Error>` bodies are not sent.
- Station, podcast and episode IDs follow the new scheme: database items from 1000, Radio-Browser stations their 32 hex digits, episodes `<podcast ID>X<episode number>`. The legacy IDs `1000+i` and `3000+i` are not used.
- `Recent` is new: the last streams of a radio, newest first (`/recent`, or the Recent directory on the start page). The legacy `/recent` answered the start page. "My Last" is dropped from the Radio-Browser overview.
- The unread state is per radio, not per user.
- An unknown station ID in a list or search gives the error directory, not an empty page.
- XML radios get every episode with the full field set; the play status is ignored, as in the legacy XML output.
- Nextcloud (`nc`) stations are listed but cannot be played yet (501). Own streams (step 11), `m3u.php`, `image.php`, the logo cache and `media/default.png` are not served yet.
- Radio-Browser answers are cached in memory for `CACHE_EXPIRE`; the cache is not part of the JSON export.

See [development.md](development.md) for building, testing and cross-compiling.