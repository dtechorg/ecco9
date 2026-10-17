$ErrorActionPreference = 'Stop'

$trainerPath = Join-Path $HOME '.unsloth\studio\unsloth_studio\Lib\site-packages\studio\backend\core\training\trainer.py'
$outputPath = 'C:\ddd\deltecho-chat\target_resolution_context.txt'
$patterns = @(
    'target_modules =',
    'target_modules=',
    'full_finetuning',
    'full finetuning',
    'finetuning_method',
    'training_method',
    'load_in_4bit',
    'modules_to_save'
)

$matches = Select-String -Path $trainerPath -Pattern $patterns -CaseSensitive:$false -Context 6,10
@(
    "TRAINER=$trainerPath"
    $matches | ForEach-Object { $_.ToString() }
) | Set-Content -Path $outputPath -Encoding utf8
Write-Output $outputPath
