@echo off
rem convert-sales-files.cmd: one click - builds sales-pitch-deck.pptx (to present) and
rem wholeops-product-overview.pdf (to email) in this folder from their .md files, replacing
rem the old ones. Needs PowerPoint and Microsoft Edge. Items 414.2 and 418.2.
echo Making the deck (PowerPoint)...
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0convert-deck.ps1"
if errorlevel 1 goto failed
echo Making the overview PDF (Edge)...
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0convert-overview.ps1"
if errorlevel 1 goto failed
timeout /t 5 >nul 2>nul
exit /b 0
:failed
echo.
echo The files were not all made. Read the message above.
pause
exit /b 1
