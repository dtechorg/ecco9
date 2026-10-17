$ErrorActionPreference = 'Stop'

$modelPath = 'C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192'
$outputPath = 'C:\ddd\deltecho-chat\stable_model_files.json'
$fileNames = @(
    'config.json',
    'tokenizer_config.json',
    'special_tokens_map.json',
    'echoself.manifest.json',
    'echoself_tokenizer_manifest.json'
)

$files = [ordered]@{}
foreach ($fileName in $fileNames) {
    $path = Join-Path $modelPath $fileName
    $files[$fileName] = Get-Content -Path $path -Raw | ConvertFrom-Json
}

$files | ConvertTo-Json -Depth 20 | Set-Content -Path $outputPath -Encoding utf8
Write-Output $outputPath
