# Audiobookshelf

`--kind audiobookshelf`. Measured against Audiobookshelf 3.0.1 and its web app, not taken from its documentation. The phone apps, OpenID, shared links and podcast feeds were not measured: run with `--watch` first and read what would have been refused.

## What Audiobookshelf answers without checking the key

Examples, as measured. cross-check-auth holds no list of them: sent every request, it asks for a key on everything but the paths further down.

**Audiobookshelf sends the book being played to anyone who has the id of the listening session, with no key or with a made-up one, for as long as the session is open.**

- `/public/session/{Id}/track/{Index}` (GET, HEAD)
- `/hls/{Stream}/{File}` (GET, HEAD)

**Audiobookshelf sends a cover to anyone who has the book's id, with no key or with a made-up one.**

- `/api/items/{Id}/cover` (GET, HEAD)

**An author's picture is not refused with no key. Not measured with a picture: the test author has none.**

- `/api/authors/{Id}/image` (GET, HEAD)

**Audiobookshelf tells anyone its version, how people sign in, and whether it has been set up.**

- `/status` (GET)

Audiobookshelf reads these under `/audiobookshelf` or without it, and with a doubled slash. The book being played it also reads in capitals and with a closing slash. A route that matches only the spelling above is walked around. [Send every request past it](../../../docs/proxies.md#send-every-request-not-a-list) and that stops mattering.

## Paths passed from a signed-in address

Each group of paths from here down is a rule, and its name is what `--open` and `--close` take.

An app asks for these with no key while it is in use. They are passed without one only from an address a key was accepted from in the last ten minutes (`--bypass-for`), and logged as `bypassed`. From anywhere else they need a key.

**An app's player asks for the book it is playing with no key.** Rule `player`.

- `/public/session/{Id}/track/{Index}` (GET, HEAD)
- `/hls/{Stream}/{File}` (GET, HEAD)

**An app asks for a picture with no key.** Rule `pictures`.

- `/api/items/{Id}/cover` (GET, HEAD)
- `/api/authors/{Id}/image` (GET, HEAD)

**A button pressed in the web app after its key has run out, which is what renews the key.** Rule `buttons`. Only with the `Next-Action` header the web app puts on one.

- `/library`, `/library/*` (POST)
- `/settings`, `/settings/*` (POST)
- `/account`, `/account/*` (POST)

**Signing out after the key has run out.** Rule `sign-out`.

- `/internal-api/logout` (POST)
- `/logout` (POST)

**An app's live connection, which carries its key inside where a proxy cannot see it.** Rule `live`.

- `/socket.io/` (GET, HEAD, POST)

A browser tab left alone for more than an hour and ten minutes has neither a key nor a signed-in address. The first button pressed in it does nothing; opening any page renews the key.

A stranger's button press is only sent to sign in. It is still not passed: Audiobookshelf never answers a post to a page that carries a form or JSON, so a stranger could hold connections open with one.

## Paths that need no key

Passed without one, and only when written plainly: any other spelling needs a key.

**The web app's own files, which a browser loads before anyone has signed in.** Rule `web-app`.

- `/_next/static/*` (GET, HEAD)
- `/images/*` (GET, HEAD)
- `/favicon.ico`, `/manifest.webmanifest`, `/sw.js` (GET, HEAD)

**A page of the web app, which Audiobookshelf draws only for a browser whose key it accepts and sends any other to sign in.** Rule `pages`.

- `/`, `/login` (GET, HEAD)
- `/library`, `/library/*` (GET, HEAD)
- `/settings`, `/settings/*` (GET, HEAD)
- `/account`, `/account/*` (GET, HEAD)

**An app asks this before sign-in, to find the server and draw its sign-in screen.** Rule `before-sign-in`.

- `/status` (GET, HEAD)

**Signing in: the caller has no key yet.** Rule `sign-in`.

- `/login` (POST)
- `/internal-api/login` (POST)

**Renewing a key that has run out: the caller has none that works.** Rule `renew`.

- `/auth/refresh` (POST)
- `/internal-api/refresh` (GET, HEAD, POST)

Setting up a new server, `POST /init`, is not among them: set it up before putting it behind cross-check-auth.

## Paths `--strict` closes

Passed with no key unless `--strict` is set. Turn it on if nobody outside uses these: each then needs a key, which its caller does not have.

**Signing in with OpenID: the caller has no key yet.** Rule `openid`.

- `/auth/openid` (GET, HEAD)
- `/auth/openid/callback` (GET, HEAD)
- `/auth/openid/mobile-redirect` (GET, HEAD)

**A book shared by a link, which whoever has the link opens with no key.** Rule `share`.

- `/share/{Slug}` (GET, HEAD)
- `/public/share/{Slug}` (GET, HEAD)
- `/public/share/{Slug}/cover` (GET, HEAD)
- `/public/share/{Slug}/track/{Index}` (GET, HEAD)
- `/public/share/{Slug}/download` (GET, HEAD)
- `/public/share/{Slug}/progress` (PATCH)

**A podcast feed opened for a podcast app, which fetches it with no key.** Rule `feed`.

- `/feed/{Slug}` (GET, HEAD)
- `/feed/{Slug}/cover` (GET, HEAD)
- `/feed/{Slug}/cover.{Format}` (GET, HEAD)
- `/feed/{Slug}/item/{EpisodeId}/*` (GET, HEAD)

**Whether the server is there, as a monitor asks it, and a phone app when a server is first added to it.** Rule `ping`.

- `/ping` (GET, HEAD)
- `/healthcheck` (GET, HEAD)

**A browser asks this before a request from another site's page, and never puts a key on it.** Rule `preflight`.

- `/*` (OPTIONS)

## Where a key is looked for

- A bearer token in the `Authorization` header.
- `token` in the address, its name in lower case.
- The web app's `access_token` cookie. A browser goes on sending one whose hour is up, so that one counts as no key.

Every key found has to be one Audiobookshelf accepts. A header and `token` are tried together as they came, so Audiobookshelf decides which counts; a cookie is tried by itself. Only the key is sent, never the cookie that renews it.

## Who is signed in

Audiobookshelf is asked whose key it is, and says. An API key is its user's.

## How long a key lasts

A key from signing in lasts an hour and the app renews it. Signing out does not end it: it works until its hour is up. An API key works until it is deleted.

## A base path

Audiobookshelf puts `/audiobookshelf` in front of its web app and reads every path with it or without, and so does cross-check-auth. For a server set up with another, put it on the address: `--server http://audiobookshelf:80/books`.
