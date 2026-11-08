#!/usr/bin/env bash
# Runs every test suite once: Go, web unit tests, containerised integration tests, Playwright e2e.
set -euo pipefail
cd "$(dirname "$0")/.."

go test ./...
npm --prefix web test
docker compose -f docker-compose.test.yml run --rm test

# E2E needs a fresh instance (first test performs account setup).
docker compose -f docker-compose.test.yml down
trap 'docker compose -f docker-compose.test.yml down' EXIT
docker compose -f docker-compose.test.yml up -d --build app-e2e
npm --prefix e2e ci
npx --prefix e2e playwright test --config e2e/playwright.config.ts
