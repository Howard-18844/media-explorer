FROM node:22-bookworm-slim AS web
WORKDIR /web
COPY web/ /web/
RUN if [ -f package.json ]; then npm ci && npm run build; else mkdir -p dist; fi

FROM golang:1.26-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/dist/ /src/web/dist/
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/media-explorer ./cmd/media-explorer

FROM golang:1.26-trixie AS test
RUN sed -i 's/^Components: main$/Components: main non-free non-free-firmware/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update \
 && apt-get install -y --no-install-recommends \
      ffmpeg libvips-tools libimage-exiftool-perl libheif-plugin-x265 libheif-plugin-libde265 \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /src

FROM debian:trixie-slim AS runtime
RUN sed -i 's/^Components: main$/Components: main non-free non-free-firmware/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update \
 && apt-get install -y --no-install-recommends \
      ffmpeg libvips-tools libimage-exiftool-perl intel-media-va-driver-non-free \
      vainfo libheif-plugin-libde265 ca-certificates tini curl \
 && rm -rf /var/lib/apt/lists/*
RUN groupadd -g 1000 me && useradd -u 1000 -g 1000 -m -s /usr/sbin/nologin me \
 && mkdir -p /data /media && chown me:me /data
COPY --from=build /out/media-explorer /usr/local/bin/media-explorer
ENV ME_DATA_DIR=/data ME_MEDIA_ROOTS=/media
USER me
EXPOSE 8750
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD curl -fsS "http://127.0.0.1:${ME_PORT:-8750}/api/health" || exit 1
# Low CPU priority (nice 10): the app and the ffmpeg/vips work it starts give
# way to Jellyfin, Emby and other services when they need the CPU.
ENTRYPOINT ["tini","--","nice","-n","10","/usr/local/bin/media-explorer"]
