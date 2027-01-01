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

## Paths passed from a signed-in address

Each group of paths from here down is a rule, and its name is what `--open` and `--close` take.

An app asks for these with no key while it is in use. They are passed without one only from an address a key was accepted from in the last ten minutes (`--bypass-for`), and logged as `bypassed`. From anywhere else they need a key.

**A plug-in's settings page, which the web app may ask for with no key.** Rule `plugin-page`.

- `/web/ConfigurationPage` (GET, HEAD)

Jellyfin sends a plug-in's settings page to anyone, which tells a stranger which plug-ins are installed. How its web app asks for it is not measured, so it is passed from a signed-in address and not closed.

## Paths that need no key

Passed without one, and only when written plainly: any other spelling needs a key.

**The web app's own files, which a browser loads before anyone has signed in.** Rule `web-app`.

- `/` (GET, HEAD)
- `/web/*` (GET, HEAD), but not `/web/ConfigurationPage` or `/web/ConfigurationPages`

**An app asks this before sign-in, to find the server and draw its sign-in screen.** Rule `before-sign-in`.

- `/System/Info/Public` (GET, HEAD)
- `/Users/Public` (GET, HEAD)
- `/Branding/Configuration` (GET, HEAD)
- `/Branding/Css` (GET, HEAD)
- `/Branding/Css.css` (GET, HEAD)
- `/Branding/Splashscreen` (GET, HEAD)
- `/QuickConnect/Enabled` (GET, HEAD)

**Signing in: the caller has no key yet.** Rule `sign-in`.

- `/Users/AuthenticateByName` (POST)

## Paths `--strict` closes

Passed with no key unless `--strict` is set. Turn it on if nobody outside uses these: each then needs a key, which its caller does not have.

**Asking for a forgotten password: the caller has no key yet.** Rule `forgot-password`.

- `/Users/ForgotPassword` (POST)
- `/Users/ForgotPassword/Pin` (POST)

**Signing in with Quick Connect: the caller has no key yet.** Rule `quick-connect`.

- `/QuickConnect/Initiate` (POST)
- `/QuickConnect/Connect` (GET, HEAD)
- `/Users/AuthenticateWithQuickConnect` (POST)

**Whether the server is there, as a monitor asks it.** Rule `ping`.

- `/System/Ping` (GET, HEAD, POST)
- `/health` (GET, HEAD)

**A browser asks this before a request from another site's page, and never puts a key on it.** Rule `preflight`.

- `/*` (OPTIONS)

## Where a key is looked for

- `Token` in the `Authorization` header, under the `MediaBrowser` scheme.
- `ApiKey` in the address, in any case.
- The older places: `X-Emby-Token`, `X-MediaBrowser-Token`, `X-Emby-Authorization`, the `Emby` scheme and `api_key`. Jellyfin reads these only with its own setting for them on, and it is Jellyfin that is asked.

Every key found is tried on Jellyfin in the place it was found, so when a request carries two, Jellyfin decides which counts. Only the key is sent: Jellyfin rewrites its record of a device from the app and device a request names.

## Who is signed in

Jellyfin is asked whose key it is, and says. An API key is nobody's.

## A base path

For a Jellyfin set up under a base path, put it on the address: `--server http://jellyfin:8096/media`.
