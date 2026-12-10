<#
Release click (Stage 109.1): every gate a release needs before origin/main
moves - the routine the 2026-10-18/19 releases (840909b, 0.2.0-0.4.0) ran by
hand, in the same order. It commits and pushes only when every gate passes.

  release\Release.cmd                                    # gates, commit, push
  pwsh release\scripts\Invoke-Release.ps1 -DryRun         # gates only; nothing committed
  pwsh release\scripts\Invoke-Release.ps1 -NoPush         # gates + local commit
  pwsh release\scripts\Invoke-Release.ps1 -QuietMinutes 0 # skip the "tree is quiet" wait
  pwsh release\scripts\Invoke-Release.ps1 -DryRun -HoldExtra $env:TEMP\unfinished.txt
                                                         # also hold these paths, this run only
                                                         # (351.3: dry-run the finished work alone)
  pwsh release\scripts\Invoke-Release.ps1 -Wait           # also wait for the GitHub run
  pwsh release\scripts\Invoke-Release.ps1 -LocalTests     # build and test on this laptop

Where the tests run (item 177.1, user 2026-11-14): on GitHub's machines. The
click commits the release and pushes it to candidate/<version>. The Release
workflow (.github/workflows/release.yml) builds that commit, runs the whole
suite in 16 shards, and moves main to it only when every job passes; Deploy.cmd
waits for that. -LocalTests (or config.json "testsOn": "local") runs G8 and G10
here instead and pushes main itself, as before.

What ships: everything modified or new in the working tree, minus the paths
in release\hold.txt (git-ignored; one path or glob per line, `#` starts
a comment). A session whose work must not ship yet lists its paths there.

A release problem this script did not catch is a missing gate: add it here and
to the gate table in release\README.md in the same session (CLAUDE.md rule).
#>
param(
    [switch]$DryRun,
    [switch]$NoPush,
    [int]$QuietMinutes = -1,
    [switch]$KeepWorktree,
    [switch]$LocalTests,
    [switch]$Wait,
    [string[]]$HoldExtra = @(),  # more hold files in hold.txt's format, for this run only (351.3)
    [switch]$WholeTree,          # with -DryRun only: ignore hold.txt and check the whole tree, as the final "0 pending" release ships it (351)
    [switch]$SameSnapshot,       # ship the stopped run's snapshot again, not the tree: sessions keep building after G1 (428.2)
    [string[]]$Refresh = @()     # with -SameSnapshot: paths taken from the tree instead (the fix that unblocks the rerun)
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\ReleaseCommon.ps1"
# 334.1: an error no gate caught still reaches the phone; break then ends the click as before.
trap { Send-PhoneNotice "ERP release FAILED at $($script:GateName): $($_.Exception.Message)" | Out-Null; break }

$cfg = Get-ReleaseConfig
$onGitHub = -not $LocalTests -and "$($cfg.testsOn)" -ne 'local'
$repo = $RepoRoot
$go = $cfg.goBin
$goDir = Split-Path $go -Parent
$gofmt = Join-Path $goDir 'gofmt.exe'
if ($QuietMinutes -lt 0) { $QuietMinutes = [int]$cfg.quietMinutes }
$ts = Get-Date -Format 'yyyyMMdd_HHmmss'
$reportDir = Join-Path $ReleaseDir 'reports'
New-Item -ItemType Directory -Force -Path $reportDir | Out-Null
$reportPath = Join-Path $reportDir "release-$ts.md"
$report = [System.Collections.Generic.List[string]]::new()
$report.Add("# Release $ts")
# One fixed folder, not one per run (177.5): Go keys its build cache by a
# package's folder, so a new folder per run compiled every tool from cold
# (G4b alone was 130 s). G0a lets one release run at a time; G1 clears a
# folder a dead run left behind.
$wt = Join-Path $env:TEMP 'erp_release'
$script:dryStops = [System.Collections.Generic.List[string]]::new()   # 440.1: document stops a dry run notes and goes past
$script:ownerReasons = @()   # 450.2: unset, @($null).Count is 1, so a dry run with no high-risk change said "1 security reason(s) wait for the owner ()"
$graphKeep = Join-Path $env:TEMP 'erp_release_graphify'   # graphify-out between runs (G7)
$scratchDb = "wholeops_erp_release_$ts"
$state = [ordered]@{ status = 'failed'; at = (Get-Date).ToString('o'); commit = ''; tree = ''; findings = @(); flaky = @(); held = @() }

function Note([string]$line) { Write-Host "   $line"; $report.Add("- $line") }
function Save-Report {
    $report | Set-Content -LiteralPath $reportPath -Encoding utf8
    $state | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $reportDir 'last-release.json') -Encoding utf8
}
# 428.3: what a dry run checked and how it ended (reports\last-dryrun.json: each shipped
# file's hash at G1), so the release at the cut-off can say whether its set was rehearsed.
function Save-DryRunRecord([string]$status) {
    if (-not $DryRun) { return }
    $rec = [ordered]@{ at = (Get-Date).ToString('o'); version = "$($script:releaseVersion)"; status = $status; gate = "$($script:GateName)"
        wholeTree = [bool]$WholeTree; owed = @($script:ownerReasons).Count; files = $(if ($script:snapHash) { $script:snapHash } else { @{} }) }
    $rec | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $reportDir 'last-dryrun.json') -Encoding utf8
}
function Stop-Release([string]$why) {
    Write-Host ''
    Write-Host "RELEASE STOPPED: $why" -ForegroundColor Red
    # 177.5: a stop mid-G7 leaves G4c's background build running; end it and its compilers.
    if ($script:budgetBuild -and -not $script:budgetBuild.Proc.HasExited) { & taskkill.exe /T /F /PID $script:budgetBuild.Proc.Id *> $null }
    $report.Add(''); $report.Add("**Stopped:** $why")
    if (Test-Path $wt) { $report.Add("Worktree kept for inspection: $wt") }
    Save-DryRunRecord "stopped: $(($why -split "`n")[0])"
    Save-Report
    Write-Host "Report: $reportPath"
    Send-PhoneNotice "ERP release $(if ($script:releaseVersion) { "$($script:releaseVersion) " })STOPPED at $($script:GateName): $why" | Out-Null
    exit 1
}
function Invoke-Git([string[]]$a, [string]$dir = $repo, [switch]$AllowFail) { Invoke-Native -Exe 'git' -Arguments (@('-C', $dir) + $a) -AllowFail:$AllowFail }
function Get-ContentHash([string]$p) { if (Test-Path -LiteralPath $p -PathType Leaf) { (Get-FileHash -LiteralPath $p -Algorithm SHA256).Hash } else { 'MISSING' } }
function Test-Binary([string]$p) {
    $fs = [IO.File]::OpenRead($p)
    try { $buf = New-Object byte[] 8000; $n = $fs.Read($buf, 0, 8000) } finally { $fs.Dispose() }
    for ($i = 0; $i -lt $n; $i++) { if ($buf[$i] -eq 0) { return $true } }
    return $false
}
function Read-Text([string]$p) { [IO.File]::ReadAllText($p) }
function Write-Text([string]$p, [string]$s) { [IO.File]::WriteAllText($p, $s, [Text.UTF8Encoding]::new($false)) }
function Invoke-Docs([string]$group) {
    $out = Invoke-Native -Exe 'pwsh' -Arguments @('-NoProfile', '-File', 'docs/update-docs.ps1', '-Group', $group) -WorkDir $wt -AllowFail
    return @{ ok = ($LASTEXITCODE -eq 0); out = $out }
}

# G0a One release at a time (2026-10-26: two queued runs went G0-G10 side by side and each
# stopped at G11 on the other's git index.lock). CreateNew is atomic; a lock whose process is
# gone (or is a different process with a reused PID) was left by a run that died, and is taken over.
$lockPath = Join-Path $reportDir 'release.lock'
$lockHeld = $false
for ($attempt = 0; -not $lockHeld -and $attempt -lt 2; $attempt++) {
    try {
        $fs = [IO.File]::Open($lockPath, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write)
        $bytes = [Text.Encoding]::UTF8.GetBytes((@{ pid = $PID; started = (Get-Process -Id $PID).StartTime.ToString('o') } | ConvertTo-Json -Compress))
        $fs.Write($bytes, 0, $bytes.Length); $fs.Dispose()
        $lockHeld = $true
    } catch {
        if (-not (Test-Path -LiteralPath $lockPath)) { throw }
        $held = $null; try { $held = Get-Content -LiteralPath $lockPath -Raw | ConvertFrom-Json } catch { }
        $owner = if ($held -and $held.pid) { Get-Process -Id $held.pid -ErrorAction SilentlyContinue } else { $null }
        if ($owner -and [math]::Abs(($owner.StartTime - [datetime]$held.started).TotalSeconds) -lt 5) {
            # Not Stop-Release: its Save-Report would overwrite the running release's last-release.json.
            Write-Host "RELEASE STOPPED: another release is running (pid $($held.pid), started $($owner.StartTime.ToString('HH:mm'))) - let it finish, then run Release again" -ForegroundColor Red
            exit 1
        }
        Remove-Item -LiteralPath $lockPath -Force -ErrorAction SilentlyContinue
    }
}
if (-not $lockHeld) { Stop-Release "could not take the release lock $lockPath" }
Set-StayAwake   # 489.4: no idle sleep under a running release

try {
# ---------------------------------------------------------------- G0 preflight
Write-Gate 'G0 Preflight'
foreach ($tool in @('git', 'node', 'pwsh', 'graphify')) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) { Stop-Release "$tool is not on PATH" }
}
foreach ($p in @($go, $gofmt, $cfg.psql)) { if (-not (Test-Path $p)) { Stop-Release "not found: $p (release\config.json)" } }
if ($onGitHub) {
    # 177.1: the tests run on GitHub, so the push to candidate/<version> and the wait need gh signed in.
    if (-not (Get-Command 'gh' -ErrorAction SilentlyContinue)) { Stop-Release 'gh (GitHub CLI) is not on PATH - install it, or run with -LocalTests' }
    & gh auth status 2>&1 | Out-Null
    if ($LASTEXITCODE -ne 0) { Stop-Release 'gh is not signed in - run "gh auth login", or run with -LocalTests' }
    # 204.1: GitHub's Linux runner has no TEMP or USERPROFILE. 0.25.0's run died loading
    # ReleaseCommon.ps1 there, before any test ran. Load it here the same way.
    $probe = "`$ErrorActionPreference = 'Stop'; Remove-Item Env:TEMP, Env:TMP, Env:USERPROFILE -ErrorAction SilentlyContinue; . '$PSScriptRoot/ReleaseCommon.ps1'"
    $probeOut = & pwsh -NoProfile -NonInteractive -Command $probe 2>&1
    if ($LASTEXITCODE -ne 0) { Stop-Release "release/scripts/ReleaseCommon.ps1 does not load without TEMP/USERPROFILE, as on GitHub's runner: $(($probeOut | Out-String).Trim())" }
    Note 'release scripts load as on GitHub''s runner (no TEMP)'
    # 204.1: 0.25.0's promote job passed every test and still could not move main: it
    # ran `git push` from actions/checkout's depth-1 clone, which never saw main's tip
    # ("fetch first"). Trial runs never reach promote, so only a real release finds this.
    $promote = ((Get-Content -Raw (Join-Path $repo '.github/workflows/release.yml')) -split '(?m)^  promote:', 2)[1]
    if (-not $promote) { Stop-Release '.github/workflows/release.yml has no promote job - nothing would move main' }
    if ($promote -match 'git push[^\r\n]*refs/heads/main' -and $promote -notmatch 'fetch-depth:\s*0') {
        Stop-Release '.github/workflows/release.yml promote pushes main from a depth-1 checkout, which GitHub refuses ("fetch first") - move main through the API (gh api -X PATCH .../git/refs/heads/main -F force=false) or check out with fetch-depth: 0'
    }
    # 47.9.4/47.17.2 (ask 241): G10b defers browser budgets and journeys to release.yml's
    # evidence job, so promote must wait for that job or main moves without them.
    if ($promote -notmatch '(?m)^\s+needs:[^\r\n]*\bevidence\b') {
        Stop-Release '.github/workflows/release.yml promote does not need the evidence job - G10b defers browser budgets and journeys to it, so main would move without them'
    }
    Note 'release.yml promote can move main and waits for the evidence job'
}
$branch =(Invoke-Git @('rev-parse', '--abbrev-ref', 'HEAD'))[0]
if ($branch -ne 'main') { Stop-Release "the repo is on '$branch', not main" }
$staged = @((Invoke-Git @('diff', '--cached', '--name-only')) | Where-Object { $_ })
if ($staged.Count) {
    # 2026-10-19: a finished session had left a `git rm` staged; unstaging kept the deletion and Release shipped it.
    Stop-Release "already staged in the index: $(($staged | Select-Object -First 6) -join ', ') - a session may be mid-commit; let it finish. If it is finished work, ``git reset -q -- <path>`` unstages it and keeps the change; then run Release again"
}
Invoke-Git @('fetch', '-q', 'origin') | Out-Null
$behind = [int](Invoke-Git @('rev-list', '--count', 'main..origin/main'))[0]
if ($behind -gt 0) { Stop-Release "main is $behind commit(s) behind origin/main - pull first" }
$startHead = (Invoke-Git @('rev-parse', 'HEAD'))[0]
Note "HEAD $($startHead.Substring(0,7)) on main, not behind origin"
$pgArgs = @('-w', '-h', $cfg.pgHost, '-p', "$($cfg.pgPort)", '-U', $cfg.pgUser, '-d', 'postgres', '-tAc')
Invoke-Native -Exe $cfg.psql -Arguments ($pgArgs + 'select 1') | Out-Null
Note "Postgres on $($cfg.pgHost):$($cfg.pgPort) answers"

