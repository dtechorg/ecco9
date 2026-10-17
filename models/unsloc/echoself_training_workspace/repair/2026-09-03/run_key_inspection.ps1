$ErrorActionPreference = 'Stop'
$modelPath = 'C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192'
$pythonPath = Join-Path $HOME '.unsloth\studio\unsloth_studio\Scripts\python.exe'
$scriptPath = 'C:\ddd\deltecho-chat\inspect_safetensor_keys.py'
$outputPath = 'C:\ddd\deltecho-chat\stable_safetensor_keys.json'
& $pythonPath $scriptPath $modelPath $outputPath 2>&1 | Out-String | Write-Output
if ($LASTEXITCODE -ne 0) {
    throw "Safetensors inspection failed with exit code $LASTEXITCODE"
}
