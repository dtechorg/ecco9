$ErrorActionPreference = 'Stop'

$sourceRoot = 'C:\ddd\deltecho-chat'
$archiveRoot = 'C:\m\unsloc\echoself_training_workspace\repair\2026-09-03'
$modelRoot = 'C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192'
$trainer = Join-Path $HOME '.unsloth\studio\unsloth_studio\Lib\site-packages\studio\backend\core\training\trainer.py'
$trainerBackup = "$trainer.echoself-gpt2-20260903.bak"
New-Item -ItemType Directory -Path $archiveRoot -Force | Out-Null

$files = @(
    'inspect_echoself_training.ps1',
    'capture_echoself_diag.ps1',
    'extract_unsloth_errors.ps1',
    'inspect_stable_model.py',
    'capture_stable_training.ps1',
    'capture_stable_files.ps1',
    'extract_stable_job.ps1',
    'find_latest_target_error.ps1',
    'inspect_safetensor_keys.py',
    'run_key_inspection.ps1',
    'capture_trainer_source.ps1',
    'capture_target_resolution.ps1',
    'capture_model_defaults.ps1',
    'capture_defaults_loader.ps1',
    'capture_cpt_dataset.ps1',
    'capture_text_column_resolution.ps1',
    'find_dataset_column_source.ps1',
    'repair_echoself_unsloth.py',
    'prepare_echoself_cpt_dataset.py',
    'smoke_echoself_cpt.py',
    'run_echoself_cpt_smoke.ps1',
    'validate_studio_gpt2_patch.py',
    'validate_echoself_defaults.py',
    'trainer_installed.py',
    'echoself_training_diag.json',
    'unsloth_latest_errors.txt',
    'stable_model_files.json',
    'stable_job_context.txt',
    'latest_target_error.txt',
    'stable_safetensor_keys.json',
    'trainer_source_context.txt',
    'target_resolution_context.txt',
    'model_defaults_context.txt',
    'defaults_loader_context.txt',
    'cpt_dataset_context.txt',
    'text_column_resolution_context.txt',
    'dataset_column_source.txt',
    'echoself_cpt_smoke_result.json',
    'echoself_cpt_smoke.stdout.log',
    'echoself_cpt_smoke.stderr.log',
    'echoself_cpt_smoke.exit.txt',
    'studio_gpt2_patch_result.json',
    'echoself_defaults_result.json'
)

foreach ($name in $files) {
    $source = Join-Path $sourceRoot $name
    if (Test-Path $source) {
        Move-Item -Path $source -Destination (Join-Path $archiveRoot $name) -Force
    }
}

Copy-Item -Path (Join-Path $modelRoot 'unsloth_training_repair.json') -Destination $archiveRoot -Force
$defaults = Join-Path $HOME '.unsloth\studio\unsloth_studio\Lib\site-packages\studio\backend\assets\configs\model_defaults\echoself-stable-8192.yaml'
Copy-Item -Path $defaults -Destination $archiveRoot -Force
Copy-Item -Path $trainerBackup -Destination (Join-Path $archiveRoot 'trainer.py.original') -Force
Copy-Item -Path $trainer -Destination (Join-Path $archiveRoot 'trainer.py.patched') -Force

$patch = Join-Path $archiveRoot 'unsloth-studio-gpt2-native-peft.patch'
$diff = & git diff --no-index --no-ext-diff -- (Join-Path $archiveRoot 'trainer.py.original') (Join-Path $archiveRoot 'trainer.py.patched') 2>$null
$diff | Set-Content -Path $patch -Encoding utf8

Copy-Item -Path $PSCommandPath -Destination (Join-Path $archiveRoot 'archive_echoself_repair.ps1') -Force

$manifest = Get-ChildItem -Path $archiveRoot -File | Sort-Object Name | ForEach-Object {
    $hash = Get-FileHash -Algorithm SHA256 -Path $_.FullName
    [pscustomobject]@{
        name = $_.Name
        bytes = $_.Length
        sha256 = $hash.Hash.ToLowerInvariant()
        modified_utc = $_.LastWriteTimeUtc.ToString('o')
    }
}
$manifest | ConvertTo-Json -Depth 4 | Set-Content -Path (Join-Path $archiveRoot 'manifest.json') -Encoding utf8
Write-Output "ARCHIVE=$archiveRoot"
Write-Output "FILES=$($manifest.Count)"
