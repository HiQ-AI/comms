$ErrorActionPreference = 'Stop'
$state = Join-Path $env:LOCALAPPDATA 'comms'
$bin = Join-Path $state 'bin'
$skill = Join-Path $env:USERPROFILE '.claude\skills\comms'
$sid = [Security.Principal.WindowsIdentity]::GetCurrent().User
$taskName = "comms-$($sid.Value)"

$python = (Get-Command python.exe -CommandType Application | Select-Object -First 1).Source
& $python -c 'import sys; sys.exit(sys.version_info < (3, 8))'
if ($LASTEXITCODE -ne 0) { throw 'Python 3.8 or newer is required.' }
$pythonw = Join-Path (Split-Path $python) 'pythonw.exe'
if (-not (Test-Path -LiteralPath $pythonw -PathType Leaf)) { throw 'pythonw.exe is required alongside python.exe.' }
$dws = (Get-Command dws.exe -CommandType Application | Select-Object -First 1).Source

$dir = New-Item -Path $state -ItemType Directory -Force
if ($dir.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'The comms state directory must not be a link.' }
$acl = New-Object Security.AccessControl.DirectorySecurity
$acl.SetAccessRuleProtection($true, $false)
$rule = New-Object Security.AccessControl.FileSystemAccessRule($sid, 'FullControl', 'ContainerInherit, ObjectInherit', 'None', 'Allow')
$acl.AddAccessRule($rule)
Set-Acl -LiteralPath $state -AclObject $acl

. "$PSScriptRoot\windows-task.ps1"
Stop-CommsTask $taskName $state | Out-Null

New-Item -Path $bin, $skill -ItemType Directory -Force | Out-Null
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'bin\comms') -Destination (Join-Path $bin 'comms.py')
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'bin\comms.cmd') -Destination $bin
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'skills\comms\SKILL.md') -Destination $skill
Set-Content -LiteralPath (Join-Path $bin 'dws-path.txt') -Value $dws -Encoding UTF8

$action = New-ScheduledTaskAction -Execute $pythonw -Argument ('-X utf8 "{0}" daemon' -f (Join-Path $bin 'comms.py')) -WorkingDirectory $state
$logon = New-ScheduledTaskTrigger -AtLogOn -User $sid.Value
$retry = New-ScheduledTaskTrigger -Once -At ((Get-Date).AddMinutes(1)) -RepetitionInterval (New-TimeSpan -Minutes 1)
$principal = New-ScheduledTaskPrincipal -UserId $sid.Value -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew `
    -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
Register-ScheduledTask -TaskName $taskName -TaskPath '\' -Action $action -Trigger @($logon, $retry) -Principal $principal -Settings $settings -Force | Out-Null
Enable-ScheduledTask -TaskName $taskName -TaskPath '\' | Out-Null
Start-ScheduledTask -TaskName $taskName -TaskPath '\'

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -notcontains $bin) {
    [Environment]::SetEnvironmentVariable('Path', (($userPath, $bin | Where-Object { $_ }) -join ';'), 'User')
}
if (($env:Path -split ';') -notcontains $bin) { $env:Path += ";$bin" }
Write-Output "Installed: $bin\comms.cmd, $skill\SKILL.md, scheduled task $taskName"
Write-Output 'Open a new terminal and run: comms status'
