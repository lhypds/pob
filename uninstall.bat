@echo off
rem Windows entry point for uninstall, like ./uninstall.sh on macOS and Linux.
rem Removes the install, its Start menu entry and its PATH entry;
rem %USERPROFILE%\.pob is left alone.
rem Forwards to win\install.ps1 -Uninstall; any arguments are passed through.

powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0win\install.ps1" -Uninstall %*
exit /b %ERRORLEVEL%
