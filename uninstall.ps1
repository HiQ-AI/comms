param([switch]$Purge)

$ErrorActionPreference = 'Stop'
$state = Join-Path $env:LOCALAPPDATA 'comms'
$bin = Join-Path $state 'bin'
$skill = Join-Path $env:USERPROFILE '.claude\skills\comms'
$taskName = "comms-$([Security.Principal.WindowsIdentity]::GetCurrent().User.Value)"

. "$PSScriptRoot\windows-task.ps1"
$task = Stop-CommsTask $taskName $state
if ($task) { Unregister-ScheduledTask -InputObject $task -Confirm:$false }

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -contains $bin) {
    [Environment]::SetEnvironmentVariable('Path', (($userPath -split ';' | Where-Object { $_ -ne $bin }) -join ';'), 'User')
}
$env:Path = ($env:Path -split ';' | Where-Object { $_ -ne $bin }) -join ';'

foreach ($file in @((Join-Path $bin 'comms.cmd'), (Join-Path $bin 'comms.py'), (Join-Path $bin 'dws-path.txt'), (Join-Path $skill 'SKILL.md'))) {
    if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file -Force }
}
if ($Purge) {
    if (Test-Path -LiteralPath $state) { Remove-Item -LiteralPath $state -Recurse -Force }
    Write-Output 'Removed comms and its state (subscriptions, events).'
} else {
    Write-Output "Removed comms; state kept in $state (use -Purge to delete)."
}