$holdFile = Join-Path $ReleaseDir 'hold.txt'
$holds = @()
if (Test-Path $holdFile) {
    $holds = Get-Content $holdFile | ForEach-Object { ($_ -replace '#.*$', '').Trim() } | Where-Object { $_ }
}
# 351.3: -HoldExtra adds paths for this run only, so a dry run can check the finished
# work while other sessions are still building, without editing the shared hold.txt.
# 351 (owner, 2026-11-30: "push with evrything in the branch 0 pending"): -WholeTree previews
# that release while sessions still hold work. A real release never ignores hold.txt.
if ($WholeTree) {
    if (-not $DryRun) { Stop-Release '-WholeTree is for a dry run only; a release ships what hold.txt allows' }
    if (@($holds).Count) { Note "whole tree: ignoring $(@($holds).Count) hold.txt line(s) for this dry run" }
    $holds = @()
}
foreach ($hx in $HoldExtra) {
    if (-not (Test-Path -LiteralPath $hx)) { Stop-Release "hold file not found: $hx" }
    $more = @(Get-Content -LiteralPath $hx | ForEach-Object { ($_ -replace '#.*$', '').Trim() } | Where-Object { $_ })
    $holds = @($holds) + $more
    Note "also held for this run ($($more.Count) line(s) from $hx)"
}
# A docs run made with held work in the tree lists that work's outputs in these
# manifests, and G7's orphan check then stops the release (2026-10-29: Stage
# 140.12's report-catalog-4 page). G7 regenerates all three from the release
# set, so with anything held the snapshot starts them from HEAD.
if (@($holds).Count) { $holds = @($holds) + @('docs/generated/guides-manifest.json', 'docs/generated/kb-manifest.json', 'docs/generated/manuals-manifest.json') }
function Test-Held([string]$path) {
    foreach ($h in $holds) {
        $pat = $h.Replace('\', '/')
        if ($pat.EndsWith('/')) { if ($path.StartsWith($pat)) { return $true } }
        elseif ($path -like $pat) { return $true }
    }
    return $false
}

# G0 Handover budget (351.7): G7's doclint stops a release whose handover page is over 150
# lines, 4 minutes in (2026-11-30 at 09:31: 151 lines). Count it here, before the wait.
$handover = Join-Path $repo 'docs/ai_handover.md'
if (-not (Test-Held 'docs/ai_handover.md') -and (Test-Path -LiteralPath $handover)) {
    $hLines = [IO.File]::ReadAllText($handover).Split("`n").Count - 1
    $hWhy = "docs/ai_handover.md has $hLines lines, over its 150-line budget (doclint handover-budget): move released §6 entries, word for word, to the top of the list in the newest dated file under docs/archive/handovers/, and point their links to the archive at the archive itself"
    # 440.1: a dry run notes a document stop and goes on, so one rehearsal also reaches the build and the tests.
    if ($hLines -gt 150) { if ($DryRun) { $script:dryStops.Add("G0 $hWhy"); Note "dry run goes on: $hWhy" } else { Stop-Release $hWhy } }
}

# G0 Quiet tree (351.5): wait until no file that ships changed in the last QuietMinutes,
# instead of stopping at once. Sessions write their records (tracker, handover) all day, and
# on 2026-11-30 the click stopped at 09:26 on two status lines written a minute before. The
# wait runs before the snapshot stop, so nobody is held while it waits; it stops only if the
# tree is never quiet within the cap.
# 428.4 (0.35.0, 2026-12-02: ask 427 was written from 18:02 to 18:20, so the wait ran to
# its 30-min cap and the release never started): the records every session writes all
# day (tracker, ledger, handover) never count as busy - G11/G12 keep a newer edit of
# them - and after one quiet window whatever is still being written is held for this
# run, a whole ask at a time (every file its board card names), instead of waiting on.
# hold.txt is not touched: the next release looks again. A dry run checks the tree as
# it is (428.3), so it does not wait.
$recordFiles = @('docs/micro_checklist.md', 'docs/project_ledger.md', 'docs/ai_handover.md', 'docs/archive/micro_checklist_closed_stages.md')
function Get-BusyFiles([int]$minutes) {
    $cut = (Get-Date).AddMinutes(-$minutes)
    $recent = [System.Collections.Generic.List[object]]::new()
    $st = (& git -C $repo status --porcelain=v1 -z -uall) -join ''
    foreach ($e in ($st -split "`0" | Where-Object { $_.Length -gt 3 })) {
        $p = $e.Substring(3)
        if ($e.Substring(0, 2) -eq ' D' -or (Test-Held $p) -or $p -in $recordFiles) { continue }
        $f = Join-Path $repo $p
        if (Test-Path -LiteralPath $f -PathType Leaf) {
            $w = (Get-Item -LiteralPath $f).LastWriteTime
            if ($w -gt $cut) { $recent.Add([pscustomobject]@{ Path = $p; At = $w }) }
        }
    }
    return , $recent
}
if ($SameSnapshot) { $QuietMinutes = 0; Note 'same snapshot as the stopped run: no quiet wait, sessions keep building' }
elseif ($DryRun -and $QuietMinutes -gt 0) { $QuietMinutes = 0; Note 'dry run: no quiet wait, it checks the tree as it is (428.3)' }
if ($QuietMinutes -gt 0) {
    $quietStart = Get-Date
    $quietSaid = [datetime]::MinValue
    while ($true) {
        $recent = Get-BusyFiles $QuietMinutes
        if (-not $recent.Count) { break }
        $waited = ((Get-Date) - $quietStart).TotalMinutes
        if ($waited -ge $QuietMinutes) {
            # Each busy file goes to the ask whose card names it (the card written last, if
            # several do); the whole ask is held, since half an ask is worse than none.
            . "$PSScriptRoot/BoardCommon.ps1"
            $cards = @(Read-BoardCards | Where-Object { $_.files } | Sort-Object { "$($_.updated)" } -Descending)
            $norm = { param($x) "$x".Replace('\', '/') -replace '^\./', '' }
            $byAsk = [ordered]@{}
            foreach ($r in $recent) {
                $c = $cards | Where-Object { @($_.files | ForEach-Object { & $norm $_ }) -contains $r.Path } | Select-Object -First 1
                $key = if ($c) { "ask $($c.ask) ($($c.name))" } else { 'no card' }
                if (-not $byAsk.Contains($key)) { $byAsk[$key] = [System.Collections.Generic.List[string]]::new() }
                $files = if ($c) { @($c.files | ForEach-Object { & $norm $_ }) } else { @($r.Path) }
                foreach ($f in $files) { if (-not $byAsk[$key].Contains($f) -and $f -notin $recordFiles) { $byAsk[$key].Add($f) } }
            }
            $busyHold = @($byAsk.Values | ForEach-Object { $_ } | Select-Object -Unique)
            foreach ($k in $byAsk.Keys) { Note "still being written at the cut-off, held for this run: $k - $($byAsk[$k] -join ', ')" }
            # A held file another card also names takes that ask's part with it; G8/G10 say if it needed it.
            foreach ($f in $busyHold) {
                $also = @($cards | Where-Object { @($_.files | ForEach-Object { & $norm $_ }) -contains $f -and "ask $($_.ask) ($($_.name))" -notin $byAsk.Keys } | ForEach-Object { "ask $($_.ask)" } | Select-Object -Unique)
                if ($also.Count) { Note "held $f also carries $($also -join ', ')'s changes" }
            }
            $holds = @($holds) + $busyHold + @('docs/generated/guides-manifest.json', 'docs/generated/kb-manifest.json', 'docs/generated/manuals-manifest.json')
            $state.busyHeld = $busyHold
            $state.busyAsks = @($byAsk.Keys | ForEach-Object { if ($_ -match '^ask (\S+) ') { $Matches[1] } })   # 450.3: G11 names them as held
            Send-PhoneNotice "ERP release: still being written at the cut-off, held for this run - $(@($byAsk.Keys) -join '; ')" | Out-Null
            break
        }
        if (((Get-Date) - $quietSaid).TotalMinutes -ge 2) {
            Write-Host "   waiting for $QuietMinutes quiet min ($([int]$waited) of $QuietMinutes, then what is still busy is held): $(($recent | Sort-Object At -Descending | Select-Object -First 4 | ForEach-Object Path) -join ', ')"
            $quietSaid = Get-Date
        }
        Start-Sleep -Seconds 20
    }
    $waited = [int]((Get-Date) - $quietStart).TotalMinutes
    if ($state.Contains('busyHeld')) { Note "waited $waited min; the rest of the tree is quiet" }
    else { Note "tree quiet for $QuietMinutes min$(if ($waited) { " (waited $waited min)" })" }
}

# G0b Snapshot stop (352.3): every Claude session's edits wait while the ship list is read
# and the snapshot is copied (about a minute); the board-guard hook tells them to retry in
# a minute. G11/G12 already keep edits made after the snapshot. A stop someone else raised
# stays as it is.
. "$PSScriptRoot/BoardCommon.ps1"
# G0c One heavy job at a time (423.5): the release waits for the Go job or ready check that
# is running, then holds heavy.lock to its end so no check compiles alongside it. A real
# release goes ahead of the checks queued in board\queue\; a dry run takes its turn like one.
$heavyLock = Join-Path $script:BoardDir 'heavy.lock'
$heavyHeld = $false
$heavyWhy = $null
Wait-BoardHeavyTurn -By $(if ($DryRun) { 'Release (dry run)' } else { 'Release' }) -Deadline (Get-Date).AddMinutes(180) -GaveUp ([ref]$heavyWhy) -Jump:(-not $DryRun) | ForEach-Object { Write-Host "   $_" }
if ($heavyWhy) { Stop-Release "waited 180 min for the machine: $heavyWhy" }
$heavyHeld = $true
Note 'holding the heavy-job lock: ready checks wait for this release'
$snapshotStop = $false
$liveStop = Read-Freeze
# A dry run commits nothing, so it never stops anyone (owner, 2026-11-29: "Do not ask anyone to stop building").
if (-not $DryRun -and -not $SameSnapshot -and (-not $liveStop -or $liveStop.stale)) {
    Write-Freeze -by 'Release' -reason 'Release snapshot: copying the files to ship' -kind 'snapshot' -ownerPid $PID -sid (Get-BoardSessionId)
    $snapshotStop = $true
    Note 'session edits held while the snapshot is copied'
}

# What the tree holds: " M"/"??" add or change a file, " D" deletes one.
# 428.2 (0.35.0, 2026-12-02): -SameSnapshot reads it from the stopped run's worktree
# instead. 0.35.0's 18:41 run stopped in G7 on a script fault after the waiting
# sessions had gone back to work, so the tree no longer held what was green at the
# cut-off. The worktree still holds that snapshot (its gate edits - cache versions,
# gofmt, regenerated registers - are made the same way again); it is copied aside
# before G1 rebuilds the folder. -Refresh takes the named paths from the tree.
$pinDir = $null; $pinAt = $null; $pinHash = @{}
# Kept outside the worktree, because G1 rebuilds the folder on every run: when the
# shipped snapshot was cut, and what each shipped file held in the tree then. A
# second -SameSnapshot rerun once took the folder's own date (the first rerun's),
# so tree work saved between the two would have counted as untouched at G12.
$snapInfo = "$wt.snapshot.json"
if ($SameSnapshot) {
    if ($DryRun) { Stop-Release '-SameSnapshot is for a rerun of a stopped release, not a dry run' }
    if (-not (Test-Path -LiteralPath (Join-Path $wt '.git'))) { Stop-Release "-SameSnapshot: no snapshot at $wt - run Release without it" }
    $pinAt = (Get-Item -LiteralPath $wt).CreationTime
    if (Test-Path -LiteralPath $snapInfo) {
        try {
            $si = Get-Content -LiteralPath $snapInfo -Raw | ConvertFrom-Json
            $pinAt = [datetime]::new([long]$si.atTicks)
            if ($si.hashes) { foreach ($p in $si.hashes.PSObject.Properties) { $pinHash[$p.Name] = [string]$p.Value } }
        } catch { Stop-Release "-SameSnapshot: $snapInfo is unreadable ($($_.Exception.Message))" }
    }
    $raw = (& git -C $wt status --porcelain=v1 -z -uall --no-renames) -join ''
} else {
    $raw = (& git -C $repo status --porcelain=v1 -z -uall) -join ''
}
$entries = $raw -split "`0" | Where-Object { $_ }
$changed = [System.Collections.Generic.List[object]]::new()
foreach ($e in $entries) { $changed.Add([pscustomobject]@{ Code = $e.Substring(0, 2); Path = $e.Substring(3) }) }
if ($SameSnapshot) {
    # A run that reached G10 or G11 staged the worktree ('D ', 'A ', 'M '), so the
    # codes are read again from the files, in the tree's own terms (0.35.0's 19:07 rerun).
    foreach ($c in $changed) {
        $c.Code = if (-not (Test-Path -LiteralPath (Join-Path $wt $c.Path))) { ' D' } elseif ($c.Code -in @('A ', '??', 'AM')) { '??' } else { ' M' }
    }
    $pinDir = Join-Path $env:TEMP "erp_release_pin_$ts"
    foreach ($c in $changed) {
        if ($c.Code -eq ' D') { continue }
        $d = Join-Path $pinDir $c.Path
        New-Item -ItemType Directory -Force -Path (Split-Path $d -Parent) | Out-Null
        Copy-Item -LiteralPath (Join-Path $wt $c.Path) -Destination $d -Force
    }
    $treeCodes = @{}
    foreach ($e in (((& git -C $repo status --porcelain=v1 -z -uall) -join '') -split "`0" | Where-Object { $_ })) { $treeCodes[$e.Substring(3)] = $e.Substring(0, 2) }
    foreach ($r in $Refresh) {
        $r = $r.Replace('\', '/')
        if (-not $treeCodes.ContainsKey($r)) { Stop-Release "-Refresh $r : the tree has no change there" }
        $null = $changed.Remove(@($changed | Where-Object { $_.Path -eq $r })[0])
        $changed.Add([pscustomobject]@{ Code = $treeCodes[$r]; Path = $r })
        if ($treeCodes[$r] -ne ' D') {
            $d = Join-Path $pinDir $r
            New-Item -ItemType Directory -Force -Path (Split-Path $d -Parent) | Out-Null
            Copy-Item -LiteralPath (Join-Path $repo $r) -Destination $d -Force
        }
    }
    Note "same snapshot as the run started $($pinAt.ToString('HH:mm')): $($changed.Count) file(s) from $wt$(if ($Refresh.Count) { "; from the tree: $($Refresh -join ', ')" })"
}

$ship = @($changed | Where-Object { -not (Test-Held $_.Path) })
$held = @($changed | Where-Object { Test-Held $_.Path } | ForEach-Object Path)
$state.held = $held
if ($held.Count) { Note "held back ($($held.Count)): $($held -join ', ')" }
$ahead = [int](Invoke-Git @('rev-list', '--count', 'origin/main..main'))[0]
if ($ship.Count -eq 0 -and $ahead -eq 0) {
    Write-Host 'Nothing to release: the tree matches origin/main.' -ForegroundColor Green
    $state.status = 'nothing'; $state.commit = $startHead; Save-Report; exit 0
}
Note "$($ship.Count) file(s) to ship, $ahead unpushed commit(s)"
# 497.1 (0.41.0, 2026-12-10): the first candidate failed GitHub's phone-2G budget, and a
# rerun from the tree for its fix would also have shipped the 77 files sessions changed
# after that candidate's snapshot. A main ahead of origin/main is a candidate GitHub has
# not promoted: ship only the fix, with -SameSnapshot -Refresh or -HoldExtra.
if ($ahead -gt 0 -and -not $DryRun -and -not $SameSnapshot -and -not $HoldExtra.Count) {
    Stop-Release "main is $ahead commit(s) ahead of origin/main: a candidate GitHub has not promoted (failed or still running). A release from the tree now would also ship what sessions changed after that candidate's snapshot. Ship only the fix: -SameSnapshot -Refresh <paths> while $wt holds the snapshot, else -HoldExtra <a file listing every other changed path>."
}

# ----------------------------------------------------------------- G1 snapshot
# A clean worktree at HEAD plus the shipped files: the release is built and
# tested exactly as it will be committed, while other sessions keep working in
# the shared tree. LF checkout, so it matches the commit byte for byte.
Write-Gate 'G1 Snapshot'
# 177.5: the last release's code map redraw works in this folder until it ends.
$redraw = Read-BrainRedraw
if ($redraw -and $redraw.state -eq 'running') {
    Note "waiting for the last release's code map redraw (pid $($redraw.pid))"
    $redraw = Wait-BrainRedraw 10
    if ($redraw.state -eq 'running') { Stop-Release "the code map redraw (pid $($redraw.pid)) is still running after 10 min - see $BrainRedrawDir\redraw.log" }
}
if (Test-Path -LiteralPath $wt) {
    # A run that died (or -KeepWorktree) left it; keep its graph cache, drop the rest.
    $oldGraph = Join-Path $wt 'graphify-out'
    if ((Test-Path -LiteralPath $oldGraph) -and -not (Test-Path -LiteralPath $graphKeep)) { Move-Item -LiteralPath $oldGraph -Destination $graphKeep }
    Invoke-Native -Exe 'git' -Arguments @('-C', $repo, 'worktree', 'remove', '--force', $wt) -AllowFail | Out-Null
    if (Test-Path -LiteralPath $wt) { Remove-Item -LiteralPath $wt -Recurse -Force }
}
Invoke-Native -Exe 'git' -Arguments @('-C', $repo, 'worktree', 'prune') -AllowFail | Out-Null
Invoke-Native -Exe 'git' -Arguments @('-C', $repo, '-c', 'core.autocrlf=false', 'worktree', 'add', '--detach', $wt, 'HEAD') | Out-Null
if (-not $SameSnapshot -and (Test-Path -LiteralPath $snapInfo)) { Remove-Item -LiteralPath $snapInfo -Force }
$g1At = Get-Date
$snapHash = @{}
foreach ($c in $ship) {
    $src = if ($pinDir) { Join-Path $pinDir $c.Path } else { Join-Path $repo $c.Path }
    $dst = Join-Path $wt $c.Path
    if ($c.Code -eq ' D') {
        if (Test-Path -LiteralPath $dst) { Remove-Item -LiteralPath $dst -Force }
        $snapHash[$c.Path] = 'MISSING'
        continue
    }
    New-Item -ItemType Directory -Force -Path (Split-Path $dst -Parent) | Out-Null
    Copy-Item -LiteralPath $src -Destination $dst -Force
    $snapHash[$c.Path] = Get-ContentHash $src
    if ($pinDir -and $c.Path -notin @($Refresh | ForEach-Object { $_.Replace('\', '/') })) {
        # G12 syncs a file back only while the tree still holds what this snapshot was
        # cut from: a tree file written after the stopped run's snapshot is someone's
        # newer work and stays as it is.
        $tf = Join-Path $repo $c.Path
        $snapHash[$c.Path] = if ($pinHash.ContainsKey($c.Path)) { $pinHash[$c.Path] }
            elseif ((Test-Path -LiteralPath $tf) -and (Get-Item -LiteralPath $tf).LastWriteTime -le $pinAt) { Get-ContentHash $tf } else { 'EDITED' }
    }
}
if ($pinDir) { Remove-Item -LiteralPath $pinDir -Recurse -Force -ErrorAction SilentlyContinue }
# 428.3: was this set rehearsed? The last dry run's record against the files just copied.
$dryRec = Join-Path $reportDir 'last-dryrun.json'
if (-not $DryRun -and -not $SameSnapshot) {
    if (-not (Test-Path -LiteralPath $dryRec)) { Note 'rehearsal: no dry run on record' }
    else {
        try {
            $dry = Get-Content -LiteralPath $dryRec -Raw | ConvertFrom-Json -AsHashtable
            $was = if ($dry.files) { $dry.files } else { @{} }
            $differ = @(@($snapHash.Keys) + @($was.Keys) | Select-Object -Unique | Where-Object { "$($snapHash[$_])" -ne "$($was[$_])" })
            $when = ([datetime]$dry.at).ToString('dd MMM HH:mm')
            $what = if ($differ.Count) { "on a different set ($($differ.Count) file(s) differ, e.g. $(($differ | Select-Object -First 3) -join ', '))" } else { 'on this same set' }
            Note "rehearsal: the last dry run ($when) $($dry.status) $what"
        } catch { Note "rehearsal: $dryRec is unreadable ($($_.Exception.Message))" }
    }
}
if (-not $DryRun) {
    $cutAt = if ($pinAt) { $pinAt } else { $g1At }
    [IO.File]::WriteAllText($snapInfo, (@{ at = $cutAt.ToString('yyyy-MM-dd HH:mm:ss'); atTicks = $cutAt.Ticks; hashes = $snapHash } | ConvertTo-Json -Depth 3), [Text.UTF8Encoding]::new($false))
}
# 428.1 (0.35.0, 2026-12-02): starting the manifests from HEAD (held work, above)
# also undid a retirement the tree had made: 366.2 deleted release-notes-2/-3 and
# took them out of the KB and guides manifests, the snapshot shipped the deletions,
# HEAD's manifests still listed them, and G7 stopped on "orphaned; explicit
# retirement required". An output is dropped from the snapshot's manifest only when
# the tree's manifest no longer lists it and the snapshot no longer has the file.
foreach ($m in @('docs/generated/guides-manifest.json', 'docs/generated/kb-manifest.json', 'docs/generated/manuals-manifest.json')) {
    if (-not (Test-Held $m)) { continue }
    $treeM = Join-Path $repo $m; $snapM = Join-Path $wt $m
    if (-not (Test-Path -LiteralPath $treeM) -or -not (Test-Path -LiteralPath $snapM)) { continue }
    try { $kept = @((Get-Content -LiteralPath $treeM -Raw | ConvertFrom-Json).outputs | ForEach-Object { $_.path }) } catch { continue }
    $headJ = Get-Content -LiteralPath $snapM -Raw | ConvertFrom-Json
    $retired = @($headJ.outputs | Where-Object { $_.path -notin $kept -and -not (Test-Path -LiteralPath (Join-Path $wt $_.path)) } | ForEach-Object { $_.path })
    if (-not $retired.Count) { continue }
    $headJ.outputs = @($headJ.outputs | Where-Object { $_.path -notin $retired })
    [IO.File]::WriteAllText($snapM, ($headJ | ConvertTo-Json -Depth 8) + "`n", [Text.UTF8Encoding]::new($false))
    Note "retired in the tree, so also out of the snapshot's $(Split-Path $m -Leaf): $($retired -join ', ')"
}
Note "worktree $wt"
if ($snapshotStop) { Clear-Freeze; $snapshotStop = $false; Note 'session edits free again' }
# 351.7: count the handover again on the snapshot, the copy G7's doclint reads. The quiet
# wait can last minutes: on 2026-12-08 at 01:41 an entry written during it took the page
# past 150 lines after G0 had counted it, and G7 stopped the click instead.
$snapHandover = Join-Path $wt 'docs/ai_handover.md'
if (Test-Path -LiteralPath $snapHandover) {
    $hLines = [IO.File]::ReadAllText($snapHandover).Split("`n").Count - 1
    $hWhy = "docs/ai_handover.md has $hLines lines in the snapshot, over its 150-line budget (doclint handover-budget): move released §6 entries, word for word, to the top of the list in the newest dated file under docs/archive/handovers/, and point their links to the archive at the archive itself"
    if ($hLines -gt 150) { if ($DryRun) { $script:dryStops.Add("G0 $hWhy"); Note "dry run goes on: $hWhy" } else { Stop-Release $hWhy } }
}

# ------------------------------------------------------------- G2 line endings
# git apply / some editors write CRLF under core.autocrlf=true; the doc
# generators hash bytes, so they must see what will be committed. Never a
# binary (four PNGs were nearly corrupted this way on 2026-10-19), never a file
# the index already stores with CRLF (the docs/generated manifests).
Write-Gate 'G2 Line endings'
$mixed = @((Invoke-Git @('ls-files', '--eol') $wt) | Where-Object { $_ -match '^i/(mixed|crlf)' } | ForEach-Object { ($_ -split "`t")[-1] })
$fixed = 0
# Files .gitattributes keeps CRLF (the .cmd launchers) stay as they are. One
# check-attr per 200 paths, not one per file (177.5: 502 files took 71 s).
$keepCrlf = @{}
$present = @($ship | Where-Object { $_.Code -ne ' D' } | ForEach-Object { $_.Path })
for ($i = 0; $i -lt $present.Count; $i += 200) {
    $chunk = $present[$i..([Math]::Min($i + 199, $present.Count - 1))]
    & git -C $wt check-attr eol -- @chunk | ForEach-Object { if ($_ -match '^(.*): eol: crlf$') { $keepCrlf[$Matches[1]] = $true } }
}
foreach ($c in $ship | Where-Object { $_.Code -ne ' D' }) {
    $p = Join-Path $wt $c.Path
    if ($mixed -contains $c.Path -or $keepCrlf.ContainsKey($c.Path) -or (Test-Binary $p)) { continue }
    $s = Read-Text $p
    if ($s.Contains("`r`n")) { Write-Text $p ($s.Replace("`r`n", "`n")); $fixed++ }
}
Note "$fixed file(s) converted to LF"

# ---------------------------------------------------------------- G3 gofmt
Write-Gate 'G3 gofmt'
# One gofmt -l over every shipped Go file (177.5); only the ones it names are
# looked at one by one.
$goShip = @($ship | Where-Object { $_.Code -ne ' D' -and $_.Path -like '*.go' })
$unformatted = @{}
for ($i = 0; $i -lt $goShip.Count; $i += 200) {
    $chunk = @($goShip[$i..([Math]::Min($i + 199, $goShip.Count - 1))] | ForEach-Object { $_.Path })
    Invoke-Native -Exe $gofmt -Arguments (@('-l') + $chunk) -WorkDir $wt -AllowFail | Where-Object { $_ } | ForEach-Object { $unformatted[$_.Trim().Replace('\', '/')] = $true }
}
foreach ($c in $goShip | Where-Object { $unformatted.ContainsKey($_.Path) }) {
    $p = Join-Path $wt $c.Path
    $headWasClean = $true
    if ($c.Code -ne '??') {
        # HEAD's copy goes through a file: a PowerShell pipe would add CRLF and
        # make every file look unformatted.
        $headTmp = Join-Path $env:TEMP "release_gofmt_$ts.go"
        Write-Text $headTmp (((& git -C $wt show "HEAD:$($c.Path)") -join "`n") + "`n")
        $headWasClean = -not ((Invoke-Native -Exe $gofmt -Arguments @('-l', $headTmp) -AllowFail) | Where-Object { $_ })
        Remove-Item $headTmp -ErrorAction SilentlyContinue
    }
    if ($headWasClean) { Invoke-Native -Exe $gofmt -Arguments @('-w', $p) | Out-Null; Note "gofmt -w $($c.Path)" }
}

# ---------------------------------------------------------- G4 cache versions
# Browsers keep yesterday's screens unless the ?v= numbers move (Stage 53.17):
# any changed file under public/ bumps the view-module version (and app.js?v=,
# which TestStage55ShellAndViewModuleCacheVersionsAgree keeps equal); a changed
# styles.css bumps its own ?v=.
Write-Gate 'G4 Cache versions'
$publicChanged = @($ship | Where-Object { $_.Path -like 'public/*' -and $_.Path -ne 'public/index.html' })
if ($publicChanged.Count) {
    $appPath = Join-Path $wt 'public/app.js'; $htmlPath = Join-Path $wt 'public/index.html'
    $app = Read-Text $appPath; $html = Read-Text $htmlPath
    $headApp = (& git -C $wt show 'HEAD:public/app.js') -join "`n"
    $verRe = "const VIEW_MODULE_VERSION = '(\d+)';"
    $cur = [int]([regex]::Match($app, $verRe).Groups[1].Value)
    $old = [int]([regex]::Match($headApp, $verRe).Groups[1].Value)
    if ($cur -eq $old) {
        $new = $cur + 1
        Write-Text $appPath ([regex]::Replace($app, $verRe, "const VIEW_MODULE_VERSION = '$new';"))
        # 297.1: db.js moves with app.js (TestEveryAppScriptCarriesTheReleaseVersion).
        Write-Text $htmlPath ([regex]::Replace($html, '/(app|db)\.js\?v=\d+', ('/$1.js?v=' + $new)))
        Note "view modules, app.js and db.js ?v=$cur -> $new"
    } else { Note "view modules already at ?v=$cur (HEAD $old)" }
    if ($ship | Where-Object { $_.Path -eq 'public/styles.css' }) {
        $html = Read-Text $htmlPath
        $headHtml = (& git -C $wt show 'HEAD:public/index.html') -join "`n"
        $cssRe = 'styles\.css\?v=(\d+)'
        $c1 = [int]([regex]::Match($html, $cssRe).Groups[1].Value); $c0 = [int]([regex]::Match($headHtml, $cssRe).Groups[1].Value)
        if ($c1 -eq $c0) { Write-Text $htmlPath ([regex]::Replace($html, $cssRe, "styles.css?v=$($c1 + 1)")); Note "styles.css ?v=$c1 -> $($c1 + 1)" }
    }
    # Stage 137: the print agent script (qz-print.js, print-agent.js since ask 263)
    # is a shell script of its own (?v=N); it changed in 06547bb with no new N,
    # so browsers could keep the old one.
    # 234.6: theme-boot.js and components/erp-typeahead.js are shell scripts too (?v=N).
    # Each is its path under public/, which is also how index.html names it.
    # 234.5 loads print-agent.js through loadViewModule (VIEW_MODULE_VERSION),
    # so index.html may not name it: a script index.html does not name is skipped.
    foreach ($shellJs in @('print-agent.js', 'theme-boot.js', 'components/erp-typeahead.js')) {
        if (-not ($ship | Where-Object { $_.Path -eq "public/$shellJs" })) { continue }
        $html = Read-Text $htmlPath
        if (-not [regex]::IsMatch($html, [regex]::Escape($shellJs) + '\?v=\d+')) { continue }
        $headHtml = (& git -C $wt show 'HEAD:public/index.html') -join "`n"
        $verRe = [regex]::Escape($shellJs) + '\?v=(\d+)'
        $q1 = [int]([regex]::Match($html, $verRe).Groups[1].Value); $q0 = [int]([regex]::Match($headHtml, $verRe).Groups[1].Value)
        if ($q1 -eq $q0) { Write-Text $htmlPath ([regex]::Replace($html, $verRe, "$shellJs`?v=$($q1 + 1)")); Note "$shellJs ?v=$q1 -> $($q1 + 1)" }
    }
    # 297.1: the store app (public/store/) has one stamp of its own: every ?v= in
    # its page and scripts and its service worker's cache name (TestStoreAppStampsAgree).
    # It stayed at 2 from 0.12.0 on, so phones kept that store.js through every
    # later release. A change to it, or to sticker-engine.js it imports, bumps it.
    if ($ship | Where-Object { $_.Path -like 'public/store/*' -or $_.Path -eq 'public/sticker-engine.js' }) {
        $swRe = "const CACHE = 'store-app-v(\d+)';"
        $s1 = [int]([regex]::Match((Read-Text (Join-Path $wt 'public/store/sw.js')), $swRe).Groups[1].Value)
        $s0 = [int]([regex]::Match(((& git -C $wt show 'HEAD:public/store/sw.js') -join "`n"), $swRe).Groups[1].Value)
        if ($s1 -eq $s0) {
            $sNew = $s1 + 1
            Get-ChildItem -LiteralPath (Join-Path $wt 'public/store') -File | Where-Object { $_.Extension -in '.js', '.html' } | ForEach-Object {
                $t = Read-Text $_.FullName
                $u = [regex]::Replace([regex]::Replace($t, '\?v=\d+', "?v=$sNew"), 'store-app-v\d+', "store-app-v$sNew")
                if ($u -ne $t) { Write-Text $_.FullName $u }
            }
            Note "store app ?v=$s1 -> $sNew"
        } else { Note "store app already at ?v=$s1 (HEAD $s0)" }
    }
} else { Note 'no public/ change' }

# ---------------------------------------------------- G4d PrintBridge download
# Stage 137.4: the ERP serves public/downloads/printbridge-setup.exe and offers
# an update from printbridge-version.txt. Both must be the agent's current
# release (../PrintBridge), or every computer is offered an old one.
Write-Gate 'G4d PrintBridge download'
$pbExe = Join-Path $wt 'public/downloads/printbridge-setup.exe'; $pbVerFile = Join-Path $wt 'public/downloads/printbridge-version.txt'
if (-not (Test-Path $pbExe) -or -not (Test-Path $pbVerFile)) { Stop-Release 'public/downloads/printbridge-setup.exe or printbridge-version.txt is missing - build it with ..\PrintBridge\installer\build.ps1 -Universal' }
$pbServed = (Read-Text $pbVerFile).Trim()
$pbSrc = Join-Path (Split-Path $repo -Parent) 'PrintBridge/agent/internal/agent/handlers.go'
if (Test-Path $pbSrc) {
    $pbAgent = [regex]::Match((Read-Text $pbSrc), 'BuildVersion\s*=\s*"([^"]+)"').Groups[1].Value
    # 249.1 (2026-11-24): an agent bump not yet committed in ..\PrintBridge is unreleased work,
    # held with its downloads in hold.txt, so the served version may also equal the committed one.
    $pbCommitted = [regex]::Match(((& git -C (Split-Path $repo -Parent | Join-Path -ChildPath 'PrintBridge') show 'HEAD:agent/internal/agent/handlers.go' 2>$null) -join "`n"), 'BuildVersion\s*=\s*"([^"]+)"').Groups[1].Value
    # 453 (2026-12-04): 0.3.3 shipped without a commit in ..\PrintBridge (committed: 0.3.2), so
    # the next uncommitted bump (0.3.4, ask 452 still building) stopped a release that changed
    # no download. An uncommitted agent bump beside a download this release leaves as HEAD has
    # it is the same unreleased work: the download stays, and the release goes on.
    $pbHead = ((& git -C $repo show 'HEAD:public/downloads/printbridge-version.txt' 2>$null) -join '').Trim()
    $pbWip = $pbAgent -and $pbAgent -ne $pbCommitted -and $pbServed -eq $pbHead
    if ($pbAgent -and $pbAgent -ne $pbServed -and $pbCommitted -ne $pbServed -and -not $pbWip) { Stop-Release "PrintBridge is $pbAgent but the ERP serves $pbServed - run ..\PrintBridge\installer\build.ps1 -Universal -OutDir <a temp folder> and copy its three files (printbridge-setup.exe, printbridge-update.json, printbridge-version.txt) into public\downloads" }
    if ($pbAgent -ne $pbServed -and $pbWip -and $pbCommitted -ne $pbServed) { Note "PrintBridge download $pbServed unchanged from HEAD; $pbAgent in ..\PrintBridge is not committed (committed: $pbCommitted), so it is not released yet" }
    elseif ($pbAgent -ne $pbServed) { Note "PrintBridge download $pbServed = the committed agent; $pbAgent in ..\PrintBridge is not committed yet" }
    else { Note "PrintBridge download $pbServed (agent source $pbAgent)" }
} else { Note "PrintBridge download $pbServed (no ..\PrintBridge on this machine to compare)" }
# 203.3: from 0.3.0 installed agents replace themselves from
# printbridge-update.json. It must describe the served installer exactly
# (version, name, size, SHA-256), or every agent refuses the update - or never
# sees it. The signature itself is checked by the agents (and by
# `go run ./cmd/pbsign verify` in ..\PrintBridge\agent on the key's machine).
$pbUpd = Join-Path $wt 'public/downloads/printbridge-update.json'
$pbNeedsUpd = $false; try { $pbNeedsUpd = [version]$pbServed -ge [version]'0.3.0' } catch { }
if ($pbNeedsUpd -or (Test-Path $pbUpd)) {
    if (-not (Test-Path $pbUpd)) { Stop-Release "public/downloads/printbridge-update.json is missing - installed PrintBridge agents cannot update to $pbServed. build.ps1 -Universal writes it; copy it beside printbridge-setup.exe" }
    try { $pbM = (Read-Text $pbUpd) | ConvertFrom-Json } catch { Stop-Release "public/downloads/printbridge-update.json is not valid JSON: $($_.Exception.Message)" }
    $pbHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $pbExe).Hash.ToLowerInvariant()
    $pbSize = (Get-Item -LiteralPath $pbExe).Length
    $pbBad = @()
    if ($pbM.version -ne $pbServed) { $pbBad += "version $($pbM.version) (served $pbServed)" }
    if ($pbM.file -ne 'printbridge-setup.exe') { $pbBad += "file $($pbM.file)" }
    if ([int64]$pbM.size -ne $pbSize) { $pbBad += "size $($pbM.size) (exe $pbSize)" }
    if ("$($pbM.sha256)".ToLowerInvariant() -ne $pbHash) { $pbBad += 'sha256 differs from the exe' }
    if (-not $pbM.signature) { $pbBad += 'no signature' }
    if ($pbBad) { Stop-Release ("printbridge-update.json does not match the served installer: " + ($pbBad -join '; ') + " - copy all three files from one build.ps1 -Universal run") }
    Note "PrintBridge update file matches the installer ($pbServed)"
}

# --------------------------------------------------------- G4b Release number
# One number everywhere: the release decides it, internal/server/VERSION holds
# it (an unstamped build and the manuals' "release:" read that file), and
# Deploy.cmd ships exactly it. Until 2026-10-19 the number was worked out only
# at deploy time, so production said 0.4.0 while VERSION and the manuals still
# said 0.1.0. Same rule as cmd/releasever: a feat change moves MINOR, a
# docs-only change PATCH; MAJOR only by hand (deploy.ps1 -Version).
Write-Gate 'G4b Release number'
$live = $null
foreach ($h in $cfg.hosts) { try { $live = Invoke-RestMethod -Uri "https://$h/api/v1/version" -TimeoutSec 20; break } catch { } }
if (-not $live -or -not $live.version -or -not $live.git_commit -or $live.git_commit -eq 'dev') { Stop-Release 'cannot read the live release number from production (/api/v1/version)' }
& git -C $wt cat-file -e "$($live.git_commit)^{commit}" 2>$null
if ($LASTEXITCODE -ne 0) { Stop-Release "the live commit $($live.git_commit) is not in this repo's history" }
function Test-Code([string]$p) { $p -and $p -notlike 'docs/*' -and $p -notlike '*.md' }
# Code in the tree, or in commits made since origin outside this script: either
# means the full suite (G10) and a MINOR bump.
$codeShips = @($ship | Where-Object { Test-Code $_.Path }).Count -gt 0 -or
             @((Invoke-Git @('diff', '--name-only', 'origin/main', 'HEAD')) | Where-Object { Test-Code $_ }).Count -gt 0
$sinceLive = Invoke-Native -Exe $go -Arguments @('run', './cmd/releasever', '-previous', $live.version, '-since', $live.git_commit) -WorkDir $wt
$existing = ($sinceLive | Where-Object { $_ -match '^\d+\.\d+\.\d+$' } | Select-Object -Last 1)
$lv = [int[]]($live.version -split '\.'); $ev = [int[]]($existing -split '\.')
$releaseVersion = if ($ev[0] -gt $lv[0] -or $ev[1] -gt $lv[1]) { $existing }            # a feat commit since live already moved MINOR
                  elseif ($codeShips) { "$($lv[0]).$($lv[1] + 1).0" }                  # this release ships code: MINOR
                  elseif ($existing -ne $live.version) { $existing }                   # docs-only, PATCH already moved
                  else { "$($lv[0]).$($lv[1]).$($lv[2] + 1)" }                          # docs-only: PATCH
Write-Text (Join-Path $wt 'internal/server/VERSION') "$releaseVersion`n"
$state.version = $releaseVersion
$releaseKind = if ($codeShips) { 'feat' } else { 'docs' }
Note "release $releaseVersion (live $($live.version) at $($live.git_commit); this release ships $(if ($codeShips) { 'code' } else { 'docs only' }))"

# ------------------------------------------------- G4c budget, before the slow gates
# Its files are final once G4 has bumped the versions and nothing after G4 writes
# them, so it is judged here, not after the ~5 min of G5-G7 (0.11.0: stopped at
# G8 at 5:52 for 983 bytes).
Write-Gate 'G4c Release budget'
# 177.4: the stripped Linux server binary is measured here as well, built the
# way CI builds it (.github/workflows/ci.yml, "Enforce release artifact
# budgets"). Before, G4c never passed -binary, so every release passed while
# CI was red on every push at the binary budget.
# 177.5: that build takes 30-60 s, so it runs in the background at below-normal
# priority (Start-BudgetBuild) from the moment its inputs are final - right after
# G7's KB step, the last step that rewrites a file the server embeds - and is
# judged before G7's document register, with G4f (Wait-BudgetBuild). Here the
# cold core is judged at once, so an overrun still stops the click early.
$budgetBin = Join-Path (Join-Path $env:TEMP 'erp_release_budget') 'erp-server'
function Test-BudgetReport([string]$text, [switch]$Binary) {
    if ($text -match '"status":\s*"over') {
        $over = [regex]::Matches($text, '"(\w+)":\s*\{[^{}]*"value":\s*(\d+)[^{}]*"limit":\s*(\d+)[^{}]*"status":\s*"over_budget"') | ForEach-Object { "$($_.Groups[1].Value) $($_.Groups[2].Value) > $($_.Groups[3].Value)" }
        Stop-Release "release budget over: $($over -join '; '). The cold core counts view-pos.js too - move new code into a lazily loaded module. Comment lines do not count (the server drops them, 283.1); comments after code and /* */ blocks in scripts still do. binary_stripped_bytes is the stripped Linux server (NFR-COST-001): look for a new dependency or embedded file"
    }
    if ($text -notmatch '"cold_core_gzip_bytes"' -or ($Binary -and $text -notmatch '"binary_stripped_bytes"[^{}]*\{[^{}]*"status":\s*"within_budget"')) {
        Stop-Release "releasebudget gave no full report:`n$(($text -split "`n" | Select-Object -Last 15) -join "`n")"
    }
    # 351.6: warn at 90% of a limit, so the release before the one that crosses it says so
    # (2026-11-30: the binary went 8 KB over 40 MiB with no warning and stopped the release).
    foreach ($m in [regex]::Matches($text, '"(\w+)":\s*\{[^{}]*"value":\s*(\d+)[^{}]*"limit":\s*(\d+)[^{}]*"status":\s*"within_budget"')) {
        $name = $m.Groups[1].Value; $v = [double]$m.Groups[2].Value; $lim = [double]$m.Groups[3].Value
        if ($lim -gt 0 -and $v -ge 0.9 * $lim -and -not $script:budgetWarned.ContainsKey($name)) {
            $script:budgetWarned[$name] = $true
            Note "budget warning: $name is $([int](100 * $v / $lim))% of its limit ($v of $lim) - plan a trim or a reviewed raise before it stops a release"
        }
    }
}
$script:budgetWarned = @{}
function Start-BudgetBuild {
    New-Item -ItemType Directory -Force -Path (Split-Path $budgetBin) | Out-Null
    Remove-Item -LiteralPath $budgetBin -ErrorAction SilentlyContinue
    $log = Join-Path $env:TEMP "release_budget_build_$ts.log"
    $saved = @{ CGO_ENABLED = $env:CGO_ENABLED; GOOS = $env:GOOS; GOARCH = $env:GOARCH }
    try {
        # The child takes this environment when it starts; the click's own stays Windows.
        $env:CGO_ENABLED = '0'; $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
        $p = Start-Process -FilePath $go -ArgumentList "build -trimpath `"-ldflags=-s -w`" -o `"$budgetBin`" ./cmd/server" -WorkingDirectory $wt -RedirectStandardOutput $log -RedirectStandardError "$log.err" -NoNewWindow -PassThru
    } finally {
        foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k], 'Process') }
    }
    $null = $p.Handle
    try { $p.PriorityClass = 'BelowNormal' } catch { }   # compile.exe inherits it
    $script:budgetBuild = [pscustomobject]@{ Proc = $p; Log = $log }
}
function Wait-BudgetBuild {
    $b = $script:budgetBuild
    $b.Proc.WaitForExit()
    $out = @(Get-Content -LiteralPath $b.Log -ErrorAction SilentlyContinue) + @(Get-Content -LiteralPath "$($b.Log).err" -ErrorAction SilentlyContinue)
    Remove-Item -LiteralPath $b.Log, "$($b.Log).err" -ErrorAction SilentlyContinue
    $script:budgetBuild = $null
    if ($b.Proc.ExitCode -ne 0) { Stop-Release "stripped Linux build (G4c) failed:`n$(($out | Select-Object -Last 20) -join "`n")" }
    $text = (Invoke-Native -Exe $go -Arguments @('run', './cmd/releasebudget', '-binary', $budgetBin) -WorkDir $wt -AllowFail) -join "`n"
    Remove-Item -LiteralPath $budgetBin -ErrorAction SilentlyContinue
    Test-BudgetReport $text -Binary
    $text
}
$budgetText = (Invoke-Native -Exe $go -Arguments @('run', './cmd/releasebudget') -WorkDir $wt -AllowFail) -join "`n"
Test-BudgetReport $budgetText
Note 'release budget: cold core within limits; the stripped Linux binary builds in the background from G7 and is judged before its register'

# ------------------------------------------------- G4e compliance reviews
# Stage 47.16.1a: every row of docs/security/compliance-control-matrix.json
# carries the date it is next reviewed by. `go test` only logs OVERDUE, so a
# calendar date never breaks a developer's build; a release does not ship
# while one has passed. Before the slow gates: it takes seconds.
Write-Gate 'G4e Compliance reviews'
$overdue = @(Get-OverdueComplianceReviews -RepoDir $wt -GoExe $go)
if ($overdue.Count) { Stop-Release "compliance review overdue in docs/security/compliance-control-matrix.json:`n$($overdue -join "`n")`nReview each row with its owner, then move its last_reviewed and review_by" }
Note 'compliance matrix: no review overdue'

# ------------------------------------------------- G5 generated Go and reports
Write-Gate 'G5 Report catalog spec'
# With -LocalTests it is always regenerated: a stale file committed outside
# Release.cmd must still be caught (accuracy before speed). With the tests on
# GitHub (177.5) it is regenerated only when its inputs ship, which saves a
# full engines compile here; the GitHub run's "Report catalog spec is current"
# step (gencatalog -check) catches a stale one before main moves.
$releasePaths = @($ship | ForEach-Object { $_.Path }) + @(Invoke-Git @('diff', '--name-only', 'origin/main', 'HEAD'))
$specInputs = @($releasePaths | Where-Object { $_ -like 'docs/specs/reports/*' -or $_ -like 'cmd/gencatalog/*' -or $_ -eq 'engines/report_catalog_spec_generated.go' })
if ($onGitHub -and -not $specInputs.Count) { Note 'catalog spec inputs unchanged (the GitHub run checks it)' }
elseif (Test-Path (Join-Path $wt 'cmd/gencatalog')) {
    $specTmp = Join-Path $env:TEMP "release_spec_$ts.go"
    Invoke-Native -Exe $go -Arguments @('run', './cmd/gencatalog', '-out', $specTmp) -WorkDir $wt | Out-Null
    $spec = Join-Path $wt 'engines/report_catalog_spec_generated.go'
    if ((Read-Text $specTmp).Replace("`r`n", "`n") -ne (Read-Text $spec).Replace("`r`n", "`n")) { Copy-Item $specTmp $spec -Force; Note 'catalog spec regenerated' } else { Note 'catalog spec current' }
    Remove-Item $specTmp -ErrorAction SilentlyContinue
} else { Note 'no catalog generator' }

# ------------------------------------------------------------ G6 attack surface
Write-Gate 'G6 Attack surface'
$surfTmp = Join-Path $env:TEMP "release_surface_$ts.json"
Invoke-Native -Exe $go -Arguments @('run', './cmd/surfacescan', '-out', $surfTmp) -WorkDir $wt | Out-Null
# G6b (Stage 49.17.1): what this release changes in the attack surface - the
# last release's manifest (HEAD) against the one just generated - into the
# report, high-risk lines (a route anyone can reach, changed authentication,
# a new dependency or outbound call) first. Read, not a stop.
$surfBase = Join-Path $env:TEMP "release_surface_base_$ts.json"
$baseLines = Invoke-Native -Exe 'git' -Arguments @('show', 'HEAD:docs/security/attack_surface.json') -WorkDir $wt -AllowFail
if ($baseLines.Count -gt 0 -and $baseLines[0] -eq '{') {
    ($baseLines -join "`n") | Set-Content -LiteralPath $surfBase -Encoding utf8NoBOM
    $impact = Invoke-Native -Exe $go -Arguments @('run', './cmd/securityimpact', '-base', $surfBase, '-new', $surfTmp) -WorkDir $wt -AllowFail
    $report.Add(''); $report.Add('Security impact (G6b):'); $impact | ForEach-Object { $report.Add("    $_") }
    $impact | Set-Content -LiteralPath (Join-Path $env:TEMP "release_impact_$ts.txt") -Encoding utf8NoBOM   # read again by G10b
    $highLines = @($impact | Where-Object { $_ -like '  ! *' } | ForEach-Object { $_.Substring(4).Trim() })
    $high = $highLines.Count
    Note "security impact: $high high-risk change(s), see the report"
    # 49.17.1 (owner, 2026-11-14: "all recommended"): a high-risk change stops
    # the release until the owner writes a one-line reason for it in
    # release\security-ack.txt (git-ignored, like hold.txt), one line each:
    #   <the change exactly as the report prints it after "! "> | <reason>
    # The reasons go into the report, so the release record says who accepted what.
    if ($high) {
        $ackFile = Join-Path $ReleaseDir 'security-ack.txt'
        $acks = @{}
        if (Test-Path $ackFile) {
            foreach ($l in Get-Content -LiteralPath $ackFile) {
                if ($l -match '^\s*(#|$)') { continue }
                $i = $l.IndexOf('|')   # the change text never holds one; a reason may
                if ($i -gt 0 -and $l.Substring($i + 1).Trim()) { $acks[$l.Substring(0, $i).Trim()] = $l.Substring($i + 1).Trim() }
            }
        }
        $unread = @($highLines | Where-Object { -not $acks.ContainsKey($_) })
        # 428.3 (0.35.0: the 11:31 dry run stopped here, so G7's retired pages were found
        # only at the 18:24 release): a dry run does not stop for the owner's reasons. It
        # writes the lines the owner answers into reports\, tells the phone, and goes on to
        # the end, so the reasons are asked for before the cut-off with the rest checked.
        if ($unread.Count -and $DryRun) {
            $script:ackNeeded = Join-Path $reportDir "security-ack-needed-$ts.txt"
            $script:ownerReasons = $unread
            (@("# Release $releaseVersion dry run $ts - the owner's reason for each high-risk change, before the cut-off.",
                "# The owner answers each with release\Approve.cmd (440.3: it shows a session's draft from reports\security-ack-draft.txt and adds it on Y),",
                "# or copies the line into release\security-ack.txt and writes the reason after the '|'.") + @($unread | ForEach-Object { "$_ | " })) |
                Set-Content -LiteralPath $script:ackNeeded -Encoding utf8
            $report.Add('    Waiting for the owner''s reason:'); foreach ($h in $unread) { $report.Add("      $h") }
            Note "security impact: $($unread.Count) high-risk change(s) need the owner's reason before the cut-off - owner: double-click release\Approve.cmd; session: draft each reason in release\reports\security-ack-draft.txt ($($script:ackNeeded); the dry run goes on)"
            Send-PhoneNotice "ERP release $releaseVersion dry run: $($unread.Count) security reason(s) needed from the owner before the cut-off - double-click release\Approve.cmd" | Out-Null
        } elseif ($unread.Count) {
            Stop-Release ("security impact: {0} high-risk change(s) have no reason in release\security-ack.txt. The owner double-clicks release\Approve.cmd, or adds one line each, '<change> | <reason>':`n{1}" -f $unread.Count, (($unread | ForEach-Object { "    $_ | " }) -join "`n"))
        }
        $report.Add('    Accepted by the owner (release\security-ack.txt):')
        foreach ($h in $highLines) { if ($acks.ContainsKey($h)) { $report.Add("      $h - $($acks[$h])") } }
        if (-not $unread.Count) { Note "security impact: every high-risk change has the owner's reason" }
    }
    Remove-Item $surfBase -ErrorAction SilentlyContinue
} else { Note 'security impact: no manifest at HEAD to compare' }
Copy-Item $surfTmp (Join-Path $wt 'docs/security/attack_surface.json') -Force
Remove-Item $surfTmp -ErrorAction SilentlyContinue
Note 'attack_surface.json regenerated from the release set'   # the full suite's surface test re-checks it
# G6c (ask 327): docs/security/idempotency-audit.md is generated from routes.go
# and the handlers. A route added without regenerating it stopped the first
# GitHub run of 0.30.0 (ask 289) and of 0.32.0 in the guard tests, so the
# release regenerates it here, like the surface. Reads source only, no database.
$env:ERP_WRITE_IDEMPOTENCY_AUDIT = '1'
try {
    $idemOut = Invoke-Native -Exe $go -Arguments @('test', '-count=1', '-run', '^TestStage4947IdempotencyAuditIsCurrent$', './internal/server/') -WorkDir $wt -AllowFail
    if ($LASTEXITCODE -ne 0) { Stop-Release "idempotency audit: could not regenerate docs/security/idempotency-audit.md:`n$(($idemOut | Select-Object -Last 10) -join "`n")" }
} finally { Remove-Item Env:ERP_WRITE_IDEMPOTENCY_AUDIT -ErrorAction SilentlyContinue }
Note 'idempotency-audit.md regenerated from the release set'

# ---------------------------------------------------------------- G7 docs
Write-Gate 'G7 Guides, KB, brain, register'
# 177.5: the code map's file list is exact here (every file is filed in a region
# below). Its counts come from the code graph of the last release: rebuilding the
# graph takes minutes, so Invoke-BrainRedraw.ps1 does it after the push and Deploy
# (D6) brings the exact map in. The graph comes from the last redraw, else the
# shared tree's copy; with neither, it is built here once.
$graphDir = Join-Path $wt 'graphify-out'
$sharedGraph = Join-Path $repo 'graphify-out/graph.json'
if (Test-Path -LiteralPath $graphKeep) { Move-Item -LiteralPath $graphKeep -Destination $graphDir }
elseif (Test-Path -LiteralPath $sharedGraph) {
    New-Item -ItemType Directory -Force -Path $graphDir | Out-Null
    Copy-Item -LiteralPath $sharedGraph -Destination $graphDir
}
if (-not (Test-Path -LiteralPath (Join-Path $graphDir 'graph.json'))) {
    Note 'no code graph yet - building it once (a few minutes)'
    $run = Get-GraphifyRun
    $graphOut = Invoke-Native -Exe $run.Exe -Arguments $run.Arguments -WorkDir $wt -AllowFail
    if ($LASTEXITCODE -ne 0) { Stop-Release "graphify failed:`n$(($graphOut | Select-Object -Last 10) -join "`n")" }
}
$kb = Invoke-Docs 'KB'
if (-not $kb.ok) { Stop-Release "update-docs -Group KB failed:`n$(($kb.out | Select-Object -Last 15) -join "`n")" }
# 177.5: the KB content is embedded in the server and was the last such file
# to change, so G4c's stripped Linux build starts now and runs beside the rest of G7.
Start-BudgetBuild
# G7's own steps are timed apart (KB above; map and brain; register) to see what to cut next.
Write-Gate 'G7 Checklist map, brain'
# The checklist's module map (2026-11-10): counts and empty-sub-module markers are refreshed
# here, so a session that forgot to run it never ships stale numbers; a skeleton that differs
# between the tracker and its archive, an open item in the archive or an item outside a module
# stops the release.
$map = Invoke-Native -Exe 'pwsh' -Arguments @('-NoProfile', '-File', 'docs/update-checklist-map.ps1') -WorkDir $wt -AllowFail
if ($LASTEXITCODE -ne 0) { Stop-Release "checklist module map (docs/update-checklist-map.ps1):`n$(($map | Select-Object -Last 10) -join "`n")" }
Note (($kb.out | Where-Object { $_ -match 'Published' }) -join ' ')
# brainmap itself names the files no region claims (update-docs only reports
# that the generator failed), so ask it first.
$brainTmp = Join-Path $env:TEMP "release_brain_$ts"
$probe = Invoke-Native -Exe $go -Arguments @('run', './cmd/brainmap', '-out', $brainTmp) -WorkDir $wt -AllowFail
Remove-Item $brainTmp -Recurse -Force -ErrorAction SilentlyContinue
$unclaimed = @($probe | Where-Object { $_ -match '^\s{2}\S' } | ForEach-Object { $_.Trim() } | Where-Object { Test-Path -LiteralPath (Join-Path $wt $_) })
if ($unclaimed.Count) {
    # A new file no region claims: file it beside its nearest sibling in the
    # same folder (2026-10-19: stock_location_txn_defaults.go went next to
    # stock_locations.go). The settings.ignore list is never a sibling.
    $mapPath = Join-Path $wt 'docs/brain/brain.map.json'
    $lines = [System.Collections.Generic.List[string]]((Read-Text $mapPath) -split "`n")
    foreach ($f in $unclaimed) {
        if (-not $f.Contains('/')) { Stop-Release "$f is at the repo root and no region claims it - add it to brain.map.json (a region, or settings.ignore like Open-ERP.cmd)" }
        $dir = ($f -replace '/[^/]+$', '') + '/'
        $inIgnore = $false; $best = -1; $bestLen = -1
        for ($i = 0; $i -lt $lines.Count; $i++) {
            if ($lines[$i] -match '"ignore"\s*:\s*\[') { $inIgnore = $true; continue }
            if ($inIgnore) { if ($lines[$i] -match '^\s*\]') { $inIgnore = $false }; continue }
            if ($lines[$i] -match '^\s*"([^"*]+)",?\s*$' -and $Matches[1].StartsWith($dir)) {
                $sib = $Matches[1]
                if ($sib.Substring($dir.Length).Contains('/')) { continue }   # same folder only
                $len = 0; while ($len -lt [Math]::Min($sib.Length, $f.Length) -and $sib[$len] -eq $f[$len]) { $len++ }
                if ($len -gt $bestLen) { $best = $i; $bestLen = $len }
            }
        }
        if ($best -lt 0) { Stop-Release "no brain region holds a file in $dir - add $f to docs/brain/brain.map.json by hand" }
        $indent = [regex]::Match($lines[$best], '^\s*').Value
        if (-not $lines[$best].TrimEnd().EndsWith(',')) { $lines[$best] = $lines[$best].TrimEnd() + ',' }
        $comma = if ($lines[$best + 1] -match '^\s*\]') { '' } else { ',' }
        $lines.Insert($best + 1, "$indent`"$f`"$comma")
        Note "brain: $f filed beside $(($lines[$best].Trim()).Trim(','))"
    }
    Write-Text $mapPath ($lines -join "`n")
}
$brain = Invoke-Docs 'Brain'
if (-not $brain.ok) { Stop-Release "brain redraw failed:`n$(($brain.out | Select-Object -Last 15) -join "`n")" }
Note 'brain: every file filed; counts from the last graph, exact map after the push'

# G4c's second half and G4f come before the register: the register records the
# footprint ledger's bytes and hash, so the ledger must be final first.
Write-Gate 'G4c Release budget: stripped binary'
$budgetText = Wait-BudgetBuild
Note 'release budget within limits (stripped Linux binary included)'

# ------------------------------------------------- G4f footprint ledger
# 162.21 (user, 2026-11-11): each release records one entry in the footprint
# ledger (cmd/epicledger, docs/qa/epic-ledger.json), from the budget report just
# taken, so the next epic has a point to compare with. Warn-only: a missing entry
# never stops a release. Its commit is the one this release is built on.
Write-Gate 'G4f Footprint ledger'
$budgetFile = Join-Path $env:TEMP "release_budget_$ts.json"
$i, $j = $budgetText.IndexOf('{'), $budgetText.LastIndexOf('}')
if ($i -ge 0 -and $j -gt $i) {
    Write-Text $budgetFile $budgetText.Substring($i, $j - $i + 1)
    $ledgerOut = Invoke-Native -Exe $go -Arguments @('run', './cmd/epicledger', 'record', '-id', "release-$releaseVersion", '-label', "release $releaseVersion", '-root', '.', '-budget', $budgetFile, '-replace') -WorkDir $wt -AllowFail
    if ($LASTEXITCODE -ne 0) { Note "WARNING footprint ledger not recorded: $(($ledgerOut | Select-Object -Last 3) -join ' ')" }
    else { Note "footprint ledger: release-$releaseVersion recorded" }
    Remove-Item -LiteralPath $budgetFile -ErrorAction SilentlyContinue
} else { Note 'WARNING footprint ledger not recorded: no budget report' }

Write-Gate 'G7 Document register'
$regTmp = Join-Path $env:TEMP "release_register_$ts.json"
$lint = Invoke-Native -Exe $go -Arguments @('run', './cmd/doclint', '-root', '.', '-write-register', $regTmp) -WorkDir $wt -AllowFail
if (-not (Test-Path $regTmp)) { Stop-Release 'doclint could not write the document register' }
Copy-Item $regTmp (Join-Path $wt 'docs/governance/document-register.json') -Force
Remove-Item $regTmp -ErrorAction SilentlyContinue
# One doclint run: the register it just wrote is the inventory, so nothing is
# unregistered or missing any more. Every other finding stands: ci.yml runs
# doclint -strict on main and fails on any finding (264.3 - 0.28.0 stopped only
# on broken links and shipped 12 KB reviews past due and an over-budget handover).
$lintBad = @($lint | Where-Object { $_ -match '^\[warn\] ' -and $_ -notmatch ': (unregistered|missing-registered-file): ' })
if ($lintBad.Count) {
    $lintWhy = "doclint: $($lintBad.Count) finding(s) that fail ci.yml's doclint -strict (a review past due: review the page and set last_verified; handover-budget: move released handover entries to docs/archive/handovers/):`n$(($lintBad | Select-Object -First 15) -join "`n")"
    if ($DryRun) { $script:dryStops.Add("G7 $lintWhy"); Write-Host "   dry run goes on (440.1): $lintWhy" } else { Stop-Release $lintWhy }
} else { Note 'document register rewritten; doclint clean (as ci.yml runs it, -strict)' }

# ---------------------------------------------------------------- G8 static
Write-Gate 'G8 Build, vet, JS'
# Build, vet and compiling the two test programs G10 runs only read
# the tree, so they run side by side (Stage 109.10); the Go build cache is safe
# to share between them.
function Start-GoJob([string]$name, [string[]]$a) {
    # The name goes into a file name: "compile internal/server tests" once made a
    # folder path that did not exist (2026-10-19).
    $log = Join-Path $env:TEMP ("release_g8_{0}_{1}.log" -f ($name -replace '[^A-Za-z0-9_-]', '_'), $ts)
    $p = Start-Process -FilePath $go -ArgumentList $a -WorkingDirectory $wt -RedirectStandardOutput $log -RedirectStandardError "$log.err" -NoNewWindow -PassThru
    $null = $p.Handle
    [pscustomobject]@{ Name = $name; Proc = $p; Log = $log }
}
$testExes = [System.Collections.Generic.List[string]]::new()
# 177.1: on GitHub the Release workflow builds, vets and compiles the same commit
# before anything else, so the laptop only checks the JS here.
$goJobs = @()
# 365.1/365.2 (ask 365, "make sure nothing fails in github"): the Go packages and tests this
# release changes. With tests on GitHub the laptop vets those packages here and runs those
# tests with the guards in G10, so a vet error or a broken changed test costs minutes here,
# not a ~17-minute GitHub round.
$goChanged = @(((& git -C $wt status --porcelain=v1 -z -uall) -join '') -split "`0" | Where-Object { $_ -match '^[ MARCU?!]{2} ' -and $_.Substring(0, 2) -notmatch 'D' } | ForEach-Object { $_.Substring(3) } | Where-Object { $_ -like '*.go' -and $_ -notmatch '(^|/)testdata/' })
$goPkgs = @($goChanged | ForEach-Object { (Split-Path $_ -Parent) -replace '\\', '/' } | Where-Object { $_ } | Select-Object -Unique | Where-Object { @(Get-ChildItem -LiteralPath (Join-Path $wt $_) -Filter '*.go' -File -ErrorAction SilentlyContinue).Count })
if ($onGitHub -and $goPkgs.Count) { $goJobs += Start-GoJob 'vet changed packages' (@('vet') + @($goPkgs | ForEach-Object { "./$_" })) }
if (-not $onGitHub) {
    $goJobs = @((Start-GoJob 'build' @('build', './...')), (Start-GoJob 'vet' @('vet', './...')))
    foreach ($p in @('engines', 'internal/server')) {
        $exe = Join-Path $env:TEMP "release_$($p -replace '/', '_')_$ts.test.exe"
        $testExes.Add($exe)
        $goJobs += Start-GoJob "compile $p tests" @('test', '-c', '-o', $exe, "./$p")
    }
}
# 285.2: every script in public/, not only the ones this release changed. A
# broken string in view-attribute-library.js went out in 0.24.0 and stayed
# broken through five releases because no later release touched that file.
$jsFiles = @(Get-ChildItem -LiteralPath (Join-Path $wt 'public') -Recurse -File -Include '*.js', '*.mjs' |
    ForEach-Object { $_.FullName.Substring($wt.Length).TrimStart('\', '/') })
if ($jsFiles.Count -lt 100) { Stop-Release "node --check found only $($jsFiles.Count) scripts under public/" }
# 378.3: Node 26 passes `node --check` on a .js file that holds import/export however
# broken it is (368.1's quote inside a '...' string got past this gate and the ready
# check), so a module is checked again as a .mjs copy, which Node parses as a module.
$esmCheck = Join-Path ([IO.Path]::GetTempPath()) "release-esm-check-$PID.mjs"
$esmCount = 0
foreach ($js in $jsFiles) {
    $full = Join-Path $wt $js
    Invoke-Native -Exe 'node' -Arguments @('--check', $full) | Out-Null
    if ($js -notlike '*.js' -or -not (Select-String -LiteralPath $full -Pattern '^\s*(import|export)\b(?!\s*\()' -Quiet)) { continue }
    $esmCount++
    Copy-Item -LiteralPath $full -Destination $esmCheck -Force
    $out = @(& node --check $esmCheck 2>&1 | ForEach-Object { "$_" })
    if ($LASTEXITCODE -ne 0) {
        Remove-Item -LiteralPath $esmCheck -Force -ErrorAction SilentlyContinue
        Stop-Release "node --check (as a module) failed for $js`n$(($out | Select-Object -First 6) -join "`n")"
    }
}
Remove-Item -LiteralPath $esmCheck -Force -ErrorAction SilentlyContinue
Note "node --check: $($jsFiles.Count) file(s), $esmCount checked again as modules"
# 251.1: a browser module with its own node tests (public/*.test.mjs, e.g. the
# photo alignment reader in print-align.js) runs them here; go test never sees them.
$jsTests = @(Get-ChildItem -LiteralPath (Join-Path $wt 'public') -Filter '*.test.mjs' -File | ForEach-Object FullName)
if ($jsTests.Count) {
    Invoke-Native -Exe 'node' -Arguments (@('--test') + $jsTests) | Out-Null
    Note "node --test: $($jsTests.Count) file(s)"
}
# 221.1: a page drawn as an SVG image takes its CSS through svgStyle() in print-pdf.js,
# which escapes it for XML. 0.25.0 shipped a "<style>" inside a CSS comment, the raw
# copy made the image undecodable, and every silent bill print failed. The browser
# smoke run (G10a) is optional, so this check is static and always runs.
$rawSvgCss = @(Get-ChildItem -LiteralPath (Join-Path $wt 'public') -Filter '*.js' -Recurse -File | Where-Object {
        $t = Get-Content -LiteralPath $_.FullName -Raw
        $t -match 'image/svg\+xml' -and $t -match '<style>(\$\{|[''"`]\s*\+)'
    } | ForEach-Object { $_.FullName.Substring($wt.Length + 1) })
$rawSvgCss = @($rawSvgCss | Where-Object { $_ -ne 'public\print-pdf.js' -or (Get-Content -LiteralPath (Join-Path $wt $_) -Raw) -notmatch '(?s)export function svgStyle\(css\) \{\s*return `<style>\$\{String\(css\)\.replace\(/&/g, ''&amp;''\)\.replace\(/</g, ''&lt;''\)\}</style>`' })
if ($rawSvgCss.Count) { Stop-Release "CSS put raw into an SVG image (use svgStyle from print-pdf.js): $($rawSvgCss -join ', ')" }
Note 'SVG image CSS: escaped through svgStyle'
foreach ($j in $goJobs) {
    $j.Proc.WaitForExit()
    $out = @(Get-Content -LiteralPath $j.Log -ErrorAction SilentlyContinue) + @(Get-Content -LiteralPath "$($j.Log).err" -ErrorAction SilentlyContinue)
    Remove-Item -LiteralPath $j.Log, "$($j.Log).err" -ErrorAction SilentlyContinue
    if ($j.Proc.ExitCode -ne 0) { Stop-Release "go $($j.Name) failed:`n$(($out | Select-Object -Last 20) -join "`n")" }
}
Note $(if ($onGitHub) { "go vet clean on $($goPkgs.Count) changed package(s) (365.1); the whole build and vet in the GitHub run" } else { 'go build + go vet clean; test programs compiled' })

# ---------------------------------------------------- G9 data-change scan
Write-Gate 'G9 What this changes in client data'
Invoke-Git @('add', '-A') $wt | Out-Null
$newMigrations = @((Invoke-Git @('diff', '--cached', '--name-only', '--diff-filter=A', 'HEAD', '--', 'db/') $wt) | Where-Object { $_ -like '*.sql' } | ForEach-Object { Join-Path $wt $_ })
$goDiff = Invoke-Git @('diff', '--cached', 'HEAD', '--', '*.go') $wt
$findings = Get-DataChangeFindings -MigrationFiles $newMigrations -AddedGoLines @(Get-AddedGoLines $goDiff)
$state.findings = @($findings | ForEach-Object { "[$($_.Kind)] $($_.File):$($_.Line) $($_.Text)" })
Format-Findings $findings | ForEach-Object { Note $_ }
Note "$($newMigrations.Count) new migration(s); the Deploy click asks before running any [client data] / [DESTRUCTIVE] change"
# G9b (2026-10-26): a deploy/ script this release changes reaches the server only if
# deploy/deploy.ps1 ships it - 0.15.0 changed restore_drill.sh and the server kept the August copy.
$deployChanged = @((Invoke-Git @('diff', '--cached', '--name-only', 'HEAD', '--', 'deploy/') $wt) | Where-Object { $_ -match '^deploy/[^/]+\.(sh|service)$' })
if ($deployChanged.Count) {
    $shipper = Get-Content -LiteralPath (Join-Path $wt 'deploy/deploy.ps1') -Raw
    foreach ($f in $deployChanged) {
        $name = Split-Path $f -Leaf
        if ($shipper -notmatch [regex]::Escape($name)) { Note "deploy/$name changed but deploy/deploy.ps1 does not ship it - the server keeps its old copy (add it to deploy.ps1's list, or copy it by hand after the deploy)" }
        else { Note "deploy/$name changed - the deploy ships it" }
    }
}
# G9c (2026-10-31): a new retention / cleanup setting ships Off. 0.20.0 added
# platform.import_file_retention_days at 30, so the hourly sweep deleted import files and
# failed rows on app and minn the day it deployed. A setting this release adds whose key
# names a retention, cleanup, purge or expiry must default to "0" or "" - the client picks
# the value. A reviewed exception says so on its Key line: // G9c-ok: <why>.
$settingsAdded = @((Invoke-Git @('diff', '--cached', '-U0', 'HEAD', '--', 'engines/settings_definitions.go') $wt) | Where-Object { $_ -like '+*' -and $_ -notlike '+++*' } | ForEach-Object { $_.Substring(1) })
$pendingKey = $null; $keyOk = $false
foreach ($l in $settingsAdded) {
    if ($l -match 'Key:\s*"([^"]+)"') { $pendingKey = $Matches[1]; $keyOk = $l -match 'G9c-ok' }
    if ($pendingKey -and $l -match 'Default:\s*"([^"]*)"') {
        $def = $Matches[1]
        if (-not $keyOk -and $pendingKey -match '(?i)retention|cleanup|purge|expir|sweep|delete_after|keep_days' -and $def -notin @('', '0')) {
            Stop-Release "new setting $pendingKey defaults to `"$def`": a retention / cleanup setting ships Off (Default `"0`") so a deploy never starts deleting client data; or mark its Key line // G9c-ok: <why> (G9c)"
        }
        $pendingKey = $null
    }
}

# ------------------------------------------------- G10 fresh database + tests
# Every migration from empty (the shared wholeops_erp hides ordering and
# from-zero bugs), then the suite. Packages share test data, so each test
# process gets its own copy of the migrated database (CREATE DATABASE ...
# TEMPLATE, a file copy) and up to four run side by side: the engines tests in
# three groups, internal/server, then the small packages. One package at a
# time on one database took ~15 minutes (Stage 109.9). Four at a time, not
# more: a test process may open 50 connections and local Postgres allows 100.
# Every release runs the whole suite (a docs change can break server tests).
Write-Gate 'G10 Fresh database, migrations, tests'
$testTimesPath = Join-Path $wt 'release/test-times.json'
function Save-TestTimes([hashtable]$t) {
    # Sorted by name and rounded, so a release's diff of this file stays small.
    $o = [ordered]@{}
    foreach ($k in ($t.Keys | Sort-Object -CaseSensitive)) { $o[$k] = [math]::Round([double]$t[$k], 2) }
    Write-Text $testTimesPath ((($o | ConvertTo-Json) -replace "`r`n", "`n") + "`n")
}
function Get-DbUrl([string]$name) { "postgres://$($cfg.pgUser)@$($cfg.pgHost):$($cfg.pgPort)/$($name)?sslmode=disable" }
if ($onGitHub) {
    # 177.1: the GitHub run migrates an empty database and runs every test of this
    # exact commit. Here the split's times are only brought up to date from the
    # last GitHub run's shards, so its 16 shards stay even.
    $ranCount = 'on GitHub'
    $times = Read-TestTimes $testTimesPath
    Push-Location $repo   # gh finds the GitHub repository from the folder's origin
    try {
        $lastRun = @((& gh run list --workflow release.yml --status completed --limit 1 --json databaseId 2>$null) | ConvertFrom-Json)
        if ($lastRun.Count) {
            $dl = Join-Path $env:TEMP "release_times_$ts"
            & gh run download $lastRun[0].databaseId --pattern 'shard-*' --dir $dl 2>&1 | Out-Null
            $n = 0
            foreach ($f in @(Get-ChildItem -LiteralPath $dl -Recurse -Filter 'times-*.json' -ErrorAction SilentlyContinue)) {
                (Get-Content -LiteralPath $f.FullName -Raw | ConvertFrom-Json).PSObject.Properties | ForEach-Object { $times[$_.Name] = [double]$_.Value; $n++ }
            }
            Remove-Item $dl -Recurse -Force -ErrorAction SilentlyContinue
            if ($n) { Save-TestTimes $times }
            Note "test times: $n taken from GitHub run $($lastRun[0].databaseId)"
        }
    } catch { Note "WARNING test times: not refreshed from GitHub ($($_.Exception.Message))" }
    finally { Pop-Location }
    # 335.1: the guard tests also run here, before the push, on an empty database
    # migrated like GitHub's. GitHub cancels its run on the first failure, so two
    # broken guards cost two ~45-minute rounds (ask 333 lost 90 minutes that way);
    # here both show in one ~5-minute pass and nothing is pushed.
    $guardExe = Join-Path $env:TEMP "release_erp_server_$ts.exe"
    Invoke-Native -Exe $cfg.psql -Arguments ($pgArgs + "CREATE DATABASE $scratchDb") | Out-Null
    try {
        Invoke-Native -Exe $go -Arguments @('build', '-o', $guardExe, './cmd/server') -WorkDir $wt | Out-Null
        $env:DATABASE_URL = Get-DbUrl $scratchDb; $env:TEST_DATABASE_URL = $env:DATABASE_URL
        $mig = Invoke-Native -Exe $guardExe -Arguments @('-migrate') -WorkDir $env:TEMP -AllowFail
        if ($LASTEXITCODE -ne 0) { Stop-Release "migrate from empty failed:`n$(($mig | Select-Object -Last 15) -join "`n")" }
        # 365.6: GitHub's "other packages" job runs here first: every package with tests
        # outside engines and internal/server (about 20 s of tests). 0.34.0's first GitHub
        # round failed on cmd/gendocs, which no laptop gate ran.
        $otherPkgs = @((Invoke-Native -Exe $go -Arguments @('list', '-f', '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}', './...') -WorkDir $wt) | Where-Object { $_ -and $_ -notin @('wholeops_erp/engines', 'wholeops_erp/internal/server') })
        $sw = [Diagnostics.Stopwatch]::StartNew()
        $otherOut = Invoke-Native -Exe $go -Arguments (@('test', '-p', '1', '-count=1', '-timeout', '20m') + $otherPkgs) -WorkDir $wt -AllowFail
        if ($LASTEXITCODE -ne 0) { Stop-Release "tests outside engines and internal/server failed (GitHub's other-packages job, 365.6):`n$((@($otherOut | Where-Object { $_ -match '^(\s*--- FAIL|FAIL|panic:|\s+\S+_test\.go:\d+:|\S+\.go:\d+:\d+:)' }) | Select-Object -First 30) -join "`n") - fix and click Release again; nothing was pushed" }
        Note "tests outside engines and internal/server: $($otherPkgs.Count) package(s) passed in $([int]$sw.Elapsed.TotalSeconds)s (GitHub's other-packages job, 365.6)"
        # 365.2: every Test in a changed _test.go file, and the tests GitHub failed last
        # (release/board/github-failures.txt, written by the Deploy click's watch, 365.3).
        $also = @{}
        # 489.5: a test file whose only change is import lines has no changed test; G8's
        # build and vet compile it. Ask 480 renamed the module in every file, so 2,693 tests
        # counted as changed and G10 ran almost the whole suite here, over an hour (GitHub's
        # shards take about 15 minutes). One diff for all of them; a new (untracked) file is
        # not in it and still counts.
        $importOnly = [System.Collections.Generic.HashSet[string]]::new()
        $cur = $null; $onlyImports = $false
        foreach ($l in @(& git -C $wt diff -U0 HEAD -- '*_test.go' 2>$null)) {
            if ($l -match '^diff --git a/(.+) b/') { if ($cur -and $onlyImports) { [void]$importOnly.Add($cur) }; $cur = $Matches[1]; $onlyImports = $true; continue }
            if ($l -match '^(\+\+\+|---) ' -or $l -notmatch '^[+-]') { continue }
            if ($l -notmatch '^[+-]\s*(import\s+)?(\w+\s+)?"[\w./-]+"\s*$') { $onlyImports = $false }
        }
        if ($cur -and $onlyImports) { [void]$importOnly.Add($cur) }
        $importOnlyN = 0
        foreach ($f in @($goChanged | Where-Object { $_ -like '*_test.go' })) {
            if ($importOnly.Contains(($f -replace '\\', '/'))) { $importOnlyN++; continue }
            $pkg = (Split-Path $f -Parent) -replace '\\', '/'
            foreach ($m in [regex]::Matches([IO.File]::ReadAllText((Join-Path $wt $f)), '(?m)^func (Test\w+)\(t \*testing\.T\)')) { if (-not $also[$pkg]) { $also[$pkg] = [System.Collections.Generic.List[string]]::new() }; $also[$pkg].Add($m.Groups[1].Value) }
        }
        $ghFail = Join-Path $repo 'release/board/github-failures.txt'
        $ghCount = 0
        if (Test-Path -LiteralPath $ghFail) {
            foreach ($l in Get-Content -LiteralPath $ghFail) {
                if (($l -replace '#.*$', '').Trim() -match '^([\w./-]+)\s+(Test\w+)$') {
                    $gp, $gt = $Matches[1], $Matches[2]
                    # GitHub's shards name a package by its last folder ("server"): find its folder.
                    if (-not (Test-Path -LiteralPath (Join-Path $wt $gp)) -and (Test-Path -LiteralPath (Join-Path $wt "internal/$gp"))) { $gp = "internal/$gp" }
                    if (-not $also[$gp]) { $also[$gp] = [System.Collections.Generic.List[string]]::new() }; $also[$gp].Add($gt); $ghCount++
                }
            }
        }
        # 365.6: and every engines and internal/server test GitHub last timed at half a
        # second or less (release/test-times.json): mostly the tests that read the code,
        # registers and guides, which an edit somewhere else breaks. 0.34.0's GitHub round
        # failed on three of them (4937, 373, 139) after a ~25-minute click.
        $fastN = 0
        foreach ($pkg in 'engines', 'internal/server') {
            $have = [System.Collections.Generic.HashSet[string]]::new()
            foreach ($f in @(Get-ChildItem -LiteralPath (Join-Path $wt $pkg) -Filter '*_test.go' -File)) {
                foreach ($m in [regex]::Matches([IO.File]::ReadAllText($f.FullName), '(?m)^func (Test\w+)\(t \*testing\.T\)')) { [void]$have.Add($m.Groups[1].Value) }
            }
            foreach ($k in @($times.Keys)) {
                if ($times[$k] -le 0.5 -and $have.Contains($k)) { if (-not $also[$pkg]) { $also[$pkg] = [System.Collections.Generic.List[string]]::new() }; $also[$pkg].Add($k); $fastN++ }
            }
        }
        $alsoN = 0; foreach ($k in @($also.Keys)) { $also[$k] = @($also[$k] | Select-Object -Unique); $alsoN += $also[$k].Count }
        Note "before the push: the guard tests + $alsoN more: changed, last failed on GitHub ($ghCount) or fast ($fastN at 0.5 s or less on GitHub); $importOnlyN test file(s) changed only in imports left out (489.5)"
        $guardOut = @(& (Join-Path $PSScriptRoot 'Invoke-GuardTests.ps1') -Root $wt -Go $go -Also $also)
        if ($LASTEXITCODE -ne 0) { Stop-Release "$(($guardOut | Select-Object -Last 1) -join '') - fix and click Release again; nothing was pushed" }
        Note "$(($guardOut | Select-Object -Last 1) -join '') (on this laptop, before the push)"
    } finally {
        Remove-Item Env:\DATABASE_URL, Env:\TEST_DATABASE_URL -ErrorAction SilentlyContinue
        Remove-Item $guardExe -ErrorAction SilentlyContinue
        Invoke-Native -Exe $cfg.psql -Arguments ($pgArgs + "DROP DATABASE IF EXISTS $scratchDb") -AllowFail | Out-Null
    }
    Note 'tests: on GitHub after the push - migrate from empty and the whole suite on this exact commit; main moves only when every job passes'
} else {
Invoke-Native -Exe $cfg.psql -Arguments ($pgArgs + "CREATE DATABASE $scratchDb") | Out-Null
$serverExe = Join-Path $env:TEMP "release_erp_server_$ts.exe"
Invoke-Native -Exe $go -Arguments @('build', '-o', $serverExe, './cmd/server') -WorkDir $wt | Out-Null
$copies = [System.Collections.Generic.List[string]]::new()   # $testExes was compiled in G8
$logDir = Join-Path $env:TEMP "release_tests_$ts"
New-Item -ItemType Directory -Force -Path $logDir | Out-Null
$savedPath = $env:PATH
# `go test` puts Go's own bin first on PATH for tests that run go; the compiled
# test binaries below are started directly, so do the same.
$env:PATH = "$goDir;$env:PATH"
try {
    $env:DATABASE_URL = Get-DbUrl $scratchDb; $env:TEST_DATABASE_URL = $env:DATABASE_URL
    $mig = Invoke-Native -Exe $serverExe -Arguments @('-migrate') -WorkDir $env:TEMP -AllowFail
    if ($LASTEXITCODE -ne 0) { Stop-Release "migrate from empty failed:`n$(($mig | Select-Object -Last 15) -join "`n")" }
    if ($mig | Where-Object { $_ -match '\[sync-warn\]' }) { Stop-Release "migrate printed [sync-warn]:`n$(($mig | Where-Object { $_ -match 'sync-warn' }) -join "`n")" }
    Note (($mig | Where-Object { $_ -match '^Applied' }) -join ' ')

    # 177.7: the guard tests (release\guard-tests.txt) first, on their own copy of
    # the database: a missed registration stops the release here, in about a
    # minute, not when the last job ends (ask 174 found nine of them last).
    $guardDb = "$($scratchDb)_guards"
    Invoke-Native -Exe $cfg.psql -Arguments ($pgArgs + "CREATE DATABASE $guardDb TEMPLATE $scratchDb") | Out-Null
    $copies.Add($guardDb)
    $env:DATABASE_URL = Get-DbUrl $guardDb; $env:TEST_DATABASE_URL = $env:DATABASE_URL
    $guardOut = @(& (Join-Path $PSScriptRoot 'Invoke-GuardTests.ps1') -Root $wt -Go $go -Exes @{ 'engines' = $testExes[0]; 'internal/server' = $testExes[1] })
    if ($LASTEXITCODE -ne 0) { Stop-Release (($guardOut | Select-Object -Last 1) -join '') }
    Note (($guardOut | Select-Object -Last 1) -join '')

    # The jobs.
    $pkgs = @((Invoke-Native -Exe $go -Arguments @('list', '-f', '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}', './...') -WorkDir $wt) | Where-Object { $_ })
    $jobs = [System.Collections.Generic.List[object]]::new()
    $times = @{}
    function New-TestJob($name, $kind, $pkg, $exe, $dir, $run, $pkgList) {
        [pscustomobject]@{ Name = $name; Kind = $kind; Pkg = $pkg; Exe = $exe; Dir = $dir; Run = $run; Pkgs = $pkgList; Db = ''; Out = ''; Proc = $null; Code = $null; Expect = @() }
    }
    # Always the whole suite, docs-only or not: server tests check the help
    # links into KB articles, so a docs change can break them.
    if ($true) {
        $engDir = Join-Path $wt 'engines'
        # Tests, examples and fuzz seeds - everything `go test` runs (benchmarks it skips).
        $names = @((Invoke-Native -Exe $testExes[0] -Arguments @('-test.list', '.*') -WorkDir $engDir) | Where-Object { $_ -match '^(Test|Example|Fuzz)\w*$' } | Sort-Object)
        # Three groups of equal running time (Split-TestsByTime in ReleaseCommon.ps1,
        # the same split the GitHub shards make), from each test's time in the last
        # run: release\test-times.json, committed with each release.
        $times = Read-TestTimes $testTimesPath
        $groups = 3
        $split = Split-TestsByTime -Names $names -Times $times -Groups $groups
        $bucket = $split.Buckets; $load = $split.Load
        for ($g = 0; $g -lt $groups; $g++) {
            $jobs.Add((New-TestJob "engines$($g + 1)" 'exe' 'wholeops_erp/engines' $testExes[0] $engDir "^($($bucket[$g] -join '|'))$" @()))
            $jobs[$jobs.Count - 1].Expect = @($bucket[$g])
        }
        Note ("engines groups by last run's times: {0}" -f (($load | ForEach-Object { '{0:n0}s' -f $_ }) -join ' / '))
        $srvDir = Join-Path $wt 'internal/server'
        $srvNames = @((Invoke-Native -Exe $testExes[1] -Arguments @('-test.list', '.*') -WorkDir $srvDir) | Where-Object { $_ -match '^(Test|Example|Fuzz)\w*$' })
        $jobs.Add((New-TestJob 'server' 'exe' 'wholeops_erp/internal/server' $testExes[1] $srvDir "^($($srvNames -join '|'))$" @()))
        $jobs[$jobs.Count - 1].Expect = $srvNames
        $jobs.Add((New-TestJob 'small' 'go' '' $go $wt '' @($pkgs | Where-Object { $_ -notin @('wholeops_erp/engines', 'wholeops_erp/internal/server') })))
    }

    # Run them all at once, each on its own database copy: four database-heavy
    # jobs (a test process may open 50 connections; local Postgres allows 100)
    # plus the small packages, which barely touch the database.
    $queue = [System.Collections.Generic.Queue[object]]::new($jobs)
    $running = [System.Collections.Generic.List[object]]::new()
    $clock = [Diagnostics.Stopwatch]::StartNew()
    Write-Host "   $($jobs.Count) test job(s) side by side..."
    while ($queue.Count -or $running.Count) {
        while ($queue.Count -and $running.Count -lt 5) {
            $j = $queue.Dequeue()
            $j.Db = "$($scratchDb)_$($j.Name)"
            Invoke-Native -Exe $cfg.psql -Arguments ($pgArgs + "CREATE DATABASE $($j.Db) TEMPLATE $scratchDb") | Out-Null
            $copies.Add($j.Db)
            $env:DATABASE_URL = Get-DbUrl $j.Db; $env:TEST_DATABASE_URL = $env:DATABASE_URL
            $j.Out = Join-Path $logDir "$($j.Name).log"
            # -test.v on the engines groups records each test's time for the next split.
            $a = if ($j.Kind -eq 'exe') { @('-test.count=1', "-test.timeout=$($cfg.testTimeout)") + $(if ($j.Run) { @('-test.v', '-test.run', $j.Run) } else { @() }) }
                 else { @('test') + $j.Pkgs + @('-p', '1', '-count=1', '-timeout', $cfg.testTimeout) }
            $j.Proc = Start-Process -FilePath $j.Exe -ArgumentList $a -WorkingDirectory $j.Dir -RedirectStandardOutput $j.Out -RedirectStandardError "$($j.Out).err" -NoNewWindow -PassThru
            $null = $j.Proc.Handle   # keeps the exit code readable after the process ends
            $running.Add($j)
        }
        Start-Sleep -Milliseconds 500
        foreach ($j in @($running | Where-Object { $_.Proc.HasExited })) {
            $j.Proc.WaitForExit(); $j.Code = $j.Proc.ExitCode; $running.Remove($j) | Out-Null
            Write-Host ("   {0,-9} {1} at {2:mm\:ss}" -f $j.Name, $(if ($j.Code -eq 0) { 'ok' } else { "FAILED ($($j.Code))" }), $clock.Elapsed)
        }
    }
    # Each engines test's time, kept for the next run's split.
    $newTimes = @{} + $times
    foreach ($j in $jobs | Where-Object { $_.Run }) {
        foreach ($l in Get-Content -LiteralPath $j.Out) { if ($l -match '^--- (PASS|FAIL|SKIP): (Test\w+) \(([\d.]+)s\)') { $newTimes[$Matches[2]] = [double]$Matches[3] } }
    }
    if ($newTimes.Count) { Save-TestTimes $newTimes }
    $testLog = Join-Path $reportDir "release-$ts-tests.log"
    $all = foreach ($j in $jobs) { "===== $($j.Name)"; Get-Content -LiteralPath $j.Out; Get-Content -LiteralPath "$($j.Out).err" -ErrorAction SilentlyContinue }
    $all | Set-Content -LiteralPath $testLog -Encoding utf8

    # Which tests failed; a failure that passes on rerun (alone, on the same copy) is flaky.
    $failed = [System.Collections.Generic.List[object]]::new()
    foreach ($j in $jobs | Where-Object { $_.Code -ne 0 }) {
        $lines = @(Get-Content -LiteralPath $j.Out) + @(Get-Content -LiteralPath "$($j.Out).err" -ErrorAction SilentlyContinue)
        if ($lines | Where-Object { $_ -match '\[build failed\]|^panic:|setup failed' }) { Stop-Release "test job $($j.Name) did not build or panicked - see $testLog" }
        $pending = @(); $found = 0
        foreach ($l in $lines) {
            if ($l -match '^\s*--- FAIL: (\w+)') { $pending += $Matches[1] }
            elseif ($j.Kind -eq 'go' -and $l -match '^(FAIL|ok)\s+(wholeops_erp/\S+)') { foreach ($t in $pending | Select-Object -Unique) { $failed.Add([pscustomobject]@{ Job = $j; Pkg = $Matches[2]; Test = $t }); $found++ }; $pending = @() }
        }
        if ($j.Kind -eq 'exe') { foreach ($t in $pending | Select-Object -Unique) { $failed.Add([pscustomobject]@{ Job = $j; Pkg = $j.Pkg; Test = $t }); $found++ } }
        if (-not $found) { Stop-Release "test job $($j.Name) failed without a named test - see $testLog" }
    }
    $still = @()
    foreach ($f in $failed) {
        $env:DATABASE_URL = Get-DbUrl $f.Job.Db; $env:TEST_DATABASE_URL = $env:DATABASE_URL
        $passed = $false
        for ($r = 1; $r -le [int]$cfg.flakyReruns -and -not $passed; $r++) {
            if ($f.Job.Kind -eq 'exe') { Invoke-Native -Exe $f.Job.Exe -Arguments @('-test.run', "^$($f.Test)$", '-test.count=1') -WorkDir $f.Job.Dir -AllowFail | Out-Null }
            else { Invoke-Native -Exe $go -Arguments @('test', $f.Pkg, '-run', "^$($f.Test)$", '-count=1') -WorkDir $wt -AllowFail | Out-Null }
            $passed = ($LASTEXITCODE -eq 0)
        }
        if ($passed) { $state.flaky += "$($f.Pkg) $($f.Test)"; Note "flaky (failed once, passed on rerun): $($f.Test)" } else { $still += "$($f.Pkg) $($f.Test)" }
    }
    if ($still.Count) { Stop-Release "tests fail: $($still -join ', ') - see $testLog" }
    # More than a few flaky tests is a pattern, not luck - stop rather than ship it.
    if ($state.flaky.Count -gt 3) { Stop-Release "$($state.flaky.Count) tests failed and then passed on rerun ($($state.flaky -join ', ')) - too many to call flaky; see $testLog" }
    # Every test ran: each group must report a result for every test it was
    # given (splitting the suite must never drop one silently).
    foreach ($j in $jobs | Where-Object { $_.Expect.Count }) {
        $seen = @{}
        foreach ($l in Get-Content -LiteralPath $j.Out) { if ($l -match '^--- (PASS|FAIL|SKIP): (\w+) \(') { $seen[$Matches[2]] = $true } }
        $missing = @($j.Expect | Where-Object { -not $seen.ContainsKey($_) })
        if ($missing.Count) { Stop-Release "test job $($j.Name) never reported $($missing.Count) of its $($j.Expect.Count) tests ($(($missing | Select-Object -First 5) -join ', ')) - see $testLog" }
    }
    $ranCount = ($jobs | ForEach-Object { $_.Expect.Count } | Measure-Object -Sum).Sum
    Note "all $ranCount engines + server tests, examples and fuzz seeds reported a result"
    Note ("tests green: {0} in {1:mm\:ss} ({2})" -f (($jobs | ForEach-Object Name) -join ', '), $clock.Elapsed, 'engines in 3 groups, each job on its own database copy')
} finally {
    $env:PATH = $savedPath
    Remove-Item Env:\DATABASE_URL, Env:\TEST_DATABASE_URL -ErrorAction SilentlyContinue
    Remove-Item $serverExe -ErrorAction SilentlyContinue
    foreach ($e in $testExes) { Remove-Item $e -ErrorAction SilentlyContinue }
    Remove-Item $logDir -Recurse -Force -ErrorAction SilentlyContinue
}
foreach ($db in @($copies) + $scratchDb) { Invoke-Native -Exe $cfg.psql -Arguments ($pgArgs + "DROP DATABASE IF EXISTS $db") -AllowFail | Out-Null }
}   # end of the -LocalTests G10

# ------------------------------------------------------- G10a browser smoke run
# 158.4: the snapshot's own server and screens in a real browser, through Guide (the bug
# inspector, outside the repo - config.json "guide"): admin and cashier1 signed in, the POS
# screen, one sale end to end (PO -> GRN -> sale -> same-day return, numbers read back) and
# the Sales Register showing that bill. The tests prove the rules; this proves the app opens
# and sells. Its migrations also run over a copy of the dev data (wholeops_erp_smoke, cloned
# once and reused), where G10 only migrates an empty database. Stops on an uncaught browser
# error, a failed request or 5xx, a step that could not be done, a PANIC row, or a setup
# failure of the release's own (migrate, server start); a number that differs between two
# places and the server's other error rows are warnings. Skipped, with a note, when Guide,
# Node, Playwright or Edge is not on this machine.
Write-Gate 'G10a Browser smoke run'
$guidePs1 = if ($cfg.PSObject.Properties['guide']) { [Environment]::ExpandEnvironmentVariables([string]$cfg.guide) } else { '' }
$smokeResult = 'not run'
if ($onGitHub) {
    # 177.2: the smoke run needs this laptop's Guide, Edge and dev data and takes minutes;
    # the click no longer waits for it. Run it on its own with -LocalTests when wanted.
    $smokeResult = 'not run (tests on GitHub)'
    Note 'smoke: not run - the tests run on GitHub (-LocalTests runs it here)'
} elseif (-not $guidePs1 -or -not (Test-Path -LiteralPath $guidePs1)) {
    Note "WARNING smoke: SKIPPED - Guide is not at '$guidePs1' on this machine"
} else {
    # The snapshot's tree before and after: G11 commits whatever is in it, so nothing may be left behind.
    Invoke-Git @('add', '-A') $wt | Out-Null; $treeBefore = (Invoke-Git @('write-tree') $wt)[0]
    $smokePath = $env:PATH; $env:PATH = "$goDir;$env:PATH"   # Guide builds with the go on PATH: the release's own
    try {
        $smokeOut = Invoke-Native -Exe 'pwsh' -Arguments @('-NoProfile', '-File', $guidePs1, '-Suite', 'smoke', '-Roles', 'admin,cashier1',
            '-WorkingTree', '-Repo', $wt, '-Db', 'wholeops_erp_smoke', '-BinSuffix', 'release', '-PgPort', [string]$cfg.pgPort) -AllowFail
        $smokeCode = $LASTEXITCODE
    } finally { $env:PATH = $smokePath }
    Invoke-Git @('add', '-A') $wt | Out-Null; $treeAfter = (Invoke-Git @('write-tree') $wt)[0]
    if ($treeAfter -ne $treeBefore) {
        $stray = Invoke-Git @('diff', '--name-only', $treeBefore, $treeAfter) $wt   # an array already: Invoke-Native returns one
        Stop-Release "the smoke run wrote into the release snapshot, so it would ship: $(($stray | Select-Object -First 8) -join ', ')"
    }
    $setup = @($smokeOut | Where-Object { $_ -match 'SETUP FAILED: (.+)$' } | ForEach-Object { $_ -replace '^.*SETUP FAILED: ', '' })
    $runDir = ''
    foreach ($l in $smokeOut) { if ($l -match '^\[guide\] report: (.+)\\report\.html$') { $runDir = $Matches[1] } }
    if ($setup.Count -and $setup[0] -match 'node is not on PATH|Playwright is not installed|is not installed|no free port') {
        Note "WARNING smoke: SKIPPED - $($setup[0])"
    } elseif ($setup.Count -or -not $runDir -or -not (Test-Path -LiteralPath (Join-Path $runDir 'findings.json'))) {
        Stop-Release "the smoke run could not start (exit $smokeCode):`n$(($smokeOut | Select-Object -Last 15) -join "`n")"
    } else {
        $found = @((Get-Content -LiteralPath (Join-Path $runDir 'findings.json') -Raw | ConvertFrom-Json).findings)
        $rows = @(); try { $rows = @(Get-Content -LiteralPath (Join-Path $runDir 'server-errors.json') -Raw | ConvertFrom-Json) } catch { }
        $stops = @($found | Where-Object { $_.severity -eq 'high' -and $_.kind -ne 'numbers' } | ForEach-Object { "$($_.role) | $($_.step) | $($_.kind): $($_.message)" })
        $stops += @($rows | Where-Object { $_.severity -eq 'PANIC' } | ForEach-Object { "server PANIC: $($_.module_source): $($_.error_message)" })
        $warns = @($found | Where-Object { $_.kind -eq 'numbers' -or $_.severity -eq 'medium' } | ForEach-Object { "$($_.step) | $($_.kind): $($_.message)" })
        $warns += @($rows | Where-Object { $_.severity -ne 'PANIC' } | ForEach-Object { "server $($_.severity): $($_.module_source): $($_.error_message)" })
        $report.Add(''); $report.Add("Browser smoke run (G10a) - Guide report: $runDir\report.html")
        ($stops + $warns) | Select-Object -First 40 | ForEach-Object { $report.Add("    $_") }
        if ($stops.Count) { Stop-Release "the browser smoke run found $($stops.Count) problem(s):`n$(($stops | Select-Object -First 10) -join "`n")`nReport: $runDir\report.html" }
        $smokeResult = "pass ($($warns.Count) warning(s))"
        Note "smoke: signed in, POS screen, one sale and the Sales Register - $($warns.Count) warning(s); Guide report $runDir\report.html"
    }
}

# ------------------------------------------------ G10b release-candidate gate
# Stage 47.17.3 / 49.17.2: one evidence record for this exact candidate (base commit +
# tree, migrations with checksums, SBOM, config contract, surface diff, the results
# G8/G10 just produced, the exceptions register, run evidence). cmd/releasegate holds
# the rules; release\gate-policy.json says which of them only warn. Written to %TEMP% and
# copied in (Controlled Folder Access), kept in reports\ with the release report.
Write-Gate 'G10b Release-candidate gate'
Invoke-Git @('add', '-A') $wt | Out-Null
$rcTree = (Invoke-Git @('write-tree') $wt)[0]
$rcOut = Join-Path $env:TEMP "release_rc_$ts"
$impactFile = Join-Path $env:TEMP "release_impact_$ts.txt"
$rcResults = if ($onGitHub) {
    # 177.2: build, vet and tests run on GitHub after the push; main moves only when they pass there.
    # 47.9.4 / 47.17.2 (ask 241): release.yml's evidence job runs the browser budgets and the
    # journeys on the candidate and judges them; promote needs it. The record says deferred.
    @('-result', 'build=github (release.yml, before main moves)', '-result', 'vet=github (release.yml, before main moves)', '-result', 'tests=github (release.yml: every package, 16 shards)', '-result', "smoke=$smokeResult", '-github-kinds', 'browser_budget,journey')
} else {
    @('-result', 'build=pass', '-result', 'vet=pass', '-result', "tests=pass ($ranCount engines+server tests, $($state.flaky.Count) flaky)", '-result', "smoke=$smokeResult")
}
$rcArgs = @('run', './cmd/releasegate', 'check', '-root', '.', '-base', $startHead, '-tree', $rcTree, '-out', $rcOut) + $rcResults
if (Test-Path -LiteralPath $impactFile) { $rcArgs += @('-impact-file', $impactFile) }
$rcOutLines = Invoke-Native -Exe $go -Arguments $rcArgs -WorkDir $wt -AllowFail
$rcCode = $LASTEXITCODE
$report.Add(''); $report.Add('Release-candidate gate (G10b):'); $rcOutLines | ForEach-Object { $report.Add("    $_") }
if (Test-Path -LiteralPath $rcOut) { Get-ChildItem -LiteralPath $rcOut | ForEach-Object { Copy-Item -LiteralPath $_.FullName -Destination $reportDir -Force } }
Remove-Item $impactFile, $rcOut -Recurse -ErrorAction SilentlyContinue
$rcWarn = @($rcOutLines | Where-Object { $_ -match '^(WARN|NOT-RUN)\s' }).Count
if ($rcCode -ne 0) { Stop-Release "release-candidate gate failed:`n$(($rcOutLines | Where-Object { $_ -match '^FAIL' }) -join "`n")`nRecord: $reportDir" }
Note "release-candidate record written to reports\ ($rcWarn warning/not-run - see the report; docs/operations/release-candidate-gate.md)"

if ($DryRun -and $script:dryStops.Count) {
    # 440.1: the document stops noted on the way, now that the build and tests have run too.
    Stop-Release "the dry run reached the end, but the release would stop on $($script:dryStops.Count) gate(s):`n$($script:dryStops -join "`n")"
}
if ($DryRun) {
    $owed = @($script:ownerReasons).Count
    $state.status = if ($owed) { 'dry-run passed but G6' } else { 'dry-run passed' }
    $files = Invoke-Git @('diff', '--cached', '--name-status', '--no-renames', 'HEAD') $wt
    $report.Add(''); $report.Add('Would commit:'); $files | ForEach-Object { $report.Add("    $_") }
    Save-DryRunRecord $(if ($owed) { "passed every gate but G6 ($owed owner reason(s))" } else { 'passed every gate' })
    Save-Report
    Write-Host ''
    if ($owed) {
        # 428.3: green except the owner's reasons - the release stops at G6 until they are in.
        Write-Host "DRY RUN PASSED every gate but G6: $owed security reason(s) wait for the owner ($($script:ackNeeded)). The release stops at G6 until release\security-ack.txt has them. $($files.Count) file(s) would ship." -ForegroundColor Yellow
    } else {
        Write-Host "DRY RUN PASSED - every gate green; nothing committed. $($files.Count) file(s) would ship." -ForegroundColor Green
    }
    Write-Host "Worktree: $wt"
    Write-Host "Report:   $reportPath"
    $said = if ($owed) { "passed every gate but G6: $owed security reason(s) needed from the owner before the cut-off" } else { 'passed: every gate green' }
    Send-PhoneNotice "ERP release $releaseVersion dry run $said, $($files.Count) file(s) would ship" | Out-Null
    exit 0
}

# --------------------------------------------------------------- G11 commit
# Through the shared index, and only if the tree has not moved since the
# snapshot - another session's newer edit must never be overwritten.
Write-Gate 'G11 Commit'
Invoke-Git @('add', '-A') $wt | Out-Null
$tree = (Invoke-Git @('write-tree') $wt)[0]
$headTree = (Invoke-Git @('rev-parse', 'HEAD^{tree}') $wt)[0]
if ((Invoke-Git @('rev-parse', 'HEAD'))[0] -ne $startHead) { Stop-Release 'HEAD moved during the release (another session committed) - run Release again' }
if ((Invoke-Git @('diff', '--cached', '--name-only')) | Where-Object { $_ }) { Stop-Release 'the shared index gained staged files during the release - run Release again' }
$moved = @($snapHash.Keys | Where-Object { (Get-ContentHash (Join-Path $repo $_)) -ne $snapHash[$_] })
# 351.9: an edit made after the snapshot no longer stops the release. The commit takes
# the tested blobs, G12 syncs back only files nobody touched since the snapshot, and
# Deploy builds from a clean worktree of the commit, so the newer edit is never lost or
# shipped untested: it stays in the tree for the next release. 0.34.0 lost a 30-minute
# click here to three tracker and script edits made after its snapshot.
if ($moved.Count) { Note "$($moved.Count) file(s) changed in the tree after the snapshot: this commit ships the tested copy, the newer edits stay in the tree for the next release: $(($moved | Select-Object -First 8) -join ', ')$(if ($moved.Count -gt 8) { ', ...' })" }
$newCommit = $startHead
if ($tree -ne $headTree) {
    # The tested blobs go into the shared index as arguments, not through a
    # PowerShell pipe: piping text into git re-encodes it ("malformed index
    # info", found by the sandbox run on 2026-10-19).
    $ns = Invoke-Git @('diff', '--cached', '--no-renames', '--name-status', 'HEAD') $wt
    $adds = [System.Collections.Generic.List[object]]::new(); $dels = [System.Collections.Generic.List[string]]::new()
    foreach ($l in $ns) {
        $st, $p = $l -split "`t", 2
        if ($st -eq 'D') { $dels.Add($p); continue }
        $meta = ((Invoke-Git @('ls-files', '-s', '--', $p) $wt)[0] -split "`t", 2)[0] -split ' '
        $adds.Add(@($meta[0], $meta[1], $p))
    }
    try {
        for ($i = 0; $i -lt $adds.Count; $i += 40) {
            $a = @('-C', $repo, 'update-index', '--add')
            foreach ($e in $adds[$i..([Math]::Min($i + 39, $adds.Count - 1))]) { $a += @('--cacheinfo', $e[0], $e[1], $e[2]) }
            Invoke-Native -Exe 'git' -Arguments $a | Out-Null
        }
        for ($i = 0; $i -lt $dels.Count; $i += 40) {
            Invoke-Native -Exe 'git' -Arguments (@('-C', $repo, 'update-index', '--force-remove', '--') + $dels[$i..([Math]::Min($i + 39, $dels.Count - 1))]) | Out-Null
        }
    } catch { Invoke-Git @('reset', '-q') | Out-Null; Stop-Release "git update-index refused the release entries; index reset, nothing committed: $($_.Exception.Message)" }
    $sharedTree = (Invoke-Git @('write-tree'))[0]
    if ($sharedTree -ne $tree) { Invoke-Git @('reset', '-q') | Out-Null; Stop-Release 'the staged tree did not match the tested tree; index reset, nothing committed' }

    # Message: the ledger sections this release adds, else the new asks in the checklist.
    # Since 2026-11-10 the checklist is arranged by module: a new ask adds a run header
    # (> **User, <date>: "<words>"**) to its Asks log instead of a "## Stage" heading.
    # 450.3 (0.38.0 named asks 446-448 as shipped; G0 had held their files at the cut-off):
    # a section whose ask G0 held is listed last, marked held, since the ledger always ships.
    $heldAsks = @($state['busyAsks'] | Where-Object { $_ })
    $shipT = [System.Collections.Generic.List[string]]::new(); $heldT = [System.Collections.Generic.List[string]]::new()
    foreach ($h in @((Invoke-Git @('diff', '--cached', 'HEAD', '--', 'docs/project_ledger.md') $wt) | Where-Object { $_ -match '^\+## \d+\. ' })) {
        $t = ($h -replace '^\+## \d+\.\s*', '') -replace '\s*\(\d{4}-.*$', ''
        $nums = @()
        if ($h -match '\(\d{4}-\d{2}-\d{2}\b[^)]*?\basks? (\d+)(?:-(\d+))?') {
            $lo = [int]$Matches[1]; $hi = if ($Matches[2]) { [int]$Matches[2] } else { $lo }
            if ($hi -ge $lo -and $hi - $lo -lt 50) { $nums = @($lo..$hi | ForEach-Object { "$_" }) }
        }
        if ($heldAsks.Count -and @($nums | Where-Object { $_ -in $heldAsks }).Count) { $heldT.Add("$t (held at the cut-off: ships in the next release)") } else { $shipT.Add($t) }
    }
    $titles = @($shipT) + @($heldT)
    if (-not $titles.Count) {
        $titles = @((Invoke-Git @('diff', '--cached', 'HEAD', '--', 'docs/micro_checklist.md') $wt) | ForEach-Object {
            if ($_ -match '^\+> \*\*User, \d{4}-\d{2}-\d{2}: "([^"]+)"') { $w = $Matches[1]; if ($w.Length -gt 80) { $w.Substring(0, 77) + '...' } else { $w } }
            elseif ($_ -match '^\+## Stage ') { ($_ -replace '^\+## ', '') -replace '\s*\(opened.*$', '' }
        } | Select-Object -Unique)
    }
    if (-not $titles.Count) {
        # No new ledger section or stage: name the checklist items this release adds or moves (0.6.0 said only "39 file(s)").
        $ids = @((Invoke-Git @('diff', '--cached', 'HEAD', '--', 'docs/micro_checklist.md') $wt) | ForEach-Object { if ($_ -match '^\+- \[[ x]\] \*\*([0-9][0-9A-Za-z.]*) ') { $Matches[1] } } | Select-Object -Unique)
        if ($ids.Count) { $titles = @('items ' + (($ids | Select-Object -First 12) -join ', ') + $(if ($ids.Count -gt 12) { " (+$($ids.Count - 12) more)" } else { '' })) }
    }
    # feat: / docs: so cmd/releasever counts this commit the way G4b did.
    $subject = if ($titles.Count) { "${releaseKind}: release $releaseVersion - " + (($titles | Select-Object -First 4) -join '; ') } else { "${releaseKind}: release $releaseVersion - $($ns.Count) file(s)" }
    if ($subject.Length -gt 200) { $subject = $subject.Substring(0, 197) + '...' }
    $body = @($subject, '')
    $body += $titles | ForEach-Object { "- $_" }
    $body += ''
    $body += if ($onGitHub) { "Gates passed (release/scripts/Invoke-Release.ps1): snapshot, LF, gofmt, cache versions, compliance reviews, catalog spec, attack surface, KB, brain, register, JS, budget. Build, vet, migrate from empty and the full tests run on GitHub (.github/workflows/release.yml) before main moves to this commit." }
              else { "Gates passed (release/scripts/Invoke-Release.ps1): snapshot, LF, gofmt, cache versions, compliance reviews, catalog spec, attack surface, KB, brain, register, build, vet, JS, budget, migrate from empty, full tests." }
    if ($state.flaky.Count) { $body += "Flaky (passed on rerun): $($state.flaky -join ', ')" }
    if ($held.Count) { $body += "Held back: $($held -join ', ')" }
    $msgFile = Join-Path $env:TEMP "release_msg_$ts.txt"
    Write-Text $msgFile (($body -join "`n") + "`n")
    Invoke-Native -Exe 'git' -Arguments @('-C', $repo, 'commit', '-q', '-F', $msgFile) | Out-Null
    $newCommit = (Invoke-Git @('rev-parse', 'HEAD'))[0]
    if ((Invoke-Git @('rev-parse', 'HEAD^{tree}'))[0] -ne $tree) { Stop-Release "committed $newCommit but its tree differs from the tested one - check before pushing" }
    Remove-Item $msgFile -ErrorAction SilentlyContinue
    Note "committed $($newCommit.Substring(0,7)): $subject"
} else { Note 'nothing new to commit (pushing earlier commits)' }
$state.commit = $newCommit; $state.tree = $tree

# ---------------------------------------------- G12 sync regenerated files back
# The shared tree gets the committed version of every file the release changed
# (version bumps, gofmt, regenerated docs) - but only where nobody touched the
# file since the snapshot, and never a held path.
Write-Gate 'G12 Sync the shared tree'
$synced = 0
foreach ($p in (Invoke-Git @('diff', '--name-only', $startHead, $newCommit))) {
    if (-not $p -or (Test-Held $p)) { continue }
    $dst = Join-Path $repo $p; $src = Join-Path $wt $p
    if (-not (Test-Path -LiteralPath $src)) { continue }
    $untouched = if ($snapHash.ContainsKey($p)) { (Get-ContentHash $dst) -eq $snapHash[$p] } else {
        # Still the old HEAD's content? git diff applies git's own line-ending
        # rules (a CRLF checkout, the i/mixed manifests), the way git status does.
        & git -C $repo diff --quiet $startHead -- $p 2>$null
        (-not (Test-Path -LiteralPath $dst)) -or ($LASTEXITCODE -eq 0)
    }
    if ($untouched -and (Get-ContentHash $dst) -ne (Get-ContentHash $src)) {
        New-Item -ItemType Directory -Force -Path (Split-Path $dst -Parent) | Out-Null
        Copy-Item -LiteralPath $src -Destination $dst -Force; $synced++
    }
}
# G12b (2026-10-26): a cache-version bump G4 made in a file the tree keeps its
# own copy of (held, or edited since the snapshot) is carried into that copy,
# that one line only. 0.17.0 bumped VIEW_MODULE_VERSION to 66 in a held app.js
# and the working copy stayed at 65 - its next release would have shipped 65
# again, and browsers would have kept the old screens.
$cacheLines = @(
    @{ File = 'public/app.js'; Re = "const VIEW_MODULE_VERSION = '(\d+)';"; Fmt = "const VIEW_MODULE_VERSION = '{0}';" },
    @{ File = 'public/index.html'; Re = 'app\.js\?v=(\d+)'; Fmt = 'app.js?v={0}' },
    @{ File = 'public/index.html'; Re = '/db\.js\?v=(\d+)'; Fmt = '/db.js?v={0}' },
    @{ File = 'public/index.html'; Re = 'styles\.css\?v=(\d+)'; Fmt = 'styles.css?v={0}' },
    @{ File = 'public/index.html'; Re = 'print-agent\.js\?v=(\d+)'; Fmt = 'print-agent.js?v={0}' },
    @{ File = 'public/index.html'; Re = 'theme-boot\.js\?v=(\d+)'; Fmt = 'theme-boot.js?v={0}' },
    @{ File = 'public/index.html'; Re = 'erp-typeahead\.js\?v=(\d+)'; Fmt = 'erp-typeahead.js?v={0}' },
    # 297.1: the store app's one stamp, in each file that carries it.
    @{ File = 'public/store/index.html'; Re = '\?v=(\d+)'; Fmt = '?v={0}' },
    @{ File = 'public/store/store.js'; Re = '\?v=(\d+)'; Fmt = '?v={0}' },
    @{ File = 'public/store/store-floor.js'; Re = '\?v=(\d+)'; Fmt = '?v={0}' },
    @{ File = 'public/store/sw.js'; Re = '\?v=(\d+)'; Fmt = '?v={0}' },
    @{ File = 'public/store/sw.js'; Re = 'store-app-v(\d+)'; Fmt = 'store-app-v{0}' }
)
foreach ($c in $cacheLines) {
    $dst = Join-Path $repo $c.File; $src = Join-Path $wt $c.File
    if (-not (Test-Path -LiteralPath $dst) -or -not (Test-Path -LiteralPath $src)) { continue }
    $committed = [regex]::Match((Read-Text $src), $c.Re); $mine = [regex]::Match((Read-Text $dst), $c.Re)
    if (-not $committed.Success -or -not $mine.Success) { continue }
    if ([int]$mine.Groups[1].Value -lt [int]$committed.Groups[1].Value) {
        Write-Text $dst ([regex]::Replace((Read-Text $dst), $c.Re, ($c.Fmt -f $committed.Groups[1].Value)))
        Note "$($c.File): $($c.Fmt -f $mine.Groups[1].Value) -> $($c.Fmt -f $committed.Groups[1].Value) carried into the shared tree's own copy"
    }
}
& git -C $repo update-index -q --refresh 2>$null | Out-Null   # drop stat-only "modified" entries
Note "$synced file(s) synced; tree changes left: $((Invoke-Git @('status', '--porcelain')).Where({ $_ }).Count)"

# ---------------------------------------------------------------- G13 push
Write-Gate 'G13 Push'
if ($NoPush) { Note 'not pushed (-NoPush)'; $state.status = 'committed' }
elseif ($onGitHub) {
    # 177.2: push the release commit to candidate/<version>, not main. release.yml tests that
    # exact commit and fast-forwards main to it only when every job passes. Deploy waits for that.
    $candidate = "candidate/$releaseVersion"
    # 265.8: GitHub answered one push with "Internal Server Error" and took the same push
    # a minute later, so a refused push is tried three times before the release stops.
    for ($try = 1; $try -le 3; $try++) {
        $push = Invoke-Native -Exe 'git' -Arguments @('-C', $repo, 'push', 'origin', "$($newCommit):refs/heads/$candidate") -AllowFail
        if ($LASTEXITCODE -eq 0) { break }
        if ($try -lt 3) { Note "push to $candidate refused (try $try of 3), trying again in 30 s"; Start-Sleep -Seconds 30 }
    }
    if ($LASTEXITCODE -ne 0) { $state.status = 'committed'; Stop-Release "push to $candidate failed:`n$(($push | Select-Object -Last 5) -join "`n")" }
    $state.status = 'committed'; $state.tests = 'github'; $state.candidate = $candidate
    Note "pushed to $candidate - GitHub now builds and tests it; main moves when every job passes"
    # The run appears a few seconds after the push.
    $runUrl = ''; $runId = ''
    for ($i = 0; $i -lt 15 -and -not $runId; $i++) {
        Start-Sleep -Seconds 2
        $runs = Invoke-Native -Exe 'gh' -Arguments @('run', 'list', '--workflow', 'release.yml', '--commit', $newCommit, '--limit', '1', '--json', 'databaseId,url') -WorkDir $repo -AllowFail
        if ($LASTEXITCODE -eq 0) { try { $r = @(($runs -join "`n") | ConvertFrom-Json); if ($r.Count) { $runId = [string]$r[0].databaseId; $runUrl = [string]$r[0].url } } catch { } }
    }
    $state.run = $runUrl
    Note $(if ($runUrl) { "GitHub run: $runUrl" } else { 'GitHub run: not listed yet - see the Actions tab' })
    if ($Wait -and $runId) {
        Save-Report
        Write-Host "   waiting for the GitHub run..."
        & gh run watch $runId --exit-status --interval 15 2>&1 | Select-Object -Last 3 | ForEach-Object { Write-Host "   $_" }
        if ($LASTEXITCODE -ne 0) { Stop-Release "the GitHub run failed - main did not move. See $runUrl" }
        & git -C $repo fetch -q origin main 2>$null
        $state.status = 'passed'
        Note 'GitHub run passed; main moved to the release commit'
    }
}
else {
    $push = Invoke-Native -Exe 'git' -Arguments @('-C', $repo, 'push', 'origin', 'main') -AllowFail
    if ($LASTEXITCODE -ne 0) { $state.status = 'committed'; Stop-Release "push failed:`n$(($push | Select-Object -Last 5) -join "`n")" }
    Note (($push | Select-Object -Last 1) -join '')
    $state.status = 'passed'
}
Save-Report
if (-not $KeepWorktree) {
    # 177.5: the exact code map is drawn now, in the background at low priority, from this
    # worktree (the release commit's files). The redraw keeps the graph for the next G7 and
    # removes the worktree; Deploy (D6) brings the map into the shared tree.
    $redrawScript = Join-Path $PSScriptRoot 'Invoke-BrainRedraw.ps1'
    Start-Process -FilePath 'pwsh' -ArgumentList "-NoProfile -File `"$redrawScript`" -Worktree `"$wt`" -Commit $newCommit" -WorkingDirectory $env:TEMP -WindowStyle Hidden
    Note "code map redraw started in the background ($BrainRedrawDir)"
}
Write-Host ''
$done = if ($onGitHub -and $state.status -ne 'passed') {
    "RELEASED $($newCommit.Substring(0,7)) to $($state.candidate) - GitHub tests it now; Deploy.cmd waits for that run"
} else {
    "RELEASED $($newCommit.Substring(0,7)) - next: Deploy.cmd"
}
Write-Host $done -ForegroundColor Green
Write-Host "Report: $reportPath"
Send-PhoneNotice "ERP $releaseVersion $done" | Out-Null
exit 0
} catch {
    Stop-Release "$($_.Exception.Message)"
} finally {
    # exit inside the try still runs this, so every way out of a release frees the lock
    if ($lockHeld) { Remove-Item -LiteralPath $lockPath -Force -ErrorAction SilentlyContinue }
    if ($heavyHeld) { Remove-Item -LiteralPath $heavyLock -Force -ErrorAction SilentlyContinue }
    if ($snapshotStop) { Clear-Freeze }
    Set-StayAwake $false
}
