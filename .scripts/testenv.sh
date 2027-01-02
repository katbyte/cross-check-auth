#!/usr/bin/env bash
#
# Bring up a throwaway Emby, Jellyfin or Audiobookshelf in Docker with one
# film that has a subtitle beside it, or one audiobook with a cover, complete
# its setup, mint an API key, make an ordinary account, put a Traefik in front
# of it that asks cross-check-auth about every request, and print the
# environment the live tests need.
#
#   eval "$(CROSS_CHECK_AUTH_TEST_KIND=emby .scripts/testenv.sh up)"   # start, export CROSS_CHECK_AUTH_TEST_*
#   CROSS_CHECK_AUTH_TEST_KIND=emby .scripts/testenv.sh down            # stop and remove everything
#
# CROSS_CHECK_AUTH_TEST_KIND is emby, jellyfin or audiobookshelf; all three can
# be up at once.
#
# cross-check-auth itself is not started here: the tests run it on this machine,
# with the settings each needs, at the address Traefik is told to ask.
#
# The server is given a proxy nothing listens on, so nothing it would ask of
# the internet leaves the container. It is embyfin-exporter's
# .scripts/testenv.sh cut down to what a program that only checks keys needs.

set -euo pipefail

KIND="${CROSS_CHECK_AUTH_TEST_KIND:-}"
case "$KIND" in
  emby)
    IMAGE="${CROSS_CHECK_AUTH_TEST_IMAGE:-emby/embyserver:latest}"
    PORT="${CROSS_CHECK_AUTH_TEST_PORT:-19297}"
    INSIDE_PORT=8096
    ;;
  jellyfin)
    IMAGE="${CROSS_CHECK_AUTH_TEST_IMAGE:-jellyfin/jellyfin:latest}"
    PORT="${CROSS_CHECK_AUTH_TEST_PORT:-19397}"
    INSIDE_PORT=8096
    ;;
  audiobookshelf)
    IMAGE="${CROSS_CHECK_AUTH_TEST_IMAGE:-ghcr.io/advplyr/audiobookshelf:latest}"
    PORT="${CROSS_CHECK_AUTH_TEST_PORT:-19497}"
    INSIDE_PORT=80
    ;;
  *)
    echo "CROSS_CHECK_AUTH_TEST_KIND=$KIND: want emby, jellyfin or audiobookshelf" >&2
    exit 1
    ;;
esac

NAME="${CROSS_CHECK_AUTH_TEST_CONTAINER:-cross-check-auth-test-${KIND}}"
# the proxy in front of the server, and the network the two share
PROXY_IMAGE="${CROSS_CHECK_AUTH_TEST_PROXY_IMAGE:-traefik:v3.7}"
PROXY_NAME="${NAME}-traefik"
PROXY_PORT="${CROSS_CHECK_AUTH_TEST_PROXY_PORT:-$((PORT + 1))}"
NETWORK="${NAME}-net"
# where the tests run cross-check-auth, and Traefik asks it
GATE_PORT="${CROSS_CHECK_AUTH_TEST_GATE_PORT:-$((PORT + 2))}"
# not TMPDIR: on macOS that is /var/folders/..., which Docker does not share
# by default, and the bind mounts silently come up empty
DATA="${CROSS_CHECK_AUTH_TEST_DATA:-${HOME}/.cache/cross-check-auth/testenv/${KIND}}"
ADMIN="wendy"
PASSWORD="cross-check-auth-test"
# a second, ordinary account: the viewer whose key the tests check
VIEWER="alice"
FILM="Alien (1979)"
AUTHOR="Mary Shelley"
BOOK="Frankenstein"
URL="http://127.0.0.1:${PORT}"
PROXY_URL="http://127.0.0.1:${PROXY_PORT}"

log() { echo "==> $*" >&2; }

