$ErrorActionPreference = 'Stop'

$python = Join-Path $HOME '.unsloth\studio\unsloth_studio\Scripts\python.exe'
$script = 'C:\ddd\deltecho-chat\smoke_echoself_cpt.py'
$stdout = 'C:\ddd\deltecho-chat\echoself_cpt_smoke.stdout.log'
$stderr = 'C:\ddd\deltecho-chat\echoself_cpt_smoke.stderr.log'
$exitFile = 'C:\ddd\deltecho-chat\echoself_cpt_smoke.exit.txt'

Remove-Item -Path $stdout, $stderr, $exitFile -Force -ErrorAction SilentlyContinue
$process = Start-Process -FilePath $python -ArgumentList @($script) -Wait -PassThru -NoNewWindow -RedirectStandardOutput $stdout -RedirectStandardError $stderr
$process.ExitCode | Set-Content -Path $exitFile -Encoding ascii
Write-Output "EXIT_CODE=$($process.ExitCode)"
Write-Output "STDOUT=$stdout"
Write-Output "STDERR=$stderr"
exit $process.ExitCode
