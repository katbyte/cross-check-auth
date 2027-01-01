# Plug-ins

Each folder here is one kind of server. It holds everything cross-check-auth knows about that server, and nothing outside it knows any of it.

| Plug-in | `--kind` | Paths it closes |
|---|---|---|
| [Emby](emby) | `emby` | subtitles |
| [Jellyfin](jellyfin) | `jellyfin` | films, audio, subtitles, live TV |
| [Audiobookshelf](audiobookshelf) | `audiobookshelf` | covers, the book being played |

## What a plug-in holds

- where a request carries its key
- the path of the server a key is tried on
- the paths an app asks for with no key while it is in use, passed only from an address that just sent one
- the paths that carry no key by their nature, such as signing in
- a name for each reason a path is listed, which `--open` and `--close` take: use the name another plug-in gives the same thing
- a stand-in server for the tests, which judges keys the way the real one was measured to

## Adding one

Measure a real server first; its documentation is not enough.

1. Add a folder here that meets `Plugin` in [`plugins.go`](plugins.go), with a `README.md` that lists its paths and what the server was found to answer without a key.
2. Add a line for it in [`cli/plugins.go`](../../cli/plugins.go).
3. Add it to `.scripts/testenv.sh`, `KINDS` in the makefile and the acceptance workflow, so the live tests run against a real one.
