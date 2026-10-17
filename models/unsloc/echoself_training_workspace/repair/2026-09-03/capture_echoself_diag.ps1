$ErrorActionPreference = 'Continue'
$out = 'C:\ddd\deltecho-chat\echoself_training_diag.json'
$processes = Get-CimInstance Win32_Process |
  Where-Object { $_.Name -match 'python|conda|unsloth|train|wsl' } |
  Select-Object ProcessId, Name, ExecutablePath, CommandLine

$commands = Get-Command python, python3, py, conda, nvidia-smi -ErrorAction SilentlyContinue |
  Select-Object Name, Source, Version

$nvidia = (& nvidia-smi 2>&1 | Out-String)
$assets = Get-ChildItem 'C:\m\echoself-complete' -Recurse -File |
  Where-Object { $_.Name -match 'token|vocab|merge|special|config|trainer|train|log|error' } |
  Select-Object FullName, Length, LastWriteTime

$payload = [ordered]@{
  capturedAt = (Get-Date).ToString('o')
  processes = @($processes)
  commands = @($commands)
  nvidia = $nvidia
  assets = @($assets)
}
$payload | ConvertTo-Json -Depth 6 | Set-Content -Encoding utf8 $out
Write-Output $out
