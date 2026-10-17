$ErrorActionPreference = 'Continue'

Write-Output '=== Active training-related processes ==='
Get-CimInstance Win32_Process |
  Where-Object { $_.Name -match 'python|conda|unsloth|train|wsl' } |
  Select-Object ProcessId, Name, ExecutablePath, CommandLine |
  Format-List

Write-Output '=== Python command resolution ==='
Get-Command python, python3, py, conda, nvidia-smi -ErrorAction SilentlyContinue |
  Select-Object Name, Source, Version |
  Format-Table -AutoSize

Write-Output '=== NVIDIA status ==='
& nvidia-smi 2>&1 | Out-String | Write-Output

Write-Output '=== EchoSelf model assets ==='
Get-ChildItem 'C:\m\echoself-complete' -Recurse -File |
  Where-Object { $_.Name -match 'token|vocab|merge|special|config|trainer|train|log|error' } |
  Select-Object FullName, Length, LastWriteTime |
  Format-Table -AutoSize

Write-Output '=== Candidate environment roots ==='
@(
  'C:\Users\OC\miniconda3\envs',
  'C:\Users\OC\anaconda3\envs',
  'C:\ProgramData\miniconda3\envs',
  'C:\ProgramData\anaconda3\envs',
  'C:\m\echoself-complete\.venv',
  'C:\m\echoself-complete\venv'
) | Where-Object { Test-Path $_ } | ForEach-Object {
  Write-Output $_
  Get-ChildItem $_ -Directory -ErrorAction SilentlyContinue | Select-Object -ExpandProperty FullName
}
