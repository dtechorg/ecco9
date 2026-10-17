@echo off
setlocal
set "PYTHON=%USERPROFILE%\.unsloth\studio\unsloth_studio\Scripts\python.exe"
set "SCRIPT=%~dp0gate_echoself_checkpoints.py"
set "BASELINE=%~dp0training_runs\full_smoke_20260902"
set "VALIDATION=%~dp0echoself_training_workspace\corpora\stable\echoself-cognitive-stable.validation.alpaca.jsonl"
set "TEST=%~dp0echoself_training_workspace\corpora\stable\echoself-cognitive-stable.test.alpaca.jsonl"

if "%~1"=="" (
  echo Usage: %~nx0 RUN_DIRECTORY [PROMOTION_DIRECTORY]
  echo.
  echo Example:
  echo   %~nx0 "%USERPROFILE%\.unsloth\studio\outputs\echoself-stable-8192_LONG_RUN"
  exit /b 2
)

set "RUN_DIR=%~1"
set "REPORT_DIR=%RUN_DIR%\gate_report"

if not exist "%PYTHON%" (
  echo Unsloth Studio Python runtime not found: %PYTHON%
  exit /b 3
)

if "%~2"=="" (
  "%PYTHON%" "%SCRIPT%" --run-dir "%RUN_DIR%" --baseline-model "%BASELINE%" --validation "%VALIDATION%" --test "%TEST%" --output-dir "%REPORT_DIR%" --max-length 1024 --device auto
) else (
  "%PYTHON%" "%SCRIPT%" --run-dir "%RUN_DIR%" --baseline-model "%BASELINE%" --validation "%VALIDATION%" --test "%TEST%" --output-dir "%REPORT_DIR%" --max-length 1024 --device auto --promote-dir "%~2"
)

set "RC=%ERRORLEVEL%"
if "%RC%"=="0" (
  echo.
  echo Checkpoint gate passed. Review: %REPORT_DIR%\CHECKPOINT_GATE_REPORT.md
) else (
  echo.
  echo Checkpoint gate blocked promotion. Review: %REPORT_DIR%\CHECKPOINT_GATE_REPORT.md
)
exit /b %RC%
