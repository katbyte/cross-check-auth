# The proxy's side

The proxy asks crosscheckauth about each request before passing it on, and passes it only on a 2xx. Traefik's setup is the one the tests run. The nginx and Caddy ones are written from each proxy's documentation and are not tested here.

Keep crosscheckauth where only the proxy can reach it. Anyone who can ask it directly can try keys on it.

## Traefik

```yaml
http:
  routers:
    media:
      rule: "Host(`media.example.net`)"
      middlewares: [crosscheckauth]
      service: media
  middlewares:
    crosscheckauth:
      forwardAuth:
        address: "http://crosscheckauth:8099/"
        authResponseHeaders:
          - X-Crosscheckauth-User
          - X-Crosscheckauth-User-From
  services:
    media:
      loadBalancer:
        servers:
          - url: "http://emby:8096"
```

`authResponseHeaders` copies the two names onto the request, replacing any the request brought with it. To keep them in the access log:

```text
--accesslog=true
--accesslog.format=json
--accesslog.fields.headers.names.X-Crosscheckauth-User=keep
--accesslog.fields.headers.names.X-Crosscheckauth-User-From=keep
```

They appear there as `request_X-Crosscheckauth-User` and `request_X-Crosscheckauth-User-From`.

## nginx

```nginx
location / {
    auth_request /crosscheckauth;
    auth_request_set $crosscheckauth_user $upstream_http_x_crosscheckauth_user;
    auth_request_set $crosscheckauth_from $upstream_http_x_crosscheckauth_user_from;
    proxy_set_header X-Crosscheckauth-User $crosscheckauth_user;
    proxy_set_header X-Crosscheckauth-User-From $crosscheckauth_from;
    proxy_pass http://emby:8096;
}

location = /crosscheckauth {
    internal;
    proxy_pass http://crosscheckauth:8099/;
    proxy_pass_request_body off;
    proxy_set_header Content-Length "";
    proxy_set_header X-Original-Method $request_method;
    proxy_set_header X-Original-URI $request_uri;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
```

nginx takes only a 2xx, a 401 or a 403 from the check. The 429 and 503 below reach the viewer as a 500.

## Caddy

```caddyfile
media.example.net {
    forward_auth crosscheckauth:8099 {
        uri /
        copy_headers X-Crosscheckauth-User X-Crosscheckauth-User-From
    }
    reverse_proxy emby:8096
}
```

## Send every request, not a list

A route that sends only the unchecked paths past crosscheckauth matches how a path is spelled, and the server reads many spellings as the same place: another case, `..` in the middle, a letter percent-encoded. A request spelled the other way misses the route and reaches the server unasked.

Sent every request, crosscheckauth needs a key on all of them but the few that carry none by their nature, and passes those only when spelled plainly. `crosscheckauth paths --kind emby` lists both.

Start with `--watch`. An app that asks for something with no key shows up as `would refuse` with `key=nowhere`, before anything breaks.

## What the proxy has to say

crosscheckauth reads the viewer's request from the headers the proxy adds, and the viewer's own headers, which the proxy passes along:

- the method, from `X-Forwarded-Method` or `X-Original-Method`
- the address, from `X-Forwarded-Uri` or `X-Original-URI`
- where it came from, from the last entry of `X-Forwarded-For`

With no address given, nothing counts as a path that needs no key.

When another proxy sits in front of the one that asks, name it with `--trusted-proxies` so its word on where a request came from is taken. Otherwise every viewer looks like that proxy, and they share its limit on refused keys.

## What it answers

| Status | Meaning |
|---|---|
| 200 | pass |
| 401 | no key, or one the server refused |
| 429 | too many refused keys from this address in a minute |
| 503 | the server could not be asked |

`/healthz` answers 200 while it is up.
