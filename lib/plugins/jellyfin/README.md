# Jellyfin

`--kind jellyfin`. Measured against Jellyfin 12.4, not taken from its documentation.

## What Jellyfin answers without checking the key

Examples, as measured. cross-check-auth holds no list of them: sent every request, it asks for a key on everything but the paths further down.

**Jellyfin sends the film, episode or track itself to anyone who has its id, with no key or with a made-up one.**

- `/Videos/{ItemId}/stream` (GET, HEAD)
- `/Videos/{ItemId}/stream.{Container}` (GET, HEAD)
- `/Audio/{ItemId}/stream` (GET, HEAD)
- `/Audio/{ItemId}/stream.{Container}` (GET, HEAD)

**Jellyfin sends a subtitle to anyone who has the film's id, with no key or with a made-up one.**

- `/Videos/{ItemId}/{MediaSourceId}/Subtitles/{Index}/Stream.{Format}` (GET, HEAD)
- `/Videos/{ItemId}/{MediaSourceId}/Subtitles/{Index}/{StartPositionTicks}/Stream.{Format}` (GET, HEAD)

**Live TV as it is watched or recorded, which Jellyfin's own description of itself says needs no key. Not measured: it takes a tuner.**

- `/LiveTv/LiveRecordings/{RecordingId}/stream` (GET, HEAD)
- `/LiveTv/LiveStreamFiles/{StreamId}/stream.{Container}` (GET, HEAD)

Jellyfin reads a path in any case, and with `.`, `..` and percent-encoding in it. A route that matches only the spelling above is walked around. [Send every request past it](../../../docs/proxies.md#send-every-request-not-a-list) and that stops mattering.

## Paths that need no key

Passed without one, and only when written plainly: any other spelling needs a key.

**The web app's own files, which a browser loads before anyone has signed in.**

- `/` (GET, HEAD)
- `/web/*` (GET, HEAD)

**An app asks this before sign-in, to find the server and draw its sign-in screen.**

- `/System/Info/Public` (GET, HEAD)
- `/System/Ping` (GET, HEAD, POST)
- `/Users/Public` (GET, HEAD)
- `/Branding/Configuration` (GET, HEAD)
- `/Branding/Css` (GET, HEAD)
- `/Branding/Css.css` (GET, HEAD)
- `/Branding/Splashscreen` (GET, HEAD)
- `/QuickConnect/Enabled` (GET, HEAD)

**Signing in, with a password or Quick Connect, and asking for a forgotten password: the caller has no key yet.**

- `/Users/AuthenticateByName` (POST)
- `/Users/AuthenticateWithQuickConnect` (POST)
- `/QuickConnect/Initiate` (POST)
- `/QuickConnect/Connect` (GET, HEAD)
- `/Users/ForgotPassword` (POST)
- `/Users/ForgotPassword/Pin` (POST)

**Whether the server is up, as a monitor asks it. The answer is one word.**

- `/health` (GET, HEAD)

**A browser asks this before a request from another site's page, and never puts a key on it.**

- `/*` (OPTIONS)

Everything else needs a key.

## Where a key is looked for

- `Token` in the `Authorization` header, under the `MediaBrowser` scheme.
- `ApiKey` in the address, in any case.
- The older places: `X-Emby-Token`, `X-MediaBrowser-Token`, `X-Emby-Authorization`, the `Emby` scheme and `api_key`. Jellyfin reads these only with its own setting for them on, and it is Jellyfin that is asked.

Every key found is tried on Jellyfin in the place it was found, so when a request carries two, Jellyfin decides which counts. Only the key is sent: Jellyfin rewrites its record of a device from the app and device a request names.

## Who is signed in

Jellyfin is asked whose key it is, and says. An API key is nobody's.

## A base path

For a Jellyfin set up under a base path, put it on the address: `--server http://jellyfin:8096/media`.
