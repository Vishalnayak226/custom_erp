# release/scripts/Approve-SecurityAck.ps1 - the owner's one click for the release's
# security reasons (item 440.3). A dry run's G6 writes each high-risk change that
# needs the owner's reason to release\reports\security-ack-needed-<time>.txt; a
# session drafts a reason for each in release\reports\security-ack-draft.txt
# ("<change> | <reason>", one line each). This shows every change still without a
# reason, with its draft, and adds it to release\security-ack.txt only when the
# owner says so: Y takes the draft, E lets the owner type the reason, N skips.
# The reason stays the owner's: nothing is written without a key press here.
# Runs from any folder (release\Approve.cmd).
param([string]$ReleaseDir = '')
$ErrorActionPreference = 'Stop'
if (-not $ReleaseDir) { $ReleaseDir = Split-Path -Parent $PSScriptRoot }
$reports = Join-Path $ReleaseDir 'reports'
$ackFile = Join-Path $ReleaseDir 'security-ack.txt'
$draftFile = Join-Path $reports 'security-ack-draft.txt'

function Read-Pairs([string]$path) {
    $pairs = [ordered]@{}
    if (-not (Test-Path -LiteralPath $path)) { return $pairs }
    foreach ($l in Get-Content -LiteralPath $path -Encoding utf8) {
        if ($l -match '^\s*(#|$)') { continue }
        $i = $l.IndexOf('|')   # the change text never holds one; a reason may
        if ($i -le 0) { continue }
        $pairs[$l.Substring(0, $i).Trim()] = $l.Substring($i + 1).Trim()
    }
    return $pairs
}

$needed = Get-ChildItem -LiteralPath $reports -Filter 'security-ack-needed-*.txt' -ErrorAction SilentlyContinue |
    Sort-Object LastWriteTime -Descending | Select-Object -First 1
if (-not $needed) { Write-Host 'No dry run has asked for a security reason. Nothing to approve.' -ForegroundColor Green; exit 0 }

$asked = Read-Pairs $needed.FullName
$done = Read-Pairs $ackFile
$drafts = Read-Pairs $draftFile
$open = @($asked.Keys | Where-Object { -not $done[$_] })
Write-Host "Security reasons asked for by $($needed.Name)"
if (-not $open.Count) { Write-Host 'Every change already has your reason in release\security-ack.txt.' -ForegroundColor Green; exit 0 }

$added = 0
foreach ($change in $open) {
    Write-Host ''
    Write-Host "Change:  $change" -ForegroundColor Yellow
    $draft = [string]$drafts[$change]
    if ($draft) { Write-Host "Reason:  $draft" } else { Write-Host 'Reason:  (no draft - type your own with E)' -ForegroundColor DarkGray }
    $answer = ''
    while ($answer -notin @('Y', 'E', 'N')) {
        $answer = (Read-Host $(if ($draft) { 'Add this reason? Y = yes, E = type my own, N = skip' } else { 'E = type my own, N = skip' })).Trim().ToUpperInvariant()
        if ($answer -eq 'Y' -and -not $draft) { $answer = '' }
    }
    if ($answer -eq 'N') { Write-Host 'Skipped: the release stops at G6 until this change has a reason.'; continue }
    $reason = if ($answer -eq 'Y') { $draft } else { (Read-Host 'Your reason').Trim() }
    if (-not $reason) { Write-Host 'No reason typed: skipped.'; continue }
    Add-Content -LiteralPath $ackFile -Value "$change | $reason (owner, Approve.cmd $(Get-Date -Format 'yyyy-MM-dd HH:mm'))" -Encoding utf8
    $added++
    Write-Host 'Added.' -ForegroundColor Green
}
Write-Host ''
$left = $open.Count - $added
Write-Host ("{0} reason(s) added to release\security-ack.txt{1}" -f $added, $(if ($left) { "; $left still open" } else { '; the release can pass G6' }))
