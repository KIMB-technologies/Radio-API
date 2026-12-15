## General

This is a GoLang rewrite of the Radio-API by KIMB-technologies, https://github.com/KIMB-technologies/Radio-API.
The rewrite lives in the `ng-golang` branch and only in this branch. Do not change branches or commits outside of it.

## Folder Layout
- `.github`: Deployment and CI
- `legacy`: The older PHP based version of Radio-API. This is there to provide a reference for you. You can run and work with with using the build in PHP server and the `legacy/utils/router.php` file:
	- In the repo root: `php -S localhost:8080 -t ./legacy/php/ ./legacy/utils/router.php`
		- Will run at: http://localhost:8080/
		- You can use the GUI-Code: `ZdsY0` for the GUI at http://localhost:8080/gui/
		- The MAC is: `aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`
		- The RID is: `NAJJG59PI2T0K1L7L5Y8`
		- It stores the data in `legacy/php/data/` -> You will see data changes if you do something in the interface, API. We can use git to undo changes.
	- Do not use Docker to run it locally!
	- In the folder `docs` a copy of the API-Docs from the repo https://github.com/kimbtech/WiFi-RadioAPI is available
- `.gitignore`
- `AGENTS.md`
- `LICENSE`: Keep GPLv3
- `Readme.md`: Update incrementally to match the new version, but keep the top line referring to the rewrite and 
- `VERSION`: Use by the CI in `.github`

## Coding rules
- Use tabs for indentation
- Try to use as few packages/ external libraries as possible. Stick with standard library if possible. You may use relevant and big external packages if you need them for extensive tasks in multiple locations. Not one big library for something that can be solved with 50 lines and standard packages.
- Do not use big JS/ HTML/ CSS based bundling frameworks like webpack. Build on Go HTML templates and clean HTML, CSS, JS files. You can use small libraries like jQuery or Bootstrap. The files will be bundled into the go binary as single-fat-binary.
- We need the ability to compile this repo into single-fat-binaries for many different platforms (cross-compile). We will also embed those into Docker images.

## New Architecture
- Use a SQLite database for data storage. It should have a JSON import and export function. No redis or external cache, use internal caching in the go app or database tables (if pure cache, do not include in JSON dump)
- Stay with two languages, German and English as currently. Make it easily translatable into more languages
- Relevant configuration shall be in a ini file or read from environment (e.g, values from PHP API, database file name, initial admin user credentials)
- We still want the network filter as in CONF_ALLOWED_DOMAIN for all web request
- Provide the following services via HTTP:
	- The services are divided into three "routes"
	1. JSON API: A JSON (e.g., openAPI) based API for all tasks of the system (route /api/)
		- Admin: Show all radios, users; Register and update radios, users; Delete radios, user; Export and import database dumps as JSON; 
		- User: Register and log in; List all user's radios; Claim a radio by Code from radio screen.
		- Radio: Clean and well defined api endpoints for everything the old Radio-API provides. Included edit and update calls, e.g., the ones used in POST based old `/gui`. Add radio stations, podcast, show preview, ...
	2. Web interface (route /app/):
		- The webinterface builds JS/ HTML/ CSS, it entirely uses the JSON API from 1.
		- Admin and User view, then the Radio view (1. JSON API, all three subparts)
	3. actual Radio-API (all other routes as needed)
		- Has to implement the Radio-API for XML and JSON 
		- An exact copy in terms of responses and routes of the old php Radio-API
		- Internally it should be abstract and route to the newer 1. JSON-API `Radio:` part above
		- It should be possible to add more translation layers between Radio-specific parts and the more genreal "1. Radio-API JSON" part 
	
## Development plan
- See ROADMAP.md

## Deploy and CI
- The docker build and other .github files will be updated later.
- Do not push to git or tag any commits!