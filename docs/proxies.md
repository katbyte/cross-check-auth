# The proxy's side

The proxy asks cross-check-auth about each request before passing it on, and passes it only on a 2xx. Traefik's setup is the one the tests run. The nginx and Caddy ones are written from each proxy's documentation and are not tested here.

Keep cross-check-auth where only the proxy can reach it. Anyone who can ask it directly can try keys on it.

In Docker, give it a network that holds only it, the proxy and the server, and publish no port. Nothing else can ask it, and if it were broken into it could reach nothing else. [`docker-compose.yml`](../docker-compose.yml) does this, and runs it read-only with no privileges. The image holds no shell.

## Traefik

```yaml
http:
  routers:
    media:
      rule: "Host(`media.example.net`)"
      middlewares: [cross-check-auth]
      service: media
  middlewares:
    cross-check-auth:
      forwardAuth:
        address: "http://cross-check-auth:8099/"
        trustForwardHeader: false
        maxResponseBodySize: 4096
        authResponseHeaders:
          - X-Cross-Check-Auth-User
          - X-Cross-Check-Auth-User-From
  services:
    media:
      loadBalancer:
        servers:
          - url: "http://emby:8096"
```

`trustForwardHeader: false` has Traefik say where a request came from itself, taking nothing the request claims. `maxResponseBodySize` caps the answer Traefik will read; cross-check-auth's are under a hundred bytes. It needs Traefik 3.6.9 or later: leave it out on an older one. With another proxy in front of Traefik, set `trustForwardHeader: true` and name that proxy in the entry point's `forwardedHeaders.trustedIPs`.

`authResponseHeaders` copies the two names onto the request, replacing any the request brought with it. To keep them in the access log:

```text
--accesslog=true
--accesslog.format=json
--accesslog.fields.headers.names.X-Cross-Check-Auth-User=keep
--accesslog.fields.headers.names.X-Cross-Check-Auth-User-From=keep
```

They appear there as `request_X-Cross-Check-Auth-User` and `request_X-Cross-Check-Auth-User-From`.

On a refused request those two hold whatever the request brought, so do not trust them there. Read `downstream_X-Cross-Check-Auth-User-From`, which is the refusal's own word: `memory` when someone signed in from that address lately, and missing for a stranger. A rule that bans on refusals, such as one in CrowdSec, should count only the lines where it is missing.

## nginx

```nginx
location / {
    auth_request /cross-check-auth;
    auth_request_set $cross_check_auth_user $upstream_http_x_cross_check_auth_user;
    auth_request_set $cross_check_auth_from $upstream_http_x_cross_check_auth_user_from;
    proxy_set_header X-Cross-Check-Auth-User $cross_check_auth_user;
    proxy_set_header X-Cross-Check-Auth-User-From $cross_check_auth_from;
    proxy_pass http://emby:8096;
}

location = /cross-check-auth {
    internal;
    proxy_pass http://cross-check-auth:8099/;
    proxy_pass_request_body off;
    proxy_set_header Content-Length "";
    proxy_set_header X-Original-Method $request_method;
    proxy_set_header X-Original-URI $request_uri;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
```

nginx takes only a 2xx, a 401 or a 403 from the check. The 429 and 503 below reach the user as a 500.

## Caddy

```caddyfile
media.example.net {
    forward_auth cross-check-auth:8099 {
        uri /
        copy_headers X-Cross-Check-Auth-User X-Cross-Check-Auth-User-From
    }
    reverse_proxy emby:8096
}
```

## Send every request, not a list

A route that sends only the unchecked paths past cross-check-auth matches how a path is spelled, and the server reads many spellings as the same place: another case, `..` in the middle, a letter percent-encoded. A request spelled the other way misses the route and reaches the server unasked.

Sent every request, cross-check-auth needs a key on all of them but the few that carry none by their nature, and passes those only when spelled plainly. `cross-check-auth paths --kind emby` lists both.

Start with `--watch`. An app that asks for something with no key shows up as `would refuse` with `key=nowhere`, before anything breaks.

## What the proxy has to say

cross-check-auth reads the user's request from the headers the proxy adds, and the user's own headers, which the proxy passes along:

- the method, from `X-Forwarded-Method` or `X-Original-Method`
- the address, from `X-Forwarded-Uri` or `X-Original-URI`
- where it came from, from the last entry of `X-Forwarded-For`

With no address given, nothing counts as a path that needs no key.

When another proxy sits in front of the one that asks, name it with `--trusted-proxies` so its word on where a request came from is taken. Otherwise every user looks like that proxy, and they share its limit on refused keys.

## What it answers

| Status | Meaning |
|---|---|
| 200 | pass |
| 401 | no key, or one the server refused |
| 429 | too many refused keys from this address in a minute |
| 503 | the server could not be asked |

`/healthz` answers 200 while it is up. `cross-check-auth health` asks it, and is the image's health check.
