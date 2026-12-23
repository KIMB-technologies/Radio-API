# Setup

- Radio-API can be run using Docker (recommended way) [&darr;](#setup-using-docker).
- It is also possible to run Radio-API on a simple webserver with PHP [&darr;](#manual-setup).
- For backups and migrations see the Im- & Export feature [&darr;](#im---export).

## Setup using Docker
The entire API is bundled in a [Docker Image](https://hub.docker.com/r/kimbtechnologies/radio_api).

1. Redirect the HTTP requests of the radio to your server (running *Radio-API*).
	- This can be done by altering the DNS queries or other techniques depending on your network setup and router.
	- In the end, the HTTP request of the radio to `*.wifiradiofrontier.com` needs to be routed to *Radio-API*.
		Besides the HTTP requests, the radio fetches the current time via NTP and expects an NTP server at `time.wifiradiofrontier.com`.
	- The [Radio-DNS](https://hub.docker.com/r/kimbtechnologies/radio_dns) Docker Image is an all-inclusive solution
		- [Radio-DNS](https://hub.docker.com/r/kimbtechnologies/radio_dns) provides a DNS server altering requests for `*.wifiradiofrontier.com`.
		- It has a feature to define an `ALLOWED_DOMAIN`, only requests from the corresponding IP address will be answered.
			Use a DynDNS hostname as your `ALLOWED_DOMAIN`. If hosted in the local network `ALLOWED_DOMAIN` can be `all`.
		- **Change the DNS server in the configuration of your radio to the IP of your DNS resolver.**
			(This may be done via the web interface of the radio, accessible at the local IP address of the radio.)
2. Run the Docker Container of *Radio-API*.
	- See [docker-compose.yml](https://github.com/KIMB-technologies/Radio-API/blob/master/docker-compose.yml)
		for Docker configuration and [below](#nginx-load-balancer) for reverse proxy setup.
	- It is recommended to save the folder `/php-code/data/` as a volume, because all stations and podcasts are stored there.
	- Configure the image
		- `CONF_DOMAIN` The domain where the system is hosted (will be reached via HTTP).
		- `CONF_ALLOWED_DOMAIN` Like `ALLOWED_DOMAIN` in the DNS image, only requests from the corresponding IP address will be answered.
			Use, e.g., the dynamic DNS host name of your local home router.
			You may give a list of multiple allowed host names, divided by `,`.
			*The API would be publicly usable, if `CONF_ALLOWED_DOMAIN` is set to `all`.*
			*If hosted in a local network using `all` is recommended.*
		- `CONF_STREAM_JSON` URL to a JSON list of streams or `false` to disable (see [Own Streams](#own-streams))
		- There are some more options, see defaults in [docker-compose.yml](https://github.com/KIMB-technologies/Radio-API/blob/master/docker-compose.yml).
		- The default setup uses Redis for fast caching of values. Redis may be disabled by setting `CONF_USE_JSON_CACHE=true`, which enables a JSON file-based caching as fallback (cached items are then stored in `./data/cache`).
	- Make sure that *Radio-API* is available at port `80` (and `443` for newer JSON-based radios) for requests with the hostname `*.wifiradiofrontier.com` and `CONF_DOMAIN`.
		- Radio-API Docker will automatically create a self-signed SSL certificate and the container listens at port `443`. The radio does not check the SSL certificate.
	- There are two ways to store which episodes of podcasts have already been listened to (new ones are marked by `*`)
		- Create a cron job to `/cron.php`, e.g., `docker exec --user www-data radio_api php /cron.php`. (This will dump the already played episodes to a JSON file in `./data/` and *Radio-API* will load the file into redis on container startup).
		- Use the data volume of Redis. (Redis will (re-)load its dump files on container startup.)
3. Done
	- Start the radio and open `Internet Radio`.
	- You will see the entries described at [Usage](./Readme.md#usage).
	- Use the GUI (web interface) to define the list of stations and podcasts. It can be accessed with a browser at `CONF_DOMAIN/gui`. 
	- You will need the code shown by the radio to log into the GUI. 
	- Each connected radio has its own list of user-defined radio stations and podcasts, the *own streams* are global.

> The API can be placed outside of the local network as well as inside.

### Platforms
The [Docker Image](https://hub.docker.com/r/kimbtechnologies/radio_api) of *Radio-API* is available for `linux/amd64`, `linux/arm/v6`, `linux/arm/v7`, `linux/arm64/v8`, and `linux/arm64` and thus also for, e.g., Raspberry Pis.
The image of [Radio DNS](https://hub.docker.com/r/kimbtechnologies/radio_dns) is available for `linux/amd64`, `linux/arm/v7`, `linux/arm64/v8`, and `linux/arm64`.

## Manual Setup 
> We recommend the Docker-based setup as the manual setup might be a bit fiddly and is less tested.  
> You are welcome to file bug reports as issues or open pull requests!

1. Redirect the HTTP requests of the radio to your server (running *Radio-API*).
	- This is the same as with the Docker based setup (see [here](#setup-using-docker)).
2. Run the *Radio-API* on your webserver.
	- Preface:
		- The manual setup does not rely on *Redis* (which is replaced by file-based caching).
		- The only requirement is a current version of PHP (code analysis shows compatibility with PHP > 8.1, code is tested with 8.5).
		- In most cases the default extensions of PHP are sufficient for Radio-API. It uses, among others, `php-mbstring`.
		- You do not need a cron job, all data is stored in `./data/` and the cache files in `./data/cache/`.
		- You may change the folder for cache files to, e.g., a ramdisk. If you do so, use the script Im- & Export to transfer data. 
		- The proxy feature is provided by PHP, but might be less stable than the NGINX proxy.
		- Streams, podcasts, and logos using `https` need the OpenSSL extension of PHP.
		- Ensure that PHP/ the webserver can write to `./data/` (and the folders configured for logs and cache files)! If you use logo caching, also `./media/` needs to be writable.
		- If you use a newer JSON-based radio, make sure to provide SSL access to Radio-API. You can use any certificate, but requests with host `airable.wifiradiofrontier.com` and port `443` need to be routed to Radio-API.
	- Download the latest source of the *Radio-API* [here](https://github.com/KIMB-technologies/Radio-API/releases/latest).
	- Extract the zip and place the folder `php` in the web root of your server (this is our  `./`, other files are not needed).
	- Configure *Radio-API* in `./data/env.json` (The config values are the same as for the Docker-based mode, always use strings for the values!):
		- `CONF_DOMAIN` The domain where the system is hosted (will be reached via HTTP).
		- `CONF_RADIO_DOMAIN` (optional) A different domain used for connections from the radio.
			This allows using Radio-API with two domains, one for GUI access and one for access by the radios.
			Will default to `CONF_DOMAIN` if not set.
		- `CONF_ALLOWED_DOMAIN` You may give a list of multiple allowed host names, divided by `,`.
			*The API would be publicly usable, if `CONF_ALLOWED_DOMAIN` is set to `all`.*
			*If hosted in a local network using `all` is recommended.*
		- `CONF_SHUFFLE_MUSIC` Randomly shuffle music in Nextcloud radio stations
		- `CONF_CACHE_EXPIRE` Cache duration of IPs, podcasts, RadioBrowser requests, ...
		- `CONF_STREAM_JSON` URL to a JSON list of streams or `false` to disable (see [Own Streams](#own-streams)).
		- `CONF_LOG_DIR` (optional) Change the folder where log files are written to (defaults to `./data/`).
		- `CONF_CACHE_DIR` (optional) Change the folder used by the file based cache (defaults to `./data/cache/`).
		- `CONF_IM_EXPORT_TOKEN` (optional) Define a token for use with the Im- & Export web interface *Im- & Export* [&darr;](#im---export).
		- `CONF_USE_LOGO_CACHE` (optional, default `false`) Cache logos of radio stations. This will make sure logos are served without HTTPS and convert SVG files to PNG (assuming [`rsvg-convert`](https://pkgs.alpinelinux.org/package/v3.19/community/x86_64/rsvg-convert) is available on the system). Logos are stored in `./media/`.
		- `CONF_FAVORITE_ITEMS` (optional, default empty) Comma-separated list of items to be favorites and shown on top of the list by the radio, e.g., `Radio,Radio-Browser`
		- `CONF_LEGACY_NEXTCLOUD` (optional, default `false`) Set to `true` if you are using Nextcloud streams and the Nextcloud server is running a version below 31
		- `CONF_TRUST_X_IP_PROTO` (optional, default `false`) Set to `true` if running behind a reverse proxy which sets the headers `X-Real-IP` and `X-Forwarded-Proto` (see [below](#nginx-load-balancer))
		- `CONF_PROXY_LOCAL_RANGE` (optional, default `false`) Set to `true` if streams (using the proxy), podcasts, Nextcloud shares, or logos are located on servers in the local network
		- `CONF_ALLOW_NEW_RADIOS` (optional, default `true`) Set to `false` to disable the setup of new radios, radios already known will continue to work
		- **Attention:** Optional parameters have a leading `____` in the default `env.json`, make sure to remove them.
		- The `CONF_REDIS_*` values are ignored and `CONF_USE_JSON_CACHE` is always `true`.
	- Make sure that *Radio-API* is available at port `80` (and `443` for newer JSON-based radios) for requests with the hostname `*.wifiradiofrontier.com` and `CONF_DOMAIN`.
	- Block HTTP access to `./data/` (and `./classes/`) for security reasons (might be omitted in a local network installation).
	- Rewrite requests to PHP:
		- All requests which do not point to an existing file need to be redirected to `./index.php`.
		- E.g. `http://radio.example.com/setupapp/iden/asp/BrowseXML/loginXML.asp?token=0` must call `./index.php`.
		- `./index.php` checks the get parameter `uri` for the path value, e.g., `"/setupapp/iden/asp/BrowseXML/loginXML.asp"`.
			If this fails, `$_SERVER['REQUEST_URI']` is checked and the part before the first `?` is taken as path value.
		- It is important, that the path value starts with `/` and contains the full path, but without get parameters starting at `?`.
		- See the example for NGINX below. The built-in webserver of PHP may be used for development with the `./utils/router.php` in this repository.
		- Radio-API needs access to HTTP headers, especially `Authorization` and `Accept-Language` are used.
3. Done
	- Start the radio and open `Internet Radio`.
	- You will see the entries described above at [Usage](./Readme.md#usage).

### Updates
> Generally, it is good to have a backup at hand. So use the *Im- & Export* [&darr;](#im---export) interface and download an export before updates.

- Docker install:
	- Make sure to store the redis volume or to run the cron job. 
	- Then Radio-API can be restarted using a newer version of the Docker Image.
	- It will find the dumps from the cron job and load them into Redis on restart.
- Manual install:
	- Create a backup/ export via the *Im- & Export* [&darr;](#im---export) interface.
	- Create a copy of files in the folder `./data` (`./data/cache` can be deleted).
	- Install the new version of Radio-API (download zip, extract `./php` folder to web root).
	- Copy the previously saved files back to `./data`.
	- Import the backup/ export (`./data` does not contain RadioBrowser infos and new/ known podcasts)


### Rewrite with NGINX 

```nginx 
# error pages (optional)
error_page 404 /gui/index.php?err=404;
error_page 403 /gui/index.php?err=403;

# handle file requests
location / {
	try_files $uri $uri/ @nofile;
}

# block access to configuration
location ~ ^/(data|classes){
	deny all;
	return 403;
}

# do the path value rewrite to get parameter "uri"
location @nofile {
	rewrite ^(.*)$ /index.php?uri=$1 last;
}
```

## General Information

### Known Issues with newer JSON-based Radios
- Creating a radio station by streaming files from Nextcloud shares does not work (see [#78](https://github.com/KIMB-technologies/Radio-API/issues/78))
- Own Stream does not always play items correctly (radio requests wrong ID)
	- Own Streams combine radio stations (live) and podcast episodes (not live)
	- This combination seems to be a problem, only having one of *live* or *not live* in Own Streams at a time works
- Sometimes one has to click twice before the radio reacts
	- No idea

### Troubleshooting 
- A log file of (unknown) requests received by the Radio-API is created at `CONF_LOG_DIR/requests.log`. (`CONF_LOG_DIR` defaults to `./data`)  
- Errors with the RadioBrowser API are logged at `CONF_LOG_DIR/radiobrowser.log`.
- If the Radio-API is unable to parse a JSON-file in `./data/`, it will initialize a new one, while the old one is renamed to `*.error.json`.
- PHP error messages are disabled by default, set `DEV=dev` in the environment to enable them.
- Restart Radio-API (e.g., the Docker container will reload the radio mac/ id table).
- Erase the data folder/ volume of redis and restart Radio-API. Clear the `CONF_CACHE_DIR` (defaults to `data/cache/`) folder.
- Check the outputs from the Docker Container `docker-compose logs`
	- Make sure that your radio sends the requests to Radio-API (i.e., the DNS setup works)
- Test the Radio-API with the *Radio Emulator* (older and newer radios)
	- The emulator acts like a radio: It opens the menus of your server, checks the answers, and prints the results.
	- Download `radio-emulator-*` for your system from a [release of the Go version](https://github.com/KIMB-technologies/Radio-API/releases) (`v0.y.z`) and run it in a terminal:
		- `./radio-emulator-linux-amd64 http://radio.example.com -run-test` (older radios, XML)
		- `./radio-emulator-linux-amd64 https://radio.example.com -run-test` (newer radios, JSON)
		- `./radio-emulator-linux-amd64 192.168.0.10 -run-test` (use the IP of your DNS server to test the DNS setup, too; add `-radio json` for newer radios)
	- Add `-v` to see all requests, omit `-run-test` to browse the menus interactively.
	- The emulator is made for the Go version, so a warning might not be a problem when using the PHP version.
	- The emulator is set up as a new radio, so this does not work with `CONF_ALLOW_NEW_RADIOS=false`.
- Test the Radio-API with your browser (older radios, XML)
	1. `http://radio.example.com/setupapp/iden/asp/BrowseXML/loginXML.asp?token=0` (returns `<EncryptedToken>3a3f5ac48a1dab4e</EncryptedToken>`)
	2. `http://radio.example.com/setupapp/iden/asp/BrowseXML/loginXML.asp?gofile=&mac=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&dlang=eng&fver=4&ven=iden00` (returns `<?xml version="1.0" encoding="UTF-8" standalone="yes"?> <ListOfItems> ... </ListOfItems>`) 
	3. Get the GUI-Code from the preceding response and try to use it to access the GUI at `http://radio.example.com/gui/`
- Test the Radio-API in a terminal (newer radios, JSON)
	1. Connection command
		- request
			```bash 
				curl -k https://radio.example.com \
				-H "Authorization: $(echo -n "AA00BB11CC22:$(echo -n "something"|md5)"|base64 )" \
				-H "Accept-Language: de-DE" \
				-H "Host: airable.wifiradiofrontier.com" 
			```
		- returns 
			```json
			{
				"id": ["airable", "directory", "index"],
				"title": "Index",
				...
				"content": {
					"entries": [
						{
							"id": [...]
							....
						},
					]
				}
			}
			```
		- make sure this works (the radio checks with such request if the server provides a valid API endpoint)
	2. Get GUI code
		- request
			```bash 
				curl -k https://radio.example.com/index \
				-H "Authorization: $(echo -n "AA00BB11CC22:$(echo -n "something"|md5)"|base64 )" \
				-H "Accept-Language: de-DE" \
				-H "Host: airable.wifiradiofrontier.com" 
			```
		- returns 
			```json
			{
				"id": ["frontiersmart", "directory", "list"],
				"title": "Liste",
				...
				"content": {
					"entries": [
						...
						{
							"id": [ "frontiersmart", "directory", "guicodezxxx" ],
							"title": "GUI-Code: Zxxx",
							"url": "https://radio.example.com/?go=initial"
						}
					]
				}
			}
			```
		- look for the GUI code and try to log in with it in web interface

### Im- & Export
There is an Im- & Export web interface at `./gui/im-export.php`.
To activate and use it, a token must be set in the configuration as `CONF_IM_EXPORT_TOKEN`.
This token needs to have at least 15 chars and must consist only of `[A-Za-z0-9]`.

Using the token a JSON file containing all Radio-API data can be created and downloaded.
This file contains for each radio the list of radio stations, podcasts, stations last listened to via RadioBrowser, and podcast episodes already listened to. 
It also contains the list for assigning GUI-Codes to radios and the configuration file used in non-Docker mode.

Such an export JSON file can be imported to Radio-API afterwards.
Thereby, all data can be replaced, appended, or only the data for one radio might be overwritten.
(The configuration file used in non-Docker mode will not be imported.)
More information is available at the Im- & Export web interface.

### Nginx Load Balancer
An example file to use *Radio-API* behind an nginx load balancer as reverse proxy.
Set `CONF_TRUST_X_IP_PROTO=true` for *Radio-API*, otherwise the headers `X-Real-IP` and `X-Forwarded-Proto` are ignored.

```nginx
server {
	server_name radio.example.com .wifiradiofrontier.com;

	location / {
		set $url "${scheme}${request_uri}";
		if ( $url ~* "^http/gui.*$" ){ # rewrite GUI to ssl
			return 301 https://radio.example.com$request_uri;
		}

		proxy_pass http://127.0.0.1:8080/; # the port of the running Docker Container with *Radio-API*
		proxy_set_header X-Real-IP $remote_addr; # needed to detect allowed domains 
		proxy_http_version 1.1;
		proxy_read_timeout 3m;
		proxy_send_timeout 3m;
		proxy_set_header Host $host;
		proxy_set_header X-Forwarded-Proto $scheme;
	}

	listen 80; # needed by radios (older, XML)
	listen [::]:80;	

	listen [::]:443 ssl; # add for GUI and newer radios (JSON)
	listen 443 ssl;
	# more ssl setup ....
	#	the radios do not check the certificate chain, so a self-signed or a different domain is ok
}
```

### Own Streams
By setting `CONF_STREAM_JSON` to a URL pointing to a JSON resource, the *Own Streams* can be enabled.
(`CONF_STREAM_JSON=false` disables the feature completely.)
*Own Streams* are server-specific and shared across all users of one Radio-API server.

The idea of *Own Streams* is to be able to automatically add files for streaming to the Radio when these files are available and created outside of Radio-API.
E.g. some external service creates audio files by cutting the audio tracks from videos, then this service may provide a `CONF_STREAM_JSON` URL to pass the files to Radio-API.
This makes it easy to listen via the radio to the audio files created.

The JSON resource at `CONF_STREAM_JSON` should look like this:
```json
[
	{
		"name": "Name A",
		"url": "https://stream.example.com/file.mp3",
		"live": false,
		"proxy": true,
		"logo" : "https://stream.example.com/logo.png"
	},
	{
		"name": "Name B",
		"url": "http://stream.example.com/live.m3u",
		"live": true,
		"proxy": false,
		"logo" : "http://stream.example.com/live.png"
	}
]
```

JSON list of objects with the following keys each:
- `name` Contains the name of the file to stream as shown by the radio.
- `url` Contains the URL of the stream (either a file, e.g., mp3, or a streamable resource, e.g., m3u).
- `live` (optional, default `true`) Live streams cannot be paused or fast-forwarded, for non-live streams the entire file needs to be available from the start.
- `proxy` (optional, default `false`) Use the internal proxy to allow HTTPS URLs.
- `logo` (optional) URL to an image to display as logo in the radio's display.