# api METHOD PATH [BODY] [TOKEN] - curl against the test server, failing
# loudly. The key goes where each server reads one: Jellyfin no longer reads
# Emby's header.
api() {
  local method=$1 path=$2 body=${3:-} token=${4:-}
  local args=(-fsS -X "$method" "${URL}${path}" -H 'Content-Type: application/json')
  [ -n "$token" ] && args+=(-H "X-Emby-Token: ${token}" -H "Authorization: MediaBrowser Token=\"${token}\"")
  [ -n "$body" ] && args+=(-d "$body")
  curl "${args[@]}"
}

# film_count TOKEN - how many films the server has found
film_count() {
  api GET '/Items?Recursive=true&IncludeItemTypes=Movie' '' "$1" | jq -r .TotalRecordCount
}

# wipe_data removes the data directory. The container writes its config as
# its own user, and on Linux those files land in the bind mount owned by
# someone the calling user is not. A throwaway root container always can.
wipe_data() {
  [ -d "${DATA}" ] || return 0
  rm -rf "${DATA}" 2>/dev/null && return 0

  log "removing container-owned files"
  docker run --rm -v "${DATA}:/data" mirror.gcr.io/library/alpine:3 sh -c 'rm -rf /data/..?* /data/.[!.]* /data/*' >/dev/null 2>&1 ||
    docker run --rm -v "${DATA}:/data" alpine:3 sh -c 'rm -rf /data/..?* /data/.[!.]* /data/*' >/dev/null 2>&1 || true
  rm -rf "${DATA}" 2>/dev/null || true
}

# fixtures lays out what the server will hold: for Audiobookshelf one
# audiobook, and for the others one film.
fixtures() {
  log "generating fixtures under ${DATA}"
  wipe_data
  if [ "$KIND" = "audiobookshelf" ]; then book_fixtures; else film_fixtures; fi
}

# film_fixtures lays out one film: two seconds of a test pattern, and a
# subtitle file beside it for the server to offer.
film_fixtures() {
  mkdir -p "${DATA}/media/films/${FILM}" "${DATA}/config"
  # a file inside the film's own, as a film carries its subtitle fonts, and a poster beside it: both are things a server hands out
  printf 'a file carried inside the film\n' > "${DATA}/attachment.txt"
  ffmpeg -nostdin -loglevel error -y -f lavfi -i "testsrc2=s=640x360:r=24" -f lavfi -i "sine=frequency=440:sample_rate=44100" -t 2 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest -attach "${DATA}/attachment.txt" -metadata:s:t mimetype=text/plain -metadata:s:t filename=attachment.txt "${DATA}/media/films/${FILM}/${FILM}.mkv"
  ffmpeg -nostdin -loglevel error -y -f lavfi -i "testsrc2=s=600x900" -frames:v 1 "${DATA}/media/films/${FILM}/poster.jpg"
  printf '1\n00:00:00,000 --> 00:00:01,500\nIn space no one can hear you scream.\n' > "${DATA}/media/films/${FILM}/${FILM}.en.srt"
}

# book_fixtures lays out one audiobook: twenty seconds of a tone, long enough
# to be cut into pieces when it is streamed, and a cover beside it.
book_fixtures() {
  mkdir -p "${DATA}/media/${AUTHOR}/${BOOK}" "${DATA}/config" "${DATA}/metadata"
  ffmpeg -nostdin -loglevel error -y -f lavfi -i "sine=frequency=440:sample_rate=44100" -t 20 -c:a libmp3lame -b:a 64k -metadata "title=${BOOK}" -metadata "album=${BOOK}" -metadata "artist=${AUTHOR}" "${DATA}/media/${AUTHOR}/${BOOK}/${BOOK}.mp3"
  ffmpeg -nostdin -loglevel error -y -f lavfi -i "testsrc2=s=600x600" -frames:v 1 "${DATA}/media/${AUTHOR}/${BOOK}/cover.jpg"
}

