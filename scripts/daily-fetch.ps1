# Daily catch-up of NSE price files. Run by the "stockUp daily fetch" scheduled task
# (see install-daily-task.ps1); safe to run by hand too.
#
# It calls `stockup fetch prices`, `stockup fetch bundles`, then `stockup fetch filings`. Each downloads every
# missing day and stops politely. A second copy started while one is running exits at
# once (run lock).
# Output is appended to data\logs\fetch-prices-YYYY-MM-DD.log.

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$logDir = Join-Path $root 'data\logs'
New-Item -ItemType Directory -Force $logDir | Out-Null
$log = Join-Path $logDir ('fetch-prices-{0}.log' -f (Get-Date -Format 'yyyy-MM-dd'))
Add-Content -Path $log -Value ("==== {0} daily fetch" -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'))
# cmd /c keeps stderr as plain text in the log (PowerShell 5.1 would wrap it in errors).
cmd /c "`"$root\bin\stockup.exe`" fetch prices >> `"$log`" 2>&1"
$prices = $LASTEXITCODE
Add-Content -Path $log -Value ("==== prices exit code {0}" -f $prices)
# The PR bundle follows the price calendar, so it runs second (even if prices stopped
# early: it then fetches bundles for the days that are stored).
cmd /c "`"$root\bin\stockup.exe`" fetch bundles >> `"$log`" 2>&1"
$bundles = $LASTEXITCODE
Add-Content -Path $log -Value ("==== bundles exit code {0}" -f $bundles)
# Company results filings (Phase 3): new monthly list rows and their XBRL files. During the
# multi-day backfill this continues where the last run stopped; the 7 h budget keeps it
# inside the task's 8 h limit.
cmd /c "`"$root\bin\stockup.exe`" fetch filings -for 7h >> `"$log`" 2>&1"
$filings = $LASTEXITCODE
Add-Content -Path $log -Value ("==== filings exit code {0}" -f $filings)
if ($prices -ne 0) { exit $prices }
if ($bundles -ne 0) { exit $bundles }
exit $filings
