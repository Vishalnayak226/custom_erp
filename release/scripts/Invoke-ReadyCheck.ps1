# release/scripts/Invoke-ReadyCheck.ps1 - is one ask's work ready to ship? (item 352.1)
#
# Checks the ask's files the way a release will ship them: a clean worktree at HEAD
# plus only these files, in %TEMP%, so other sessions' half-done work in the shared
# tree can neither break nor hide anything. Then:
#   tracker   every item has a status past "Not started" (not Needs decision or Blocked)
#   gofmt     the Go files are formatted
#   build     go build of the touched packages and cmd/server; go vet of the touched packages
#   tests     the tests defined in the touched _test.go files (go test -p 1)
#   migration each new migration is recorded in the test database
#   guards    release/guard-tests.txt (Invoke-GuardTests.ps1) on the shared test database;
#             when one fails, again on two databases migrated from empty, this ask's and
#             plain HEAD's (351.8): only a guard failing on the ask's and not on HEAD's
#             is yours (the shared database carries other asks' migrations)
#   layout    go test ./internal/repolayout/ (names and places, Articles 3 and 4)
#   brain     every new file is claimed by a region in docs/brain/brain.map.json (G7);
#             list brain.map.json among the files when the ask adds its claim
#   doclint   go run ./cmd/doclint -strict; findings in this ask's files fail it
#   js        node --check on the touched public/ scripts
#   hold      release/hold.txt names none of the files
# Green with every hold line gone marks the card "ready"; green but still held marks it
# "verified": remove the hold lines, then run again with -HoldOnly (seconds).
# Mark the ask's items Done only on a green check (extends 335.2).
#
# Go work is heavy (the first principle): the check waits while any Go build or test
# runs on this machine, and two ready checks never run at once.
#
#   pwsh release/scripts/Invoke-ReadyCheck.ps1 -Ask 345 -Files engines/a.go,engines/a_test.go -Items 323.8
#   pwsh release/scripts/Invoke-ReadyCheck.ps1 -Ask 345      (files and items from your card)
#   pwsh release/scripts/Invoke-ReadyCheck.ps1 -Ask 345 -HoldOnly
#
# A file other asks also edit (routes.go, a guide) cannot be copied whole: their
# half-done hunks come with it. Give your own hunks as a patch instead and leave the
# file out of -Files; the check applies the patch to HEAD:
#   git diff -- internal/server/routes.go > $env:TEMP\348-routes.patch
#   (delete the other asks' @@ blocks from it), then
#   pwsh release/scripts/Invoke-ReadyCheck.ps1 -Ask 348 -Files ... -Patch $env:TEMP\348-routes.patch
param(
    [Parameter(Mandatory)][string]$Ask,
    [string[]]$Files = @(),
    [string[]]$Patch = @(),  # patches of your own hunks in shared files (git diff format)
    [string[]]$Items = @(),
    [string]$Name = '',
    [switch]$HoldOnly,
    [switch]$InTree,         # check the shared tree as it stands instead of HEAD plus the files
    [switch]$SkipGuards,
    [switch]$KeepWorktree,
    [int]$WaitMinutes = 45
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/BoardCommon.ps1"
$repo = $script:BoardRepo
$sid = Get-BoardSessionId
function Split-List([string[]]$v) { @($v | ForEach-Object { $_ -split '[,\s]+' } | Where-Object { $_ }) }

# ------------------------------------------------------------------ inputs
$card = Read-BoardCard $sid
if (-not $card) { $card = @{ sid = $sid; name = ''; ask = $Ask; items = @(); files = @(); state = 'built'; eta = ''; next = ''; note = '' } }
if ($Name) { $card.name = $Name }
$cardSameAsk = ($card.ask -eq $Ask)
$Files = @(Split-List $Files | ForEach-Object { $_.Replace('\', '/') -replace '^\./', '' })
$Items = @(Split-List $Items)
if (-not $Files.Count -and $cardSameAsk) { $Files = @($card.files) }
if (-not $Items.Count -and $cardSameAsk) { $Items = @($card.items) }
$Patch = @(Split-List $Patch)
if (-not $Patch.Count -and $cardSameAsk -and $card.patches) { $Patch = @($card.patches) }
# Each patch names its files on its "+++ b/<path>" lines; those files come from the
# patch, not from the shared tree.
$patched = [ordered]@{}
foreach ($p in $Patch) {
    if (-not (Test-Path -LiteralPath $p -PathType Leaf)) { Write-Output "Patch not found: $p"; exit 2 }
    $targets = @(Get-Content -LiteralPath $p | Where-Object { $_ -match '^\+\+\+ b/(.+?)\s*$' } | ForEach-Object { $Matches[1] })
    if (-not $targets.Count) { Write-Output "No '+++ b/<file>' line in $p - make it with git diff."; exit 2 }
    foreach ($t in $targets) { $patched[$t] = $p }
}
$copyFiles = @($Files | Where-Object { -not $patched.Contains($_) })   # copied whole into HEAD
$Files = @(@($copyFiles) + @($patched.Keys) | Select-Object -Unique)    # every file of the ask
if (-not $Files.Count) { Write-Output "No files: pass -Files, or put them on your card (Set-Card.ps1 -Ask $Ask -Files ...)."; exit 2 }
$card.ask = $Ask; $card.files = $Files; if ($Items.Count) { $card.items = $Items }
if ($Patch.Count) { $card.patches = @($Patch | ForEach-Object { (Resolve-Path -LiteralPath $_).Path }) }
$card.pid = Get-BoardSessionPid

$deleted = @()
foreach ($f in $copyFiles) {
    if (Test-Path -LiteralPath (Join-Path $repo $f) -PathType Leaf) { continue }
    & git -C $repo cat-file -e "HEAD:$f" 2>$null
    if ($LASTEXITCODE -eq 0) { $deleted += $f } else { Write-Output "Not found and not in HEAD: $f"; exit 2 }
}
$hashes = [ordered]@{}
foreach ($f in $Files) {
    $p = if ($patched.Contains($f)) { $patched[$f] } else { Join-Path $repo $f }   # a patched file is its patch
    $hashes[$f] = if (Test-Path -LiteralPath $p -PathType Leaf) { (Get-FileHash -LiteralPath $p -Algorithm SHA256).Hash } else { 'DELETED' }
}

# hold.txt, matched the way the release matches it
$holdFile = Join-Path $repo 'release/hold.txt'
$holds = if (Test-Path $holdFile) { @(Get-Content $holdFile | ForEach-Object { ($_ -replace '#.*$', '').Trim() } | Where-Object { $_ }) } else { @() }
$held = @($Files | Where-Object {
    $f = $_
    @($holds | Where-Object { $pat = $_.Replace('\', '/'); if ($pat.EndsWith('/')) { $f.StartsWith($pat) } else { $f -like $pat } }).Count -gt 0
})

if ($HoldOnly) {
    $r = $card.ready
    if (-not $r -or $r.ask -ne $Ask -or $r.verdict -ne 'green') { Write-Output "No green ready check for ask $Ask on your card - run the full check first."; exit 1 }
    $changed = @($Files | Where-Object { -not $r.hashes -or $r.hashes[$_] -ne $hashes[$_] })
    if ($changed.Count) { Write-Output "Changed since the green check, so run the full check again: $($changed -join ', ')"; exit 1 }
    if ($held.Count) { Write-Output "Still held in release/hold.txt: $($held -join ', ')"; exit 1 }
    $card.state = 'ready'; $card.ready.held = @(); $card.ready.summary = "$($r.summary); hold lines removed"
    Write-BoardCard $card
    Write-Output "READY: ask $Ask - green check, files unchanged, nothing held."
    exit 0
}

$f0 = Read-Freeze
if ($f0 -and -not $f0.stale -and $f0.session -ne $sid) { Write-Output "A stop is on ($($f0.by): $($f0.reason)) - run the check after it is lifted."; exit 1 }

# The tests' database, as the release finds it (release/config.json); the tests' own
# default port is not this machine's.
$cfg = Get-Content (Join-Path $repo 'release/config.json') -Raw | ConvertFrom-Json
$psql = [Environment]::ExpandEnvironmentVariables($cfg.psql)
if (-not $env:TEST_DATABASE_URL) { $env:TEST_DATABASE_URL = "postgres://$($cfg.pgUser)@$($cfg.pgHost):$($cfg.pgPort)/custom_erp?sslmode=disable" }
if (-not $env:DATABASE_URL) { $env:DATABASE_URL = $env:TEST_DATABASE_URL }
$one = & $psql -tA -c 'select 1' $env:TEST_DATABASE_URL 2>&1
if ("$one".Trim() -ne '1') { Write-Output "The test database does not answer ($($env:TEST_DATABASE_URL)): $one"; exit 3 }

# ------------------------------------------------------------------ one heavy job at a time
New-Item -ItemType Directory -Force -Path $script:BoardDir | Out-Null
$lockPath = Join-Path $script:BoardDir 'heavy.lock'
$deadline = (Get-Date).AddMinutes($WaitMinutes)
$lockHeld = $false
$said = [datetime]::MinValue
while (-not $lockHeld) {
    $busy = Get-BoardHeavyProcesses
    $lockOwner = $null
    if (Test-Path -LiteralPath $lockPath) {
        try { $lockOwner = Get-Content -LiteralPath $lockPath -Raw | ConvertFrom-Json } catch { }
        if (-not $lockOwner -or -not (Test-BoardPidAlive $lockOwner.pid)) { Remove-Item -LiteralPath $lockPath -Force -ErrorAction SilentlyContinue; $lockOwner = $null }
    }
    if (-not $busy.Count -and -not $lockOwner) {
        try {
            $fs = [IO.File]::Open($lockPath, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write)
            $b = [Text.Encoding]::UTF8.GetBytes((@{ pid = $PID; ask = $Ask; by = $card.name; at = (Get-Date).ToString('o') } | ConvertTo-Json -Compress))
            $fs.Write($b, 0, $b.Length); $fs.Dispose(); $lockHeld = $true; break
        } catch { }
    }
    if ((Get-Date) -gt $deadline) { Write-Output "Gave up after $WaitMinutes min: the machine stayed busy (Go processes: $($busy.Count); ready check lock: $(if ($lockOwner) { "ask $($lockOwner.ask)" } else { 'free' }))."; exit 3 }
    if (((Get-Date) - $said).TotalMinutes -ge 2) {
        Write-Output ("{0} waiting: {1} Go process(es) running{2}" -f (Get-Date).ToString('HH:mm'), $busy.Count, $(if ($lockOwner) { ", ready check of ask $($lockOwner.ask) running" } else { '' }))
        $said = Get-Date
    }
    Start-Sleep -Seconds 20
}

$steps = [System.Collections.Generic.List[object]]::new()
$log = [System.Collections.Generic.List[string]]::new()
function Add-Step([string]$name, [string]$result, [string]$detail = '', [string[]]$out = @()) {
    $steps.Add([ordered]@{ name = $name; result = $result; detail = $detail })
    $mark = @{ pass = 'PASS'; fail = 'FAIL'; warn = 'WARN'; skip = 'skip' }[$result]
    Write-Output ("{0,-4} {1,-9} {2}" -f $mark, $name, $detail)
    $log.Add("## $name - $mark $detail")
    if ($result -eq 'fail' -and $out.Count) { $out | Select-Object -Last 40 | ForEach-Object { $log.Add("    $_") } }
}
function Invoke-Step([string]$dir, [string]$exe, [string[]]$a) {
    # A tool's stderr is output here, never a script error.
    $ErrorActionPreference = 'Continue'
    Push-Location $dir
    try { $o = @(& $exe @a 2>&1 | ForEach-Object { "$_" }); return @{ code = $LASTEXITCODE; out = $o } } finally { Pop-Location }
}
# The guard tests on a database migrated from empty by the server built from $dir (351.8).
function Invoke-FreshGuards([string]$dir, [string]$tag) {
    $db = "erp_ready_$($tag)_$PID"
    $exe = Join-Path ([IO.Path]::GetTempPath()) "erp-ready-$tag-$PID.exe"
    $pg = "postgres://$($cfg.pgUser)@$($cfg.pgHost):$($cfg.pgPort)"
    $admin = "$pg/postgres?sslmode=disable"
    $keep = @($env:DATABASE_URL, $env:TEST_DATABASE_URL)
    try {
        & $psql -tA -c "DROP DATABASE IF EXISTS $db" $admin 2>&1 | Out-Null
        $c = & $psql -tA -c "CREATE DATABASE $db" $admin 2>&1
        if ($LASTEXITCODE -ne 0) { return @{ err = "CREATE DATABASE $db failed: $c"; out = @() } }
        $b = Invoke-Step $dir 'go' @('build', '-o', $exe, './cmd/server')
        if ($b.code -ne 0) { return @{ err = 'the server did not build'; out = $b.out } }
        $env:DATABASE_URL = "$pg/$($db)?sslmode=disable"; $env:TEST_DATABASE_URL = $env:DATABASE_URL
        $m = Invoke-Step ([IO.Path]::GetTempPath()) $exe @('-migrate')
        if ($m.code -ne 0) { return @{ err = 'migrate from empty failed'; out = @($m.out | Select-Object -Last 15) } }
        $g = Invoke-Step $dir 'pwsh' @('-NoProfile', '-File', (Join-Path $dir 'release/scripts/Invoke-GuardTests.ps1'), '-Root', $dir)
        return @{ err = $null; out = $g.out; failed = @($g.out | Where-Object { $_ -match '^::error::guard: (.+)$' } | ForEach-Object { $Matches[1] }) }
    } finally {
        $env:DATABASE_URL = $keep[0]; $env:TEST_DATABASE_URL = $keep[1]
        Remove-Item -LiteralPath $exe -ErrorAction SilentlyContinue
        & $psql -tA -c "DROP DATABASE IF EXISTS $db" $admin 2>&1 | Out-Null
    }
}
$wt = $null
$baseWt = $null
$clock = [Diagnostics.Stopwatch]::StartNew()
try {
    # -------------------------------------------------------------- tracker
    $tracker = Join-Path $repo 'docs/micro_checklist.md'
    $archive = Join-Path $repo 'docs/archive/micro_checklist_closed_stages.md'
    if (-not $Items.Count) { Add-Step 'tracker' 'warn' 'no items given (-Items or your card)' }
    else {
        $bad = @(); $seen = @()
        foreach ($id in $Items) {
            $hit = Select-String -LiteralPath $tracker -SimpleMatch "**$id " | Select-Object -First 1
            $status = if ($hit) { if ($hit.Line -match '.*\*Status: ([^*]+)\*') { $Matches[1].Trim() } else { '(no status)' } }
                      elseif (Select-String -LiteralPath $archive -SimpleMatch "**$id " -Quiet) { 'Done (archived)' } else { $null }
            if (-not $status) { $bad += "$id not found" }
            elseif ($status -match '^(Not started|Needs decision|Blocked|\(no status\))') { $bad += "$id $status" }
            $seen += "$id $status"
        }
        if ($bad.Count) { Add-Step 'tracker' 'fail' ($bad -join '; ') } else { Add-Step 'tracker' 'pass' ($seen -join '; ') }
    }

    # -------------------------------------------------------------- the tree to check
    if ($InTree) { $root = $repo }
    else {
        $wt = Join-Path ([IO.Path]::GetTempPath()) "erp-ready-$Ask-$PID"
        & git -C $repo worktree prune 2>$null | Out-Null
        & git -C $repo -c core.autocrlf=false worktree add --detach $wt HEAD 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "git worktree add failed for $wt" }
        foreach ($f in $copyFiles) {
            $dst = Join-Path $wt $f
            if ($deleted -contains $f) { Remove-Item -LiteralPath $dst -Force -ErrorAction SilentlyContinue; continue }
            New-Item -ItemType Directory -Force -Path (Split-Path $dst -Parent) | Out-Null
            Copy-Item -LiteralPath (Join-Path $repo $f) -Destination $dst -Force
        }
        foreach ($p in $Patch) {
            # --recount forgives hand-deleted hunks. A hunk with no context lines (git diff -U0)
            # must go through --unidiff-zero: plain apply exits 0 but puts it at the end of the
            # file (erp-8b, ask 355). So pick the mode from the patch, never by retrying.
            $zero = $false; $inHunk = $false; $ctx = 0; $newFile = $false
            foreach ($l in (Get-Content -LiteralPath $p)) {
                if ($l -match '^diff --git ') { if ($inHunk -and -not $ctx -and -not $newFile) { $zero = $true }; $inHunk = $false; $newFile = $false; continue }
                if ($l -match '^--- /dev/null') { $newFile = $true; continue }
                if ($l -match '^@@ ') { if ($inHunk -and -not $ctx -and -not $newFile) { $zero = $true }; $inHunk = $true; $ctx = 0; continue }
                if ($inHunk -and $l.StartsWith(' ')) { $ctx++ }
            }
            if ($inHunk -and -not $ctx -and -not $newFile) { $zero = $true }
            $mode = @(if ($zero) { '--unidiff-zero' })   # @() keeps it an array; a bare string splats as characters
            $out = & git -C $wt apply --recount @mode --whitespace=nowarn $p 2>&1
            if ($LASTEXITCODE -ne 0) { Add-Step 'patch' 'fail' "does not apply to HEAD: $p" @($out); throw 'stopped: a patch does not apply to HEAD' }
        }
        if ($Patch.Count) { Add-Step 'patch' 'pass' "$($Patch.Count) patch(es): $(@($patched.Keys) -join ', ')" }
        # The layout and security guards list files through git: stage them in the
        # worktree's own index (never the shared tree's).
        & git -C $wt add -A 2>&1 | Out-Null
        $root = $wt
    }

    $goFiles = @($Files | Where-Object { $_ -like '*.go' -and $deleted -notcontains $_ })
    $goDirs = @($Files | Where-Object { $_ -like '*.go' } | ForEach-Object { ($_ -replace '/[^/]+$', '') } | Sort-Object -Unique)

    # -------------------------------------------------------------- gofmt
    if ($goFiles.Count) {
        $gofmt = Join-Path (Split-Path (Get-Command go).Source -Parent) 'gofmt.exe'
        $r = Invoke-Step $root $gofmt (@('-l') + $goFiles)
        $unformatted = @($r.out | Where-Object { $_ })
        if ($unformatted.Count) { Add-Step 'gofmt' 'fail' "not formatted: $($unformatted -join ', ')" } else { Add-Step 'gofmt' 'pass' "$($goFiles.Count) file(s)" }
    } else { Add-Step 'gofmt' 'skip' 'no Go files' }

    # -------------------------------------------------------------- build and vet
    if ($goDirs.Count) {
        $pkgs = @(@($goDirs | ForEach-Object { "./$_/" }) + @('./cmd/server/') | Sort-Object -Unique)
        # One main package alone would write server.exe into the tree.
        $r = Invoke-Step $root 'go' (@('build') + $(if ($pkgs.Count -eq 1) { @('-o', 'NUL') } else { @() }) + $pkgs)
        if ($r.code -ne 0) { Add-Step 'build' 'fail' ($pkgs -join ' ') $r.out } else { Add-Step 'build' 'pass' ($pkgs -join ' ') }
        $vetPkgs = @($goDirs | ForEach-Object { "./$_/" })
        $r = Invoke-Step $root 'go' (@('vet') + $vetPkgs)
        if ($r.code -ne 0) { Add-Step 'vet' 'fail' ($vetPkgs -join ' ') $r.out } else { Add-Step 'vet' 'pass' ($vetPkgs -join ' ') }
    } else { Add-Step 'build' 'skip' 'no Go files' }

    # -------------------------------------------------------------- tests in the touched test files
    $testFiles = @($goFiles | Where-Object { $_ -like '*_test.go' })
    if ($testFiles.Count) {
        $byDir = @{}
        foreach ($tf in $testFiles) {
            $d = $tf -replace '/[^/]+$', ''
            $names = @(Select-String -LiteralPath (Join-Path $root $tf) -Pattern '^func (Test\w+)\(\s*\w+\s+\*testing\.T\s*\)' | ForEach-Object { $_.Matches[0].Groups[1].Value })
            if (-not $byDir.ContainsKey($d)) { $byDir[$d] = @() }
            $byDir[$d] += $names
        }
        foreach ($d in $byDir.Keys) {
            $names = @($byDir[$d] | Sort-Object -Unique)
            if (-not $names.Count) { Add-Step 'tests' 'warn' "$d`: no Test functions in the touched files"; continue }
            $r = Invoke-Step $root 'go' @('test', '-p', '1', '-count=1', '-timeout', '45m', '-run', "^($($names -join '|'))$", "./$d/")
            $failed = @($r.out | Where-Object { $_ -match '^--- FAIL: (\w+)' } | ForEach-Object { ($_ -split '\s+')[2] })
            if ($r.code -ne 0) { Add-Step 'tests' 'fail' ("$d`: $(if ($failed.Count) { 'failed ' + ($failed -join ', ') } else { "exit $($r.code)" })") $r.out }
            else { Add-Step 'tests' 'pass' "$d`: $($names.Count) test(s)" }
        }
    } elseif ($goFiles.Count) { Add-Step 'tests' 'warn' 'Go files changed but no _test.go among them' }
    else { Add-Step 'tests' 'skip' 'no Go files' }

    # -------------------------------------------------------------- migrations in the test database
    $migs = @($Files | Where-Object { $_ -like 'db/migrations/*.sql' -and $deleted -notcontains $_ } | ForEach-Object { Split-Path $_ -Leaf })
    if ($migs.Count) {
        $url = $env:TEST_DATABASE_URL
        $missing = @()
        foreach ($m in $migs) {
            $n = & $psql -tA -c "select count(*) from public.schema_migrations where migration_file = '$($m -replace "'", "''")'" $url 2>&1
            if ("$n".Trim() -ne '1') { $missing += $m }
        }
        if ($missing.Count) { Add-Step 'migration' 'fail' "not applied to the test database (tests do not cover it): $($missing -join ', ')" }
        else { Add-Step 'migration' 'pass' "$($migs.Count) recorded in the test database" }
    }

    # -------------------------------------------------------------- guards
    if ($SkipGuards) { Add-Step 'guards' 'skip' '-SkipGuards' }
    else {
        $r = Invoke-Step $root 'pwsh' @('-NoProfile', '-File', (Join-Path $root 'release/scripts/Invoke-GuardTests.ps1'), '-Root', $root)
        $sum = @($r.out | Where-Object { $_ -match '^guard tests: (\d+) of (\d+) failed' }) | Select-Object -First 1
        if ($r.code -eq 0) { Add-Step 'guards' 'pass' (@($r.out | Where-Object { $_ -like 'guard tests:*' }) -join ' ') }
        elseif ($sum -and $sum -match '^guard tests: (\d+) of (\d+) failed' -and $Matches[1] -eq $Matches[2]) {
            # Every guard failed: the run itself could not test (database, build), so HEAD tells nothing.
            Add-Step 'guards' 'fail' "no guard test passed ($($Matches[1]) of $($Matches[2])): the run could not test - see the report" $r.out
        }
        else {
            $mine = @($r.out | Where-Object { $_ -match '^::error::guard: (.+)$' } | ForEach-Object { $Matches[1] })
            if (-not $mine.Count) { Add-Step 'guards' 'fail' 'the guard run failed before any test (build error?)' $r.out }
            else {
                # 351.8: the shared test database carries every ask's migrations, so a run at
                # plain HEAD on it fails the same way when this ask's own migration breaks a
                # guard (0.34.0: ask 340's bank_account columns and TestStage4962), and the
                # failure was excused. Run again on two databases migrated from empty, as G10
                # and GitHub do: this ask's files on HEAD, and plain HEAD.
                $baseWt = Join-Path ([IO.Path]::GetTempPath()) "erp-ready-base-$PID"
                & git -C $repo -c core.autocrlf=false worktree add --detach $baseWt HEAD 2>&1 | Out-Null
                $fa = Invoke-FreshGuards $root 'ask'
                $fb = if ($fa.err) { $null } else { Invoke-FreshGuards $baseWt 'base' }
                if ($fa.err) { Add-Step 'guards' 'fail' "$($mine -join '; ') on the shared database; on a fresh one: $($fa.err)" $fa.out }
                elseif ($fb.err) { Add-Step 'guards' 'fail' "$($mine -join '; '); plain HEAD could not be compared: $($fb.err)" $fb.out }
                else {
                    $own = @($fa.failed | Where-Object { $fb.failed -notcontains $_ })
                    $headToo = @($fa.failed | Where-Object { $fb.failed -contains $_ })
                    $sharedOnly = @($mine | Where-Object { $fa.failed -notcontains $_ })
                    $why = @()
                    if ($headToo.Count) { $why += "also failing at plain HEAD, not yours: $($headToo -join '; ')" }
                    if ($sharedOnly.Count) { $why += "failing only on the shared database (other asks' migrations): $($sharedOnly -join '; ')" }
                    if ($own.Count) { Add-Step 'guards' 'fail' ("$($own -join '; ') (on a database migrated from empty)$(if ($why.Count) { " - $($why -join ' - ')" })") $fa.out }
                    else { Add-Step 'guards' 'warn' ($why -join ' - ') }
                }
            }
        }
    }

    # -------------------------------------------------------------- layout
    $r = Invoke-Step $root 'go' @('test', '-count=1', './internal/repolayout/')
    if ($r.code -ne 0) { Add-Step 'layout' 'fail' 'go test ./internal/repolayout/' $r.out } else { Add-Step 'layout' 'pass' 'names and places' }

    # -------------------------------------------------------------- brain: every file claimed by a region (release G7)
    $graph = Join-Path $repo 'graphify-out/graph.json'
    if (Test-Path -LiteralPath $graph) {
        $brainOut = Join-Path ([IO.Path]::GetTempPath()) "erp-ready-brain-$PID"
        $r = Invoke-Step $root 'go' @('run', './cmd/brainmap', '-graph', $graph, '-out', $brainOut)
        Remove-Item -LiteralPath $brainOut -Recurse -Force -ErrorAction SilentlyContinue
        $i = [array]::FindIndex([string[]]$r.out, [Predicate[string]] { param($l) $l -match 'not claimed by any region' })
        $unclaimed = if ($i -ge 0) { @($r.out[($i + 1)..($r.out.Count - 1)] | Where-Object { $_ -match '^\s+\S' } | ForEach-Object { $_.Trim().Replace('\', '/') }) } else { @() }
        $ownUnclaimed = @($unclaimed | Where-Object { $Files -contains $_ })
        if ($ownUnclaimed.Count) { Add-Step 'brain' 'fail' "no region in docs/brain/brain.map.json claims: $($ownUnclaimed -join ', ')" }
        elseif ($unclaimed.Count) { Add-Step 'brain' 'warn' "$($unclaimed.Count) other file(s) unclaimed: $(($unclaimed | Select-Object -First 4) -join ', ')" }
        elseif ($i -lt 0 -and $r.code -ne 0) { Add-Step 'brain' 'fail' 'go run ./cmd/brainmap failed' $r.out }
        else { Add-Step 'brain' 'pass' 'every file claimed' }
    } else { Add-Step 'brain' 'skip' 'no graphify-out/graph.json' }

    # -------------------------------------------------------------- doclint
    $mdFiles = @($Files | Where-Object { $_ -like '*.md' })
    $r = Invoke-Step $root 'go' @('run', './cmd/doclint', '-strict')
    # -match, not -like: in -like, '[warn]' is a character class and never matched (erp-18, 2026-11-30).
    $allFind = @($r.out | Where-Object { $_ -match '^\[warn\] ' })
    # Release G7 rewrites the document register first, so a new doc is never "unregistered" there; skip those as G7 does.
    $findings = @($allFind | Where-Object { $_ -notmatch ': (unregistered|missing-registered-file): ' })
    $ownFind = @($findings | Where-Object { $line = $_.Replace('\', '/'); @($mdFiles | Where-Object { $line.Contains($_) }).Count -gt 0 })
    if ($ownFind.Count) { Add-Step 'doclint' 'fail' "$($ownFind.Count) finding(s) in this ask's docs" $ownFind }
    elseif ($findings.Count) { Add-Step 'doclint' 'warn' "$($findings.Count) finding(s), none in this ask's docs: $(($findings | Select-Object -First 3) -join ' | ')" }
    elseif ($r.code -ne 0 -and -not $allFind.Count) { Add-Step 'doclint' 'fail' "exit $($r.code)" $r.out }
    else { Add-Step 'doclint' 'pass' "$($mdFiles.Count) doc(s) of this ask" }

    # -------------------------------------------------------------- js
    $js = @($Files | Where-Object { $_ -like 'public/*.js' -and $deleted -notcontains $_ })
    if ($js.Count) {
        $bad = @()
        foreach ($j in $js) { $r = Invoke-Step $root 'node' @('--check', $j); if ($r.code -ne 0) { $bad += $j } }
        if ($bad.Count) { Add-Step 'js' 'fail' "node --check: $($bad -join ', ')" } else { Add-Step 'js' 'pass' "$($js.Count) script(s)" }
    }

    # -------------------------------------------------------------- hold
    if ($held.Count) { Add-Step 'hold' 'warn' "still held: $($held -join ', ')" } else { Add-Step 'hold' 'pass' 'nothing held' }
} catch {
    Add-Step 'error' 'fail' $_.Exception.Message
} finally {
    if ($lockHeld) { Remove-Item -LiteralPath $lockPath -Force -ErrorAction SilentlyContinue }
    foreach ($w in @($wt, $baseWt)) {
        if ($w -and (Test-Path -LiteralPath $w) -and -not $KeepWorktree) {
            & git -C $repo worktree remove --force $w 2>&1 | Out-Null
            if (Test-Path -LiteralPath $w) { Remove-Item -LiteralPath $w -Recurse -Force -ErrorAction SilentlyContinue }
        }
    }
}

$fails = @($steps | Where-Object { $_.result -eq 'fail' })
$warns = @($steps | Where-Object { $_.result -eq 'warn' })
$verdict = if ($fails.Count) { 'red' } else { 'green' }
$summary = if ($fails.Count) { "failed: $(($fails | ForEach-Object { $_.name }) -join ', ')" } else { "all checks pass$(if ($warns.Count) { " ($($warns.Count) warning(s))" })" }
$card.ready = [ordered]@{ ask = $Ask; at = (Get-Date).ToString('o'); verdict = $verdict; summary = $summary; held = $held; hashes = $hashes; steps = @($steps) }
if ($verdict -eq 'green') { $card.state = if ($held.Count) { 'verified' } else { 'ready' } }
elseif ($card.state -in @('ready', 'verified')) { $card.state = 'built' }
Write-BoardCard $card
$report = Join-Path $script:BoardDir "ready-$Ask.md"
(@("# Ready check: ask $Ask - $($verdict.ToUpper()) ($((Get-Date).ToString('yyyy-MM-dd HH:mm')), $([int]$clock.Elapsed.TotalMinutes) min, $(if ($InTree) { 'shared tree' } else { 'HEAD plus the files' }))", '') + $log) | Set-Content -LiteralPath $report -Encoding utf8
Write-Output ''
if ($verdict -eq 'green' -and $held.Count) { Write-Output "GREEN, still held: remove the hold lines, then run with -HoldOnly to mark it ready. Report: $report" }
elseif ($verdict -eq 'green') { Write-Output "READY: ask $Ask - $summary. Mark its items Done. Report: $report" }
else { Write-Output "NOT READY: ask $Ask - $summary. Report: $report" }
exit $(if ($verdict -eq 'green') { 0 } else { 1 })
