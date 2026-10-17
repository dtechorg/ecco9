$ErrorActionPreference = 'Stop'

$sitePackages = Join-Path $HOME '.unsloth\studio\unsloth_studio\Lib\site-packages'
$roots = @(
    (Join-Path $sitePackages 'studio'),
    (Join-Path $sitePackages 'trl'),
    (Join-Path $sitePackages 'unsloth'),
    (Join-Path $sitePackages 'unsloth_zoo')
) | Where-Object { Test-Path $_ }
$output = 'C:\ddd\deltecho-chat\dataset_column_source.txt'
$files = foreach ($root in $roots) {
    Get-ChildItem -Path $root -Recurse -Filter '*.py' -File -ErrorAction SilentlyContinue
}
$matches = $files | Select-String -Pattern 'Detected string columns|Auto-detected text column' -CaseSensitive:$false -Context 12,24
@(
    "SITE_PACKAGES=$sitePackages"
    "FILES_SCANNED=$($files.Count)"
    $matches | ForEach-Object { $_.ToString() }
) | Set-Content -Path $output -Encoding utf8
Write-Output $output
