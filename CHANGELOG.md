# Changelog

## 0.4.2 (Unreleased)

- **A release needs a signed tag.** One made without `git tag -s` stops before anything is built.
- **The Traefik examples set two more settings.** `trustForwardHeader` and `maxResponseBodySize`, which Traefik 3.7 warns about when left out.

## 0.4.1 (2027-01-01)

- **Releases are signed and attested.** `gh attestation verify` checks an image or a downloaded file came from this repository.

## 0.4.0 (2027-01-01)

- **A player gets only the film its address asked to play.** Emby's stream pieces and subtitles no longer pass for every item.
- **The log says which kind of bypass.** `listed=bypass` is now `bypass-ip` or `bypass-playing`.

## 0.3.2 (2027-01-01)

- **A TV's player gets its subtitles.** A whole subtitle file is passed with no key from a signed-in address; rule `subtitles`.

## 0.3.1 (2027-01-01)

- **An app left paused is not refused its pictures when it wakes.** `--bypass-for` and `--remember-name` now default to 90 minutes.
- **The image holds the program and nothing else.** No shell for someone who broke in to use; `cross-check-auth health` is its health check.
- **The compose examples lock it down.** A network of its own, files that cannot be written to and no privileges.

## 0.3.0 (2027-01-01)

- **Audiobookshelf is supported.** `--kind audiobookshelf` keeps its covers, and the book being played, from strangers.
- **A rule can be opened or closed by name.** `--open ping` keeps one under `--strict` and `--close share` closes one; `paths` lists the names.

## 0.2.1 (2026-12-29)

- **The state file is logged.** A line when it is read and when it is written at the stop, with who is remembered and for how long.

## 0.2.0 (2026-12-29)

- **A plug-in's settings page is no longer open to strangers.** Emby and Jellyfin are passed it only from a signed-in address.
- **`--strict` closes what few setups need:** forgotten passwords, Emby Connect, Quick Connect, pings and a browser's cross-site question.

## 0.1.1 (2026-12-29)

- **Emby's web app is no longer refused its chapter and backdrop pictures, or its browser icon.**
- **`paths` lists only what is passed with no key.** What a server leaves unchecked is in each plug-in's README.

## 0.1.0 (2026-12-29)

- **First version.** Answers a reverse proxy on whether a request's key is one the Emby or Jellyfin server behind it accepts.
