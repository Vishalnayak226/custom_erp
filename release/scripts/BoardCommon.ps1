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

function Get-BoardClaudeProcesses {
    # Every running claude.exe with the session id on its command line. VS Code starts
    # a session as `claude.exe ... --resume=<id>` and starts a new process (a new pid)
    # each time it reloads, so the id, not the pid on a card, says a session is live
    # (392.1). A session started fresh carries no id; its card's pid finds it.
    @(Get-CimInstance Win32_Process -Filter "Name='claude.exe'" -ErrorAction SilentlyContinue | ForEach-Object {
        $id = if ($_.CommandLine -match '--(?:resume|session-id)[= ]"?([0-9a-fA-F-]{36})') { $Matches[1].ToLower() } else { '' }
        [pscustomobject]@{ Pid = [int]$_.ProcessId; Sid = $id; Path = $_.ExecutablePath }
    })
}

function Get-BoardLiveSessions([object[]]$cards) {
    # Session id -> $true for every session with a running claude process.
    $procs = Get-BoardClaudeProcesses
    $live = @{}
    $byPid = @{}
    foreach ($p in $procs) {
        if ($p.Sid) { $live[$p.Sid] = $true }
        $byPid[$p.Pid] = $p
    }
    foreach ($c in $cards) {
        if (-not $c.pid) { continue }
        $p = $byPid[[int]$c.pid]
        # A reused pid belongs to whichever session its own command line names.
        if ($p -and (-not $p.Sid -or $p.Sid -eq "$($c.sid)".ToLower())) { $live["$($c.sid)".ToLower()] = $true }
    }
    return $live
}

