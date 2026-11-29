@echo off
rem Windows entry point for install, like ./install.sh on macOS and Linux.
rem Installs what this folder builds (building it if needed): the app under
rem %LOCALAPPDATA%\Programs\Pob, a Start menu entry, and pob on the PATH.
rem Forwards to win\install.ps1; any arguments are passed through.

powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0win\install.ps1" %*
exit /b %ERRORLEVEL%
