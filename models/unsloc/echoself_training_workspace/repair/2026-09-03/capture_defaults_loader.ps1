$ErrorActionPreference = 'Stop'

$modelsRoot = Join-Path $HOME '.unsloth\studio\unsloth_studio\Lib\site-packages\studio\backend\utils\models'
$outputPath = 'C:\ddd\deltecho-chat\defaults_loader_context.txt'
$sourceFiles = Get-ChildItem -Path $modelsRoot -Recurse -Filter '*.py' -File
$matches = $sourceFiles | Select-String -Pattern '^def load_model_defaults' -Context 20,120
@(
    "MODELS_ROOT=$modelsRoot"
    $matches | ForEach-Object { $_.ToString() }
) | Set-Content -Path $outputPath -Encoding utf8
Write-Output $outputPath
