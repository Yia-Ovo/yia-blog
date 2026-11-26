param(
    [string]$Server = 'https://sryia.cn',
    [string]$Project = 'D:\develop\yia-blog',
    [string]$Python = 'C:\Python314\python.exe'
)
$ErrorActionPreference = 'Stop'
$script = Join-Path $Project 'blog-server\tools\codex-sync\bridge.py'
if (-not (Test-Path -LiteralPath $script)) { throw 'Bridge source does not exist.' }
if (-not (Test-Path -LiteralPath $Python)) { throw 'Python executable does not exist.' }
& $Python -B $script --pair --server $Server --project $Project
if ($LASTEXITCODE -ne 0) { throw 'Pairing failed; startup was not installed.' }
$pythonWindowless = Join-Path (Split-Path -Parent $Python) 'pythonw.exe'
$action = New-ScheduledTaskAction -Execute $pythonWindowless -Argument ('-B "' + $script + '"') -WorkingDirectory $Project
$trigger = New-ScheduledTaskTrigger -AtLogOn -User ([System.Security.Principal.WindowsIdentity]::GetCurrent().Name)
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
Register-ScheduledTask -TaskName 'Yia Codex Bridge' -Action $action -Trigger $trigger -Settings $settings -Description 'Owner-only project chat sync and local continuation' -Force | Out-Null
Start-ScheduledTask -TaskName 'Yia Codex Bridge'
Write-Host 'Bridge installed and started. It will run after Windows sign-in.'
