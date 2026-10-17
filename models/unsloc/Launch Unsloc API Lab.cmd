@echo off
setlocal
cd /d "%~dp0"
where pythonw.exe >nul 2>&1
if %errorlevel%==0 (
  start "Unsloc API Lab" pythonw.exe "%~dp0unsloc_desktop.pyw"
  exit /b 0
)
where pyw.exe >nul 2>&1
if %errorlevel%==0 (
  start "Unsloc API Lab" pyw.exe -3 "%~dp0unsloc_desktop.pyw"
  exit /b 0
)
echo Python 3.12 or later was not found on PATH.
echo Install Python with Tkinter support, then run this launcher again.
pause
exit /b 1
