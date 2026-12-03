@echo off
rem Approve.cmd: one click - the owner's reasons for the release's high-risk changes (item 440.3)
pwsh -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\Approve-SecurityAck.ps1" %*
echo.
pause
