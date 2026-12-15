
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

Edit `config.ini`: set `ALLOWED_DOMAIN`, and `ADMIN_USER` and `ADMIN_PW` for the first start. Then run:

```sh
./radio-api -config config.ini
```

Every key in `config.ini` can also be set as an environment variable with the same name. The variable wins over the file.

The JSON API is at `/api/`, and its OpenAPI spec is at `/api/openapi.yaml`. The RapiDoc preview of the spec is at `/api/`. Log in with `POST /api/login` to get a token, then send it as `Authorization: Bearer <token>`. Set `ALLOW_REGISTER = false` to turn off `POST /api/register`; admins then create accounts with `POST /api/admin/users`.

See [development.md](development.md) for building, testing and cross-compiling.