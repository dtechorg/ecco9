[CmdletBinding()]
param(
    [string]$BaseUrl = $(if ($env:UNSLOTH_BASE_URL) { $env:UNSLOTH_BASE_URL } elseif ($env:UNSLOC_BASE_URL) { $env:UNSLOC_BASE_URL } else { 'http://127.0.0.1:8888' }),
    [string]$Username = $(if ($env:UNSLOTH_USERNAME) { $env:UNSLOTH_USERNAME } else { 'unsloth' }),
    [string]$Password,
    [string]$ApiKey = $env:UNSLOTH_API_KEY,
    [switch]$PromptForPassword,
    [string]$Model,
    [string]$Prompt = 'Explain in three short points why local model inference can be useful.',
    [double]$Temperature = 0.2,
    [int]$MaxTokens = 256,
    [switch]$SkipChat,
    [string]$OutputPath
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$BaseUrl = $BaseUrl.TrimEnd('/')
$headers = @{ Accept = 'application/json'; 'User-Agent' = 'UnslocApiDemo/1.0' }
$report = [ordered]@{
    started_at = (Get-Date).ToString('o')
    base_url = $BaseUrl
    checks = @()
    schema_operation_count = 0
    discovered_models = @()
    chat = $null
}

function Convert-SecureStringToPlainText {
    param([Security.SecureString]$SecureValue)
    $pointer = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($SecureValue)
    try { [Runtime.InteropServices.Marshal]::PtrToStringBSTR($pointer) }
    finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($pointer) }
}

function Invoke-Api {
    param(
        [Parameter(Mandatory)][string]$Method,
        [Parameter(Mandatory)][string]$Path,
        [object]$Body,
        [switch]$HideBody
    )

    $uri = if ($Path -match '^https?://') { $Path } else { "$BaseUrl/$($Path.TrimStart('/'))" }
    $started = [Diagnostics.Stopwatch]::StartNew()
    try {
        $parameters = @{
            Uri = $uri
            Method = $Method
            Headers = $headers
            TimeoutSec = 300
            UseBasicParsing = $true
        }
        if ($null -ne $Body) {
            $parameters.ContentType = 'application/json'
            $parameters.Body = ($Body | ConvertTo-Json -Depth 20 -Compress)
        }
        $response = Invoke-WebRequest @parameters
        $started.Stop()
        $content = [string]$response.Content
        $result = [pscustomobject]@{
            method = $Method
            path = $Path
            status = [int]$response.StatusCode
            ok = $true
            elapsed_ms = [math]::Round($started.Elapsed.TotalMilliseconds)
            body = if ($HideBody) { '<sensitive response omitted>' } else { $content }
            parsed = if ($content) { $content | ConvertFrom-Json } else { $null }
        }
    }
    catch {
        $started.Stop()
        $status = 0
        if ($_.Exception.Response -and $_.Exception.Response.StatusCode) {
            $status = [int]$_.Exception.Response.StatusCode
        }
        $content = if ($_.ErrorDetails.Message) { [string]$_.ErrorDetails.Message } else { [string]$_.Exception.Message }
        $parsed = $null
        try { $parsed = $content | ConvertFrom-Json } catch { }
        $result = [pscustomobject]@{
            method = $Method
            path = $Path
            status = $status
            ok = $false
            elapsed_ms = [math]::Round($started.Elapsed.TotalMilliseconds)
            body = if ($HideBody) { '<sensitive response omitted>' } else { $content }
            parsed = $parsed
        }
    }

    $report.checks += [ordered]@{
        method = $result.method
        path = $result.path
        status = $result.status
        ok = $result.ok
        elapsed_ms = $result.elapsed_ms
        body_preview = if ($HideBody) { '<sensitive response omitted>' } elseif ($result.body.Length -gt 500) { $result.body.Substring(0, 500) + '...' } else { $result.body }
    }
    $color = if ($result.ok) { 'Green' } else { 'Yellow' }
    Write-Host ("{0,-6} {1,-36} HTTP {2,-3} {3,6} ms" -f $Method, $Path, $result.status, $result.elapsed_ms) -ForegroundColor $color
    return $result
}

function Get-ModelIds {
    param([object]$Response)
    $ids = [Collections.Generic.List[string]]::new()
    if ($Response -and $Response.data) {
        foreach ($item in $Response.data) {
            if ($item.id) { [void]$ids.Add([string]$item.id) }
        }
    }
    if ($Response -and $Response.models) {
        foreach ($item in $Response.models) {
            if ($item -is [string]) { [void]$ids.Add($item) }
            elseif ($item.id) { [void]$ids.Add([string]$item.id) }
            elseif ($item.name) { [void]$ids.Add([string]$item.name) }
        }
    }
    return @($ids | Sort-Object -Unique)
}

