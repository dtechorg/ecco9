$ErrorActionPreference = 'Stop'

$trainerPath = Join-Path $HOME '.unsloth\studio\unsloth_studio\Lib\site-packages\studio\backend\core\training\trainer.py'
$outputPath = 'C:\ddd\deltecho-chat\text_column_resolution_context.txt'
$matches = Select-String -Path $trainerPath -Pattern 'Auto-detected text column|text_column|dataset_text_field|Detected string columns' -CaseSensitive:$false -Context 12,24
@(
    "TRAINER=$trainerPath"
    $matches | ForEach-Object { $_.ToString() }
) | Set-Content -Path $outputPath -Encoding utf8
Write-Output $outputPath
