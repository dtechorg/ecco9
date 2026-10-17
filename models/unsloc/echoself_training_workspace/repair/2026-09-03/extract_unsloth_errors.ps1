$ErrorActionPreference = 'Stop'
$logDir = Join-Path $HOME '.unsloth\studio\logs'
$latest = Get-ChildItem $logDir -Filter 'backend-*.log' |
  Sort-Object LastWriteTime -Descending |
  Select-Object -First 1
$out = 'C:\ddd\deltecho-chat\unsloth_latest_errors.txt'
$patterns = 'pad token|PAD|Traceback|Exception|Error|ERROR|CUDA|NVML|training|dataset|tokenizer|trainer'
$matches = Select-String -Path $latest.FullName -Pattern $patterns -CaseSensitive:$false |
  Select-Object -Last 250
@(
  "LOG=$($latest.FullName)"
  "SIZE=$($latest.Length)"
  "MODIFIED=$($latest.LastWriteTime.ToString('o'))"
  '=== MATCHES ==='
  $matches.Line
  '=== LAST 160 LINES ==='
  Get-Content $latest.FullName -Tail 160
) | Set-Content -Encoding utf8 $out
Write-Output $out
