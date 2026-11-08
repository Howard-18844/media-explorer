# media-explorer

Self-hosted, Windows-Explorer-style media browser. Go backend, Docker Compose deployment, VAAPI (Intel Quick Sync) thumbnails.

## Prerequisites

- Docker with the Compose plugin
- An Intel GPU exposed as `/dev/dri` (for hardware thumbnails)

## Setup

```sh
cp .env.example .env                # set MEDIA_DIR and RENDER_GID
getent group render | cut -d: -f3   # value for RENDER_GID
mkdir -p data && sudo chown 1000:1000 data
docker compose up -d --build
```

Open http://<host>:8750 and create the admin account.

To stamp a version (shown in `/api/health` and the startup log; default `dev`):

```sh
docker compose build --build-arg VERSION=1.0.0
docker compose up -d
```

## Ports

Only 8750 (TCP) is used. It never uses 8096, 8920, 7359 or 1900.

## Hardware check (N95)

```sh
scripts/hwcheck.sh
```

Runs `docker compose exec app ...` from the host. Inside the container, run it with `ME_IN_CONTAINER=1`. It needs `4K/hevc10.mkv` in the media dir (generate it with `testdata/gen-fixtures.sh`), or set `ME_HW_SAMPLE`.

## Tests

```sh
docker compose -f docker-compose.test.yml run --rm test
```

Runs all Go tests, `-race`, and the `integration` tests against real ffmpeg, libvips and exiftool.

### End-to-end (Playwright)

`e2e/` drives the real app in Google Chrome against the fixture library (`testdata/library`, made by `testdata/gen-fixtures.sh`). Each run needs a fresh container, because the first test creates the admin account:

```sh
docker compose -f docker-compose.test.yml down
docker compose -f docker-compose.test.yml up -d --build app-e2e
npm --prefix e2e ci
npx --prefix e2e playwright test --config e2e/playwright.config.ts
docker compose -f docker-compose.test.yml down
```

### Everything

`scripts/test-all.sh` runs `go test ./...`, the web unit tests, the containerised Go tests and the Playwright suite in order.

## Troubleshooting

- `required variable RENDER_GID is missing a value`: copy `.env.example` to `.env` and set `RENDER_GID` to `getent group render | cut -d: -f3`.
- App cannot write to `/data` (permission denied): if `./data` did not exist before the first `docker compose up`, Docker creates it as root. Run `sudo chown 1000:1000 data` and restart.
- Check VAAPI hardware decoding with `scripts/hwcheck.sh`; it prints PASS or FAIL with the reason.
