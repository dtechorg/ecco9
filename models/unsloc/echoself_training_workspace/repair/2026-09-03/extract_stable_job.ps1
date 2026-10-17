$ErrorActionPreference = 'Stop'

$logDirectory = Join-Path $HOME '.unsloth\studio\logs'
$latestLog = Get-ChildItem -Path $logDirectory -Filter 'backend-*.log' |
    Sort-Object -Property LastWriteTime -Descending |
    Select-Object -First 1
$outputPath = 'C:\ddd\deltecho-chat\stable_job_context.txt'
$pattern = 'No layers to finetune|target_modules|q_proj|echoself-stable-8192|Starting training job|Training error'
$matches = Select-String -Path $latestLog.FullName -Pattern $pattern -CaseSensitive:$false -Context 12,16 |
    Select-Object -Last 30
@(
    "LOG=$($latestLog.FullName)"
    "MODIFIED=$($latestLog.LastWriteTime.ToString('o'))"
    '=== LATEST JOB CONTEXT ==='
    $matches | ForEach-Object { $_.ToString() }
) | Set-Content -Path $outputPath -Encoding utf8
Write-Output $outputPath
