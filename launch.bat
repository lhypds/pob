@echo off
rem Windows entry point for launch, like ./launch.sh on macOS and Linux.
rem Builds Pob, then asks which instance(s) to start — `pob launch`.
rem Forwards to win\launch.ps1; any arguments go on to `pob launch`.

powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0win\launch.ps1" %*
exit /b %ERRORLEVEL%
