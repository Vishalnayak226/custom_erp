# release/scripts/Invoke-GuardTests.ps1 - the guard tests (item 177.7): the
# tests in release/guard-tests.txt, which read the code and the registers and
# run in seconds. They run before the long tests: as the GitHub run's first job
# (.github/workflows/release.yml, "guards"), and first in the laptop's G10 with
# -LocalTests, so a missed registration stops a release in minutes, not at the
# end of the suite. Exit 0 only when every listed test ran and passed; a listed
# test that no longer exists is a failure, so a rename cannot drop a guard.
param(
    [string]$Root = '',        # the repository; default: the one this script is in
    [string]$Go = 'go',
    [hashtable]$Exes = @{},    # package folder -> its compiled test program (G10 has them); others run through go test
    [hashtable]$Also = @{}     # 365.2: package folder -> more tests that must pass (the Release click's changed tests and
                               # the tests GitHub failed last); one that does not run is noted, not failed
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/ReleaseCommon.ps1"
if (-not $Root) { $Root = $script:RepoRoot }
$guards = Read-GuardTests (Join-Path $Root 'release/guard-tests.txt')
$clock = [Diagnostics.Stopwatch]::StartNew()
$bad = [System.Collections.Generic.List[string]]::new()
$count = 0
$alsoCount = 0
$alsoMissing = [System.Collections.Generic.List[string]]::new()
foreach ($pkg in @(@($guards.Keys) + @($Also.Keys) | Select-Object -Unique)) {
    $names = @($guards[$pkg] | Where-Object { $_ })
    $extra = @($Also[$pkg] | Where-Object { $_ -and $names -notcontains $_ } | Select-Object -Unique)
    if (-not (Test-Path -LiteralPath (Join-Path $Root $pkg))) { foreach ($n in $extra) { $alsoMissing.Add("$pkg $n") }; $extra = @() }
    if (-not $names.Count -and -not $extra.Count) { continue }
    $count += $names.Count
    $alsoCount += $extra.Count
    # 365.6: a long list (the Release click's fast tests) runs in parts, each -run
    # well under Windows' 32K command line.
    $parts = [System.Collections.Generic.List[string]]::new(); $cur = ''
    foreach ($n in @(@($names) + @($extra))) {
        if ($cur -and ($cur.Length + $n.Length) -gt 12000) { $parts.Add($cur); $cur = '' }
        $cur = if ($cur) { "$cur|$n" } else { $n }
    }
    if ($cur) { $parts.Add($cur) }
    $out = [System.Collections.Generic.List[string]]::new(); $code = 0
    foreach ($part in $parts) {
        $run = "^($part)$"
        if ($Exes.ContainsKey($pkg)) {
            Push-Location (Join-Path $Root $pkg)
            try { $o = @(& $Exes[$pkg] '-test.count=1' '-test.v' '-test.timeout' '20m' '-test.run' $run 2>&1 | ForEach-Object { "$_" }) } finally { Pop-Location }
        } else {
            Push-Location $Root
            try { $o = @(& $Go test -count=1 -v -timeout 20m -run $run "./$pkg" 2>&1 | ForEach-Object { "$_" }) } finally { Pop-Location }
        }
        if ($LASTEXITCODE -ne 0) { $code = $LASTEXITCODE }
        $out.AddRange([string[]]$o)
    }
    $out = $out.ToArray()
    $result = @{}
    foreach ($l in $out) { if ($l -match '^--- (PASS|FAIL|SKIP): (\w+) \(') { $result[$Matches[2]] = $Matches[1] } }
    $pkgBad = @()
    $passedAlone = 0
    foreach ($n in $names) {
        if (-not $result.ContainsKey($n)) { $pkgBad += "$pkg $n did not run - renamed or removed? Update release/guard-tests.txt" }
        elseif ($result[$n] -eq 'FAIL') { $pkgBad += "$pkg $n failed" }
    }
    foreach ($n in $extra) {
        if (-not $result.ContainsKey($n)) { $alsoMissing.Add("$pkg $n") }
        elseif ($result[$n] -eq 'FAIL') {
            # As GitHub's shards do (Invoke-TestShard.ps1): a test that passes when run again
            # alone failed on order or timing, so it is noted, not a stop.
            $one = "^$n`$"
            if ($Exes.ContainsKey($pkg)) { Push-Location (Join-Path $Root $pkg); try { $again = @(& $Exes[$pkg] '-test.count=1' '-test.v' '-test.timeout' '10m' '-test.run' $one 2>&1 | ForEach-Object { "$_" }) } finally { Pop-Location } }
            else { Push-Location $Root; try { $again = @(& $Go test -count=1 -v -timeout 10m -run $one "./$pkg" 2>&1 | ForEach-Object { "$_" }) } finally { Pop-Location } }
            if ($again -match "^--- PASS: $n \(") { Write-Host "note: $pkg $n failed with the others and passed alone"; $passedAlone++ }
            else { $pkgBad += "$pkg $n failed" }
        }
    }
    if ($out -match '^panic:') { $pkgBad += "$pkg test run panicked: $(@($out -match '^panic:')[0])" }
    if ($code -ne 0 -and -not $pkgBad.Count -and -not $passedAlone) { $pkgBad += "$pkg guard tests exited $code (build failure or panic)" }
    if ($pkgBad.Count) {
        # The failing tests' own lines, so the reason is in the log without a rerun (365.2:
        # the last 60 lines of a package once showed only a worker list, not the failure).
        $why = @($out | Where-Object { $_ -match '^\s*--- FAIL|^\s+\S+_test\.go:\d+:|^panic:|^\s+\S+\.go:\d+ \+0x|cannot|undefined|\[build failed\]' } | Select-Object -First 60)
        if (-not $why.Count) { $why = @($out | Select-Object -Last 60) }
        $why | ForEach-Object { Write-Host "   $_" }
        foreach ($b in $pkgBad) { $bad.Add($b); Write-Host "::error::guard: $b" }
    } else {
        Write-Host ("guard {0}: {1} test(s) passed{2}" -f $pkg, $names.Count, $(if ($extra.Count) { " + $($extra.Count) more" }))
    }
}
if ($alsoMissing.Count) { Write-Host "note: $($alsoMissing.Count) extra test(s) did not run (renamed, removed or behind a build tag): $(($alsoMissing | Select-Object -First 8) -join ', ')" }
$more = if ($alsoCount) { " + $alsoCount more" } else { '' }
if ($bad.Count) {
    if ($env:GITHUB_STEP_SUMMARY) { (@('### Guard tests failed') + @($bad | ForEach-Object { "- $_" })) | Add-Content -LiteralPath $env:GITHUB_STEP_SUMMARY }
    Write-Output ("guard tests: {0} of {1}{4} failed in {2:n0}s - {3}" -f $bad.Count, $count, $clock.Elapsed.TotalSeconds, ($bad -join '; '), $more)
    exit 1
}
Write-Output ("guard tests: all {0}{2} passed in {1:n0}s" -f $count, $clock.Elapsed.TotalSeconds, $more)
exit 0