function Get-BoardClaudeExe {
    # The claude.exe the running sessions use (VS Code's own copy, not on PATH), else
    # `claude` on PATH, else the newest VS Code extension's copy.
    $run = Get-BoardClaudeProcesses | Where-Object Path | Select-Object -First 1
    if ($run) { return $run.Path }
    $cmd = Get-Command claude -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($cmd) { return $cmd.Source }
    $ext = Get-ChildItem -LiteralPath (Join-Path $HOME '.vscode/extensions') -Directory -Filter 'anthropic.claude-code-*' -ErrorAction SilentlyContinue |
        Sort-Object { try { [version](($_.Name -replace '^anthropic\.claude-code-', '') -replace '-.*$', '') } catch { [version]'0.0' } } -Descending
    foreach ($d in $ext) {
        $p = Join-Path $d.FullName 'resources/native-binary/claude.exe'
        if (Test-Path -LiteralPath $p) { return $p }
    }
    return $null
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

function Get-BoardTranscriptDir {
    # Claude Code keeps each session's transcript under ~/.claude/projects/<repo path
    # with :, \, / and spaces as dashes>. Its last write is the session's last activity.
    Join-Path $HOME (".claude/projects/" + ($script:BoardRepo -replace '[:\\/ ]', '-'))
}

function Get-BoardTranscriptTime([string]$sid) {
    $p = Join-Path (Get-BoardTranscriptDir) "$sid.jsonl"
    if (Test-Path -LiteralPath $p) { return (Get-Item -LiteralPath $p).LastWriteTime }
    return [datetime]::MinValue
}

function Get-BoardTranscripts {
    $dir = Get-BoardTranscriptDir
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

function Wait-BoardHeavyTurn {
    # One heavy job at a time (first principle), shared by the ready check and the release
    # (423.5). Waits until no Go job runs, nobody holds release/board/heavy.lock and no older
    # live ticket waits in release/board/queue/, then takes the lock; the caller removes it
    # when its work ends. Past $Deadline it gives up and sets $GaveUp to why.
    # Waiters take turns (423.4): each leaves a ticket named by when it started, and only the
    # oldest live ticket may take the lock. Before this a check polling every 20 s had no place
    # in line: ask 369's waited 120 min on 2026-12-02 while 402, 422 and 407, started later, ran.
    # -Jump (the real release) leaves a ticket that sorts first and goes ahead of the line, but
    # still waits for the job that is running (489.2). The wait lines go to the caller's output every 2 minutes.
    # -HoldMinutes (468.5) writes an end time into the lock: past it, waiters treat the lock as
    # stale, so a stalled map redraw or doc run cannot hold the line for good. Taking the lock sets
    # ERP_HEAVY_HOLDER, so the holder's own children (the release's update-docs, a ready check's
    # brain step) run without waiting for a turn their parent already holds.
    param([string]$Ask, [string]$By, [datetime]$Deadline, [ref]$GaveUp, [switch]$Jump, [int]$HoldMinutes = 0)
    $GaveUp.Value = $null
    New-Item -ItemType Directory -Force -Path $script:BoardDir | Out-Null
    $lockPath = Join-Path $script:BoardDir 'heavy.lock'
    $queueDir = Join-Path $script:BoardDir 'queue'
    $ticket = $null
    $key = if ($Ask) { "ask $Ask" } else { "by $By" }
    if (-not $Jump) {
        New-Item -ItemType Directory -Force -Path $queueDir | Out-Null
        # A wait that gave up leaves <stamp>-<pid>.gaveup (425.4): rerun with the same ask (or caller)
        # within 60 min, it keeps its old stamp and so its old place in line.
        $stamp = '{0:yyyyMMddHHmmssfff}' -f (Get-Date)
        $kept = $false
        foreach ($g in @(Get-ChildItem -LiteralPath $queueDir -Filter '*.gaveup' -ErrorAction SilentlyContinue | Sort-Object Name)) {
            $o = $null; try { $o = Get-Content -LiteralPath $g.FullName -Raw | ConvertFrom-Json } catch { }
            $old = $g.LastWriteTime -lt (Get-Date).AddMinutes(-60)
            if (-not $o -or $old -or $o.key -eq $key) { Remove-Item -LiteralPath $g.FullName -Force -ErrorAction SilentlyContinue }
            if ($o -and -not $old -and $o.key -eq $key -and -not $kept) { $stamp = $g.BaseName -replace '-\d+$', ''; $kept = $true }
        }
        $ticket = Join-Path $queueDir ('{0}-{1}.json' -f $stamp, $PID)
        # A ticket past its own deadline counts as gone, so a check stopped inside a pwsh that lives on cannot hold the line.
        Set-Content -LiteralPath "$ticket.part" -Value (@{ pid = $PID; ask = $Ask; by = $By; until = $Deadline.ToString('o') } | ConvertTo-Json -Compress) -Encoding utf8
        Move-Item -LiteralPath "$ticket.part" -Destination $ticket -Force   # whole, never half-written
    }
    $jumpTicket = $null
    if ($Jump) {
        # 489.2: the release's ticket sorts before every stamp, so a queued check counts it ahead
        # and lets it take the lock when the running job ends. With no ticket, release 489 waited
        # while ask 487's and then 488's queued checks each won the race for the freed lock.
        New-Item -ItemType Directory -Force -Path $queueDir | Out-Null
        $jumpTicket = Join-Path $queueDir ('00000000000000000-{0}.json' -f $PID)
        Set-Content -LiteralPath "$jumpTicket.part" -Value (@{ pid = $PID; ask = $Ask; by = $By; until = $Deadline.ToString('o') } | ConvertTo-Json -Compress) -Encoding utf8
        Move-Item -LiteralPath "$jumpTicket.part" -Destination $jumpTicket -Force
    }
    $said = [datetime]::MinValue
    try {
        while ($true) {
            $busy = Get-BoardHeavyProcesses
            $ahead = 0
            if ($ticket) {
                foreach ($t in @(Get-ChildItem -LiteralPath $queueDir -Filter '*.json' -ErrorAction SilentlyContinue | Sort-Object Name)) {
                    if ($t.FullName -eq $ticket) { break }
                    $o = $null; try { $o = Get-Content -LiteralPath $t.FullName -Raw | ConvertFrom-Json } catch { }
                    $live = $o -and (Test-BoardPidAlive $o.pid) -and (-not $o.until -or [datetime]$o.until -gt (Get-Date))
                    if ($live) { $ahead++ } else { Remove-Item -LiteralPath $t.FullName -Force -ErrorAction SilentlyContinue }
                }
            }
            $owner = $null
            if (Test-Path -LiteralPath $lockPath) {
                try { $owner = Get-Content -LiteralPath $lockPath -Raw | ConvertFrom-Json } catch { }
                $expired = $owner -and $owner.until -and ([datetime]$owner.until -lt (Get-Date))
                if (-not $owner -or -not (Test-BoardPidAlive $owner.pid) -or $expired) { Remove-Item -LiteralPath $lockPath -Force -ErrorAction SilentlyContinue; $owner = $null }
            }
            if (-not $busy.Count -and -not $owner -and $ahead -eq 0) {
                try {
                    $fs = [IO.File]::Open($lockPath, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write)
                    $info = @{ pid = $PID; ask = $Ask; by = $By; at = (Get-Date).ToString('o') }
                    if ($HoldMinutes -gt 0) { $info.until = (Get-Date).AddMinutes($HoldMinutes).ToString('o') }
                    $b = [Text.Encoding]::UTF8.GetBytes(($info | ConvertTo-Json -Compress))
                    $fs.Write($b, 0, $b.Length); $fs.Dispose()
                    $env:ERP_HEAVY_HOLDER = "$PID"
                    return
                } catch { }
            }
            $holder = if (-not $owner) { '' } elseif ($owner.ask) { "ready check of ask $($owner.ask)" } else { "$($owner.by)" }
            if ((Get-Date) -gt $Deadline) {
                $GaveUp.Value = "the machine stayed busy (Go processes: $($busy.Count); heavy-job lock: $(if ($owner) { $holder } else { 'free' }); $ahead ahead in line)"
                if ($ticket) { Set-Content -LiteralPath ([IO.Path]::ChangeExtension($ticket, '.gaveup')) -Value (@{ key = $key } | ConvertTo-Json -Compress) -Encoding utf8 }
                return
            }
            if (((Get-Date) - $said).TotalMinutes -ge 2) {
                Write-Output ("{0} waiting: {1} Go process(es) running{2}, {3} ahead in line" -f (Get-Date).ToString('HH:mm'), $busy.Count, $(if ($owner) { ", $holder running" } else { '' }), $ahead)
                $said = Get-Date
            }
            Start-Sleep -Seconds 20
        }
    } finally {
        if ($ticket) { Remove-Item -LiteralPath $ticket -Force -ErrorAction SilentlyContinue }
        if ($jumpTicket) { Remove-Item -LiteralPath $jumpTicket -Force -ErrorAction SilentlyContinue }
    }
}

function Test-BoardHeavyTurnNeeded {
    # 468.5: true when a heavy script must first wait for the heavy-job turn - not when a turn
    # holder (the release, a ready check, another heavy script) started it, and not in CI.
    if ($env:ERP_HEAVY_HOLDER -and (Test-BoardPidAlive $env:ERP_HEAVY_HOLDER)) { return $false }
    if ($env:CI -or $env:GITHUB_ACTIONS) { return $false }
    return $true
}

function Invoke-InHeavyTurn {
    # 468.5 (owner: "why it is reheating so much"): runs a heavy script - the code-map redraw,
    # the doc regeneration, a Guide run - inside the same one-at-a-time turn as the ready check
    # and the release, so they no longer pile up on the CPU. The script calls this when
    # Test-BoardHeavyTurnNeeded says so; this waits for the turn (-Jump: ahead of the line, for
    # a run the owner is watching), reruns the script in a child pwsh with the same parameters,
    # frees the lock and returns the child's exit code for the script to exit with.
    param([Parameter(Mandatory)][string]$By, [Parameter(Mandatory)][string]$Script, [hashtable]$Bound = @{},
        [int]$WaitMinutes = 90, [int]$HoldMinutes = 60, [switch]$Jump)
    $p = @{}
    foreach ($k in $Bound.Keys) { $v = $Bound[$k]; $p[$k] = if ($v -is [switch]) { $v.IsPresent } else { $v } }
    $why = $null
    Wait-BoardHeavyTurn -By $By -Deadline (Get-Date).AddMinutes($WaitMinutes) -GaveUp ([ref]$why) -Jump:$Jump -HoldMinutes $HoldMinutes | Out-Host
    if ($why) {
        Write-Host "$By did not start: no heavy-job turn within $WaitMinutes min ($why). Run it again; it keeps its place in line for 60 min."
        return 3
    }
    $lockPath = Join-Path $script:BoardDir 'heavy.lock'
    try {
        $json = ($p | ConvertTo-Json -Compress -Depth 5) -replace "'", "''"
        $cmd = "`$p = '$json' | ConvertFrom-Json -AsHashtable; `$global:LASTEXITCODE = 0; & '$($Script -replace "'", "''")' @p; exit `$LASTEXITCODE"
        & pwsh -NoProfile -EncodedCommand ([Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($cmd))) | Out-Host
        return $LASTEXITCODE
    } finally {
        # Free the lock only while it is still ours: past -HoldMinutes another job may hold it.
        $owner = $null; try { $owner = Get-Content -LiteralPath $lockPath -Raw -ErrorAction Stop | ConvertFrom-Json } catch { }
        if ($owner -and "$($owner.pid)" -eq "$PID") { Remove-Item -LiteralPath $lockPath -Force -ErrorAction SilentlyContinue }
        $env:ERP_HEAVY_HOLDER = $null
    }
}
