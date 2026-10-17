$ErrorActionPreference = 'Stop'

$packageRoot = Join-Path $HOME '.unsloth\studio\unsloth_studio\Lib\site-packages\studio\backend'
$defaultsRoot = Join-Path $packageRoot 'assets\configs\model_defaults'
$outputPath = 'C:\ddd\deltecho-chat\model_defaults_context.txt'
$yamlFiles = Get-ChildItem -Path $defaultsRoot -File
$sourceFiles = Get-ChildItem -Path $packageRoot -Recurse -Filter '*.py' -File
$resolverMatches = $sourceFiles | Select-String -Pattern 'Loaded default model defaults|model_defaults|default.yaml' -Context 8,14
$gptMatches = $yamlFiles | Select-String -Pattern 'gpt2|c_attn|c_fc|all-linear' -CaseSensitive:$false -Context 4,8

@(
    "DEFAULTS_ROOT=$defaultsRoot"
    '=== YAML FILES ==='
    $yamlFiles | ForEach-Object { $_.Name }
    '=== GPT-2 OR GENERIC LINEAR TARGETS ==='
    $gptMatches | ForEach-Object { $_.ToString() }
    '=== RESOLVER SOURCE ==='
    $resolverMatches | ForEach-Object { $_.ToString() }
) | Set-Content -Path $outputPath -Encoding utf8
Write-Output $outputPath
