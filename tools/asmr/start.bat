@echo off
rem Starts the ASMR subtitle program. The first time it installs what it needs (about 5 GB).
title ASMR subtitles
cd /d "%~dp0"
if not exist .venv\ready (
  py -3.12 -m venv .venv || python -m venv .venv || goto failed
  .venv\Scripts\python -m pip install --disable-pip-version-check -r requirements.txt || goto failed
  echo ok> .venv\ready
)
.venv\Scripts\python server.py %*
if not errorlevel 1 exit /b
:failed
echo It stopped. The reason is above.
pause
