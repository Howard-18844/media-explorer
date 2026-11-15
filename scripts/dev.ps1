# Runs media-explorer locally on http://localhost:8750 with the demo media
# (scripts/gen-demo.sh, run it once with Git Bash) and the test library.
# Data (account, index, thumbnails) lives in .dev/.
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
npm --prefix web run build | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'web build failed' }
New-Item -ItemType Directory -Force .dev, testdata/demo, testdata/library | Out-Null
# The preview may assign another port (Windows can reserve 8750's range after an update).
$env:ME_PORT = if ($env:PORT) { $env:PORT } else { '8750' }
$env:ME_DATA_DIR = (Resolve-Path .dev).Path
$env:ME_VOLUME_CHECK = 'exists'
$env:ME_MEDIA_ROOTS = "Demo=$((Resolve-Path testdata/demo).Path),Library=$((Resolve-Path testdata/library).Path)"
go run ./cmd/media-explorer
