# release/scripts/Show-Board.ps1 - every session's work, state and time on one
# screen (item 352.2), plus the stop switch (352.3) and what to run for a session
# that is gone (352.4).
#
#   pwsh release/scripts/Show-Board.ps1           the table
#   pwsh release/scripts/Show-Board.ps1 -Detail   also files, next steps and resume commands
#
# STALE: a card not updated for -StaleMinutes while its work is open.
# GONE: the session's claude process has ended (closed, crashed or restarted).
# Active: when the session last did anything (its transcript). A session active in
# the last 2 hours with no card is listed below the table.
param(
    [int]$StaleMinutes = 30,
    [switch]$Detail
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/BoardCommon.ps1"

$now = Get-Date
function Format-Age([datetime]$t) {
    $m = [int][math]::Floor(($now - $t).TotalMinutes)
    if ($m -lt 1) { return 'now' }
    if ($m -lt 60) { return "$m min" }
    return ('{0}h{1:00}' -f [math]::Floor($m / 60), ($m % 60))
}

$f = Read-Freeze
if ($f -and -not $f.stale) {
    Write-Output ("STOP is on - by {0} since {1}: {2}" -f $f.by, ([datetime]$f.since).ToString('HH:mm'), $f.reason)
} elseif ($f) {
    Write-Output ("(old stop by {0} is void: its process has ended - Set-Freeze.ps1 -Off clears the file)" -f $f.by)
} else {
    Write-Output 'No stop.'
}
$heavy = Get-BoardHeavyProcesses
Write-Output ("Heavy jobs now: {0}" -f $(if ($heavy.Count) { ($heavy | Group-Object ProcessName | ForEach-Object { "$($_.Count) $($_.Name)" }) -join ', ' } else { 'none' }))
Write-Output ''

$cards = Read-BoardCards
$seen = Get-BoardTranscripts

$rows = foreach ($c in $cards) {
    $updated = [datetime]$c.updated
    $alive = Test-BoardPidAlive $c.pid
    $flags = @()
    if (-not $alive) { $flags += 'GONE' }
    elseif ($c.state -notin @('ready', 'idle', 'stopped') -and ($now - $updated).TotalMinutes -gt $StaleMinutes) { $flags += 'STALE' }
    $last = if ($seen.ContainsKey($c.sid)) { $seen[$c.sid] } else { $updated }
    [pscustomobject]@{
        Session = if ($c.name) { $c.name } else { $c.sid.Substring(0, 8) }
        Ask     = $c.ask
        Items   = (@($c.items) -join ' ')
        State   = $c.state + $(if ($c.ready) { " ($($c.ready.verdict))" } else { '' })
        ETA     = $c.eta
        Card    = Format-Age $updated
        Active  = Format-Age $last
        Flag    = $flags -join ' '
        Next    = $c.next
        _card   = $c
    }
}
# Sessions active in the last 2 hours that never wrote a card.
$known = @{}; foreach ($c in $cards) { $known[$c.sid] = $true }
$nocard = @($seen.GetEnumerator() | Where-Object { -not $known[$_.Key] -and ($now - $_.Value).TotalHours -lt 2 } | Sort-Object Value -Descending)

if (-not $rows -and -not $nocard) { Write-Output 'No cards yet. Each session writes one with release/scripts/Set-Card.ps1.'; exit 0 }
$rows = @($rows | Sort-Object @{ e = { if ($_.Flag -match 'GONE') { 2 } elseif ($_.State -match '^(ready|idle)') { 1 } else { 0 } } }, Session)
$rows | Select-Object Session, Ask, Items, State, ETA, Card, Active, Flag | Format-Table -AutoSize | Out-String -Width 220 | ForEach-Object { $_.TrimEnd() }
foreach ($n in $nocard) { $a = Format-Age $n.Value; Write-Output ("no card: session {0} - last active {1}" -f $n.Key.Substring(0, 8), $(if ($a -eq 'now') { 'now' } else { "$a ago" })) }

$open = @($rows | Where-Object { $_.State -notmatch '^(ready|idle)' -and $_.Flag -notmatch 'GONE' })
$ready = @($rows | Where-Object { $_.State -match '^ready' })
$gone = @($rows | Where-Object { $_.Flag -match 'GONE' -and $_.State -notmatch '^(ready|idle)' })
Write-Output ''
Write-Output ("{0} open | {1} ready | {2} gone with work open | {3} with no card" -f $open.Count, $ready.Count, $gone.Count, $nocard.Count)

if ($Detail) {
    foreach ($r in $rows) {
        $c = $r._card
        Write-Output ''
        Write-Output ("[{0}] ask {1} | {2} | {3}" -f $r.Session, $c.ask, $c.state, $(if ($r.Flag) { $r.Flag } else { 'live' }))
        if ($c.next) { Write-Output "  next:  $($c.next)" }
        if ($c.note) { Write-Output "  note:  $($c.note)" }
        if (@($c.files).Count) { Write-Output "  files: $(@($c.files) -join ', ')" }
        if ($c.ready) { Write-Output ("  ready check {0} at {1}: {2}" -f $c.ready.verdict, ([datetime]$c.ready.at).ToString('HH:mm'), $c.ready.summary) }
        Write-Output "  session id: $($c.sid)"
    }
}
if ($gone.Count) {
    Write-Output ''
    Write-Output 'Gone with work open - reopen each in a terminal in the repo folder:'
    foreach ($g in $gone) { Write-Output ("  claude --resume {0}    # {1}: {2}" -f $g._card.sid, $g.Session, $g.Next) }
}
