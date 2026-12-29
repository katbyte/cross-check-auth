# Changelog

## 0.2.0

- **A plug-in's settings page is no longer open to strangers.** Emby and Jellyfin are passed it only from a signed-in address.
- **`--strict` closes what few setups need:** forgotten passwords, Emby Connect, Quick Connect, pings and a browser's cross-site question.

## 0.1.1

- **Emby's web app is no longer refused its chapter and backdrop pictures, or its browser icon.**
- **`paths` lists only what is passed with no key.** What a server leaves unchecked is in each plug-in's README.

## 0.1.0

- **First version.** Answers a reverse proxy on whether a request's key is one the Emby or Jellyfin server behind it accepts.
