# release/scripts/BoardCommon.ps1 - shared by the session board, the stop switch
# and the ready check (ask 352). Dot-source it; it defines functions only.
#
# Everything lives in git-ignored files on this machine:
#   release/board/<session id>.json   one card per Claude session (352.2)
#   ~/.claude/projects/<repo>/<session id>.jsonl   each session's transcript: its last
#                                     change is when the session last did anything
#   release/freeze.txt                the stop switch (352.3, 352.5), "key: value" lines
# release/scripts/board-guard.js (the PreToolUse hook) reads the same files.

$script:BoardRepo = Split-Path (Split-Path $PSScriptRoot -Parent) -Parent
$script:BoardDir = Join-Path $script:BoardRepo 'release/board'
$script:FreezePath = Join-Path $script:BoardRepo 'release/freeze.txt'

function Get-BoardSessionId {
    # Claude Code gives every shell its session id; a person at a terminal has none.
    if ($env:CLAUDE_CODE_SESSION_ID) { return $env:CLAUDE_CODE_SESSION_ID }
    return 'manual'
}

function Get-BoardSessionPid {
    # The session's own claude process, so a card or a stop outlives this script.
    if ($env:CLAUDE_PID) { return [int]$env:CLAUDE_PID }
    return $PID
}

function Test-BoardPidAlive([object]$id) {
    if (-not $id) { return $false }
    return [bool](Get-Process -Id ([int]$id) -ErrorAction SilentlyContinue)
}

function Read-BoardCard([string]$sid) {
    $p = Join-Path $script:BoardDir "$sid.json"
    if (-not (Test-Path -LiteralPath $p)) { return $null }
    try { return Get-Content -LiteralPath $p -Raw | ConvertFrom-Json -AsHashtable } catch { return $null }
}

function Write-BoardCard([hashtable]$card) {
    New-Item -ItemType Directory -Force -Path $script:BoardDir | Out-Null
    $card.updated = (Get-Date).ToString('o')
    $p = Join-Path $script:BoardDir "$($card.sid).json"
    # Write then rename, so Show-Board never reads half a card.
    $tmp = "$p.tmp$PID"
    $card | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $tmp -Encoding utf8
    Move-Item -LiteralPath $tmp -Destination $p -Force
}

function Read-BoardCards {
    if (-not (Test-Path -LiteralPath $script:BoardDir)) { return @() }
    @(Get-ChildItem -LiteralPath $script:BoardDir -Filter '*.json' -File | ForEach-Object {
        try { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json -AsHashtable } catch { $null }
    } | Where-Object { $_ -and $_.sid })
}

function Read-Freeze {
    # $null when there is no stop, or when the process that raised it is gone
    # (a crashed release or a closed session never leaves every session locked).
    if (-not (Test-Path -LiteralPath $script:FreezePath)) { return $null }
    $f = @{}
    foreach ($line in Get-Content -LiteralPath $script:FreezePath) {
        if ($line -match '^\s*([a-z]+)\s*:\s*(.*)$') { $f[$Matches[1]] = $Matches[2].Trim() }
    }
    if ($f.pid -and -not (Test-BoardPidAlive $f.pid)) { $f.stale = $true }
    return $f
}

function Write-Freeze([string]$by, [string]$reason, [string]$kind = 'stop', [int]$ownerPid = 0, [string]$sid = '') {
    if (-not $ownerPid) { $ownerPid = Get-BoardSessionPid }
    if (-not $sid) { $sid = Get-BoardSessionId }
    $lines = @(
        "by: $by"
        "session: $sid"
        "pid: $ownerPid"
        "kind: $kind"
        "since: $((Get-Date).ToString('o'))"
        "reason: $($reason -replace '[\r\n]+', ' ')"
    )
    $tmp = "$($script:FreezePath).tmp$PID"
    $lines | Set-Content -LiteralPath $tmp -Encoding utf8
    Move-Item -LiteralPath $tmp -Destination $script:FreezePath -Force
}

function Clear-Freeze {
    Remove-Item -LiteralPath $script:FreezePath -Force -ErrorAction SilentlyContinue
}

function Get-BoardTranscripts {
    # Claude Code keeps each session's transcript under ~/.claude/projects/<repo path
    # with :, \, / and spaces as dashes>. Its last write is the session's last activity.
    $slug = $script:BoardRepo -replace '[:\\/ ]', '-'
    $dir = Join-Path $HOME ".claude/projects/$slug"
    $out = @{}
    if (Test-Path -LiteralPath $dir) {
        Get-ChildItem -LiteralPath $dir -Filter '*.jsonl' -File | ForEach-Object { $out[$_.BaseName] = $_.LastWriteTime }
    }
    return $out
}

function Get-BoardHeavyProcesses {
    # The first principle's heavy jobs: Go builds, tests and vet from any session.
    @(Get-Process go, compile, link, vet -ErrorAction SilentlyContinue)
}
