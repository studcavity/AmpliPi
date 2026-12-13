# Builds the binaries AmpliPi ships in bin/<arch>/ on Debian 12 (Bookworm, the base OS), see bin/README.md.
# Every third-party source is pinned to a commit and checked out by hash, so a moved tag can't change the build.
# Build with bin/build.bash; --platform picks the architecture (linux/amd64 = x64, linux/arm/v7 = arm, linux/arm64 = arm64).
FROM debian:bookworm AS base
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends build-essential ca-certificates git pkg-config \
    && rm -rf /var/lib/apt/lists/*

# fetch <url> <commit> <dir>: shallow clone of exactly one commit
RUN printf '%s\n' '#!/bin/sh' 'set -e' 'git init -q "$3" && cd "$3"' 'git fetch -q --depth 1 "$1" "$2"' \
    'git checkout -q FETCH_HEAD' '[ "$(git rev-parse HEAD)" = "$2" ]' > /usr/local/bin/fetch && chmod +x /usr/local/bin/fetch

FROM base AS find_lms_server
COPY streams/find_lms_server.c /src/
RUN mkdir -p /out && gcc -O2 -o /out/find_lms_server /src/find_lms_server.c

FROM base AS pianobar
RUN apt-get update && apt-get install -y --no-install-recommends libao-dev libcurl4-gnutls-dev libgcrypt20-dev libjson-c-dev \
    libavcodec-dev libavfilter-dev libavformat-dev libavutil-dev && rm -rf /var/lib/apt/lists/*
# 2024.12.21
RUN fetch https://github.com/PromyLOPh/pianobar.git 6f4e4cac83d15cc5cb921dcb01625e40724809f1 /src
RUN make -C /src -j"$(nproc)" && mkdir -p /out && cp /src/pianobar /out/

FROM base AS shairport-sync
RUN apt-get update && apt-get install -y --no-install-recommends xmltoman autoconf automake libtool libpopt-dev libconfig-dev \
    libasound2-dev libavahi-client-dev libssl-dev libsoxr-dev libplist-dev libsodium-dev libavutil-dev libavcodec-dev \
    libavformat-dev uuid-dev xxd libgcrypt20-dev libglib2.0-dev && rm -rf /var/lib/apt/lists/*
# 4.3.7
RUN fetch https://github.com/mikebrady/shairport-sync.git 0b1c4391ffd398e7b145eb4b98416261380adeea /src
WORKDIR /src
RUN autoreconf -if
ARG FLAGS="--sysconfdir=/etc --with-alsa --with-soxr --with-avahi --with-ssl=openssl --with-systemd --with-metadata --with-mpris-interface"
RUN ./configure $FLAGS --with-airplay-2 && make -j"$(nproc)" && mkdir -p /out && cp shairport-sync /out/shairport-sync-ap2
RUN make clean && ./configure $FLAGS && make -j"$(nproc)" && cp shairport-sync /out/shairport-sync

# go-librespot's go.mod needs a newer Go than Debian ships, so this stage uses the official Go image (also Bookworm)
FROM golang:1.25-bookworm AS go-librespot
RUN apt-get update && apt-get install -y --no-install-recommends libasound2-dev libflac-dev libmpg123-dev libogg-dev libvorbis-dev git && rm -rf /var/lib/apt/lists/*
# v0.10.8
RUN git init -q /src && cd /src && git fetch -q --depth 1 https://github.com/devgianlu/go-librespot.git e03bec6f0ee6308ddfdcc870da9f743bdea1fe99 \
    && git checkout -q FETCH_HEAD && [ "$(git rev-parse HEAD)" = e03bec6f0ee6308ddfdcc870da9f743bdea1fe99 ]
RUN cd /src && go build -trimpath -o /out/go-librespot ./cmd/daemon

# what gets exported: x64 and arm get everything, arm64 only needs find_lms_server (see bin/build.bash)
FROM scratch AS all
COPY --from=find_lms_server /out/ /
COPY --from=pianobar /out/ /
COPY --from=shairport-sync /out/ /
COPY --from=go-librespot /out/ /

FROM scratch AS find_lms_server-only
COPY --from=find_lms_server /out/ /
