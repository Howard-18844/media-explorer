# whisper.cpp (MIT) makes subtitles from the sound. It comes first and takes
# nothing from this folder, so it is built once and then comes from the cache.
# Its models are not in the image: they are downloaded from the settings.
# This stage is thrown away, so nothing in it is tidied.
FROM debian:trixie-slim AS whisper
RUN apt-get update \
 && apt-get install -y --no-install-recommends build-essential cmake git ca-certificates
RUN git clone --depth 1 -b v1.9.6 https://github.com/ggml-org/whisper.cpp /whisper
# Not for the CPU that builds: for any with AVX2, as the N95 has.
RUN cd /whisper \
 && cmake -B build -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DGGML_NATIVE=OFF -DGGML_SSE42=ON \
      -DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON -DGGML_BMI2=ON -DGGML_OPENMP=OFF \
 && cmake --build build -j "$(nproc)" --config Release --target whisper-cli \
 && cp build/bin/whisper-cli LICENSE /usr/local/share/

FROM node:22-bookworm-slim AS web
WORKDIR /web
# The packages first: they are installed again only when the list of them changes.
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --prefer-offline --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# Only what the program is made of, so that other files do not cause a build.
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /web/dist/ web/dist/
ARG VERSION=dev
# What was compiled before is kept, so only changed packages are compiled.
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/media-explorer ./cmd/media-explorer

FROM golang:1.26-trixie AS test
RUN sed -i 's/^Components: main$/Components: main non-free non-free-firmware/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update \
 && apt-get install -y --no-install-recommends \
      ffmpeg libvips-tools libimage-exiftool-perl libheif-plugin-x265 libheif-plugin-libde265 \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /src

# Google's own Colab tool (Apache-2.0), for ASMR subtitles while the PC is off.
FROM debian:trixie-slim AS colab
RUN apt-get update && apt-get install -y --no-install-recommends python3 python3-venv
RUN python3 -m venv /opt/colab \
 && /opt/colab/bin/pip install --no-cache-dir --disable-pip-version-check google-colab-cli==0.8.1 keyrings.alt==5.0.2 \
 && /opt/colab/bin/pip uninstall -y pip

FROM debian:trixie-slim AS runtime
RUN sed -i 's/^Components: main$/Components: main non-free non-free-firmware/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update \
 && apt-get install -y --no-install-recommends \
      ffmpeg libvips-tools libimage-exiftool-perl intel-media-va-driver-non-free \
      vainfo libheif-plugin-libde265 ca-certificates tini curl python3 \
 && rm -rf /var/lib/apt/lists/*
RUN groupadd -g 1000 me && useradd -u 1000 -g 1000 -m -s /usr/sbin/nologin me \
 && mkdir -p /data /media && chown me:me /data
COPY --from=whisper /usr/local/share/whisper-cli /usr/local/bin/whisper-cli
COPY --from=whisper /usr/local/share/LICENSE /usr/local/share/doc/whisper.cpp/LICENSE
COPY --from=colab /opt/colab /opt/colab
COPY --from=build /out/media-explorer /usr/local/bin/media-explorer
ENV ME_DATA_DIR=/data ME_MEDIA_ROOTS=/media
USER me
EXPOSE 8750
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD curl -fsS "http://127.0.0.1:${ME_PORT:-8750}/api/health" || exit 1
# Low CPU priority (nice 10): the app and the ffmpeg/vips work it starts give
# way to Jellyfin, Emby and other services when they need the CPU.
ENTRYPOINT ["tini","--","nice","-n","10","/usr/local/bin/media-explorer"]
