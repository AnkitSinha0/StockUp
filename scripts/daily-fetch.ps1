# Daily catch-up of NSE price files. Run by the "stockUp daily fetch" scheduled task
# (see install-daily-task.ps1); safe to run by hand too.
#
# It only calls `stockup fetch prices`, which downloads every missing day and stops
# politely. A second copy started while one is running exits at once (run lock).
# Output is appended to data\logs\fetch-prices-YYYY-MM-DD.log.

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$logDir = Join-Path $root 'data\logs'
New-Item -ItemType Directory -Force $logDir | Out-Null
$log = Join-Path $logDir ('fetch-prices-{0}.log' -f (Get-Date -Format 'yyyy-MM-dd'))
Add-Content -Path $log -Value ("==== {0} daily fetch" -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'))
# cmd /c keeps stderr as plain text in the log (PowerShell 5.1 would wrap it in errors).
cmd /c "`"$root\bin\stockup.exe`" fetch prices >> `"$log`" 2>&1"
Add-Content -Path $log -Value ("==== exit code {0}" -f $LASTEXITCODE)
exit $LASTEXITCODE
