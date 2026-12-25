> [!NOTE]
> This branch of the repository contains a rewrite of Radio-API in Go. The idea is to provide a single binary
> for all platforms with low resource requirements.
> This code is to a large extend created by an LLM and made to follow all the Radios' requirements like the older PHP implementation.
> At the moment there is not plan to drop the PHP version! 

# Radio-API (NG)

> Silicon Frontier, Frontier Silicon, or Frontier Nuvola (Smart) Internet Radio alternative API

see https://github.com/kimbtech/WiFi-RadioAPI for information about the (XML) API used by the radios  
see https://hub.docker.com/r/kimbtechnologies/radio_api_go for the Docker image of this version (the PHP version is at https://hub.docker.com/r/kimbtechnologies/radio_api)

> [!IMPORTANT]
> Which version to choose:
> - Modern interface and modern tech stack, not really a problem if things break &rarr; [Go](#install) 
> - Dated interface and classic tech stack, should work and be well tested &rarr; [PHP](https://github.com/KIMB-technologies/Radio-API) 

One binary with a SQLite database. It serves:

- the **Radio-API** for the radios (XML and JSON), with the same answers as the PHP version, on new paths (see [differences](#differences-from-the-php-version)),
- a **JSON API** at `/api/`, with an OpenAPI spec and Swagger UI,
- a **Web UI** at `/app/` for users and admins, in German and English.

## Install

The Go version has the releases `v0.y.z` (alpha), and later `v4` and higher; `v1` to `v3` are the PHP version. Each release has:

- binaries for Linux (amd64, arm64, armv7, armv6), macOS (arm64) and Windows (amd64) on the [releases page](https://github.com/KIMB-technologies/Radio-API/releases), with their checksums in `SHA256SUMS`,
- Docker images for Linux, `kimbtechnologies/radio_api_go`, with the tags `latest` and `0.y.z` for the full build, `latest-minimal` and `0.y.z-minimal` for the minimal build.

### Docker

```yaml
services:
  app:
    image: kimbtechnologies/radio_api_go:latest
    container_name: radio_api
    restart: unless-stopped
    ports:
      - "80:80" # the radios connect via standard HTTP on port 80
      - "443:443" # the JSON radios need HTTPS, on standard port 443
    volumes:
      - ./data/:/data/ # database and logo cache
    environment:
      - ALLOWED_DOMAIN= # who may use the server, see Configuration below
      # - LISTEN_ADDR_TLS=off # disable TLS, if only used with XML radio or reverse proxy handles TLS
      - TRUST_X_IP_PROTO=false # trust X-Real-IP headers, use with reverse proxy
      - ADMIN_USER=admin # the initial admin use, remove later, credentials in database
      - ADMIN_PW=secret # the initial admin use, remove later, credentials in database
      - ALLOW_REGISTER=true
      # - UPDATE_CHECK=true # enable update checks and notifications (off in the image)
```

The app runs as the user 1000 in the container, so the directory must belong to it: `mkdir data && sudo chown 1000:1000 data`. The image sets `LISTEN_ADDR=:80`, `LISTEN_ADDR_TLS=:443`, `DB_FILE`, `IMAGE_CACHE` and `UPDATE_CHECK=false` in the environment, so the app writes no config file on the first start. You can still put your own `radio-api.ini` into the data directory for the other keys. The image has a healthcheck.

## Build and run

Requires Go 1.27.5 (see `go.mod`):

```sh
go build -o radio-api ./cmd/radio-api
```

This is the full build, which converts logos and can cache them (`IMAGE_CACHE`). For the minimal build, without image processing and Swagger UI, add the tag `minimal`:

```sh
go build -tags minimal -o radio-api ./cmd/radio-api
```

The minimal build does not convert or cache logos: its image route answers 501, and every logo links to the logo outside (or to the default image). `/api/` links to the OpenAPI specs instead of showing Swagger UI. It is smaller: about 16 MB for linux/amd64, against about 25 MB for the full build.

On the first start without a config file, the app writes `radio-api.ini` with every key at its default, the admin user `gopher` and a random admin password. The file is readable by its owner only. Set `ALLOWED_DOMAIN` in it (it is written as `all`), then start with it:

```sh
./radio-api -config config.ini  
```

Every key can also be set as an environment variable with the same name. The variable wins over the file. If any setting is given in the environment, no file is written, since the environment is then the config. A set `ADMIN_PW` replaces the generated password.

### Just run

```sh
go run ./cmd/radio-api -config config.ini  
```

## Configuration

| Key | Default | Meaning |
| --- | --- | --- |
| `ALLOWED_DOMAIN` | required | who may use the server: `all`, or a comma-separated list of domains (their resolved IP addresses), IP addresses and IP ranges, e.g. `home.example.org, 192.0.2.7, 2001:db8:abcd::/48` |
| `LISTEN_ADDR` | `:8080` | address to listen on for HTTP |
| `LISTEN_ADDR_TLS` | `off` | address to listen on for HTTPS, e.g. `:8443`; `off` turns HTTPS off (see below) |
| `CERT_FILE`, `KEY_FILE` | `self` | certificate and key file (PEM) for HTTPS; `self` for both generates a self-signed certificate in memory |
| `LOG_FILE` | `stdout` | request log: a file path, `stdout` or `stderr` |
| `DB_FILE` | `radio-api.db` | SQLite database file |
| `ADMIN_USER`, `ADMIN_PW` | empty | initial admin, see below |
| `ALLOW_REGISTER` | `true` | `false` turns off `POST /api/register`; admins then create accounts |
| `TOKEN_EXPIRE` | `2h` | lifetime of a login token (Go duration) |
| `TRUST_X_IP_PROTO` | `false` | set `true` only behind a reverse proxy: the client IP is then read from `X-Real-IP` and the scheme from `X-Forwarded-Proto`. With `false`, both headers are ignored |
| `PROXY_LOCAL_RANGE` | `false` | `true` allows the URLs set in the app (streams, podcast feeds, Nextcloud shares, logos, Radio-Browser) to be fetched from local addresses (private, loopback, link-local and reserved ranges, such as carrier-grade NAT `100.64.0.0/10`). `STREAM_JSON` is not affected |
| `UPDATE_CHECK` | `true` | look on GitHub whether a newer release exists, a day after the start and then every three days, and tell the admins in `/app/`. `false` sends no request to GitHub |
| `CACHE_EXPIRE` | `1200` | cache lifetime, in seconds or as a Go duration (e.g. `20m`) |
| `IMAGE_CACHE` | `off` | `off`, or a directory for the logo cache (full build only). With a directory, each logo is downloaded once, converted to a 256×256 PNG and kept there, for all radios and users. Clear it in the admin view. Use an absolute path |
| `STREAM_JSON` | `off` | `off`, or the URL of a JSON list of own streams (audio URLs), shared by all radios. See [Own streams](#own-streams) |
| `FOOTER_HTML` | empty | HTML added to the footer of `/app/`, for example a link to an imprint. See [Footer](#footer) |

### Logos

Every radio entry has a logo. With `IMAGE_CACHE` off (the default), a logo links to the server it is on, and an entry without one gets the default image (`/logo-default.png`). With `IMAGE_CACHE` set to a directory, every logo links to `/api/radios/{id}/utils/image/{imageId}`, and the app serves it as a 256×256 PNG with a white background: the image is downloaded once and kept in the directory. The logo link carries the `radio_token` of the radio, which the Radio-API gives it. Without it, and without a login of the owner or an admin, the route refuses: a logo outside may carry a secret link.

Logos can be PNG, JPEG, GIF, WebP, TIFF, BMP or SVG. A logo that cannot be loaded, and the favicons in ICO format that Radio-Browser often gives, show the default image.

### Own streams

`STREAM_JSON` is the URL of a JSON list of audio streams (mp3 or similar, no podcast feeds and no shares). Its entries are shared by all radios and get the IDs 1 to 999 in the order of the list. A radio shows them under **Stream**.

```json
[
	{ "name": "Name A", "url": "https://stream.example.com/file.mp3", "live": false, "proxy": true, "logo": "https://stream.example.com/logo.png" },
	{ "name": "Name B", "url": "http://stream.example.com/live.m3u", "live": true, "proxy": false }
]
```

- `name`: the name the radio shows.
- `url`: an http or https address. Without a valid one, the entry is shown as `(url invalid!)` and cannot play.
- `live` (default `true`): a live stream is listed as a station. One that is not live is listed as an episode without a number, so the radio can fast forward it.
- `proxy` (default `false`): `true` plays the stream through this server, so https streams work on radios that cannot use https.
- `logo` (optional): an http or https address. It goes through the logo cache when `IMAGE_CACHE` is on.

The list is kept for `CACHE_EXPIRE`. Its URL may be on a local address, since you set it; the streams in it follow `PROXY_LOCAL_RANGE` when they are played. If the list cannot be read, the last list that was read is kept.

### Footer

The footer of `/app/` links to the API documentation and to GitHub, and shows the version. `FOOTER_HTML` adds your own HTML to it, the same for all languages. In the INI file, write the value between backticks, because it would otherwise end at the first `#` or `;`:

```ini
FOOTER_HTML = `<a href="https://example.org/imprint">Imprint</a> <a href="https://example.org/privacy">Privacy</a>`
```

As an environment variable, it needs no backticks. The HTML is shown as it is. The browser blocks scripts, inline styles and images from other servers in it, so use it for text and links.

### HTTPS

Set `LISTEN_ADDR_TLS` (e.g. `:8443`) to serve the same routes over HTTPS on a second port, next to the HTTP port. With `CERT_FILE` and `KEY_FILE` both `self`, the app generates a self-signed certificate in memory on each start. It is not saved, so it changes on every restart and browsers warn about it. Radios with HTTPS do not check certificates, so this is what they need. To use your own certificate, set both keys to PEM files instead. The files are read on start, and a wrong path stops the app before it listens.

Behind a reverse proxy that does the TLS, leave `LISTEN_ADDR_TLS` at `off` and set `TRUST_X_IP_PROTO = true`, so the links use the scheme of the proxy. The headers are then trusted from every client that reaches the app, so its port must be reachable only through the proxy (for example a Docker port bound to the host's loopback address), and the proxy must set `X-Real-IP` itself (nginx: `proxy_set_header X-Real-IP $remote_addr;` and `proxy_set_header X-Forwarded-Proto $scheme;`).


```conf
server {
	# the real name of the server and the two radio domains
	server_name radio.example.com .wifiradiofrontier.com .internetradiofrontier.com;

	location / {
		set $url "${scheme}${request_uri}";
		if ( $url ~* "^http/app.*$" ){ # user interface shall use HTTPs
			return 301 https://radio.example.com$request_uri;
		}

		# where Go is running, we do not net Go to do TLS, make sure to bind Go to a local port only!
		proxy_pass http://127.0.0.1:8080/; 
		
		proxy_http_version 1.1;
		proxy_read_timeout 3m;
		proxy_send_timeout 3m;

		# set TRUST_X_IP_PROTO = true 
		proxy_set_header X-Real-IP $remote_addr; 
		proxy_set_header X-Forwarded-Proto $scheme;

		# we set/ write the host here to assure that it is correctly one of the server_name values
		proxy_set_header Host $host;
	}

	# for the older XML radios
	listen 80; 
	listen [::]:80;	

	# for the newer JSON radios, and app, api
	listen [::]:443 ssl; 
	listen 443 ssl;
	# more ssl setup, like certificates, keys, ...
}
```

### Public network

`ALLOWED_DOMAIN` compares the client's IP address with its list. The entries can be mixed, separated by commas:

- A domain, such as the DynDNS name of your router: the addresses it resolves to (A and AAAA records) are let in.
- An IP address, IPv4 or IPv6, such as `192.0.2.7`: for a static address. No DNS lookup is needed.
- An IP range as address and prefix length, such as `192.0.2.0/24` or `2001:db8:abcd::/48`: for your own network or IPv6 prefix. No DNS lookup is needed.

A mistyped address or range stops the app at the start with an error. Notes:

- The radios use IPv4. A client that connects over IPv6 is let in only if a domain has its IPv6 address as an AAAA record, or if its address or range is listed. Devices usually have their own, changing IPv6 addresses, so list the prefix of your network (often a `/56` or `/64`) if it is static.
- If your internet provider shares your public IPv4 address with other customers (carrier-grade NAT, DS-Lite), they are let in too.
- After a DynDNS address changes, the new address is refused until the cache expires (`CACHE_EXPIRE`, 20 minutes by default).
- The app limits what one user can take: a radio plays at most 3 streams through the server at once (proxied and Nextcloud; one more stops the oldest) and has at most 5000 stations and podcasts (a list on the radio shows only the first 200 entries, so sort more into categories), and a user loads at most 5 feeds and logos at once.
- The app has no limit of requests. With `ALLOWED_DOMAIN = all` on the public internet, limit the requests in the reverse proxy or firewall, mainly for `/api/login` (each login check is a slow password hash) and the Radio-API paths (an unknown MAC or RID registers a new radio). Login tokens (256 bits) and radio tokens (130 bits) are too long to guess; claim codes (about 40 bits) need a login.

The HTTPS port uses TLS 1.2 or newer with Go's default cipher suites. Old TLS stacks that only offer RSA key exchange (e.g. `TLS_RSA_WITH_AES_128_CBC_SHA`) cannot connect; the XML radios use plain HTTP anyway.

The admin user is created on start if it does not exist. If it exists, its password is reset to `ADMIN_PW`. If `ADMIN_USER` and `ADMIN_PW` are both empty, an existing user in the database is used. If both are empty and there is no user, the app does not start.

## Using the app

- **JSON API** at `/api/`. The OpenAPI spec is at `/api/openapi.yaml`, Swagger UI at `/api/`. Its dropdown also shows the two Radio-API protocols (`/api/radio-xml.yaml`, `/api/radio-json.yaml`). In the minimal build, `/api/` only links to the three specs. Log in with `POST /api/login` and send the token as `Authorization: Bearer <token>`. A tool can ask for a longer token with `POST /api/login?expire=720h` (a Go duration, at most a year). `GET /api/users/{id}/tokens` lists the tokens of a user that have not expired, with the times they were made and expire.
- **Version and health**, without a login: `GET /api/version` gives the version of the build and its type (`build`: `full` or `minimal`), and `GET /api/healthz` answers 200 when the app works (the database answers, and with `IMAGE_CACHE` set, the logo cache directory is writable and new logos can be converted) or 503 when it does not. The healthcheck of a container can run `radio-api healthz` (with the same `-config` and environment as the app): it asks the running app on `LISTEN_ADDR` and exits 0 when it is healthy, 1 when not. A healthcheck from the local machine works even if `ALLOWED_DOMAIN` does not include it.
- **Web UI** at `/app/`. The language comes from `?lang=`, a saved cookie or the browser. The login is kept in the HttpOnly cookie `radio_api_token` (SameSite=Strict, not marked Secure, so it works with and without HTTPS). The token travels in clear text over plain HTTP, so use HTTPS (`LISTEN_ADDR_TLS`, or a reverse proxy) for remote access.
- **Radio-API** on all other paths, as the PHP version. An XML radio identifies itself with `?mac=`, a JSON radio with its RID in the `Authorization` header, on the Radio-API paths (`/xml/…` and `/frontiersmart/…`). The streams of the radios are at `/api/radios/{id}/utils/stream/{streamId}` (a station, an episode such as `1001X2`, or a Radio-Browser station) and the logos at `/api/radios/{id}/utils/image/{imageId}`. The radios get these links from their own API, with the `radio_token` of the radio in them; unclaiming a radio makes a new token, which revokes the old links. A radio that is not claimed, has no stations, podcasts or categories and has not called for 10 days is removed; when it calls again it gets a new code. A request without a radio identity redirects to `/app/`.

In the Web UI, users claim a radio with its code (the MAC and RID are shown masked, except to admins). On the edit page of a radio they manage its stations, podcasts and categories, find stations in Radio-Browser, merge it with another radio, export and import its content, and unclaim or delete it. The preview shows the radio's menu as the radio shows it; episodes are played and marked as heard there. On the start page, users also change their password and see their active logins. Admins see all radios and users, export and import the database as JSON, import from the PHP version, clear the logo cache, and see the version and the health checks.

### Moving from the PHP version

Export the data of the PHP version on its "Import & Export" page, and import the file as an admin in `/app/` (Administration, Import and export), or send it to `POST /api/admin/import-legacy`. Each radio with stations or podcasts is imported with its MAC, RID and GUI code, its stations, podcasts, categories and heard episodes; the last Radio-Browser stations become stations in the category `Radio-Browser latest`. A radio that is already known here is replaced. Merges are not imported. The radios have no owner afterwards: each user claims their radios with the GUI code, as before.

The content of one radio is exported and imported on its edit page (Manage radio), or with `GET /api/radios/{id}/export` and `POST /api/radios/{id}/import?mode=append` (adds to the radio) or `?mode=replace` (replaces its stations, podcasts and categories), for a backup or a move to another radio or server.

## Differences from the PHP version

The routes and responses of the Radio-API follow the [PHP version](https://github.com/KIMB-technologies/Radio-API), except for these deliberate differences:

- The paths are new. The XML radios use `/xml/…` (the start page is `/xml`), the JSON radios `/frontiersmart/…` (the airable index is `/`). The old paths `/list?tid=…`, `/recent`, `/index`, `?go=initial`, `/radio-browser?by=…`, the search on `/` and `&play` are removed; a radio that asks for one gets the start page of its protocol (on JSON, a `/` with a search gets the index). Presets and favorites that were stored on the radios with the old paths stop working and must be set up again. The routes are in [docs/Radio-Routes.md](docs/Radio-Routes.md).
- A category is opened by its ID (`/…/category/{id}`), not by its name.
- A request without a radio identity (no `mac`, no `Authorization`) redirects to `/app/`, not to `/gui/`.
- An entry without a logo links to the image route `/api/radios/{id}/utils/image/{imageId}`, which answers the default image, instead of to `media/default.png`. With `IMAGE_CACHE` on, every logo links to the image route. The default image is also served at `/logo-default.png`.
- Stream errors use HTTP status codes (400 no or invalid ID, 401 no or unknown token, 404 unknown item, 501 not playable, 502 upstream) with a JSON error body, as on the rest of `/api/`. The legacy `<Error>` bodies are not sent.
- Streams have their own path, `/api/radios/{id}/utils/stream/{streamId}`, as all utilities of the radios do. `/stream.php` is removed, without a redirect: the radios take the new links from their API.
- Station, podcast and episode IDs follow the new scheme: database items from 1000, Radio-Browser stations their 32 hex digits, episodes `<podcast ID>X<episode number>`. The legacy IDs `1000+i` and `3000+i` are not used. Own streams have the IDs 1 to 999; the legacy app keeps its own streams at 2000 to 2999.
- `Recent` is new: the last streams of a radio, newest first (`/xml/recent` or `/frontiersmart/recent`, or the Recent directory on the start page). The legacy `/recent` answered the start page. "My Last" is dropped from the Radio-Browser overview.
- The unread state is per radio, not per user.
- An unknown station ID in a list or search gives the error directory, not an empty page.
- XML radios get every episode with the full field set; the play status is ignored, as in the legacy XML output.
- Atom feeds are read as well as RSS.
- Category names may contain any characters (up to 200).
- Radio-Browser answers are cached in memory for `CACHE_EXPIRE`. The cache is not part of the JSON export.
- The last Radio-Browser page of a radio is kept in memory, not in the database.
- Own streams: an entry whose URL is not http or https is invalid (`(url invalid!)`, not playable). The legacy app also accepts other schemes, such as `ftp://`.
- No separate log of unknown requests: the request log covers them.
- Not served: `stream.php`, `m3u.php`, `image.php` and `proxy.php`. Their jobs are done by `/api/radios/{id}/utils/` (streams, Nextcloud stations, images), and the default logo is `/logo-default.png`. The `track` parameter of `stream.php` is not read, since a Nextcloud station is one stream (see [Architecture](docs/Architecture.md)).

## Documentation

- [docs/Development.md](docs/Development.md): build, test, cross-compile and code layout, for contributors
- [docs/ROADMAP.md](docs/ROADMAP.md): the plan and the open steps
- [docs/History.md](docs/History.md): what each finished step built, and why
- [docs/](docs/): design notes on the code (architecture, the Radio-API views, the Radio-API tree, the comparison with the PHP version)
- [AGENTS.md](AGENTS.md): rules for AI agents working on this repository
