$ErrorActionPreference = 'Stop'

$root = Join-Path $HOME '.unsloth\studio\assets\datasets\uploads'
$output = 'C:\ddd\deltecho-chat\cpt_dataset_context.txt'
$files = Get-ChildItem -Path $root -Recurse -Filter '*canonical*.jsonl' -File | Sort-Object LastWriteTime -Descending
$lines = [System.Collections.Generic.List[string]]::new()
$lines.Add("ROOT=$root")
foreach ($file in $files) {
    $lines.Add("FILE=$($file.FullName)")
    $lines.Add("SIZE=$($file.Length)")
    $lines.Add("MODIFIED=$($file.LastWriteTimeUtc.ToString('o'))")
    $lines.Add('FIRST_ROW=')
    $lines.Add((Get-Content -Path $file.FullName -TotalCount 1))
    $lines.Add('---')
}
$lines | Set-Content -Path $output -Encoding utf8
Write-Output $output
