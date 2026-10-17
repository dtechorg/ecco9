@echo off
setlocal
cd /d "%~dp0"
echo === Python syntax check ===
python -m compileall -q unsloc_demo tools demo_unsloc_api.py tests
if errorlevel 1 goto :fail

echo === Unit and mock integration tests ===
python -m unittest discover -s tests -p "test_*.py" -v
if errorlevel 1 goto :fail

echo === Desktop GUI smoke test ===
python -m tools.gui_smoke_test
if errorlevel 1 goto :fail

echo === Live local public-endpoint demo ===
python demo_unsloc_api.py --base-url http://127.0.0.1:8888 --skip-chat --output artifacts\live-public-test.json
if errorlevel 2 echo Live Unsloth service was unavailable; mock integration tests still completed.

echo.
echo Tests completed.
exit /b 0

:fail
echo.
echo Tests failed.
exit /b 1
