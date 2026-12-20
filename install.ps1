$ErrorActionPreference = 'Stop'
$state = Join-Path $env:LOCALAPPDATA 'comms'
$bin = Join-Path $state 'bin'
$skill = Join-Path $env:USERPROFILE '.claude\skills\comms'
$sid = [Security.Principal.WindowsIdentity]::GetCurrent().User
$taskName = "comms-$($sid.Value)"

$dws = (Get-Command dws.exe -CommandType Application | Select-Object -First 1).Source

$dir = New-Item -Path $state -ItemType Directory -Force
if ($dir.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'The comms state directory must not be a link.' }
$acl = New-Object Security.AccessControl.DirectorySecurity
$acl.SetAccessRuleProtection($true, $false)
$rule = New-Object Security.AccessControl.FileSystemAccessRule($sid, 'FullControl', 'ContainerInherit, ObjectInherit', 'None', 'Allow')
$acl.AddAccessRule($rule)
Set-Acl -LiteralPath $state -AclObject $acl

$cpu = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
$arch = switch ($cpu) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { throw 'Unsupported CPU.' }
}
$base = if ($env:COMMS_RELEASE_BASE_URL) { $env:COMMS_RELEASE_BASE_URL } else { 'https://download.hiq.earth/cli/comms/latest' }
$asset = "comms_windows_$arch.zip"
$tmp = Join-Path $state ([guid]::NewGuid().ToString())
New-Item -Path $tmp -ItemType Directory | Out-Null
try {
    $zip = Join-Path $tmp $asset
    $checksums = Join-Path $tmp 'checksums.txt'
    Invoke-WebRequest -UseBasicParsing -Uri "$base/$asset" -OutFile $zip
    Invoke-WebRequest -UseBasicParsing -Uri "$base/checksums.txt" -OutFile $checksums
    $entry = Select-String -LiteralPath $checksums -Pattern ('^([0-9a-f]{64})\s+' + [regex]::Escape($asset) + '$')
    if (!$entry -or $entry.Matches[0].Groups[1].Value -ne (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash) {
        throw 'SHA-256 mismatch.'
    }
    Expand-Archive -LiteralPath $zip -DestinationPath $tmp
    . (Join-Path $tmp 'windows-task.ps1')
    Stop-CommsTask $taskName $state | Out-Null
    New-Item -Path $bin -ItemType Directory -Force | Out-Null
    $exe = Join-Path $bin 'comms.exe'
    Copy-Item -LiteralPath (Join-Path $tmp 'comms.exe') -Destination $exe -Force
    foreach ($legacy in 'comms.cmd', 'comms.py') {
        $file = Join-Path $bin $legacy
        if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file -Force }
    }
    Set-Content -LiteralPath (Join-Path $bin 'dws-path.txt') -Value $dws -Encoding UTF8
    & $exe skill install
    if ($LASTEXITCODE -ne 0) { throw 'Skill installation failed.' }
} finally {
    Remove-Item -LiteralPath $tmp -Recurse -Force
}

$action = New-ScheduledTaskAction -Execute $exe -Argument 'daemon' -WorkingDirectory $state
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
Write-Output "Installed: $bin\comms.exe, $skill\SKILL.md, scheduled task $taskName"
Write-Output 'Open a new terminal and run: comms status'
