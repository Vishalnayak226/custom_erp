# release/scripts/Set-Freeze.ps1 - the stop switch (items 352.3 and 352.5).
# While a stop is on, release/scripts/board-guard.js refuses every other session's
# edits and commands (reads, the board and its own card stay open). The session
# that raised it keeps working. It lasts until it is lifted or the raiser's
# process ends. /freeze and /unfreeze also message every live session.
#
#   pwsh release/scripts/Set-Freeze.ps1 -Name erp-93 -Reason 'release 0.34.0: hands off the tree'
#   pwsh release/scripts/Set-Freeze.ps1 -Off               (the raiser lifts it)
#   pwsh release/scripts/Set-Freeze.ps1 -Off -Override     (the owner lifts someone else's: /unfreeze)
#   pwsh release/scripts/Set-Freeze.ps1                    (show it)
param(
    [string]$Reason = '',
    [string]$Name = '',
    [switch]$Off,
    [switch]$Override,
    [switch]$Force    # replace a live stop raised by another session
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/BoardCommon.ps1"

$sid = Get-BoardSessionId
$cur = Read-Freeze
$live = $cur -and -not $cur.stale
$mine = $cur -and $cur.session -eq $sid

if ($Off) {
    if (-not $cur) { Write-Output 'No stop to lift.'; exit 0 }
    if ($live -and -not $mine -and -not $Override) {
        Write-Output "The stop is $($cur.by)'s: '$($cur.reason)'. Only that session, or the owner with /unfreeze (-Override), lifts it."
        exit 1
    }
    Clear-Freeze
    $log = Join-Path $script:BoardDir 'freeze-log.txt'
    New-Item -ItemType Directory -Force -Path $script:BoardDir | Out-Null
    Add-Content -LiteralPath $log -Value ("{0} lifted by {1}{2}: stop by {3} since {4} - {5}" -f (Get-Date).ToString('s'), $(if ($Name) { $Name } else { $sid.Substring(0, [Math]::Min(8, $sid.Length)) }), $(if ($Override -and -not $mine) { ' (override)' } else { '' }), $cur.by, $cur.since, $cur.reason)
    Write-Output "Stop lifted (was $($cur.by): $($cur.reason))."
    exit 0
}

if (-not $Reason) {
    if ($live) { Write-Output "STOP is on - by $($cur.by) since $(([datetime]$cur.since).ToString('HH:mm')): $($cur.reason)" }
    elseif ($cur) { Write-Output "Old stop by $($cur.by) is void (its process ended). -Off clears the file." }
    else { Write-Output 'No stop.' }
    exit 0
}
if ($live -and -not $mine -and -not $Force) {
    Write-Output "A stop is already on - by $($cur.by): $($cur.reason). Wait for it, or pass -Force to take it over."
    exit 1
}
if (-not $Name) {
    $card = Read-BoardCard $sid
    if ($card -and $card.name) { $Name = $card.name }
    elseif ($cur -and $cur.session -eq $sid -and $cur.by) { $Name = $cur.by }   # same session raising again
    else { $Name = $sid.Substring(0, [Math]::Min(8, $sid.Length)) }
}
Write-Freeze -by $Name -reason $Reason
New-Item -ItemType Directory -Force -Path $script:BoardDir | Out-Null
Add-Content -LiteralPath (Join-Path $script:BoardDir 'freeze-log.txt') -Value ("{0} raised by {1}: {2}" -f (Get-Date).ToString('s'), $Name, $Reason)
Write-Output "STOP raised by $Name`: $Reason"
Write-Output 'Every other session is now refused edits and commands until it is lifted (-Off).'
