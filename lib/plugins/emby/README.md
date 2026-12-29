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

The subtitle paths above, and pictures handed out by an item's id, are discussed on [Emby's forum](https://emby.media/community/topic/128420-unauthenticated-access-to-images-by-itemid/). Sent every request, cross-check-auth asks for a key on all of them.

## Paths passed from a signed-in address

An app asks for these with no key while it is in use. They are passed without one only from an address a key was accepted from in the last ten minutes (`--bypass-for`), and logged as `bypassed`. From anywhere else they need a key. Each is listed only once a real app was seen to ask for it bare.

**An app's player asks for each piece of the stream it is playing with no key.**

- `/Videos/{Id}/hls1/{PlaylistId}/{SegmentId}.{SegmentContainer}` (GET, HEAD)

**An app asks for a picture with no key.**

- `/Items/{Id}/Images/{Type}` (GET, HEAD)
- `/Items/{Id}/Images/{Type}/{Index}` (GET, HEAD)

## Paths that need no key

Passed without one, and only when written plainly: any other spelling needs a key.

**The web app's own files, which a browser loads before anyone has signed in.**

- `/` (GET, HEAD)
- `/web/*` (GET, HEAD)

**The icon a browser asks for by itself, to show beside the page's name.**

- `/favicon.ico` (GET, HEAD)

**An app asks this before sign-in, to find the server and draw its sign-in screen.**

- `/System/Info/Public` (GET, HEAD)
- `/System/Ping` (GET, HEAD)
- `/Users/Public` (GET, HEAD)
- `/Branding/Configuration` (GET, HEAD)
- `/Branding/Css` (GET, HEAD)
- `/Branding/Css.css` (GET, HEAD)

**Signing in, and asking for a forgotten password: the caller has no key yet.**

- `/Users/AuthenticateByName` (POST)
- `/Users/ForgotPassword` (POST)
- `/Users/ForgotPassword/Pin` (POST)

**Signing in with Emby Connect: the key on it is Emby Connect's, not one of this server's.**

- `/Connect/Exchange` (GET, HEAD)

**A browser asks this before a request from another site's page, and never puts a key on it.**

- `/*` (OPTIONS)

Everything else needs a key.

## Where a key is looked for

- The `X-Emby-Token` and `X-MediaBrowser-Token` headers.
- `Token` in the `Authorization` and `X-Emby-Authorization` headers.
- `api_key` and `X-Emby-Token` in the address, in any case.

Every key found is tried on Emby in the place it was found, so when a request carries two, Emby decides which counts. Only the key is sent: Emby rewrites its record of a device from the app and device a request names.

## Who is signed in

Emby is asked for the sessions the key may see. A viewer sees only their own, which names them. An administrator sees everyone's, so is named only when the request says which device it is from. An API key is nobody's.
