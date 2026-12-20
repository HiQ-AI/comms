function Stop-CommsTask($TaskName, $State) {
    $task = Get-ScheduledTask -TaskName $TaskName -TaskPath '\' -ErrorAction SilentlyContinue
    if ($task -and $task.State -ne 'Disabled') {
        Disable-ScheduledTask -InputObject $task | Out-Null
        Stop-ScheduledTask -InputObject $task
    }

    $lock = Join-Path $State 'daemon.lock'
    $deadline = [DateTime]::UtcNow.AddSeconds(15)
    while (Test-Path -LiteralPath $lock) {
        try {
            [IO.File]::Open($lock, 'Open', 'ReadWrite', 'None').Dispose()
            break
        } catch [IO.IOException] {
            if ([DateTime]::UtcNow -ge $deadline) { throw 'The comms daemon did not release its state lock.' }
            Start-Sleep -Milliseconds 100
        }
    }
    $task
}
