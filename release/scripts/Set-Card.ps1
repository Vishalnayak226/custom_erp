# release/scripts/Set-Card.ps1 - write this session's card on the board (item 352.2).
# Run it when an ask starts, when its state changes, and before ending a turn with
# work open. Only the values you pass change; the rest of the card is kept.
#
#   pwsh release/scripts/Set-Card.ps1 -Name erp-93 -Ask 351 -Title 'Faster ready check' -Items 351.1,351.2 -State building -Eta '30 min' -Next 'run the guard tests'
#   pwsh release/scripts/Set-Card.ps1 -Files engines/foo.go,engines/foo_test.go
#   pwsh release/scripts/Set-Card.ps1 -State idle        (nothing open)
#   pwsh release/scripts/Set-Card.ps1 -Remove            (session ending; drop the card)
#   pwsh release/scripts/Set-Card.ps1 -Show              (print this session's card, change nothing; 392.1)
param(
    [string]$Name = '',       # the session's name as ListAgents shows it (erp-93); kept once given
    [string]$Ask = '',
    [string]$Title = '',      # the ask's objective in a few words; /board shows it (487.2)
    [string[]]$Items = @(),
    [string[]]$Files = @(),   # repo-relative paths of the files the ask ships
    [ValidateSet('', 'building', 'built', 'verified', 'ready', 'held', 'blocked', 'stopped', 'idle')]
    [string]$State = '',
    [string]$Eta = '',
    [string]$Next = '',       # the next step, in words another session could act on
    [string]$Note = '',
    [switch]$Remove,
    [switch]$Show,
    [switch]$Quiet
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/BoardCommon.ps1"

$sid = Get-BoardSessionId
if ($Show) {
    # /resume-all and /unfreeze send every live session one message; each reads its
    # own card here, because names in ListAgents change when a session restarts.
    $card = Read-BoardCard $sid
    if (-not $card) { Write-Output "no card for this session ($sid): write one with -Name -Ask -State -Next"; exit 0 }
    Write-Output ("card {0}: ask {1} | items {2} | {3} | eta {4}" -f $(if ($card.name) { $card.name } else { $sid.Substring(0, 8) }), $card.ask, (@($card.items) -join ' '), $card.state, $card.eta)
    if ($card.title) { Write-Output "title: $($card.title)" }
    Write-Output "next:  $($card.next)"
    if ($card.note) { Write-Output "note:  $($card.note)" }
    if (@($card.files).Count) { Write-Output "files: $(@($card.files) -join ', ')" }
    if ($card.state -in @('building', 'built', 'stopped')) { Write-Output 'Work is open: carry on with the next step.' }
    else { Write-Output "State $($card.state): nothing to resume." }
    exit 0
}
if ($Remove) {
    Remove-Item -LiteralPath (Join-Path $script:BoardDir "$sid.json") -Force -ErrorAction SilentlyContinue
    if (-not $Quiet) { Write-Output "card removed ($sid)" }
    exit 0
}
$card = Read-BoardCard $sid
if (-not $card) { $card = @{ sid = $sid; name = ''; ask = ''; items = @(); files = @(); state = 'building'; eta = ''; next = ''; note = '' } }
$card.pid = Get-BoardSessionPid
# Comma-separated values arrive as one string from a slash command or bash.
function Split-List([string[]]$v) { @($v | ForEach-Object { $_ -split '[,\s]+' } | Where-Object { $_ }) }
if ($Name) { $card.name = $Name }
if ($Ask) {
    if ($card.ask -and $card.ask -ne $Ask) { $card.items = @(); $card.files = @(); $card.Remove('ready'); $card.Remove('title') }
    $card.ask = $Ask
}
if ($PSBoundParameters.ContainsKey('Title')) { $card.title = $Title }
if ($Items.Count) { $card.items = Split-List $Items }
if ($Files.Count) { $card.files = @(Split-List $Files | ForEach-Object { $_.Replace('\', '/') -replace '^\./', '' }) }
if ($State) { $card.state = $State }
# When the ETA was given: /board reads a bare clock time ("13:30") as the one nearest to it.
if ($PSBoundParameters.ContainsKey('Eta')) { $card.eta = $Eta; $card.eta_at = (Get-Date).ToString('o') }
if ($PSBoundParameters.ContainsKey('Next')) { $card.next = $Next }
if ($PSBoundParameters.ContainsKey('Note')) { $card.note = $Note }
Write-BoardCard $card
if (-not $Quiet) {
    $who = if ($card.name) { $card.name } else { $sid.Substring(0, 8) }
    Write-Output ("card {0}: ask {1} | {2} | eta {3} | next: {4}" -f $who, $card.ask, $card.state, $card.eta, $card.next)
    if (-not $card.name) { Write-Output 'Give -Name once (your name in ListAgents) so /resume-all can message you.' }
}
