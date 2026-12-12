# Builds the Android app and publishes it on the GitHub releases page.
#
#   1. Describe the new version at the top of android/CHANGELOG.md, under "## 1.0.1".
#   2. powershell -ExecutionPolicy Bypass -File scripts/release-app.ps1 -Version 1.0.1
#
# It sets the version, runs the tests, builds MediaExplorer-1.0.1.apk, commits the
# version, pushes, and makes the release "app-v1.0.1". -DryRun stops after the build.
param(
  [Parameter(Mandatory = $true)][ValidatePattern('^\d{1,3}\.\d{1,2}\.\d{1,2}$')][string]$Version,
  [switch]$DryRun
)
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
$utf8 = New-Object System.Text.UTF8Encoding $false
$tag = "app-v$Version"
function Assert-Ok([string]$what) { if ($LASTEXITCODE -ne 0) { throw "$what failed" } }

# Nothing is changed until all of this holds.
if ((git branch --show-current) -ne 'main') { throw 'Switch to the main branch first.' }
$other = git status --porcelain --untracked-files=no | Where-Object { $_ -notmatch ' android/(CHANGELOG\.md|app/build\.gradle)$' }
if ($other -and -not $DryRun) { throw "Commit or undo these changes first:`n$($other -join "`n")" }
git fetch -q origin main --tags
Assert-Ok 'git fetch'
if (git log --oneline HEAD..origin/main) { throw 'GitHub has newer commits. Run git pull first.' }
if (git tag -l $tag) { throw "$tag is already released. Pick a higher version." }

$log = [IO.File]::ReadAllText((Resolve-Path 'android/CHANGELOG.md'), $utf8) -replace "`r", ''
$m = [regex]::Match($log, "(?ms)^## $([regex]::Escape($Version))\b[^\n]*\n(.*?)(?=^## |\z)")
if (-not $m.Success -or -not $m.Groups[1].Value.Trim()) { throw "Describe the version in android/CHANGELOG.md under '## $Version' first." }

$gradle = (Resolve-Path 'android/app/build.gradle').Path
$text = [IO.File]::ReadAllText($gradle, $utf8)
$old = [regex]::Match($text, "def appVersion = '([\d.]+)'").Groups[1].Value
if (-not $old) { throw 'No appVersion line in android/app/build.gradle.' }
if ([version]$Version -lt [version]$old) { throw "The app is already at $old. Pick a higher version." }
[IO.File]::WriteAllText($gradle, $text.Replace("def appVersion = '$old'", "def appVersion = '$Version'"), $utf8)

if (-not $env:JAVA_HOME) { $env:JAVA_HOME = 'C:\Program Files\Android\Android Studio\jbr' }
if (-not $env:ANDROID_HOME) { $env:ANDROID_HOME = "$env:LOCALAPPDATA\Android\Sdk" }
Push-Location android
try {
  .\gradlew.bat --console=plain -q testDebugUnitTest assembleRelease
  Assert-Ok 'The build'
} finally { Pop-Location }
$apk = "android/app/build/outputs/apk/release/MediaExplorer-$Version.apk"
if (-not (Test-Path $apk)) { throw "The build did not make $apk" }
Write-Host "Built $apk"
if ($DryRun) { return }

git add android/CHANGELOG.md android/app/build.gradle
git diff --cached --quiet
if ($LASTEXITCODE -ne 0) {
  git commit -q -m "chore: Android app $Version"
  Assert-Ok 'git commit'
}
git push -q origin main
Assert-Ok 'git push'

$notes = [IO.Path]::GetTempFileName()
try {
  [IO.File]::WriteAllText($notes, $m.Groups[1].Value.Trim() + "`n", $utf8)
  gh release create $tag $apk --target (git rev-parse HEAD) --title "Media Explorer for Android $Version" --notes-file $notes
  Assert-Ok 'gh release create'
} finally { Remove-Item $notes }
