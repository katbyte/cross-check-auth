# Development

```bash
make            # format and build
make test       # the tests, under the race detector
make test-live  # the live tests, against a server and proxy you name
make testacc    # the live tests, against a throwaway server and proxy in Docker
make check-all  # build, tests, every linter and the dependency check
```

Dependencies are vendored. The dev tools are pinned in `.tools/go.mod` and the makefile, and `make tools` installs them into `.tools/bin`.

## How it is put together

- [`lib/kinds`](../lib/kinds) is what a kind of media server has to say: where its apps put a key, how a key is tried on it, and which of its paths are treated in a way of their own. [`lib/kinds/emby`](../lib/kinds/emby) and [`lib/kinds/jellyfin`](../lib/kinds/jellyfin) are the two there are.
- [`lib/answers`](../lib/answers) remembers what the server said of each key, and keeps made-up keys from becoming a flood of questions.
- [`lib/gate`](../lib/gate) answers the proxy: it reads the viewer's request from the proxy's headers, decides, and logs the decision.

## Adding a kind of server

Measure a real one first; its documentation is not enough. A kind needs the places a key is read from and which wins, a path that accepts every key the server gave out and refuses every other, the paths it answers with no key, and the paths its apps ask before sign-in. Then:

1. Write the kind beside the others, with a stand-in server that judges keys the way the real one was measured to.
2. Name it in `cli/flags.go`, add a `docs/` page for it, and add it to `.scripts/testenv.sh`, `KINDS` in the makefile and the acceptance workflow.

## The tests

`make test` needs no server. Each kind's tests ask its stand-in. The command tests run the program whole against one.

## The live tests

`make testacc` starts a real Emby and a real Jellyfin in Docker, each with one film, an administrator and a viewer, and a Traefik in front that asks crosscheckauth about every request. The suite runs the program itself and checks, through the proxy:

- the server really does answer its listed paths with no key, asked directly
- the same paths need a key through the proxy, wherever an app puts it
- signing in and the web app still work with none
- no spelling of a path gets past
- Traefik's access log names who is signed in
- a key taken away stops working, made-up keys are turned away, and a stopped server is a refusal
- trying a key leaves the server's record of a device alone

`make testacc KINDS=jellyfin` runs one kind. It needs Docker, `ffmpeg` and `jq`.

To keep a server up between runs:

```bash
eval "$(CROSSCHECKAUTH_TEST_KIND=emby .scripts/testenv.sh up)"
make test-live
CROSSCHECKAUTH_TEST_KIND=emby .scripts/testenv.sh down
```
