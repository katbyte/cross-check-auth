# crosscheckauth - a key check in front of a media server

[![GitHub release](https://img.shields.io/github/v/release/katbyte/crosscheckauth?color=blueviolet)](https://github.com/katbyte/crosscheckauth/releases/latest)
[![Go Version](https://img.shields.io/github/go-mod/go-version/katbyte/crosscheckauth?color=00ADD8)](https://github.com/katbyte/crosscheckauth/blob/main/go.mod)
![build](https://github.com/katbyte/crosscheckauth/actions/workflows/build.yaml/badge.svg)
![tests](https://github.com/katbyte/crosscheckauth/actions/workflows/pr-tests.yaml/badge.svg)
![lint](https://github.com/katbyte/crosscheckauth/actions/workflows/pr-golangci-lint.yaml/badge.svg)
[![coverage](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/katbyte/crosscheckauth/badges/coverage.json)](https://github.com/katbyte/crosscheckauth/actions/workflows/coverage.yaml)

Some paths of a media server answer anyone, with no key or a made-up one. crosscheckauth closes them from the reverse proxy in front.

The proxy asks it before passing a request on. It takes the key off the request and tries it on a path of the same server that does check. Accepted, the request goes on. Refused, or no key, it stops with a 401.

**It holds no users and no keys of its own.** The server stays the only judge of a key, and it is asked with the viewer's own key, so no administrator's key is needed. For [Emby](docs/emby.md) and [Jellyfin](docs/jellyfin.md), behind Traefik, nginx or Caddy.

## Install

Any one of:

```bash
docker pull ghcr.io/katbyte/crosscheckauth:latest
go install github.com/katbyte/crosscheckauth@latest
brew install katbyte/tap/crosscheckauth
```

## Quick start

1. Run it beside the proxy, watching only. [`docker-compose.yml`](docker-compose.yml) does this:

   ```bash
   crosscheckauth serve --kind emby --server http://emby:8096 --allow-http-for emby:8096 --watch
   ```

2. Have the proxy ask it. For Traefik:

   ```yaml
   http:
     middlewares:
       crosscheckauth:
         forwardAuth:
           address: "http://crosscheckauth:8099/"
           authResponseHeaders:
             - X-Crosscheckauth-User
             - X-Crosscheckauth-User-From
   ```

   [docs/proxies.md](docs/proxies.md) has the rest, and nginx and Caddy.

3. Read what it logs. Watching, it passes everything and says what it would have refused:

   ```text
   level=warning msg="would refuse" asked=false client=203.0.113.9 key=nowhere listed=unchecked method=GET path=/Videos/6/mediasource_6/Subtitles/2/Stream.srt why="no key"
   ```

4. Take `--watch` off to enforce.

## What a decision says

One line each, on standard output: `pass`, `refuse` or `would refuse`, why, the path, the address it came from, and where the key was found: which header, the address, or `nowhere`. Never the key.

## Who is signed in

A pass is answered with two headers, which the proxy copies onto the request and can keep in its access log:

- `X-Crosscheckauth-User` is who the key belongs to.
- `X-Crosscheckauth-User-From` is `key` when the server named them for this request's key. It is `memory` when the request carried no key and the name is whoever last signed in from its address.

A name from memory never lets a request through.

## Which paths

`crosscheckauth paths --kind emby` lists the paths the server does not check, and the few that carry no key by their nature, such as signing in. Send every request past crosscheckauth, not only the listed ones: [why](docs/proxies.md#send-every-request-not-a-list).

## Settings

Each setting is a flag, an environment variable or a line in `~/.crosscheckauth`. [docs/settings.md](docs/settings.md) has the detail.

| Flag | Environment | Default | What it sets |
|---|---|---|---|
| `--kind` | `CROSSCHECKAUTH_KIND` | | `emby` or `jellyfin` |
| `--server` | `CROSSCHECKAUTH_SERVER` | | the media server's own address, not the one viewers use |
| `--listen` | `CROSSCHECKAUTH_LISTEN` | `:8099` | where the proxy asks |
| `--watch` | `CROSSCHECKAUTH_WATCH` | off | pass everything and log what would have been refused |
| `--remember` | `CROSSCHECKAUTH_REMEMBER` | `5m` | how long an accepted key passes without asking again |
| `--remember-refused` | `CROSSCHECKAUTH_REMEMBER_REFUSED` | `30s` | the same for a refused key |
| `--remember-name` | `CROSSCHECKAUTH_REMEMBER_NAME` | `1h` | how long an address keeps the name last signed in from it |
| `--tries` | `CROSSCHECKAUTH_TRIES` | `10` | refused keys an address may send in a minute |
| `--timeout` | `CROSSCHECKAUTH_TIMEOUT` | `5s` | how long the server has to answer |
| `--pass-when-unreachable` | `CROSSCHECKAUTH_PASS_WHEN_UNREACHABLE` | off | pass, not refuse, when the server cannot be asked |
| `--trusted-proxies` | `CROSSCHECKAUTH_TRUSTED_PROXIES` | | other proxies in front of the one that asks |
| `--allow-http`, `--allow-http-for` | `CROSSCHECKAUTH_ALLOW_HTTP`, `_FOR` | off | reach the server over plain http |
| `--log` | `CROSSCHECKAUTH_LOG` | warnings | `info`, `debug` or `trace` |

## Development

See [docs/development.md](docs/development.md) and [CONTRIBUTING.md](CONTRIBUTING.md).
