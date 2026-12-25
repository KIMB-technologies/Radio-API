> [!TIP]
> There are two versions of Radio-API. The PHP version and a *new* Go version:
> - PHP version: Classic and well-tested version, Docker image [`kimbtechnologies/radio_api`](https://hub.docker.com/r/kimbtechnologies/radio_api). It uses the tags `v1.*` to `v3.*` and lives in the [`master`](https://github.com/KIMB-technologies/Radio-API/tree/master) branch.
> - Go version: New version, in *early alpha*, Docker image [`kimbtechnologies/radio_api_go`](https://hub.docker.com/r/kimbtechnologies/radio_api_go), [binary releases](https://github.com/KIMB-technologies/Radio-API/releases?q=%22Radio-API+Go%22). It uses the tags `v0.*` (later `v4.*`) and lives in the [`ng-golang`](https://github.com/KIMB-technologies/Radio-API/tree/ng-golang) branch.


# Radio-API PHP

> Silicon Frontier, Frontier Silicon, or Frontier Nuvola (Smart) Internet Radio alternative API

see https://github.com/kimbtech/WiFi-RadioAPI for information about the (XML) API used by the radios  
see https://hub.docker.com/r/kimbtechnologies/radio_api for the Docker Image

## About
This is an alternative API for Frontier Nuvola (Frontier Silicon) internet radios, it can be placed on a server and will host the list of internet radio stations, podcasts etc. which then can be found in the radio's menu.

## How does *Radio-API* work?
The main idea is to redirect the HTTP requests of the radio to another server, where own stations and podcasts can be added.
This redirect is possible by manipulating the DNS queries.

> This *Radio-API* uses the [RadioBrowser](https://www.radio-browser.info/) to provide a list of radio stations.
> In addition, it allows each user to define their *own list of radio stations and podcasts*.
> Audio streams from Nextcloud shares are supported, too. 

&rarr; [Have a look at **screenshots**](./screenshots/Readme.md)

## Supported Devices
Radio-API supports the XML-based API used by older radios (roughly the ones supporting the UNDOK app) **and** the newer JSON-based API used by newer radios (roughly the ones using the OKTIV app).

Radios used for testing during development:
- Hama DIR3100MS (older, XML API)
- Majority Touro (newer, JSON API)

## Usage
- First [set up](./Setup.md) *Radio-API* and change the DNS resolver of the radio (e.g., as described there).
- Afterwards start the radio and open "Internet Radio" (or "Podcasts").
- The *Radio-API* should provide a list of:
	- **Podcast**
		- This is the user-defined list of podcasts.
		- The list of available podcasts can be changed using the GUI.
		- The list of episodes for each podcast is cached for `CONF_CACHE_EXPIRE` seconds.
		- The URL of a podcast can be an Atom RSS link or a link to a Nextcloud share.
		- Nextcloud share:
			- The system can fetch and stream audio files from Nextcloud shares.
			- The link of the share needs to look like `mycloud.example.com/s/<token>/`. 
			- All files in the shared folder will be shown in the radio as episodes.
			- The share must not have a password.
			- There is no support for subfolders in shares, only the files in the share are shown.
		- Episodes get a `*` in front of their name if they have not yet been listened to.
	- **Radio**
		- This is the user-defined list of internet radio stations.
		- The list of stations can be changed in the GUI.
		- A radio station should be a URL to some stream like MP3, M3U etc.
	- **Radio-Browser**
		- This allows browsing the radio stations in [RadioBrowser](https://www.radio-browser.info/).
		- Stations can be browsed by country (and state), language, tags, clicks and votes.
		- The stations recently opened via the radio are shown in *My Last*.
		- *Using Radio-Browser will send HTTP requests and such usage data to the [RadioBrowser API](https://api.radio-browser.info/)!*
		- In the GUI it is also possible to search for stations in RadioBrowser and add them to the user-defined stations. Stations from *My Last* are shown in the GUI, too.
	- **Stream** (if enabled in `docker-compose.yml`, see [Own Streams](./Setup.md#own-streams))
		- This is a list of server-specific streams.
		- The list is fetched from a custom URL, provided in the Docker Container setup.
		- The Streams are shared across all radios using the same *Radio-API* setup.
	- **GUI-Code**
		- This code is like a password to access the GUI for this radio and edit the radio stations and streams.
- Some newer radios may have *Internet Radio* and *Podcasts* as different modes, both modes provide the same content with Radio-API and will show podcasts and radio stations together.
- Web interface (GUI):
	- The GUI can be opened via a web browser at `radio.example.com/gui/`.
	- The GUI provides the editable lists of radio stations and podcasts.
	- A preview of the items shown by the radio is provided by the GUI, too.
		- The preview is also shown when opening `radio.example.com` in a browser and this browser has already logged into the GUI.
		- The `*` to mark new episodes can be toggled by the &check;/ &cross; in the preview.
	- Additional information texts describe the options for radio stations and podcasts.

### Notes
- This is a private project and has no connections to Frontier Nuvola/ Frontier Silicon.
- There is a limit of 1000 items per list: 1000 radio stations, 1000 streams, 1000 podcasts.
	Items from RadioBrowser do not count against this limit.
	Adding more than 200 user-defined radio stations or podcasts is not recommended.
- Nobody should host a public DNS resolver resolving wrong IPs. Some type of access control is recommended.

## Setup
See [Setup.md](./Setup.md) including hints regarding updates, backups (i.e., Im- & Export), and troubleshooting.
