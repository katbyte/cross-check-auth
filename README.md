# cross-check-auth - an auth check for a server path you cannot patch

[![GitHub release](https://img.shields.io/github/v/release/katbyte/cross-check-auth?color=blueviolet)](https://github.com/katbyte/cross-check-auth/releases/latest)
[![Go Version](https://img.shields.io/github/go-mod/go-version/katbyte/cross-check-auth?color=00ADD8)](https://github.com/katbyte/cross-check-auth/blob/main/go.mod)
![build](https://github.com/katbyte/cross-check-auth/actions/workflows/build.yaml/badge.svg)
![tests](https://github.com/katbyte/cross-check-auth/actions/workflows/pr-tests.yaml/badge.svg)
![lint](https://github.com/katbyte/cross-check-auth/actions/workflows/pr-golangci-lint.yaml/badge.svg)
[![coverage](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/katbyte/cross-check-auth/badges/coverage.json)](https://github.com/katbyte/cross-check-auth/actions/workflows/coverage.yaml)

Some servers answer anyone on paths that should need a key, and you cannot patch them. cross-check-auth closes those paths from the reverse proxy in front.

The proxy asks it before passing a request on. It takes the key off the request and tries it on a path of the same server that does check. Accepted, the request goes on. Refused, or no key, it stops with a 401.

**It holds no users and no keys of its own.** The server stays the only judge of a key, and it is asked with the user's own key, so no administrator's key is needed. It works behind Traefik, nginx or Caddy.

## Servers

Each kind of server is a plug-in, a folder under [`lib/plugins`](lib/plugins):

| Server | `--kind` | Paths it closes |
|---|---|---|
| [Emby](lib/plugins/emby) | `emby` | subtitles |
| [Jellyfin](lib/plugins/jellyfin) | `jellyfin` | films, audio, subtitles, live TV |
| [Audiobookshelf](lib/plugins/audiobookshelf) | `audiobookshelf` | covers, the book being played |

A server not listed needs a plug-in written for it: [how](lib/plugins/README.md#adding-one).

## Install

It is released as a container image:

```bash
docker pull ghcr.io/katbyte/cross-check-auth:latest
```

Or build it from source with `go install github.com/katbyte/cross-check-auth@latest`.

Releases after 0.4.0 are signed and attested by the workflow that built them. To check an image or a downloaded file came from this repository:

```bash
gh attestation verify oci://ghcr.io/katbyte/cross-check-auth:latest --repo katbyte/cross-check-auth
gh attestation verify cross-check-auth_linux_amd64.tar.gz --repo katbyte/cross-check-auth
```

## Quick start

1. Run it beside the proxy, watching only. [`docker-compose.yml`](docker-compose.yml) does this:

   ```bash
   cross-check-auth serve --kind emby --server http://emby:8096 --allow-http-for emby:8096 --watch
   ```

2. Have the proxy ask it. For Traefik:

   ```yaml
   http:
     middlewares:
       cross-check-auth:
         forwardAuth:
           address: "http://cross-check-auth:8099/"
           trustForwardHeader: false
           maxResponseBodySize: 4096
           authResponseHeaders:
             - X-Cross-Check-Auth-User
             - X-Cross-Check-Auth-User-From
   ```

   [docs/proxies.md](docs/proxies.md) has the rest, and nginx and Caddy. [`examples/traefik`](examples/traefik) is a whole setup for Emby and Jellyfin together.

3. Read what it logs. Watching, it passes everything and says what it would have refused:

   ```text
   level=warning msg="would refuse" asked=false client=203.0.113.9 key=nowhere listed=bypass-playing method=GET path=/Videos/6/mediasource_6/Subtitles/2/Stream.srt rule=subtitles why="no key"
   ```

4. Take `--watch` off to enforce.

## What a decision says

One line each, on standard output: `pass`, `refuse` or `would refuse`, why, the path, the address it came from, and where the key was found: which header, the address, or `nowhere`. Never the key.

## Who is signed in

A pass is answered with two headers, which the proxy copies onto the request and can keep in its access log:

- `X-Cross-Check-Auth-User` is who the key belongs to.
- `X-Cross-Check-Auth-User-From` is `key` when the server named them for this request's key. It is `memory` when the request carried no key and the name is whoever last signed in from its address.

A name from memory lets a request through in one case only: a path the plug-in lists as asked for bare by an app in use, such as a piece of the stream it is playing, within `--bypass-for` of a request with a key from the same address. A player's paths pass only for an item that address asked to play with a key. The log says `bypassed` for those.

A refusal names nobody, since it goes back to whoever asked. It carries `X-Cross-Check-Auth-User-From: memory` when someone signed in from that address lately, which is what tells a signed-in user's app from a stranger.

## Which paths

`cross-check-auth paths --kind emby` lists the few paths passed with no key, such as signing in. Every other path needs a key the server accepts. `--strict` passes fewer still: [which](docs/settings.md#strict). Send every request past cross-check-auth: [why](docs/proxies.md#send-every-request-not-a-list).

## Settings

Each setting is a flag, an environment variable or a line in `~/.cross-check-auth`. [docs/settings.md](docs/settings.md) has the detail.

| Flag | Environment | Default | What it sets |
|---|---|---|---|
| `--kind` | `CROSS_CHECK_AUTH_KIND` | | `emby`, `jellyfin` or `audiobookshelf` |
| `--server` | `CROSS_CHECK_AUTH_SERVER` | | the server's own address, not the public one |
| `--listen` | `CROSS_CHECK_AUTH_LISTEN` | `:8099` | where the proxy asks |
| `--watch` | `CROSS_CHECK_AUTH_WATCH` | off | pass everything and log what would have been refused |
| `--strict` | `CROSS_CHECK_AUTH_STRICT` | off | pass with no key only what no setup can do without |
| `--open` | `CROSS_CHECK_AUTH_OPEN` | | rules `--strict` leaves passed, by name, as `ping` |
| `--close` | `CROSS_CHECK_AUTH_CLOSE` | | rules whose paths need a key, by name, as `share` |
| `--remember` | `CROSS_CHECK_AUTH_REMEMBER` | `5m` | how long an accepted key passes without asking again |
| `--remember-refused` | `CROSS_CHECK_AUTH_REMEMBER_REFUSED` | `30s` | the same for a refused key |
| `--remember-name` | `CROSS_CHECK_AUTH_REMEMBER_NAME` | `90m` | how long an address keeps the name last signed in from it |
| `--bypass-for` | `CROSS_CHECK_AUTH_BYPASS_FOR` | `90m` | how long after a request with a key an address may ask the few paths an app asks for bare; `0` for never |
| `--bypass-grace` | `CROSS_CHECK_AUTH_BYPASS_GRACE` | `10m` | how long after starting with nobody remembered those paths pass from any address; `0` for never |
| `--state` | `CROSS_CHECK_AUTH_STATE` | | a file that keeps who is signed in where across restarts; the image sets one |
| `--tries` | `CROSS_CHECK_AUTH_TRIES` | `10` | refused keys an address may send in a minute |
| `--timeout` | `CROSS_CHECK_AUTH_TIMEOUT` | `5s` | how long the server has to answer |
| `--pass-when-unreachable` | `CROSS_CHECK_AUTH_PASS_WHEN_UNREACHABLE` | off | pass, not refuse, when the server cannot be asked |
| `--trusted-proxies` | `CROSS_CHECK_AUTH_TRUSTED_PROXIES` | | other proxies in front of the one that asks |
| `--allow-http`, `--allow-http-for` | `CROSS_CHECK_AUTH_ALLOW_HTTP`, `_FOR` | off | reach the server over plain http |
| `--log` | `CROSS_CHECK_AUTH_LOG` | warnings | `info`, `debug` or `trace` |
