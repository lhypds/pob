@echo off
rem Windows entry point for build, like ./build.sh on macOS and Linux.
rem Builds the Go core and the Windows shell into a distributable release.
rem Forwards to win\build.ps1; any arguments are passed through.

powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0win\build.ps1" %*
exit /b %ERRORLEVEL%
