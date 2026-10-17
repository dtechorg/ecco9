$ErrorActionPreference = 'Stop'

$modelPath = 'C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192'
$pythonPath = Join-Path $HOME '.unsloth\studio\unsloth_studio\Scripts\python.exe'
$scriptPath = 'C:\ddd\deltecho-chat\inspect_stable_model.py'
$modelOutput = 'C:\ddd\deltecho-chat\stable_model_introspection.json'
$errorOutput = 'C:\ddd\deltecho-chat\stable_training_error_context.txt'

& $pythonPath $scriptPath $modelPath $modelOutput 2>&1 | Out-String | Write-Output
if ($LASTEXITCODE -ne 0) {
    throw "Model introspection failed with exit code $LASTEXITCODE"
}

$logDirectory = Join-Path $HOME '.unsloth\studio\logs'
$latestLog = Get-ChildItem -Path $logDirectory -Filter 'backend-*.log' |
    Sort-Object -Property LastWriteTime -Descending |
    Select-Object -First 1

$matches = Select-String -Path $latestLog.FullName -Pattern 'No layers to finetune|target_modules|q_proj|Starting training job|echoself-stable-8192' -CaseSensitive:$false -Context 8,12
@(
    "LOG=$($latestLog.FullName)"
    "MODIFIED=$($latestLog.LastWriteTime.ToString('o'))"
    '=== TARGET-MODULE CONTEXT ==='
    $matches | ForEach-Object { $_.ToString() }
) | Set-Content -Path $errorOutput -Encoding utf8

[PSCustomObject]@{
    ModelIntrospection = $modelOutput
    ErrorContext = $errorOutput
} | ConvertTo-Json
