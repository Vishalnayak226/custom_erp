# release/scripts/Show-Board.ps1 - every session's work, state and time on one
# screen (item 352.2), plus the stop switch (352.3) and what to run for a session
# that is gone (352.4).
#
#   pwsh release/scripts/Show-Board.ps1           open work only: objective, what is pending, ETA (487.1)
#   pwsh release/scripts/Show-Board.ps1 -Detail   every card in one table, then files, next steps and session ids
#   pwsh release/scripts/Show-Board.ps1 -Resume   reopen every ended session with open work (392.1)
#   pwsh release/scripts/Show-Board.ps1 -Resume -DryRun -Skip erp-12,erp-40
#
# Open work: cards building, built or stopped, then blocked or held ones under Waiting
# (left out once every item on the card is Done in the tracker). The objective is the
# card's title (Set-Card -Title), else the "Taken as" of the ask's run header in the
# tracker, else its first item's title. -Width wraps the text (the Telegram desk uses 42).
# STALE (-Detail only): a card not updated for -StaleMinutes while its work is open.
# GONE: no claude process runs for the session (closed or crashed). A process VS Code
# restarted still counts as live: it carries the session id on its command line.
# Active: when the session last did anything (its transcript). A session active in
# the last 2 hours with no card is listed below the table.
# -Resume opens each GONE session in state building, built or stopped as a tab of one
# Windows Terminal window ("erp"), told to continue from its card's next step. Do not
# also open that session in VS Code while its tab runs: two processes would share it.
# The tab closes itself once the session is done: its card says ready, verified or idle
# and its turn ended 2 minutes ago (434.1).
param(
    [int]$StaleMinutes = 30,
    [switch]$Detail,
    [switch]$Resume,
    [switch]$DryRun,
    [string[]]$Skip = @(),
    [int]$Width = 100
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
# A stop always comes first: /resume-all looks for "STOP is on" at the top.
if ($f -and -not $f.stale) {
    Write-Output ("STOP is on - by {0} since {1}: {2}" -f $f.by, ([datetime]$f.since).ToString('HH:mm'), $f.reason)
    if (-not $Detail) { Write-Output '' }
} elseif ($Detail -and $f) {
    Write-Output ("(old stop by {0} is void: its process has ended - Set-Freeze.ps1 -Off clears the file)" -f $f.by)
} elseif ($Detail) {
    Write-Output 'No stop.'
}
if ($Detail) {
    $heavy = Get-BoardHeavyProcesses
    Write-Output ("Heavy jobs now: {0}" -f $(if ($heavy.Count) { ($heavy | Group-Object ProcessName | ForEach-Object { "$($_.Count) $($_.Name)" }) -join ', ' } else { 'none' }))
    Write-Output ''
}

# ---- the open-work view (487.1) ---------------------------------------------------
function Format-Plain([string]$s) {
    # Tracker Markdown to plain words: links keep their text; backticks and stars go.
    $s = $s -replace '\[([^\]]+)\]\([^)]*\)', '$1' -replace '[`*]', ''
    return ($s -replace '\s+', ' ').Trim()
}
function Limit-Text([string]$s, [int]$max) {
    if ($s.Length -le $max) { return $s }
    $cut = $s.Substring(0, $max)
    $sp = $cut.LastIndexOf(' ')
    if ($sp -gt $max / 2) { $cut = $cut.Substring(0, $sp) }
    return $cut.TrimEnd(',', ';', ':', ' ') + '...'
}
function Read-TrackerIndex {
    # Each item's open/Done and title, from the live tracker and its archive (Done items
    # move there), and each ask's run header: its own heading when that is not the owner's
    # quoted words, and its "Taken as".
    $ix = @{ items = @{}; heads = @{}; taken = @{} }
    $itemLine = '^\s*- \[([ xX])\] \*\*(\d[\w.]*?)\.?(?:\s+(.*?))?\*\*(.*)$'
    foreach ($rel in 'docs/archive/micro_checklist_closed_stages.md', 'docs/micro_checklist.md') {
        $path = Join-Path $script:BoardRepo $rel
        if (-not (Test-Path -LiteralPath $path)) { continue }
        foreach ($m in Select-String -LiteralPath $path -Pattern $itemLine) {
            $g = $m.Matches[0].Groups
            $title = $g[3].Value
            if (-not $title.Trim()) { $title = ($g[4].Value.Trim() -split '(?<=\.)\s')[0] }
            $ix.items[$g[2].Value] = @{ open = ($g[1].Value -eq ' '); title = (Format-Plain $title).TrimEnd('.') }
        }
    }
    $path = Join-Path $script:BoardRepo 'docs/micro_checklist.md'
    if (-not (Test-Path -LiteralPath $path)) { return $ix }
    foreach ($m in Select-String -LiteralPath $path -Pattern '^\*\*\d{4}-\d{2}-\d{2}.*?\(ask \d+') {
        $line = $m.Line
        $head = if ($line -match '^\*\*\d{4}-\d{2}-\d{2}\S*\s+[-—]+\s+([^"\s*][^*]*)\*\*') { Format-Plain $Matches[1] } else { '' }
        $taken = if ($line -match 'Taken as:\s*(.+?)(?:\.\s|;\s|\.?$)') { Format-Plain $Matches[1] } else { '' }
        if ($taken) { $taken = $taken.Substring(0, 1).ToUpper() + $taken.Substring(1) }
        foreach ($a in [regex]::Matches($line, '\(ask (\d+)')) {
            if ($head) { $ix.heads[$a.Groups[1].Value] = $head }
            if ($taken) { $ix.taken[$a.Groups[1].Value] = $taken }
        }
    }
    return $ix
}
function Get-EtaTime([string]$eta, [datetime]$from) {
    # A clock time on a card means the one nearest to when it was written.
    $e = $eta.Trim()
    if ($e -match '^\+?\s*(\d+)\s*(m|min|mins|minutes)$') { return $from.AddMinutes([int]$Matches[1]) }
    if ($e -match '^\+?\s*(\d+(?:\.\d+)?)\s*(h|hr|hrs|hour|hours)$') { return $from.AddHours([double]$Matches[1]) }
    if ($e -match '^(\d{4}-\d{2}-\d{2})[ T](\d{1,2}):(\d{2})$') { return ([datetime]$Matches[1]).AddHours([int]$Matches[2]).AddMinutes([int]$Matches[3]) }
    if ($e -match '^(\d{1,2}):(\d{2})$' -and [int]$Matches[1] -lt 24) {
        $t = $from.Date.AddHours([int]$Matches[1]).AddMinutes([int]$Matches[2])
        if (($t - $from).TotalHours -lt -12) { $t = $t.AddDays(1) } elseif (($t - $from).TotalHours -gt 12) { $t = $t.AddDays(-1) }
        return $t
    }
    return $null
}
function Format-Eta($c) {
    $e = "$($c.eta)".Trim()
    if (-not $e -or $e -in '-', 'none') { return @{ label = 'ETA'; text = 'not given'; at = $null } }
    $from = if ($c.eta_at) { [datetime]$c.eta_at } else { [datetime]$c.updated }
    $t = Get-EtaTime $e $from
    if (-not $t) {
        $label = if ($c.state -in 'blocked', 'held') { 'Waits on' } else { 'ETA' }
        return @{ label = $label; text = $e; at = $null }
    }
    $day = if ($t.Date -eq $now.Date) { 'today' } elseif ($t.Date -eq $now.Date.AddDays(1)) { 'tomorrow' } elseif ($t.Date -eq $now.Date.AddDays(-1)) { 'yesterday' } else { $t.ToString('ddd d MMM') }
    $s = '{0} {1}' -f $t.ToString('HH:mm'), $day
    if ($t -lt $now) { $s = "overdue (was $s)" }
    return @{ label = 'ETA'; text = $s; at = $t }
}
function Write-Wrapped([string]$first, [string]$text, [int]$indent) {
    # $first is the line's lead (ask number or label), padded to $indent; the text wraps under it.
    $max = [math]::Max(20, $Width - $indent)
    $lines = @(); $line = ''
    foreach ($w in @($text -split '\s+' | Where-Object { $_ })) {
        if ($line -and ($line.Length + 1 + $w.Length) -gt $max) { $lines += $line; $line = $w }
        else { $line = if ($line) { "$line $w" } else { $w } }
    }
    if ($line -or -not $lines.Count) { $lines += $line }
    Write-Output ($first.PadRight($indent) + $lines[0]).TrimEnd()
    foreach ($l in @($lines | Select-Object -Skip 1)) { Write-Output ((' ' * $indent) + $l) }
}
function Write-OpenBoard($rows) {
    $ix = Read-TrackerIndex
    $blocks = foreach ($r in $rows) {
        $c = $r._card
        if ($c.state -notin 'building', 'built', 'stopped', 'blocked', 'held') { continue }
        $ids = @(@($c.items) | ForEach-Object { "$_" -split '[,\s]+' } | Where-Object { $_ })
        $known = @($ids | Where-Object { $ix.items.ContainsKey($_) })
        $openIds = @($known | Where-Object { $ix.items[$_].open })
        $waiting = $c.state -in 'blocked', 'held'
        if ($waiting -and $ids.Count -and -not $openIds.Count) { continue }   # its items are all Done
        $a = "$($c.ask)"
        $what = if ($c.title) { "$($c.title)" }
                elseif ($known.Count -and $ix.items[$known[0]].title) { $ix.items[$known[0]].title }
                elseif ($ix.heads[$a]) { $ix.heads[$a] }
                elseif ($ix.taken[$a]) { $ix.taken[$a] }
                elseif ($a) { "Ask $a" } else { 'No ask on the card' }
        $pending = @()
        if ($known.Count) { $pending += '{0} of {1} items open' -f $openIds.Count, $known.Count }
        if ($c.next) { $pending += Limit-Text (Format-Plain "$($c.next)") $(if ($Width -lt 70) { 110 } else { 160 }) }
        $eta = Format-Eta $c
        $who = @($r.Session, $c.state)
        if ($c.ready -and $c.ready.verdict -eq 'red') { $who += 'ready check red' }
        if ($r.Flag -match 'GONE') { $who += 'session closed' }
        [pscustomobject]@{
            Waiting = $waiting; At = $eta.at; Ask = "$($c.ask)"; What = (Limit-Text $what 90)
            Pending = ($pending -join ' · '); EtaLabel = $eta.label; Eta = $eta.text; Who = ($who -join ', ')
        }
    }
    $askNo = { $n = 0; if ([int]::TryParse(($_.Ask -replace '\D.*$', ''), [ref]$n)) { $n } else { 99999 } }
    $inWork = @($blocks | Where-Object { -not $_.Waiting } | Sort-Object @{ e = { if ($_.At) { $_.At } else { [datetime]::MaxValue } } }, @{ e = $askNo })
    $waits = @($blocks | Where-Object { $_.Waiting } | Sort-Object @{ e = $askNo })
    Write-Output ("Open work · {0}" -f $now.ToString('ddd d MMM HH:mm'))
    if (-not $inWork.Count -and -not $waits.Count) { Write-Output ''; Write-Output 'Nothing is open.' }
    foreach ($part in @(@{ name = 'In progress'; list = $inWork }, @{ name = 'Waiting'; list = $waits })) {
        if (-not $part.list.Count) { continue }
        Write-Output ''
        Write-Output ("{0} ({1})" -f $part.name, $part.list.Count)
        foreach ($b in $part.list) {
            Write-Output ''
            if ($Width -lt 70) {
                # A phone (the Telegram desk): labels run into the text, two-space indent.
                Write-Wrapped $b.Ask $b.What 4
                if ($b.Pending) { Write-Wrapped '  ' "Pending: $($b.Pending)" 2 }
                Write-Wrapped '  ' "$($b.EtaLabel): $($b.Eta)" 2
                Write-Wrapped '  ' "By: $($b.Who)" 2
                continue
            }
            Write-Wrapped $b.Ask $b.What 6
            if ($b.Pending) { Write-Wrapped '      Pending' $b.Pending 16 }
            Write-Wrapped ('      ' + $b.EtaLabel) $b.Eta 16
            Write-Wrapped '      By' $b.Who 16
        }
    }
}

$cards = Read-BoardCards
$seen = Get-BoardTranscripts
$live = Get-BoardLiveSessions $cards

$rows = foreach ($c in $cards) {
    $updated = [datetime]$c.updated
    $alive = $live.ContainsKey("$($c.sid)")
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
$open = @($rows | Where-Object { $_.State -notmatch '^(ready|idle)' -and $_.Flag -notmatch 'GONE' })
$ready = @($rows | Where-Object { $_.State -match '^ready' })
$gone = @($rows | Where-Object { $_.Flag -match 'GONE' -and $_.State -notmatch '^(ready|idle)' })

if (-not $Detail) {
    Write-OpenBoard $rows
    $closed = @($gone | Where-Object { $_._card.state -in 'building', 'built', 'stopped' -and $_._card.sid -ne 'manual' } | ForEach-Object { $_.Session })
    Write-Output ''
    if ($ready.Count) { Write-Output ("Ready to ship: {0} asks (ready check green)." -f $ready.Count) }
    if ($closed.Count -and -not $Resume) {
        Write-Output ("Closed with work open: {0}. /resume-all reopens {1}." -f ($closed -join ', '), $(if ($closed.Count -eq 1) { 'it' } else { 'them' }))
    }
} else {
    $rows | Select-Object Session, Ask, Items, State, ETA, Card, Active, Flag | Format-Table -AutoSize | Out-String -Width 220 | ForEach-Object { $_.TrimEnd() }
    foreach ($n in $nocard) { $a = Format-Age $n.Value; Write-Output ("no card: session {0} - last active {1}" -f $n.Key.Substring(0, 8), $(if ($a -eq 'now') { 'now' } else { "$a ago" })) }
    Write-Output ''
    Write-Output ("{0} open | {1} ready | {2} gone with work open | {3} with no card" -f $open.Count, $ready.Count, $gone.Count, $nocard.Count)
}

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
if ($Detail -and $gone.Count -and -not $Resume) {
    Write-Output ''
    Write-Output 'Gone with work open (Show-Board.ps1 -Resume reopens those building, built or stopped):'
    foreach ($g in $gone) { Write-Output ("  {0} [{1}] {2}: {3}" -f $g.Session, $g._card.state, $g._card.sid, $g.Next) }
}

if (-not $Resume) { exit 0 }

# ---- -Resume: reopen ended sessions (392.1) --------------------------------------
Write-Output ''
if ($f -and -not $f.stale) { Write-Output 'STOP is on: nobody is reopened. /unfreeze lifts it.'; exit 1 }
$skipList = @($Skip | ForEach-Object { $_ -split '[,\s]+' } | Where-Object { $_ })
$me = Get-BoardSessionId
$todo = @(); $left = @()
foreach ($g in $gone) {
    $c = $g._card
    $why = if ($c.state -notin @('building', 'built', 'stopped')) { "state $($c.state) waits on something else" }
           elseif ($c.sid -eq 'manual' -or $c.sid -eq $me) { 'not a session that can be reopened' }
           elseif (-not $seen.ContainsKey($c.sid)) { 'no transcript on this machine' }
           elseif ($skipList | Where-Object { $_ -eq $g.Session -or $c.sid.StartsWith($_) }) { 'skipped (-Skip)' }
           else { '' }
    if ($why) { $left += "  {0}: {1}" -f $g.Session, $why } else { $todo += $g }
}
if (-not $todo.Count) {
    Write-Output 'Nothing to reopen: no ended session is building, built or stopped.'
    $left | ForEach-Object { Write-Output $_ }
    exit 0
}
$exe = Get-BoardClaudeExe
$wt = Get-Command wt.exe -ErrorAction SilentlyContinue | Select-Object -First 1
if (-not $exe) { Write-Output 'claude.exe not found (no running session, not on PATH, no VS Code extension).'; exit 1 }
if (-not $wt) { Write-Output 'Windows Terminal (wt.exe) not found: install it from the Microsoft Store.'; exit 1 }

# VS Code records the folder as c:/..., and the folder-trust answer is kept under that name.
$dir = $script:BoardRepo -replace '^[A-Z]:', { $_.Value.ToLower() }

function New-ResumeTabScript([string]$exe, [string[]]$claudeArgs, [string]$card, [string]$workDir, [int]$pollSeconds = 60, [int]$idleSeconds = 120, [string]$registry = (Join-Path $HOME '.claude/sessions')) {
    # What the tab runs: claude under a wrapper that closes the tab once the session is
    # done (434.1). A thread looks every $pollSeconds; when the card says ready, verified
    # or idle and claude's own status (~/.claude/sessions/<pid>.json) has been idle for
    # $idleSeconds, it stops claude. The transcript is already saved, the wrapper exits 0
    # and Windows Terminal closes the tab. A session that ends by itself with work open
    # keeps its tab, so the user sees why. Blocked waits on the owner: it stays open.
    $q = { param($s) "'" + ("$s" -replace "'", "''") + "'" }
    $body = @'
$card = __CARD__
$watch = Start-ThreadJob -ArgumentList $PID, $card -ScriptBlock {
    param($wrapper, $card)
    while ($true) {
        Start-Sleep -Seconds __POLL__
        try { $state = (Get-Content -LiteralPath $card -Raw | ConvertFrom-Json).state } catch { continue }
        if ($state -notin 'ready', 'verified', 'idle') { continue }
        $p = Get-CimInstance Win32_Process -Filter "ParentProcessId=$wrapper" | Where-Object Name -eq __NAME__ | Select-Object -First 1
        if (-not $p) { continue }
        try { $s = Get-Content -LiteralPath (Join-Path __REG__ "$($p.ProcessId).json") -Raw | ConvertFrom-Json } catch { continue }
        if ($s.status -ne 'idle' -or [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() - [long]$s.statusUpdatedAt -lt __IDLE__ * 1000) { continue }
        Stop-Process -Id $p.ProcessId -Force
        return
    }
}
# Started directly, not with &: PowerShell would hand claude the folder as C:\..., and the
# folder-trust answer is kept under c:/..., so claude would stop on its trust question.
$si = [Diagnostics.ProcessStartInfo]::new(__EXE__)
$si.UseShellExecute = $false
$si.WorkingDirectory = __DIR__
foreach ($a in @(__ARGS__)) { $si.ArgumentList.Add($a) }
$proc = [Diagnostics.Process]::Start($si)
$proc.WaitForExit()
$code = $proc.ExitCode
Remove-Job $watch -Force -ErrorAction SilentlyContinue
try { $state = (Get-Content -LiteralPath $card -Raw | ConvertFrom-Json).state } catch { $state = '' }
if ($code -ne 0 -and $state -notin 'ready', 'verified', 'idle') { Read-Host "claude ended with code $code and its card says $state. Press Enter to close this tab" | Out-Null }
exit 0
'@
    $fill = [ordered]@{
        __CARD__ = & $q $card; __REG__ = & $q $registry; __NAME__ = & $q ([IO.Path]::GetFileName($exe))
        __POLL__ = "$pollSeconds"; __IDLE__ = "$idleSeconds"; __EXE__ = & $q $exe; __DIR__ = & $q $workDir
        __ARGS__ = ($claudeArgs | ForEach-Object { & $q $_ }) -join ', '
    }
    foreach ($k in $fill.Keys) { $body = $body.Replace($k, $fill[$k]) }
    return $body
}
function Open-ResumeTab($g) {
    $c = $g._card
    $next = if ($c.next) { $c.next } else { 'carry on where you stopped' }
    $prompt = ("continue: {0}. Update your card (Set-Card.ps1) when your state changes." -f $next.TrimEnd('.')) -replace '[\r\n]+', ' '
    # The wrapper goes base64-encoded, so wt's own parsing (it splits on ';') never sees the prompt.
    $body = New-ResumeTabScript $exe @('--resume', $c.sid, '--permission-mode', 'auto', $prompt) (Join-Path $script:BoardDir "$($c.sid).json") $dir
    $enc = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($body))
    $wtArgs = '-w erp new-tab --title "{0}" --suppressApplicationTitle -d "{1}" "{2}" -NoProfile -EncodedCommand {3}' -f $g.Session, $dir, (Get-Process -Id $PID).Path, $enc
    Write-Output ("  {0} [{1}] ask {2}: {3}" -f $g.Session, $c.state, $c.ask, $next)
    if (-not $DryRun) { Start-CleanTab $wtArgs }
}
function Start-CleanTab([string]$wtArgs) {
    # Run from inside a Claude session (/resume-all, /unfreeze), the tab inherits that
    # session's variables: CLAUDE_CODE_CHILD_SESSION turns the reopened session's
    # transcript off (it never shows on the board and its work is not kept), and the
    # session id and message pipe are the caller's (392.1, found by the live test).
    # They are cleared around the launch; one the user set for the account or machine stays.
    $keep = @([Environment]::GetEnvironmentVariables('User').Keys) + @([Environment]::GetEnvironmentVariables('Machine').Keys)
    $saved = @{}
    foreach ($v in @(Get-ChildItem env: | Where-Object { $_.Name -match '^(CLAUDE|VSCODE_|ELECTRON_|MCP_CONNECTION)' -and $keep -notcontains $_.Name })) {
        $saved[$v.Name] = $v.Value
        Remove-Item -LiteralPath "env:$($v.Name)"
    }
    try { Start-Process -FilePath $wt.Source -ArgumentList $wtArgs }
    finally { foreach ($k in $saved.Keys) { Set-Item -LiteralPath "env:$k" -Value $saved[$k] } }
}
function Test-TookPrompt([string]$sid, [datetime]$since) {
    # The CLI touches the transcript as it opens it, before any prompt goes in, so the
    # file's time proves nothing (392.1's live test): look for a user line written since.
    $p = Join-Path (Get-BoardTranscriptDir) "$sid.jsonl"
    if (-not (Test-Path -LiteralPath $p)) { return $false }
    $utc = $since.ToUniversalTime()
    foreach ($l in @(Get-Content -LiteralPath $p -Tail 40 -ErrorAction SilentlyContinue)) {
        if ($l -notmatch '"type":"user"') { continue }
        try { $j = $l | ConvertFrom-Json -ErrorAction Stop } catch { continue }
        $t = $j.timestamp
        if ($j.type -ne 'user' -or -not $t) { continue }
        $t = if ($t -is [datetime]) { if ($t.Kind -eq 'Unspecified') { [datetime]::SpecifyKind($t, 'Utc') } else { $t.ToUniversalTime() } } else { ([datetimeoffset]"$t").UtcDateTime }
        if ($t -gt $utc) { return $true }
    }
    return $false
}
function Wait-TookPrompt([object[]]$gs, [datetime]$since, [int]$seconds) {
    # A resumed session writes a user line when its prompt goes in; until then it is
    # waiting on a question in its tab (the claude CLI asks a few once per machine), or
    # still loading a long transcript. It must still be running too.
    $end = (Get-Date).AddSeconds($seconds)
    do {
        $up = Get-BoardLiveSessions @($gs | ForEach-Object { $_._card })
        $waiting = @($gs | Where-Object { -not ($up.ContainsKey("$($_._card.sid)") -and (Test-TookPrompt $_._card.sid $since)) })
        if (-not $waiting.Count) { break }
        Start-Sleep -Seconds 2
    } while ((Get-Date) -lt $end)
    foreach ($g in $waiting) { $g | Add-Member -Force NotePropertyName Ended -NotePropertyValue (-not $up.ContainsKey("$($g._card.sid)")) }
    return $waiting
}
function Format-Waiting($g) {
    if ($g.Ended) { "{0} has ended: its tab in the 'erp' window shows why" -f $g.Session }
    else { "{0} is waiting on a question in its tab in the 'erp' window" -f $g.Session }
}

Write-Output ("{0} {1} session(s) as tabs of the Windows Terminal window 'erp':" -f $(if ($DryRun) { 'Would reopen' } else { 'Reopening' }), $todo.Count)
if ($DryRun) {
    foreach ($g in $todo) { Open-ResumeTab $g }
    if ($left.Count) { Write-Output 'Left closed:'; $left | ForEach-Object { Write-Output $_ } }
    exit 0
}
# The first tab goes alone: if it stops on a question, every later tab would too.
$since = Get-Date
Open-ResumeTab $todo[0]
$first = @(Wait-TookPrompt @($todo[0]) $since 90)
if ($first.Count) {
    Write-Output ("{0} (no prompt taken in 90 s). Answer or close it, then run this again." -f (Format-Waiting $first[0]))
    if ($todo.Count -gt 1) { Write-Output ("Not opened yet: {0}" -f (($todo | Select-Object -Skip 1 | ForEach-Object { $_.Session }) -join ', ')) }
    exit 0
}
foreach ($g in $todo | Select-Object -Skip 1) {
    Open-ResumeTab $g
    Start-Sleep -Seconds 4   # one claude starting at a time keeps the laptop cool
}
if ($left.Count) { Write-Output 'Left closed:'; $left | ForEach-Object { Write-Output $_ } }
$waiting = @(Wait-TookPrompt $todo $since 90)
Write-Output ("Working now: {0} of {1}." -f ($todo.Count - $waiting.Count), $todo.Count)
foreach ($g in $waiting) { Write-Output ("  " + (Format-Waiting $g)) }
Write-Output 'Leave these sessions closed in VS Code while their terminal tabs run.'
