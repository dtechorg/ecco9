$ErrorActionPreference = 'Stop'

$studioRoot = Join-Path $HOME '.unsloth\studio'
$logDirectory = Join-Path $studioRoot 'logs'
$latestLog = Get-ChildItem -Path $logDirectory -Filter 'backend-*.log' |
    Sort-Object -Property LastWriteTime -Descending |
    Select-Object -First 1
$outputPath = 'C:\ddd\deltecho-chat\latest_target_error.txt'

$errorLines = Select-String -Path $latestLog.FullName -Pattern 'No layers to finetune' -CaseSensitive:$false |
    Select-Object -Last 12
$targetLines = Select-String -Path $latestLog.FullName -Pattern "target_modules.*q_proj" -CaseSensitive:$false |
    Select-Object -Last 12

$cutoff = (Get-Date).AddHours(-24)
$recentFiles = Get-ChildItem -Path $studioRoot -Recurse -File -ErrorAction SilentlyContinue |
    Where-Object {
        $_.LastWriteTime -ge $cutoff -and
        $_.Length -lt 2MB -and
        $_.Extension -in @('.json', '.yaml', '.yml', '.toml', '.txt') -and
        $_.FullName -notlike '*\Lib\site-packages\*' -and
        $_.FullName -notlike '*\logs\*'
    }
$configHits = $recentFiles | Select-String -Pattern 'echoself-stable-8192|q_proj|target_modules' -CaseSensitive:$false -ErrorAction SilentlyContinue |
    Select-Object -Last 100

@(
    "LOG=$($latestLog.FullName)"
    "MODIFIED=$($latestLog.LastWriteTime.ToString('o'))"
    '=== NO-LAYERS ERRORS ==='
    $errorLines | ForEach-Object { "LINE $($_.LineNumber): $($_.Line)" }
    '=== TARGET MODULE LOG LINES ==='
    $targetLines | ForEach-Object { "LINE $($_.LineNumber): $($_.Line)" }
    '=== RECENT CONFIG HITS ==='
    $configHits | ForEach-Object { "$($_.Path):$($_.LineNumber):$($_.Line)" }
) | Set-Content -Path $outputPath -Encoding utf8
Write-Output $outputPath
