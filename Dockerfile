# build with the vendored deps, then ship the static binary on alpine: small, but keeps a shell
# so you can `docker exec -it cross-check-auth sh` to poke at things. runs as a non-root user.
# make docker passes VERSION/COMMIT from git; a bare `docker build .` reports "dev".
#
# REGISTRY is where the two base images come from: Google's mirror of Docker Hub, which holds
# the same images, unless a build says otherwise. Docker Hub itself (docker.io/library) limits
# how much an address may pull, which a CI runner's shared address runs into; CI builds again
# from it when the mirror gives nothing. Nothing here needs a newer Dockerfile syntax than every
# builder has, so no syntax image is named: that was a third thing to fetch before a build.
ARG GO_VERSION=1.27
ARG ALPINE_VERSION=3.25
ARG REGISTRY=mirror.gcr.io/library

FROM ${REGISTRY}/golang:${GO_VERSION}-alpine AS build
ARG VERSION=dev
ARG COMMIT=unknown
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -mod=vendor \
      -ldflags "-s -w \
        -X github.com/katbyte/go-kt/version.Version=${VERSION} \
        -X github.com/katbyte/go-kt/version.GitCommit=${COMMIT}" \
      -o /cross-check-auth .

FROM ${REGISTRY}/alpine:${ALPINE_VERSION}
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H -u 65532 crosscheck \
    && mkdir -p /var/lib/cross-check-auth \
    && chown crosscheck:crosscheck /var/lib/cross-check-auth \
    && chmod 0700 /var/lib/cross-check-auth
COPY --from=build /cross-check-auth /usr/local/bin/cross-check-auth
USER crosscheck
# set CROSS_CHECK_AUTH_KIND and CROSS_CHECK_AUTH_SERVER at runtime.
# the healthcheck assumes the default port.
ENV CROSS_CHECK_AUTH_LISTEN=:8099
# who is signed in at each address, kept across restarts: addresses and names, never keys
ENV CROSS_CHECK_AUTH_STATE=/var/lib/cross-check-auth/state.json
VOLUME /var/lib/cross-check-auth
EXPOSE 8099
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD wget -q --spider http://127.0.0.1:8099/healthz || exit 1
ENTRYPOINT ["cross-check-auth"]
CMD ["serve"]
