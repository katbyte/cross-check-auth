# Settings

Every setting is a flag, an environment variable `CROSSCHECKAUTH_` and the flag's name, or a line in a settings file. The [README](../README.md#settings) lists them all. A flag beats the environment, and the environment the file.

## The server's address

`--server` is the media server's own address, such as `http://emby:8096`. It is not the address viewers use: that one leads back through the proxy, which would ask crosscheckauth about its own question.

Each viewer's key is sent there, so plain http is refused unless the server is on this machine. For a server on a private network, say so:

- **`--allow-http-for emby:8096`** allows plain http to that address alone.
- **`--allow-http`** allows it anywhere.

A redirect from the server is never followed, since it would carry the key to wherever it points.

## Memory

Nearly every request is answered from memory, by a hash of the key. The key itself is not kept.

- **`--remember`** is how long an accepted key passes without the server being asked again. It is also how long a key keeps working after it is taken away.
- **`--remember-refused`** is the same for a refused key. Keep it short: a key refused while the server was mid-restart is refused that long.
- **`--remember-name`** is how long an address keeps the name of whoever last signed in from it.

## A server that cannot be asked

A key that cannot be judged is refused with a 503, which does not tell an app its key is bad. A key already in memory still passes. `--pass-when-unreachable` passes instead, which leaves the unchecked paths open for as long as the server is slow.

`--timeout` is how long the server has to answer.

## Made-up keys

An address that sends `--tries` refused keys in a minute has its next unknown key refused with a 429, and the server is not asked. Keys already accepted still pass. `-1` takes the limit off.

## The settings file

The program reads `~/.crosscheckauth`, or the file `--config` names. Keys are the flag names in capitals, with an underscore between words:

```env
KIND=emby
SERVER=http://emby:8096
ALLOW_HTTP_FOR=emby:8096
WATCH=true
```

A key that names no setting stops the start.

## Logging

Decisions go to standard output, one line each. What the program says of itself goes to standard error: warnings and errors unless `--log` asks for more. `--log trace` shows each question put to the server, with every key blanked.
