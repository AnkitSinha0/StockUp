# Registers (or replaces) the Windows scheduled task that keeps prices up to date.
#
#   powershell -ExecutionPolicy Bypass -File scripts\install-daily-task.ps1
#   Unregister-ScheduledTask -TaskName 'stockUp daily fetch' -Confirm:$false   # to remove
#
# Runs daily at 20:00 (NSE's file is due by about 19:30 IST). "Start when available":
# if the PC was off or asleep at 20:00, the task runs as soon as it can. It runs only
# while you're logged on, for your user, without admin rights, in a hidden window.

$ErrorActionPreference = 'Stop'
$script = Join-Path $PSScriptRoot 'daily-fetch.ps1'
$action = New-ScheduledTaskAction -Execute 'powershell.exe' `
    -Argument "-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$script`"" `
    -WorkingDirectory (Split-Path -Parent $PSScriptRoot)
$trigger = New-ScheduledTaskTrigger -Daily -At '20:00'
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -MultipleInstances IgnoreNew `
    -ExecutionTimeLimit (New-TimeSpan -Hours 8) -DontStopIfGoingOnBatteries -AllowStartIfOnBatteries
Register-ScheduledTask -TaskName 'stockUp daily fetch' -Action $action -Trigger $trigger -Settings $settings `
    -Description 'Downloads missing NSE price files, PR bundles and results filings for stockUp (stockup fetch prices, bundles, filings).' -Force | Out-Null
Get-ScheduledTask -TaskName 'stockUp daily fetch' | Select-Object TaskName, State
