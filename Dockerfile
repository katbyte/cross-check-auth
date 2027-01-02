# build with the vendored deps, then ship the static binary and nothing else: no shell and no other program, so someone who broke in would find
# nothing to run. runs as a non-root user. to poke at a running one, borrow its network from a container that has a shell:
# `docker run --rm -it --network container:cross-check-auth alpine`.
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

# what the program needs beside itself, laid out under /image as it will sit in the image: the certificates a server's is checked against, the
# time zones TZ names, and a folder for its state that only its user can read. copied whole, each folder keeps its owner and who may read it
FROM ${REGISTRY}/alpine:${ALPINE_VERSION} AS files
RUN apk add --no-cache ca-certificates tzdata \
    && mkdir -p /image/etc/ssl/certs /image/usr/share /image/var/lib/cross-check-auth \
    && cp /etc/ssl/certs/ca-certificates.crt /image/etc/ssl/certs/ \
    && cp -r /usr/share/zoneinfo /image/usr/share/ \
    && chown 65532:65532 /image/var/lib/cross-check-auth \
    && chmod 0700 /image/var/lib/cross-check-auth

FROM scratch
COPY --from=files /image/ /
COPY --from=build /cross-check-auth /usr/local/bin/cross-check-auth
USER 65532:65532
# set CROSS_CHECK_AUTH_KIND and CROSS_CHECK_AUTH_SERVER at runtime.
ENV CROSS_CHECK_AUTH_LISTEN=:8099
# who is signed in at each address, kept across restarts: addresses and names, never keys
ENV CROSS_CHECK_AUTH_STATE=/var/lib/cross-check-auth/state.json
VOLUME /var/lib/cross-check-auth
EXPOSE 8099
# the program asks itself, wherever CROSS_CHECK_AUTH_LISTEN has it answering
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s CMD ["cross-check-auth", "health"]
ENTRYPOINT ["cross-check-auth"]
CMD ["serve"]