# pull_image IMAGE fetches an image when this machine does not have it: from
# Google's mirror of Docker Hub, and from Docker Hub itself when the mirror
# does not give it, since Docker Hub limits how much an address pulls. An
# image that names another registry, as Audiobookshelf's does, comes from there.
pull_image() {
  local image=$1 mirrored="mirror.gcr.io/$1"
  docker image inspect "$image" >/dev/null 2>&1 && return 0
  case "${image%%/*}" in
    *.*)
      docker pull -q "$image" >/dev/null || { echo "could not pull ${image}" >&2; exit 1; }
      return 0
      ;;
  esac
  # an official image, one with no owner in its name, is under library/ there
  case "$image" in */*) ;; *) mirrored="mirror.gcr.io/library/${image}" ;; esac
  if docker pull -q "$mirrored" >/dev/null 2>&1; then
    docker tag "$mirrored" "$image"
    return 0
  fi
  log "mirror.gcr.io would not give ${image}: taking it from Docker Hub"
  docker pull -q "$image" >/dev/null || {
    echo "could not pull ${image} from mirror.gcr.io or from Docker Hub" >&2
    exit 1
  }
}

# gate_address is where the tests must run cross-check-auth for Traefik, in its
# container, to reach it. Docker Desktop carries host.docker.internal to this
# machine's own loopback. On Linux it is the address of Docker's bridge, so
# that is where cross-check-auth has to listen.
gate_address() {
  if [ "$(uname)" = "Linux" ]; then
    echo "$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}'):${GATE_PORT}"
  else
    echo "127.0.0.1:${GATE_PORT}"
  fi
}

# proxy starts Traefik in front of the server. Every request goes past
# cross-check-auth first, and the names it answers a pass with are copied onto
# the request and kept in the access log. docs/proxies.md gives a reader this
# same configuration, so what is tested is what is documented.
proxy() {
  pull_image "$PROXY_IMAGE"
  mkdir -p "${DATA}/traefik"
  cat > "${DATA}/traefik/dynamic.yml" <<YAML
http:
  routers:
    media:
      rule: "PathPrefix(\`/\`)"
      entryPoints: [web]
      middlewares: [cross-check-auth]
      service: media
  middlewares:
    cross-check-auth:
      forwardAuth:
        address: "http://host.docker.internal:${GATE_PORT}/"
        trustForwardHeader: false
        maxResponseBodySize: 4096
        authResponseHeaders:
          - X-Cross-Check-Auth-User
          - X-Cross-Check-Auth-User-From
  services:
    media:
      loadBalancer:
        servers:
          - url: "http://${NAME}:${INSIDE_PORT}"
YAML

  log "starting ${PROXY_IMAGE} as ${PROXY_NAME} on ${PROXY_PORT}"
  docker run -d --name "$PROXY_NAME" --network "$NETWORK" --add-host=host.docker.internal:host-gateway -p "127.0.0.1:${PROXY_PORT}:80" -v "${DATA}/traefik:/etc/traefik/dynamic:ro" "$PROXY_IMAGE" \
    --entrypoints.web.address=:80 \
    --providers.file.filename=/etc/traefik/dynamic/dynamic.yml \
    --accesslog=true --accesslog.format=json \
    --accesslog.fields.headers.defaultmode=drop \
    --accesslog.fields.headers.names.X-Cross-Check-Auth-User=keep \
    --accesslog.fields.headers.names.X-Cross-Check-Auth-User-From=keep >/dev/null

  # with nothing listening where it asks, Traefik refuses: any answer at all says it is up
  wait_for "the proxy to answer" 30 "curl -s -o /dev/null ${PROXY_URL}/"
}

# retry TRIES COMMAND... - run a command until it succeeds
retry() {
  local tries=$1
  shift
  for _ in $(seq "$tries"); do
    if "$@"; then return 0; fi
    sleep 2
  done
  echo "giving up on: $*" >&2
  return 1
}

# wait_for WHAT TRIES COMMAND
wait_for() {
  local what=$1 tries=$2 cmd=$3
  log "waiting for ${what}"
  for _ in $(seq "$tries"); do
    if eval "$cmd" >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  echo "timed out waiting for ${what}" >&2
  docker logs "$NAME" 2>&1 | tail -40 >&2
  return 1
}

# logs prints what the server itself wrote. Emby logs to
# /config/logs/embyserver.txt rather than stdout.
logs() {
  echo "==> docker logs ${PROXY_NAME}" >&2
  docker logs "$PROXY_NAME" 2>&1 | tail -40 >&2 || true
  echo "==> docker logs ${NAME}" >&2
  docker logs "$NAME" 2>&1 | tail -40 >&2 || true
  for f in "${DATA}"/config/logs/*.txt; do
    [ -f "$f" ] || continue
    echo "==> ${f} (tail)" >&2
    tail -60 "$f" >&2
    echo >&2
  done
}

# start runs the server's container. It is given a proxy nothing listens on,
# and NO_PROXY carries the container's own name: Emby pings itself over HTTP
# on startup, and that has no business going to a proxy that is not there.
start() {
  log "starting ${IMAGE} as ${NAME} on ${PORT}"
  local settings=(-v "${DATA}/config:/config")
  case "$KIND" in
    jellyfin) settings+=(-v "${DATA}/media:/media" -v "${DATA}/cache:/cache") ;;
    emby) settings+=(-v "${DATA}/media:/media") ;;
    audiobookshelf)
      # the suite signs in more often in ten minutes than Audiobookshelf allows an address, so its limit on that is off
      settings+=(-v "${DATA}/media:/audiobooks" -v "${DATA}/metadata:/metadata" -e "RATE_LIMIT_AUTH_MAX=0")
      # how many seconds a key from signing in lasts, for watching an app renew one without waiting an hour
      [ -n "${CROSS_CHECK_AUTH_TEST_KEY_LASTS:-}" ] && settings+=(-e "ACCESS_TOKEN_EXPIRY=${CROSS_CHECK_AUTH_TEST_KEY_LASTS}")
      ;;
  esac
  docker run -d --name "$NAME" --network "$NETWORK" -p "127.0.0.1:${PORT}:${INSIDE_PORT}" --hostname "$NAME" -e "HTTP_PROXY=http://127.0.0.1:9" -e "HTTPS_PROXY=http://127.0.0.1:9" -e "http_proxy=http://127.0.0.1:9" -e "https_proxy=http://127.0.0.1:9" -e "NO_PROXY=localhost,127.0.0.1,${NAME}" "${settings[@]}" "$IMAGE" >/dev/null
}

# KEY is an administrator's API key, which each kind's setup leaves here.
KEY=""

# setup_films takes an Emby or a Jellyfin from its first start to one film, an
# administrator with an API key and a viewer.
setup_films() {
  wait_for "the server to answer /Startup/User" 90 "curl -fsS ${URL}/Startup/User"

  # the first-run wizard, the way the web client drives it. Emby creates the
  # first user before the wizard and POST /Startup/User renames it; Jellyfin
  # creates it from the same call.
  log "completing the setup wizard"
  retry 15 api POST /Startup/Configuration '{"UICulture":"en-US","MetadataCountryCode":"US","PreferredMetadataLanguage":"en"} ' >/dev/null
  retry 15 api POST /Startup/User "$(jq -n --arg u "$ADMIN" --arg p "$PASSWORD" '{Name: $u, Password: $p}')" >/dev/null
  if [ "$KIND" = "jellyfin" ]; then
    retry 15 api POST /Startup/RemoteAccess '{"EnableRemoteAccess":true,"EnableAutomaticPortMapping":false}' >/dev/null
  fi
  retry 15 api POST /Startup/Complete >/dev/null

  log "logging in"
  local login access key
  login=$(curl -fsS -X POST "${URL}/Users/AuthenticateByName" -H 'Content-Type: application/json' -H 'X-Emby-Authorization: MediaBrowser Client="cross-check-auth-testenv", Device="testenv", DeviceId="testenv", Version="0"' -H 'Authorization: MediaBrowser Client="cross-check-auth-testenv", Device="testenv", DeviceId="testenv", Version="0"' -d "$(jq -n --arg u "$ADMIN" --arg p "$PASSWORD" '{Username: $u, Pw: $p}')")
  access=$(echo "$login" | jq -r '.AccessToken')
  [ "$access" != "null" ] || { echo "no AccessToken in the login response" >&2; exit 1; }

  log "creating an API key"
  api POST "/Auth/Keys?app=cross-check-auth-test" "" "$access" >/dev/null
  key=$(api GET /Auth/Keys "" "$access" | jq -r '.Items[] | select(.AppName == "cross-check-auth-test") | .AccessToken' | head -1)
  [ -n "$key" ] && [ "$key" != "null" ] || { echo "no API key in the response" >&2; exit 1; }

  log "creating user ${VIEWER}"
  local viewer
  if [ "$KIND" = "jellyfin" ]; then
    viewer=$(api POST /Users/New "$(jq -n --arg u "$VIEWER" --arg p "$PASSWORD" '{Name: $u, Password: $p}')" "$key" | jq -r .Id)
  else
    viewer=$(api POST /Users/New "$(jq -n --arg u "$VIEWER" '{Name: $u}')" "$key" | jq -r .Id)
    api POST "/Users/${viewer}/Password" "$(jq -n --arg p "$PASSWORD" '{NewPw: $p}')" "$key" >/dev/null
  fi
  [ -n "$viewer" ] && [ "$viewer" != "null" ] || { echo "could not create ${VIEWER}" >&2; exit 1; }

  log "adding the films library"
  api POST "/Library/VirtualFolders?name=Films&collectionType=movies&refreshLibrary=true" '{"LibraryOptions":{"PathInfos":[{"Path":"/media/films"}]}}' "$key" >/dev/null
  # a scan that starts before the server has taken in the new folder finds nothing, and is not run again by itself: ask for another now and then
  log "waiting for the film to be scanned"
  for try in $(seq 60); do
    [ "$(film_count "$key" || true)" = 1 ] && break
    [ $((try % 5)) -eq 0 ] && { api POST /Library/Refresh "" "$key" >/dev/null || true; }
    sleep 2
  done
  [ "$(film_count "$key" || true)" = 1 ] || { echo "timed out waiting for the film to be scanned" >&2; logs; exit 1; }

  KEY="$key"
}

# abs METHOD PATH [BODY] [TOKEN] - curl against the test Audiobookshelf,
# failing loudly.
abs() {
  local method=$1 path=$2 body=${3:-} token=${4:-}
  local args=(-fsS -X "$method" "${URL}${path}" -H 'Content-Type: application/json')
  [ -n "$token" ] && args+=(-H "Authorization: Bearer ${token}")
  [ -n "$body" ] && args+=(-d "$body")
  curl "${args[@]}"
}

# book_count TOKEN LIBRARY - how many books the server has found
book_count() {
  abs GET "/api/libraries/$2/items?limit=1" '' "$1" | jq -r .total
}

# setup_audiobookshelf takes an Audiobookshelf from its first start to one
# audiobook, an administrator with an API key and a viewer.
setup_audiobookshelf() {
  wait_for "the server to answer /status" 90 "curl -fsS ${URL}/status"

  log "making the first user"
  retry 15 abs POST /init "$(jq -n --arg u "$ADMIN" --arg p "$PASSWORD" '{newRoot: {username: $u, password: $p}}')" >/dev/null

  log "logging in"
  local login access admin key
  login=$(abs POST /login "$(jq -n --arg u "$ADMIN" --arg p "$PASSWORD" '{username: $u, password: $p}')")
  access=$(echo "$login" | jq -r '.user.accessToken')
  admin=$(echo "$login" | jq -r '.user.id')
  [ -n "$access" ] && [ "$access" != "null" ] || { echo "no accessToken in the login response" >&2; exit 1; }

  log "creating an API key"
  key=$(abs POST /api/api-keys "$(jq -n --arg id "$admin" '{name: "cross-check-auth-test", userId: $id, isActive: true}')" "$access" | jq -r '.apiKey.apiKey')
  [ -n "$key" ] && [ "$key" != "null" ] || { echo "no API key in the response" >&2; exit 1; }

  log "creating user ${VIEWER}"
  local viewer
  viewer=$(abs POST /api/users "$(jq -n --arg u "$VIEWER" --arg p "$PASSWORD" '{username: $u, password: $p, type: "user", isActive: true}')" "$key" | jq -r '.user.id')
  [ -n "$viewer" ] && [ "$viewer" != "null" ] || { echo "could not create ${VIEWER}" >&2; exit 1; }

  log "adding the books library"
  local library
  library=$(abs POST /api/libraries '{"name":"Books","mediaType":"book","folders":[{"fullPath":"/audiobooks"}]}' "$key" | jq -r '.id')
  [ -n "$library" ] && [ "$library" != "null" ] || { echo "could not create the library" >&2; exit 1; }

  log "waiting for the book to be scanned"
  for try in $(seq 60); do
    [ "$(book_count "$key" "$library" || true)" = 1 ] && break
    [ $((try % 5)) -eq 1 ] && { abs POST "/api/libraries/${library}/scan" "" "$key" >/dev/null || true; }
    sleep 2
  done
  [ "$(book_count "$key" "$library" || true)" = 1 ] || { echo "timed out waiting for the book to be scanned" >&2; logs; exit 1; }

  KEY="$key"
}

up() {
  command -v ffmpeg >/dev/null || { echo "ffmpeg is required to generate fixtures" >&2; exit 1; }
  command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }
  command -v docker >/dev/null || { echo "docker is required" >&2; exit 1; }

  down >/dev/null 2>&1 || true
  fixtures
  pull_image "$IMAGE"
  docker network create "$NETWORK" >/dev/null

  start
  if [ "$KIND" = "audiobookshelf" ]; then setup_audiobookshelf; else setup_films; fi

  proxy

  # consumed with eval "$(.scripts/testenv.sh up)"
  echo "export CROSS_CHECK_AUTH_TEST_KIND='${KIND}'"
  echo "export CROSS_CHECK_AUTH_TEST_SERVER='${URL}'"
  echo "export CROSS_CHECK_AUTH_TEST_TOKEN='${KEY}'"
  echo "export CROSS_CHECK_AUTH_TEST_ADMIN='${ADMIN}'"
  echo "export CROSS_CHECK_AUTH_TEST_VIEWER='${VIEWER}'"
  echo "export CROSS_CHECK_AUTH_TEST_PASSWORD='${PASSWORD}'"
  # the same server through Traefik, and where Traefik asks cross-check-auth
  echo "export CROSS_CHECK_AUTH_TEST_PROXY='${PROXY_URL}'"
  echo "export CROSS_CHECK_AUTH_TEST_LISTEN='$(gate_address)'"
  # for the tests that stop the server answering, and read the proxy's log
  echo "export CROSS_CHECK_AUTH_TEST_CONTAINER='${NAME}'"
  echo "export CROSS_CHECK_AUTH_TEST_PROXY_CONTAINER='${PROXY_NAME}'"
}

down() {
  log "removing ${NAME}"
  docker rm -f "$NAME" "$PROXY_NAME" >/dev/null 2>&1 || true
  docker network rm "$NETWORK" >/dev/null 2>&1 || true
  wipe_data
}

case "${1:-up}" in
  up) up ;;
  down) down ;;
  logs) logs ;;           # what the server wrote about itself, for a failing run
  image) echo "$IMAGE" ;; # the image this kind runs, for a docker pull
  *) echo "usage: CROSS_CHECK_AUTH_TEST_KIND=emby|jellyfin|audiobookshelf $0 [up|down|logs|image]" >&2; exit 1 ;;
esac
