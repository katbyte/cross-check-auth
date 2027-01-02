# Emby

`--kind emby`. Measured against Emby 4.10 and 4.11, not taken from its documentation.

## What Emby answers without checking the key

Examples, as measured. cross-check-auth holds no list of them: sent every request, it asks for a key on everything but the paths further down.

**Emby sends a subtitle to anyone who asks, with no key or with a made-up one.**

- `/Videos/{Id}/{MediaSourceId}/Subtitles/{Index}/Stream.{Format}` (GET, HEAD)
- `/Videos/{Id}/{MediaSourceId}/Subtitles/{Index}/{StartPositionTicks}/Stream.{Format}` (GET, HEAD)
- `/Items/{Id}/{MediaSourceId}/Subtitles/{Index}/Stream.{Format}` (GET, HEAD)
- `/Items/{Id}/{MediaSourceId}/Subtitles/{Index}/{StartPositionTicks}/Stream.{Format}` (GET, HEAD)

Emby reads a path in any case, with or without `/emby` or `/mediabrowser` in front, and with `.`, `..`, `//` and percent-encoding in it. A route that matches only the spelling above is walked around. [Send every request past it](../../../docs/proxies.md#send-every-request-not-a-list) and that stops mattering.

## Already public

The subtitle paths above, and pictures handed out by an item's id, are discussed on [Emby's forum](https://emby.media/community/topic/128420-unauthenticated-access-to-images-by-itemid/). Sent every request, cross-check-auth asks for a key on all of them, apart from the ones below that an app in use asks for bare, and those only from a signed-in address.

## Paths passed for what is being played

Each group of paths from here down is a rule, and its name is what `--open` and `--close` take.

A player asks for these with no key. They are passed without one only from an address a key was accepted from in the last 90 minutes (`--bypass-for`), and only for an item that address asked to play with its key in the last day, at `/Items/{Id}/PlaybackInfo`. They are logged as `bypassed`. For any other item the refusal says `not playing`, and from anywhere else they need a key.

**An app's player asks for each piece of the stream it is playing with no key.** Rule `player`.

- `/Videos/{Id}/hls1/{PlaylistId}/{SegmentId}.{SegmentContainer}` (GET, HEAD)

**An app's player asks for the subtitles of what it is playing with no key.** Rule `subtitles`.

- `/Videos/{Id}/{MediaSourceId}/Subtitles/{Index}/Stream.{Format}` (GET, HEAD)

This is one of the paths Emby sends to anyone. A stranger is still refused it, and so is someone at a viewer's address asking for a film nobody there is playing. `--close subtitles` refuses it from everyone without a key, and a player that asks bare then shows no subtitles.

## Paths passed from a signed-in address

An app asks for these with no key while it is in use. They are passed without one only from an address a key was accepted from in the last 90 minutes (`--bypass-for`), and logged as `bypassed`. From anywhere else they need a key. They are not tied to what is playing: an app fetches a picture for everything it lists.

**An app asks for a picture with no key.** Rule `pictures`.

- `/Items/{Id}/Images/{Type}` (GET, HEAD)
- `/Items/{Id}/Images/{Type}/{Index}` (GET, HEAD)

**The web app asks for a plug-in's settings page with no key.** Rule `plugin-page`.

- `/web/ConfigurationPage` (GET, HEAD)

Emby sends a plug-in's settings page to anyone, which tells a stranger which plug-ins are installed. From a signed-in address it is passed, since the web app asks for it with no key.

## Paths that need no key

Passed without one, and only when written plainly: any other spelling needs a key.

**The web app's own files, which a browser loads before anyone has signed in.** Rule `web-app`.

- `/` (GET, HEAD)
- `/web/*` (GET, HEAD), but not `/web/ConfigurationPage` or `/web/ConfigurationPages`

**The icon a browser asks for by itself, to show beside the page's name.** Rule `icon`.

- `/favicon.ico` (GET, HEAD)

**An app asks this before sign-in, to find the server and draw its sign-in screen.** Rule `before-sign-in`.

- `/System/Info/Public` (GET, HEAD)
- `/Users/Public` (GET, HEAD)
- `/Branding/Configuration` (GET, HEAD)
- `/Branding/Css` (GET, HEAD)
- `/Branding/Css.css` (GET, HEAD)

**Signing in: the caller has no key yet.** Rule `sign-in`.

- `/Users/AuthenticateByName` (POST)

## Paths `--strict` closes

Passed with no key unless `--strict` is set. Turn it on if nobody outside uses these: each then needs a key, which its caller does not have.

**Asking for a forgotten password: the caller has no key yet.** Rule `forgot-password`.

- `/Users/ForgotPassword` (POST)
- `/Users/ForgotPassword/Pin` (POST)

**Signing in with Emby Connect: the key on it is Emby Connect's, not one of this server's.** Rule `connect`.

- `/Connect/Exchange` (GET, HEAD)

**Whether the server is there, as a monitor asks it.** Rule `ping`.

- `/System/Ping` (GET, HEAD)

**A browser asks this before a request from another site's page, and never puts a key on it.** Rule `preflight`.

- `/*` (OPTIONS)

## Where a key is looked for

- The `X-Emby-Token` and `X-MediaBrowser-Token` headers.
- `Token` in the `Authorization` and `X-Emby-Authorization` headers.
- `api_key` and `X-Emby-Token` in the address, in any case.

Every key found is tried on Emby in the place it was found, so when a request carries two, Emby decides which counts. Only the key is sent: Emby rewrites its record of a device from the app and device a request names.

## Who is signed in

Emby is asked for the sessions the key may see. A viewer sees only their own, which names them. An administrator sees everyone's, so is named only when the request says which device it is from. An API key is nobody's.
