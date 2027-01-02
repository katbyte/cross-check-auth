# Settings

Every setting is a flag, an environment variable `CROSS_CHECK_AUTH_` and the flag's name, or a line in a settings file. The [README](../README.md#settings) lists them all. A flag beats the environment, and the environment the file.

## The server's address

`--server` is the server's own address, such as `http://emby:8096`. It is not the public address: that one leads back through the proxy, which would ask cross-check-auth about its own question.

Each user's key is sent there, so plain http is refused unless the server is on this machine. For a server on a private network, say so:

- **`--allow-http-for emby:8096`** allows plain http to that address alone.
- **`--allow-http`** allows it anywhere.

A redirect from the server is never followed, since it would carry the key to wherever it points.

## Memory

Nearly every request is answered from memory, by a hash of the key. The key itself is not kept.

- **`--remember`** is how long an accepted key passes without the server being asked again. It is also how long a key keeps working after it is taken away.
- **`--remember-refused`** is the same for a refused key. Keep it short: a key refused while the server was mid-restart is refused that long.
- **`--remember-name`** is how long an address keeps the name of whoever last signed in from it. Keep it no shorter than `--bypass-for`, or a restart forgets an address that could still ask bare.
- **`--bypass-for`** is how long after a request with a key an address may ask a few listed paths without one. An app's player fetches each piece of a stream bare, so those would otherwise be refused. A player's paths pass only for an item the address asked to play with a key, and pictures for the address alone. Only a request with a key starts the time again, and an app left paused sends none, so it is 90 minutes: long enough for a film left paused. `0` turns it off.
- **`--bypass-grace`** is for a restart. Started with nobody remembered, it passes those same paths with no key from any address for this long, so an app already mid-stream is not cut off. Everything else still needs a key. `0` turns it off.
- **`--state`** is a file that keeps who is signed in at each address across restarts, so there is nothing to relearn and no grace. It holds addresses, names and what each is playing, never keys, and only its owner can read it. What it holds ages out as it would have. The container image keeps one in `/var/lib/cross-check-auth`, a volume, so it lasts across a new container.

## Strict

Some paths are passed with no key because some setups need them: a second way to sign in such as Emby Connect, Quick Connect or OpenID, asking for a forgotten password, a book shared by a link, a podcast feed, a monitor's ping, and the question a browser asks for a web app hosted on another site.

`--strict` closes them, so each needs a key. Turn it on when people sign in with a name and password only. `cross-check-auth paths --kind emby` lists which paths those are, and with `--strict` what is still passed.

## One rule at a time

Every group of paths passed with no key is a rule with a name, which `paths` prints and the log gives as `rule=`. The same thing has the same name on every kind of server: `ping`, `sign-in`, `pictures`.

- **`--open ping,share`** keeps those rules passed under `--strict`. It takes only rules `--strict` would close: one passed from a signed-in address stays that way and cannot be opened to everyone.
- **`--close share,pictures`** makes those rules' paths need a key, whatever else is set. Closing a rule `--strict` keeps, such as `sign-in`, breaks the apps that rely on it, and the start of the log says so.

A name the kind does not have stops the program at the start. Run with `--watch` first: the log's `rule=` shows which rules your apps use.

## A server that cannot be asked

A key that cannot be judged is refused with a 503, which does not tell an app its key is bad. A key already in memory still passes. `--pass-when-unreachable` passes instead, which leaves the unchecked paths open for as long as the server is slow.

`--timeout` is how long the server has to answer.

## Made-up keys

An address that sends `--tries` refused keys in a minute has its next unknown key refused with a 429, and the server is not asked. Keys already accepted still pass. `-1` takes the limit off.

## The settings file

The program reads `~/.cross-check-auth`, or the file `--config` names. Keys are the flag names in capitals, with an underscore between words:

```env
KIND=emby
SERVER=http://emby:8096
ALLOW_HTTP_FOR=emby:8096
WATCH=true
```

A key that names no setting stops the start.

## Logging

Decisions go to standard output, one line each. With `--state`, so does a line when the file is read at the start and when it is written at the stop, then one for each address remembered:

```text
level=info msg="state read" aged_out=2 file=/var/lib/cross-check-auth/state.json remembered=1
level=info msg=remembered client=203.0.113.7 for=42m10s playing=1 user=alice
```

`for` is how much longer that address keeps the name, and `playing` how many items it asked to play.

What the program says of itself goes to standard error: warnings and errors unless `--log` asks for more. `--log trace` shows each question put to the server, with every key blanked.
