# Contributing

Run `make check-all` before sending a change. It builds the code, runs the tests and runs the lints. `make testacc` runs the live tests against a real Emby and Jellyfin in Docker, each behind Traefik.

## Releases

- Changes collect at the top of `CHANGELOG.md`, under the next version marked `(unreleased)`.
- A version is tagged when a batch is worth upgrading for, not for each change.
- The tag is signed, made with `git tag -s`. The release workflow stops at a tag that is not.
- Breaking changes are grouped into one release where they can be, not shipped one per release.
