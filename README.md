> [!TIP]
> There are two versions of Radio-API. The PHP version and a *new* Go version:
> - PHP version: Classic and well-tested version, Docker image [`kimbtechnologies/radio_api`](https://hub.docker.com/r/kimbtechnologies/radio_api). It uses the tags `v1.*` to `v3.*` and lives in the [`master`](https://github.com/KIMB-technologies/Radio-API/tree/master) branch.
> - Go version: New *feature complete* version, but *may still break*. Docker image [`kimbtechnologies/radio_api_go`](https://hub.docker.com/r/kimbtechnologies/radio_api_go), [binary releases](https://github.com/KIMB-technologies/Radio-API/releases?q=%22Radio-API+Go%22). It uses the tags `v0.*` (later `v4.*`) and lives in the [`ng-golang`](https://github.com/KIMB-technologies/Radio-API/tree/ng-golang) branch.

# Radio-API Go

> Silicon Frontier, Frontier Silicon, or Frontier Nuvola (Smart) Internet Radio alternative API

see https://github.com/kimbtech/WiFi-RadioAPI for information about the (XML and JSON) API used by the radios  
see https://hub.docker.com/r/kimbtechnologies/radio_api_go for the Docker image of this version  
see [releases](https://github.com/KIMB-technologies/Radio-API/releases?q=%22Radio-API+Go%22) for the binaries

## About
The Go version comes as one *single fat binary* and is backed by a SQLite database. It serves:

- the **Radio-API** for the radios (XML and JSON), with the same response formats as the PHP version,
- a **JSON API** at `/api/`, with an OpenAPI spec and Swagger UI,
- a **Web UI** at `/app/` for users and admins, built on `/api/`, in German and English.

Moving from the PHP version to the Go version? See [here](#moving-from-the-php-version).

## How does *Radio-API* work?
This is an alternative API for Frontier Nuvola (Frontier Silicon) internet radios. It can be placed on a server and will host the list of internet radio stations, podcasts, etc., which can then be found in the radio's menu.

The main idea is to redirect the HTTP(S) requests of the radio to another server, where own stations and podcasts can be added.
This redirect is possible by manipulating the DNS queries.

> This is a private project and has no connection to Frontier Nuvola / Frontier Silicon.

### Concept
1. The radio turns on and does a DNS query for `*.wifiradiofrontier.com` (or `*.internetradiofrontier.com`)
	- For *Radio-API*, the DNS server was set to a custom one (edit possible in menu and webinterface)
	- The custom DNS server, e.g., the one integrated in *Radio-API* Go, returns a self defined IP address for `*.wifiradiofrontier.com` and `*.internetradiofrontier.com`, all other DNS queries remain unchanged
2. The radio connects to the returned IP address with a matching host header
	- The radio now connects to the self defined IP address at which *Radio-API* runs instead of the default servers
	- The server with *Radio-API* needs to accept request for hosts `*.wifiradiofrontier.com` and `*.internetradiofrontier.com` at port 80 and 443 (any SSL certificate)
3. The radio uses an XML or JSON API to fetch stations, podcasts, ...
	- *Radio-API* provides those APIs and handles the radio's requests, sends stations, podcasts, ...
	- Users can manage everything in *Radio-API*'s webinterface at `/app`

### Supported Devices
*Radio-API* supports the XML-based API used by older radios (roughly the ones supporting the UNDOK app) **and** the newer JSON-based API used by newer radios (roughly the ones using the OKTIV app).

Radios used for testing during development:
- Hama DIR3100MS (older, XML API)
- Majority Touro (newer, JSON API)

The [*Radio Emulator*](./docs/Emulator.md) behaves like a radio and can be used for testing and debugging while setting up *Radio-API*.

## Install
You will need a server (external VPS, local Raspberry Pi, router, NAS server, ...) that enables *Radio-API Go* to listen on port 80 and 443 or can reverse proxy requests for hosts `*.wifiradiofrontier.com` and `*.internetradiofrontier.com` on port 80 and 443 to *Radio-API*.
The server needs to be accessible via IPv4 for the radio, a local IPv4 works fine.

Additionally, you will need a way to tamper the DNS requests for `*.wifiradiofrontier.com` and `*.internetradiofrontier.com` (some routers provide such feature).
Alternatively, *Radio-API* Go provides an integrated DNS server for tampering the DNS queries correctly. It can be activated with `LISTEN_ADDR_DNS=:53`, see details [here](#dns-server).
You only need to configure *Radio-API* Go's IPv4 address as DNS server in your radios' network settings (possible via radio's webinterface and menu in network settings).

### Download *Radio-API*
The Go version has the releases `v0.*` (feature complete, but may still break), and later `v4.*`. Each release has:

- binaries for Linux (amd64, arm64, armv7, armv6), macOS (arm64) and Windows (amd64) on the [releases page](https://github.com/KIMB-technologies/Radio-API/releases?q=%22Radio-API+Go%22),
- Docker images for Linux, [`kimbtechnologies/radio_api_go`](https://hub.docker.com/r/kimbtechnologies/radio_api_go), with the tags `latest` and `0.y.z` for the full build, `latest-minimal` and `0.y.z-minimal` for the minimal build.

The *minimal build* has no [DNS server](#dns-server), does not convert or cache logos, and only links to the OpenAPI specs instead of showing Swagger UI. For `linux/amd64` the minimal build is about 16 MB, against about 26 MB for the full build.

#### Binary
Get the binary version for your platform from the [releases page](https://github.com/KIMB-technologies/Radio-API/releases?q=%22Radio-API+Go%22) and run it:

```
./radio-api -config config.ini
```

The `-config` parameter is optional (default `./radio-api.ini`); alternatively, you can configure *Radio-API* via environment variables, which win over the file. If no environment variables are given and the config file does not exist, a new one with the default values is written and used. It contains the admin user `gopher` with a random password (`ADMIN_PW`), and `ALLOWED_DOMAIN = all`, which you should adjust. See also [`config.example.ini`](./config.example.ini).

#### Docker
A Docker compose file for *Radio-API Go* could look like:

```yaml
services:
  app:
    image: kimbtechnologies/radio_api_go:latest
    container_name: radio_api
    restart: unless-stopped
    ports:
      - "80:80" # the radios connect via standard HTTP on port 80
      - "443:443" # the JSON radios need HTTPS, on standard port 443
      # - "0.0.0.0:53:53/udp" # DNS server for the radios, over IPv4 only, see DNS server below
      # - "0.0.0.0:53:53/tcp"
    volumes:
      - ./data/:/data/ # database and logo cache
    environment:
      - ALLOWED_DOMAIN= # who may use the server, see Configuration below
      # - LISTEN_ADDR_TLS=off # disable TLS, if only used with XML radio or reverse proxy handles TLS
      - TRUST_X_IP_PROTO=false # trust X-Real-IP headers, use with reverse proxy
      - ADMIN_USER=admin # the initial admin user, remove later (the account is kept in the database)
      - ADMIN_PW=secret # the password of the initial admin user, remove later
      - ALLOW_REGISTER=true
      # - LISTEN_ADDR_DNS=:53 # turn the DNS server on
      # - DNS_RADIO_ADDR=192.168.1.2 # address or domain name of this server, as the radios reach it
      # - UPDATE_CHECK=true # enable update checks and notifications (off in the image)
```

- The app runs as the user 1000 in the container, so the directory `./data/` must belong to it: `mkdir data && sudo chown 1000:1000 data`.
- The image sets `LISTEN_ADDR=:80`, `LISTEN_ADDR_TLS=:443`, `DB_FILE`, `IMAGE_CACHE` and `UPDATE_CHECK=false` in the environment. You can configure the image via environment variables or by putting a `radio-api.ini` into the data directory for the other keys.
- The image has a healthcheck.

### Configuration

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
| `LISTEN_ADDR_DNS` | `off` | address of the DNS server for the radios (UDP and TCP), e.g. `:53`; `off` turns it off. Full build only: the minimal build does not start with it. See [DNS server](#dns-server) |
| `DNS_RADIO_ADDR` | required with `LISTEN_ADDR_DNS` | where the DNS server sends the radios: a comma-separated list of domains, IPv4, and IPv6 addresses of *Radio-API* |
| `DNS_UPSTREAM` | `8.8.8.8` | the DNS resolver for all other names: an IP address, with an optional port |
| `DNS_TIME_SERVER` | `ntp0.fau.de` | time server (NTP) the DNS server gives to the radios |
| `DNS_ENABLE_UPDATE` | `false` | `true` lets the radios reach the update servers of their manufacturer, for updates of the radio's software |
| `FOOTER_HTML` | empty | HTML added to the footer of `/app/`, for example a link to an imprint. See [Footer](#footer) |

&rarr; See also [`config.example.ini`](./config.example.ini).

The admin user is created on start if it does not exist. If it exists, its password is reset to `ADMIN_PW`. If `ADMIN_USER` and `ADMIN_PW` are both empty, an existing user in the database is used. If both are empty and there is no user, the app does not start.

> [!IMPORTANT]
> The radios will always connect on port 80 (or port 443 for HTTPS), so when `LISTEN_ADDR` and `LISTEN_ADDR_TLS` have
> different values, make sure to use a reverse proxy for requests with the hosts `*.wifiradiofrontier.com` and `*.internetradiofrontier.com`.

### First Steps
When *Radio-API* is installed and running, you can log into the Web UI (at `/app/`) with the admin credentials.
Make sure that the radios's DNS settings are updated and the DNS queries are correctly rewritten to *Radio-API*'s IP address.

After restarting your radio, you should see *Radio-API*'s list of items (Podcasts, Radio stations, ..., GUI-Code) in the radio's display. On Web UI, the radio will now show up in the list of radios in the admin view and can be claimed by a user with its *GUI-Code*. The *GUI-Code* can be found in the radio's display.

Claiming the radio allows the user to edit content for radio in Web UI and get a preview. The radio will show the new content immediately when navigating through its menus. 

## Using *Radio-API*

In the Web UI (`/app/`), users claim a radio with its code (the MAC and RID, the radio identifiers, are shown masked).
On the edit page of a radio they manage its stations, podcasts and categories, find stations in [Radio-Browser](https://www.radio-browser.info/), merge it with another radio, limit the networks it may be used from, export and import its content, and unclaim or delete it.
The preview shows the radio's menu as the radio shows it; episodes are played and marked as heard there.
On the start page, users also change their password and see their active logins.
Admins see all radios and users, export and import the database as JSON, import from the PHP version, clear the logo cache, and see the version and the health checks.

- **Web UI** at `/app/`:  
	Manage radios and users, import and export data. Manage stations and podcasts, and see a preview.
- **Radio-API** serves the API for the radios on all other paths:  
	An XML radio identifies itself with `?mac=`, a JSON radio with its RID in the `Authorization` header. The *Radio-API* paths are `/xml/…` and `/frontiersmart/…`. A request without a radio identity redirects to `/app/`.
- **JSON API** at `/api/`:  
	The OpenAPI spec is at `/api/openapi.yaml`, Swagger UI at `/api/`. Its dropdown also shows the two *Radio-API* protocols (`/api/radio-xml.yaml`, `/api/radio-json.yaml`).
- **Version and health**, without a login:  
	`GET /api/version` gives the version of the build and its type (`build`: `full` or `minimal`), and `GET /api/healthz` answers 200 when the app works (the database answers, and with `IMAGE_CACHE` set, the logo cache directory is writable) or 503 when it does not.
	The healthcheck of a container can run `radio-api healthz` (with the same `-config` and environment as the app): it asks the running app on `LISTEN_ADDR` and exits 0 when it is healthy, 1 when not. A healthcheck from the local machine works even if `ALLOWED_DOMAIN` does not include it.

## Advanced Install
### Logos
Every radio entry has a logo. With `IMAGE_CACHE` off (the default), a logo links to the server it is on, and an entry without a logo gets the default image (`/logo-default.png`). With `IMAGE_CACHE` set to a directory, every logo is served by *Radio-API* as a 256×256 PNG.

Logos can be PNG, JPEG, GIF, WebP, TIFF, BMP, ICO or SVG. The logo you enter for a podcast is shown if its feed has none. A logo that cannot be loaded shows the default image.

### Own streams
`STREAM_JSON` is the URL of a JSON list of audio streams (mp3 or similar, no podcast feeds). Its entries are shared by all radios. A radio shows them under **Stream**.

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

The list is kept for `CACHE_EXPIRE`. Its URL may be on a local address, since the admin set it; the streams in it follow `PROXY_LOCAL_RANGE` when they are played.

### Nextcloud
A Nextcloud share is a folder with audio files, shared by a public link without a password. It can be added as a station or as a podcast. *Radio-API* needs no app or account on the Nextcloud server (version 31 or newer); it uses the public WebDAV interface.

**1. The link is split** into the address of the server and the token of the share. `https://cloud.example.com/s/AbCdEf123` gives the server `https://cloud.example.com` and the token `AbCdEf123`. A server in a subfolder (`https://example.com/cloud/s/…`) and links with `/index.php/s/…` work too. The token may only have letters and digits, and nothing may follow it except a `/`.

**2. The files are listed** with a WebDAV request. The token is the username, the password is empty:

```http
PROPFIND /public.php/webdav/ HTTP/1.1
Host: cloud.example.com
Authorization: Basic <base64 of "AbCdEf123:">
Depth: 1
```

The answer is the usual WebDAV XML. *Radio-API* reads `href` (the file name), `getcontenttype` and `getcontentlength` of each file. Files of type `audio/*` are used, and an image whose name starts with `logo` becomes the logo of a podcast. The list is kept for `CACHE_EXPIRE`. `Depth: 1` asks for the shared folder only: files in subfolders are not used.

**3. The files are loaded** with the token in the URL and without an `Authorization` header:

```http
GET /public.php/dav/files/AbCdEf123/episode%201.mp3 HTTP/1.1
Host: cloud.example.com
```

- Podcast: the radio loads the file from this URL itself, or *Radio-API* does if **Stream through the server** is on.
- Station: *Radio-API* always loads the files and joins them to one stream. It uses only `.mp3` and `.aac` files whose size is in the list, and asks for parts of files with `Range` headers.

**Other servers**: any server works that has share links of this form and answers both requests as above. If its WebDAV paths differ, a reverse proxy in front of it can rewrite the two paths. This is not tested with other servers than Nextcloud. For a server in your local network, set `PROXY_LOCAL_RANGE = true`.

### DNS server
*Radio-API* (full build only) can be the DNS server of your radios, on the same server and next to the web API server.
It answers for the radio domains (`wifiradiofrontier.com`, `internetradiofrontier.com`, and subdomains of them) with the address of *Radio-API*, and responds normally for all other names by using `DNS_UPSTREAM`.

```ini
LISTEN_ADDR_DNS = :53
DNS_RADIO_ADDR = 192.168.1.2
```

Then set the IP address of this server running *Radio-API* Go as DNS server in the network settings of the radio. The radios always use port 53.

- `DNS_RADIO_ADDR` is the address at which the radios reach *Radio-API*:
	IPv4 addresses, IPv6 addresses and domains, e.g. `radio.example.com` or `192.0.2.1, 2001:db8::1`.
	The radios get all IPv4 addresses when they ask for IPv4, and all IPv6 addresses when they ask for IPv6.
	If a domain has an IPv6 address (AAAA record), *Radio-API* must be reachable there; otherwise give only the IPv4 address. (Most radios only use IPv4, so IPv6 is totally optional.)
- `DNS_TIME_SERVER` is the answer for `time.wifiradiofrontier.com`, from which the radio sets its clock.
- With `DNS_ENABLE_UPDATE = true`, `update.*` of the radio domains leads to the real servers, so you can update the software of your radio.

**Who may use it:** the DNS server uses `ALLOWED_DOMAIN`, as the web server does. Other clients are refused.

- On the public internet, list the DynDNS name, address or range of your home (see [Public network](#public-network)).
- With `ALLOWED_DOMAIN = all`, only clients in a local network (DNS query has a private address as origin) get all names. Others get the radio domains only: a DNS server that resolves everything for everyone is misused for attacks. If your radio is in another network than the server, list its address instead of `all`.
- Radios at home that ask over a public IPv6 address are not local in this sense. Give the radio the IPv4 address of the DNS server, or list your IPv6 prefix.

**Docker:** publish port 53 for UDP and TCP, as in the compose file above; host network mode is not needed. The DNS server must see the real addresses of the clients. Docker on Linux normally keeps them for IPv4, but may not for IPv6 (see next bullet).

- **IPv6 clients, when the container has no IPv6 address** (the default): with `"53:53/udp"`, Docker also listens on IPv6 and passes these queries on over IPv4. Publish the port on IPv4 only, as in the compose file (`0.0.0.0:`), which is enough for the radios. If you need IPv6, turn it on for the network of the container (`enable_ipv6: true` in the compose file), otherwise Docker will pass IPv6 requests with its own IPv4 address. 

Check that the log shows the real addresses. The log then has lines like `dns: refused a query of 172.17.0.1`. Do not allow Docker's address, `ALLOWED_DOMAIN` must not be `all`, and must not have a range like `172.16.0.0/12`, because it would let everyone in with Docker's IPv6 passing.

**Port 53 is in use:** many Linux systems run `systemd-resolved` on `127.0.0.53:53`. Use the address of the server instead of all addresses: `LISTEN_ADDR_DNS = 192.168.1.2:53`, or with Docker `"192.168.1.2:53:53/udp"` and `"192.168.1.2:53:53/tcp"`. Without Docker, a program needs the right to use ports below 1024 on Linux: `sudo setcap cap_net_bind_service=+ep radio-api`.

`DNS_UPSTREAM` must be another DNS server, else *Radio-API* would ask itself. This is checked at the start, but in Docker *Radio-API* does not know the addresses of the host, the check may not catch the error.

Leave the DNS setting of the server's own operating system (e.g. `/etc/resolv.conf`) as it is: the DNS server is for the radios. If the system does use *Radio-API* for its own lookups, a domain in `ALLOWED_DOMAIN` cannot be resolved: *Radio-API* would have to know the domain's address before it may answer the lookup.

### Footer
The footer of `/app/` links to the API documentation and to GitHub, and shows the version. `FOOTER_HTML` adds your own HTML to it, the same for all languages. In the INI file, write the value between backticks, because it would otherwise end at the first `#` or `;`:

```ini
FOOTER_HTML = `<a href="https://example.org/imprint">Imprint</a> <a href="https://example.org/privacy">Privacy</a>`
```

As an environment variable, it needs no backticks. The HTML is shown as it is. The browser blocks scripts, inline styles and images from other servers in it, so use it for text and links.

### HTTPS
Set `LISTEN_ADDR_TLS` (e.g. `:443`) to serve the same routes over HTTPS on a second port, next to the HTTP port. With `CERT_FILE` and `KEY_FILE` both `self`, the app generates a self-signed certificate in memory on each start. It is not saved, so it changes on every restart and browsers warn about it. Radios with HTTPS do not check certificates, so this is what they need. To use your own certificate, set both config keys to PEM files instead. The files are read on start, and a wrong path stops the app before it listens.

The HTTPS port uses TLS 1.2 or newer with Go's default cipher suites. Old TLS stacks that only offer RSA key exchange (e.g. `TLS_RSA_WITH_AES_128_CBC_SHA`) cannot connect; the XML radios use plain HTTP anyway.

### Reverse Proxy
Behind a reverse proxy that does the TLS, leave `LISTEN_ADDR_TLS` at `off` and set `TRUST_X_IP_PROTO = true`, so the links use the scheme of the proxy. The headers are then trusted from every client that reaches the app, so its port must be reachable only through the proxy (for example a Docker port bound to the host's loopback address), and the proxy must set `X-Real-IP` itself, e.g., for NGINX:

```nginx
# At most 10 logins and new accounts per minute from one IP address, after a few at once.
# Requests with an empty key are not counted, so all other paths have no limit.
map $uri $login_client {
	default        "";
	/api/login     $binary_remote_addr;
	/api/register  $binary_remote_addr;
}
limit_req_zone $login_client zone=radio_api_login:10m rate=10r/m;

# HSTS: browsers use the user interface over HTTPS only. The header is sent on HTTPS and with the real
# name, not to the radios. An empty value sends no header.
map "$scheme://$host" $radio_api_hsts {
	default                      "";
	"https://radio.example.com"  "max-age=31536000";
}

server {
	# the real name of the server and the two radio domains
	server_name radio.example.com .wifiradiofrontier.com .internetradiofrontier.com;

	add_header Strict-Transport-Security $radio_api_hsts always;

	location / {
		limit_req zone=radio_api_login burst=5 nodelay;
		limit_req_status 429;

		set $url "${scheme}${request_uri}";
		if ( $url ~* "^http/app.*$" ){ # user interface shall use HTTPS
			return 301 https://radio.example.com$request_uri;
		}

		# where Go is running; Go does not need to do TLS, make sure to bind it to a local port only!
		# (no slash at the end, so NGINX passes the path on unchanged)
		proxy_pass http://127.0.0.1:8080;

		proxy_http_version 1.1;
		proxy_read_timeout 3m;
		proxy_send_timeout 3m;

		# set TRUST_X_IP_PROTO = true
		proxy_set_header X-Real-IP $remote_addr;
		proxy_set_header X-Forwarded-Proto $scheme;

		# pass on the host the radio asked for, one of the server_name values
		# (needed by the user interface too; for other ports than 80 and 443 use $http_host, which includes the port)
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

The two `map` blocks and `limit_req_zone` belong in the `http` block, outside of `server` (a file in `conf.d` or `sites-enabled` is inside of it already). Only turn on HSTS if HTTPS works for the real name: for a year, browsers will not open it over HTTP any more, on any port.

### Public network
`ALLOWED_DOMAIN` compares the client's IP address with its list. The entries can be mixed, separated by commas:

- A domain, such as the DynDNS name of your router: the addresses it resolves to (A and AAAA records) are let in.
- An IP address, IPv4 or IPv6, such as `192.0.2.7`: for a static address. No DNS lookup is needed.
- An IP range as address and prefix length, such as `192.0.2.0/24` or `2001:db8:abcd::/48`: for your own network or IPv6 prefix. No DNS lookup is needed.

A mistyped address or range stops the app at the start with an error.

A radio identifies itself only by its MAC or RID, so on a server that allows many networks, someone who knows them can see the stations and podcasts of the radio. Users can therefore set **allowed networks** for each of their radios (edit page, tab *Manage radio*), with the same kinds of entries, at most 10. The radio is then refused from all other networks. `ALLOWED_DOMAIN` still applies to all requests. The page shows the IP address the server sees; behind a reverse proxy this is only right with `TRUST_X_IP_PROTO = true`.

- The radios use IPv4. A client that connects over IPv6 is let in only if a domain has its IPv6 address as an AAAA record, or if its address or range is listed. Devices usually have their own, changing IPv6 addresses, so list the prefix of your network (often a `/56` or `/64`) if it is static.
- If your internet provider shares your public IPv4 address with other customers (carrier-grade NAT, DS-Lite), they are let in too.
- After a DynDNS address changes, the new address is refused until the cache expires (`CACHE_EXPIRE`, 20 minutes by default).
- If a domain cannot be resolved any more, its last addresses stay allowed for 24 hours.
- For a server with accounts for the public, set `ALLOW_REGISTER=false` and let your own sign-up (with a check of the email address, for example) create the accounts with an admin login of the JSON API (`POST /api/admin/users`). It can also watch the number of radios per user (`GET /api/admin/radios`).
- The app limits what one user can take: a radio plays at most 3 streams through the server at once (proxied and Nextcloud; one more stops the oldest) and has at most 5000 stations and podcasts (a list on the radio shows only the first 200 entries, so sort more into categories), 200 categories and 10,000 heard episodes (the oldest are dropped), and a user loads at most 5 feeds and logos at once. For a big server, you can compile the app with higher limits, see [`docs/Development.md`](./docs/Development.md#higher-limits-for-big-servers).
- The app does not limit the number of requests, e.g., against brute-force attacks. With `ALLOWED_DOMAIN = all` on the public internet, limit the requests in the reverse proxy or firewall, mainly for `/api/login` and `/api/register` (see the [NGINX example](#reverse-proxy)) and the *Radio-API* paths (an unknown MAC or RID registers a new radio; one that nobody claims is removed after 3 days). Each login check is a slow password hash. The app runs only a few at once and answers 429 to more, so a flood of logins takes no more than half of the CPUs, but it can keep users from logging in. It also waits for clients that send their request slowly, which NGINX cuts off by default. Login tokens (256 bits) and radio tokens (130 bits) are too long to guess; claim codes need a login, and after 10 wrong codes a user has to wait an hour.

### Troubleshooting
- Check the logs in `LOG_FILE` (default `stdout`)
- Test the DNS server with `dig hama.wifiradiofrontier.com @<IP of the DNS server>`: the answer must be the address of *Radio-API*
- Test your setup of *Radio-API* with the *Radio Emulator* (supports older and newer radios)
	- It can test the DNS setup and connect to your *Radio-API* like a radio does
	- It can emulate an XML (older) or a JSON (newer) radio
	- Download `radio-emulator-*` for your system from a [release](https://github.com/KIMB-technologies/Radio-API/releases?q=%22Radio-API+Go%22).
	- See [`docs/Emulator.md`](./docs/Emulator.md)

## Moving from the PHP version
Export the data of the PHP version on its "Import & Export" page (`/gui/im-export.php`), and import the file as an admin in `/app/` (Administration, Import and export). Each radio with stations or podcasts is imported with its MAC, RID and GUI code, its stations, podcasts, categories and heard episodes; the last Radio-Browser stations become stations in the category `Radio-Browser latest`. A radio that is already known in the Go install is replaced. Merges of radios are not imported, but can easily be recreated. The imported radios have no owner afterwards: each user claims their radios with the GUI code.

The content of each radio can be exported and imported on its edit page (Manage radio), for a backup or a move to another radio or server. Admins can export and import all content, users, and radios.

### Differences from the PHP version
The responses of the *Radio-API* follow the [PHP version](https://github.com/KIMB-technologies/Radio-API), except for some deliberate differences. These are the most important ones (the [full list](docs/Legacy-Comparison.md#expected-differences) is for developers):

- The paths of the *Radio-API* are new (`/xml/…` and `/frontiersmart/…`), and station, podcast and episode IDs follow a new scheme: database items from 1000, Radio-Browser stations their 32 hex digits, episodes `<podcast ID>X<episode number>`. The legacy ID scheme `1000+i` and `3000+i` is not used. Own streams have the IDs 1 to 999; the PHP app has its own streams at 2000 to 2999.
	- This means that favorites and presets stored on the radios need to be set up again after switching from PHP to Go.
- `Recent` is new: the last streams of a radio, newest first, as the "Recent" directory on the radio's start page. "My Last" is dropped from the Radio-Browser overview.
- Atom feeds are read as well as RSS.
- Category names may contain any characters (up to 200).
- No separate log of unknown requests: the request log covers them.
- Own streams: an entry whose URL is not http or https is invalid (`(url invalid!)`, not playable). The legacy app also accepts other schemes, such as `ftp://`.

## Documentation
- [docs/Emulator.md](docs/Emulator.md): the Radio Emulator, to test a setup and find problems
- [docs/Development.md](docs/Development.md): build, test, cross-compile and code layout, for contributors
- [docs/ROADMAP.md](docs/ROADMAP.md): the plan and the open steps
- [docs/History.md](docs/History.md): what each finished step built, and why
- [docs/](docs/): design notes on the code (architecture, the *Radio-API* views, the *Radio-API* tree, the comparison with the PHP version)
- [AGENTS.md](AGENTS.md): rules for AI agents working on this repository