Write-Host 'Unsloc API Demo (Unsloth Studio)' -ForegroundColor Cyan
Write-Host "Target: $BaseUrl"
Write-Host 'Secrets are kept in memory and are not written to the report.' -ForegroundColor DarkGray
Write-Host ''

$health = Invoke-Api -Method GET -Path '/api/health'
if (-not $health.ok) {
    Write-Host "`nThe service is not reachable. Start it with: unsloth studio -H 127.0.0.1 -p 8888" -ForegroundColor Red
    exit 2
}

$authStatus = Invoke-Api -Method GET -Path '/api/auth/status'
$schema = Invoke-Api -Method GET -Path '/openapi.json'
if ($schema.ok -and $schema.parsed.paths) {
    $operationCount = 0
    foreach ($pathProperty in $schema.parsed.paths.PSObject.Properties) {
        foreach ($methodProperty in $pathProperty.Value.PSObject.Properties) {
            if ($methodProperty.Name -in @('get', 'post', 'put', 'patch', 'delete')) { $operationCount++ }
        }
    }
    $report.schema_operation_count = $operationCount
    Write-Host "OpenAPI operations discovered: $operationCount" -ForegroundColor Cyan
}

if ($ApiKey) {
    $headers.Authorization = "Bearer $ApiKey"
    Write-Host 'Using the supplied sk-unsloth API key.' -ForegroundColor Cyan
}
else {
    if (-not $Password -and $PromptForPassword) {
        $securePassword = Read-Host "Password for $Username" -AsSecureString
        $Password = Convert-SecureStringToPlainText $securePassword
    }
    if ($Password) {
        $login = Invoke-Api -Method POST -Path '/api/auth/login' -Body @{ username = $Username; password = $Password } -HideBody
        if ($login.ok -and $login.parsed.access_token) {
            $headers.Authorization = "Bearer $($login.parsed.access_token)"
            if ($login.parsed.must_change_password) {
                Write-Host 'Login succeeded, but protected routes remain blocked until the first Studio password change is completed.' -ForegroundColor Yellow
            }
            else {
                Write-Host 'Studio login succeeded.' -ForegroundColor Green
            }
        }
    }
    else {
        Write-Host 'No credential supplied. Public discovery will run; protected probes should return 401/403.' -ForegroundColor Yellow
    }
}

Write-Host "`nRead-only feature probes" -ForegroundColor Cyan
[void](Invoke-Api -Method GET -Path '/api/inference/status')
$modelsResult = Invoke-Api -Method GET -Path '/v1/models'
[void](Invoke-Api -Method GET -Path '/api/train/hardware')
[void](Invoke-Api -Method GET -Path '/api/datasets/local')

if ($modelsResult.ok) {
    $modelIds = Get-ModelIds -Response $modelsResult.parsed
    $report.discovered_models = $modelIds
    if ($modelIds.Count -gt 0) {
        Write-Host ("Loaded models: " + ($modelIds -join ', ')) -ForegroundColor Green
        if (-not $Model) { $Model = $modelIds[0] }
    }
    else {
        Write-Host 'No loaded models were reported.' -ForegroundColor Yellow
    }
}

if (-not $SkipChat) {
    if (-not $headers.Authorization) {
        Write-Host 'Chat skipped because no usable bearer credential is available.' -ForegroundColor Yellow
    }
    elseif (-not $Model) {
        Write-Host 'Chat skipped because no model was discovered or supplied with -Model.' -ForegroundColor Yellow
    }
    else {
        Write-Host "`nChat completion using model: $Model" -ForegroundColor Cyan
        $chatPayload = @{
            model = $Model
            messages = @(
                @{ role = 'system'; content = 'You are a concise assistant demonstrating a local Unsloth model.' },
                @{ role = 'user'; content = $Prompt }
            )
            temperature = $Temperature
            max_tokens = $MaxTokens
            stream = $false
        }
        $chatResult = Invoke-Api -Method POST -Path '/v1/chat/completions' -Body $chatPayload
        if ($chatResult.ok -and $chatResult.parsed.choices.Count -gt 0) {
            $answer = [string]$chatResult.parsed.choices[0].message.content
            $report.chat = [ordered]@{ model = $Model; prompt = $Prompt; answer = $answer }
            Write-Host "`nAssistant:`n$answer" -ForegroundColor White
        }
    }
}

$report.completed_at = (Get-Date).ToString('o')
if ($OutputPath) {
    $parent = Split-Path -Parent $OutputPath
    if ($parent -and -not (Test-Path $parent)) { New-Item -ItemType Directory -Path $parent -Force | Out-Null }
    $report | ConvertTo-Json -Depth 20 | Set-Content -Path $OutputPath -Encoding UTF8
    Write-Host "`nSanitized report saved to $OutputPath" -ForegroundColor Cyan
}

$Password = $null
$ApiKey = $null
Write-Host "`nDemo complete." -ForegroundColor Green
