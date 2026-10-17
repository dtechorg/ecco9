$ErrorActionPreference = 'Stop'

$packageRoot = Join-Path $HOME '.unsloth\studio\unsloth_studio\Lib\site-packages'
$trainerPath = Join-Path $packageRoot 'studio\backend\core\training\trainer.py'
$defaultsPath = Join-Path $packageRoot 'studio\backend\assets\configs\model_defaults\default.yaml'
$logDirectory = Join-Path $HOME '.unsloth\studio\logs'
$latestLog = Get-ChildItem -Path $logDirectory -Filter 'backend-*.log' |
    Sort-Object -Property LastWriteTime -Descending |
    Select-Object -First 1
$outputPath = 'C:\ddd\deltecho-chat\trainer_source_context.txt'

$trainerLines = Get-Content -Path $trainerPath
$logLines = Get-Content -Path $latestLog.FullName

@(
    "TRAINER=$trainerPath"
    '=== trainer.py lines 1400-1495 ==='
    for ($index = 1399; $index -lt [Math]::Min(1495, $trainerLines.Count); $index++) {
        '{0}: {1}' -f ($index + 1), $trainerLines[$index]
    }
    '=== default.yaml ==='
    Get-Content -Path $defaultsPath
    '=== backend log lines 3560-3665 ==='
    for ($index = 3559; $index -lt [Math]::Min(3665, $logLines.Count); $index++) {
        '{0}: {1}' -f ($index + 1), $logLines[$index]
    }
) | Set-Content -Path $outputPath -Encoding utf8
Write-Output $outputPath
