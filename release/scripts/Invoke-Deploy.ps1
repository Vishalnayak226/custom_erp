<#
Deploy click (Stage 109.2): puts the commit Release.cmd pushed onto
production, the way the 2026-10-18/19 deploys were done by hand.

  release\Deploy.cmd                              # deploy origin/main
  pwsh release\scripts\Invoke-Deploy.ps1 -Check   # read-only: what would change, nothing done
  pwsh release\scripts\Invoke-Deploy.ps1 -Yes     # no prompt (only for a scheduled run)

It refuses a commit that is not on origin/main or that Release.cmd did not
pass, shows every pending migration / backfill / background job that changes
client data and waits for YES, takes a backup (checked against its sha256)
and a rollback copy, deploys from a clean worktree of the commit with
deploy\deploy.ps1, and checks every host. remote_deploy.sh then runs one
server cleanup pass (Stage 109.3).
#>
param([switch]$Check, [switch]$Yes)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\ReleaseCommon.ps1"

$cfg = Get-ReleaseConfig
$repo = $RepoRoot
$ts = Get-Date -Format 'yyyyMMdd_HHmmss'
$reportDir = Join-Path $ReleaseDir 'reports'
New-Item -ItemType Directory -Force -Path $reportDir | Out-Null
$reportPath = Join-Path $reportDir "deploy-$ts.md"
$report = [System.Collections.Generic.List[string]]::new()
$report.Add("# Deploy $ts")
$wt = ''

function Note([string]$line) { Write-Host "   $line"; $report.Add("- $line") }
function Stop-Deploy([string]$why) {
    Write-Host ''
    Write-Host "DEPLOY STOPPED: $why" -ForegroundColor Red
    $report.Add(''); $report.Add("**Stopped:** $why")
    $report | Set-Content -LiteralPath $reportPath -Encoding utf8
    Write-Host "Report: $reportPath"
    # 334.1: -Check is read-only and short, and "not confirmed" was typed by someone at the screen.
    if (-not $Check -and $why -ne 'not confirmed') { Send-PhoneNotice "ERP deploy STOPPED at $($script:GateName): $why" | Out-Null }
    exit 1
}
function Invoke-Git([string[]]$a) { Invoke-Native -Exe 'git' -Arguments (@('-C', $repo) + $a) }
function Remote([string]$cmd) {
    $out = @(& ssh -o ConnectTimeout=20 -o BatchMode=yes $cfg.target $cmd 2>&1 | ForEach-Object { "$_" })
    if ($LASTEXITCODE -ne 0) { throw "on the server: $cmd`n$(($out | Select-Object -Last 10) -join "`n")" }
    return , $out
}
function Get-Live([string]$h) {
    try { return (Invoke-RestMethod -Uri "https://$h/api/v1/version" -TimeoutSec 20) } catch { return $null }
}
# Stage 49.17.6: release/security-floor.txt at $rev - the oldest release that
# carries no known, fixed vulnerability. Returns @(version, what was fixed).
function Get-SecurityFloor([string]$rev) {
    $line = @(& git -C $repo show "$($rev):release/security-floor.txt" 2>$null) | Where-Object { $_ -match '^\d+\.\d+\.\d+ ' } | Select-Object -First 1
    if (-not $line) { return $null }
    $parts = $line -split ' ', 2
    return @($parts[0], $parts[1])
}
function Test-BelowFloor([string]$version, $floor) {
    if (-not $floor -or $version -notmatch '^\d+\.\d+\.\d+$') { return $false }
    return ([version]$version) -lt ([version]$floor[0])
}

Set-StayAwake   # 489.4: no idle sleep while the deploy waits on GitHub or the host
try {
# ---------------------------------------------------------------- D0 preflight
Write-Gate 'D0 What is being deployed'
Invoke-Git @('fetch', '-q', 'origin') | Out-Null
$lastPath = Join-Path $reportDir 'last-release.json'
$last = if (Test-Path $lastPath) { Get-Content $lastPath -Raw | ConvertFrom-Json } else { $null }
# D0a: while a deploy waits for the owner, the release session may commit the
# three working records on top of the release (0.23.0, 2026-11-12), and the code map
# D6 brings in (177.5). The server never reads them, so Deploy ships the release
# commit under them - exactly the commit that passed the gates, and on origin. Any
# other file after it still stops.
$recordFiles = @('docs/micro_checklist.md', 'docs/project_ledger.md', 'docs/ai_handover.md') + $BrainRedrawFiles
# 232.1: the records commit also carries the docs made from the records
# (Update-RecordsDocs.ps1): every output the Content manifests declare, and the
# manifests. The release commit ships its own copy of them.
foreach ($name in 'governance', 'guides', 'kb', 'manuals') {
    $rel = "docs/generated/$name-manifest.json"
    $raw = & git -C $repo show "origin/main:$rel" 2>$null
    if ($LASTEXITCODE -ne 0) { continue }
    $recordFiles += $rel
    try { $recordFiles += @((($raw -join "`n") | ConvertFrom-Json).outputs.path) } catch { }
}
# D0f (177.3): a release whose tests run on GitHub waits on candidate/<version> until
# .github/workflows/release.yml passes and fast-forwards main to it. Wait for that run
# here; -Check only reports it. A failed run stops: main never got that commit.
if ($last -and "$($last.tests)" -eq 'github' -and $last.commit) {
    & git -C $repo merge-base --is-ancestor $last.commit origin/main 2>$null
    if ($LASTEXITCODE -ne 0) {
        $runJson = Invoke-Native -Exe 'gh' -Arguments @('run', 'list', '--workflow', 'release.yml', '--commit', $last.commit, '--limit', '1', '--json', 'databaseId,status,conclusion,url') -AllowFail
        $run = $null; try { $run = @(($runJson -join "`n") | ConvertFrom-Json)[0] } catch { }
        # 489.6: GitHub's filters by commit and by branch both returned nothing for 0.40.0's
        # queued run (on candidate/0.40.0, with that commit), so the deploy stopped. The
        # workflow's latest runs did list it: match the commit among them.
        if (-not $run) {
            $runJson = Invoke-Native -Exe 'gh' -Arguments @('run', 'list', '--workflow', 'release.yml', '--limit', '10', '--json', 'databaseId,status,conclusion,url,headSha') -AllowFail
            try { $run = @(($runJson -join "`n") | ConvertFrom-Json | Where-Object { $_.headSha -eq $last.commit })[0] } catch { }
        }
        if (-not $run) { Stop-Deploy "release $($last.commit.Substring(0, 7)) is not on origin/main and GitHub has no run of it - push $($last.candidate) again" }
        if ($Check -and $run.status -ne 'completed') {
            Note "NOTE: GitHub is still testing release $($last.commit.Substring(0, 7)) - a real deploy waits for it: $($run.url)"
        } else {
            if ($run.status -ne 'completed') { Write-Host "   waiting for the GitHub run: $($run.url)" }
            # 365.3: watch the run job by job instead of `gh run watch`, which stopped with no
            # reason. A failed job's log names its failed tests at once; once every guard, build
            # and test job has finished, a failure stops here without waiting ~10 min more for
            # the browser budgets. The names go to release/board/github-failures.txt, which the
            # next Release click runs on this laptop before it pushes (365.2).
            $failNames = [System.Collections.Generic.List[string]]::new()
            $failSaid = @{}
            $watchStart = Get-Date
            Push-Location $repo
            try {
                while ($true) {
                    $view = $null
                    try { $view = (& gh run view $run.databaseId --json status,conclusion,jobs 2>$null) -join "`n" | ConvertFrom-Json } catch { }
                    if ($view) {
                        foreach ($j in @($view.jobs | Where-Object { $_.conclusion -eq 'failure' -and -not $failSaid.ContainsKey("$($_.databaseId)") })) {
                            $failSaid["$($j.databaseId)"] = $true
                            $log = @(& gh api --allow-escape-sequences "repos/{owner}/{repo}/actions/jobs/$($j.databaseId)/logs" 2>$null | ForEach-Object { ("$_" -replace '\x1b\[[0-9;]*[A-Za-z]', '') -replace '^\S+Z ', '' })
                            $tests = @($log | Where-Object { $_ -match '^##\[error\](?:guard: )?([\w/]+) (Test\w+|Example\w+|Fuzz\w+) failed' } | ForEach-Object { "$($Matches[1]) $($Matches[2])" } | Select-Object -Unique)
                            if (-not $tests.Count) {
                                # A plain go test job ("other packages"): a package's "--- FAIL: TestX"
                                # lines come before its "FAIL wholeops_erp/<folder>" line (365.6).
                                $pend = [System.Collections.Generic.List[string]]::new()
                                $tests = @(@(foreach ($l in $log) {
                                    if ($l -match '^--- FAIL: (\w+)') { $pend.Add($Matches[1]) }
                                    elseif ($l -match '^(FAIL|ok)\s+wholeops_erp/(\S+)') { $pk = $Matches[2]; if ($Matches[1] -eq 'FAIL') { foreach ($n in $pend) { "$pk $n" } }; $pend.Clear() }
                                }) + @($pend | ForEach-Object { "? $_" }) | Select-Object -Unique)
                            }
                            $why = @($log | Where-Object { ($_ -match '^##\[error\]' -and $_ -notmatch 'Process completed with exit code') -or $_ -match '^FAIL\s+\S' } | Select-Object -First 4)
                            foreach ($t in $tests) { if (-not $failNames.Contains($t)) { $failNames.Add($t) } }
                            $line = "GitHub job '$($j.name)' failed: $(if ($tests.Count) { ($tests -join ', ') } else { ($why -join ' | ') -replace '##\[error\]', '' })"
                            Write-Host "   $line"
                            if ($failSaid.Count -eq 1) { Send-PhoneNotice "ERP release $($last.commit.Substring(0, 7)): $line" | Out-Null }
                        }
                        if ($failNames.Count) {
                            $board = Join-Path $repo 'release/board'
                            $ff = Join-Path $board 'github-failures.txt'
                            $old = @(if (Test-Path -LiteralPath $ff) { Get-Content -LiteralPath $ff | Where-Object { $_ -and $_ -notmatch '^#' } })
                            $keep = @(@($old) + @($failNames | Where-Object { $_ -notlike '? *' } | ForEach-Object { "$_ # run $($run.databaseId)" }) | Select-Object -Unique)
                            $keep = @($keep | Group-Object { ($_ -split ' # ')[0] } | ForEach-Object { $_.Group[-1] } | Select-Object -Last 60)
                            if (Test-Path -LiteralPath $board) { [IO.File]::WriteAllText($ff, (@('# <package> <Test> # run: tests GitHub failed; the Release click runs them before it pushes (365.2)') + $keep -join "`n") + "`n", [Text.UTF8Encoding]::new($false)) }
                        }
                        if ($view.status -eq 'completed') { break }
                        $early = @($view.jobs | Where-Object { $_.name -match '^(Guard|Build|Tests)' })
                        if ($failSaid.Count -and $early.Count -and -not @($early | Where-Object { $_.status -ne 'completed' }).Count) { break }
                    }
                    if (((Get-Date) - $watchStart).TotalMinutes -ge 90) { Stop-Deploy "the GitHub run of release $($last.commit.Substring(0, 7)) is still not finished after 90 min: $($run.url)" }
                    Start-Sleep -Seconds 20
                }
            } finally { Pop-Location }
            if ($failSaid.Count -or $view.conclusion -ne 'success') {
                $named = if ($failNames.Count) { " - failed: $($failNames -join ', ')" } else { '' }
                Stop-Deploy "the GitHub run of release $($last.commit.Substring(0, 7)) failed, so main did not move$named - fix it and run Release.cmd again: $($run.url)"
            }
            Invoke-Git @('fetch', '-q', 'origin') | Out-Null
            & git -C $repo merge-base --is-ancestor $last.commit origin/main 2>$null
            if ($LASTEXITCODE -ne 0) { Stop-Deploy "the GitHub run passed but main does not hold release $($last.commit.Substring(0, 7)) - see the promote job: $($run.url)" }
            Note "GitHub run passed and moved main: $($run.url)"
        }
    }
}
$target = (Invoke-Git @('rev-parse', 'origin/main'))[0]
$short = $target.Substring(0, 7)
$localOnly = [int](Invoke-Git @('rev-list', '--count', 'origin/main..main'))[0]
if ($localOnly -gt 0) {
    # With tests on GitHub, the records are committed while the run is still open and
    # cannot be pushed to main before it passes; they are not deployed either way.
    $localFiles = @((Invoke-Git @('diff', '--name-only', 'origin/main...main')) | Where-Object { $_ })
    if (@($localFiles | Where-Object { $_ -notin $recordFiles }).Count) { Stop-Deploy "main has $localOnly commit(s) that are not on origin - run Release.cmd first (never deploy what GitHub does not have)" }
    Note "main has $localOnly local commit(s) of the working records only - not deployed; push them after"
}
if ($last -and $last.commit -and $last.commit -ne $target -and $last.status -in @('passed', 'committed')) {
    & git -C $repo merge-base --is-ancestor $last.commit $target 2>$null
    if ($LASTEXITCODE -eq 0) {
        $since = @((Invoke-Git @('diff', '--name-only', "$($last.commit)..$target")) | Where-Object { $_ })
        if ($since.Count -and -not @($since | Where-Object { $_ -notin $recordFiles }).Count) {
            Note "origin/main $short adds only the working records ($($since -join ', ')) to release $($last.commit.Substring(0, 7)) - deploying the release commit"
            $target = $last.commit
            $short = $target.Substring(0, 7)
        }
    }
}
# 'committed' is a -NoPush run that passed every gate and was pushed by hand
# afterwards (0.20.0, 2026-10-30): $target is origin/main, so it is on GitHub.
if (-not $last -or $last.commit -ne $target -or $last.status -notin @('passed', 'committed')) {
    $why = "origin/main is $short but the last passed Release.cmd run is $(if ($last -and $last.commit) { "$($last.commit.Substring(0,7)) ($($last.status))" } else { 'none on this machine' }) - run Release.cmd so this exact commit goes through the gates"
    if (-not $Check) { Stop-Deploy $why }
    Note "NOTE (would stop a real deploy): $why"
} else { Note "origin/main $short passed Release.cmd at $($last.at)" }
$live = Get-Live $cfg.hosts[0]
if (-not $live) {
    $live = (Remote "curl -s -m 10 http://127.0.0.1:8080/api/v1/version") -join '' | ConvertFrom-Json
}
$liveCommit = "$($live.git_commit)"
Note "live: $($live.version) ($liveCommit)"
$floor = Get-SecurityFloor $target
if (Test-BelowFloor "$($live.version)" $floor) { Note "SECURITY: production runs $($live.version), below the security floor $($floor[0]) ($($floor[1])) - this deploy closes it" }
if ($target.StartsWith($liveCommit) -and $liveCommit.Length -ge 7) {
    Write-Host "Already live: $short is what production runs." -ForegroundColor Green
    if (-not $Check) { exit 0 }   # -Check still reports below whether the server config matches the repo
}
& git -C $repo cat-file -e "$liveCommit^{commit}" 2>$null
if ($LASTEXITCODE -ne 0) { Stop-Deploy "the live commit $liveCommit is not in this repo - fetch it, or check what production runs" }

# ------------------------------------------------------ D0c release signature
# Stage 49.10.6b.3: deploy.ps1 signs the binary with the release key on this
# machine and remote_deploy.sh checks it with the server's openssl before the
# binary runs. A missing key or an openssl that cannot check ed25519 is found
# here, before the backup, not after the build.
Write-Gate 'D0c Release signature'
$signKey = if ($env:ERP_RELEASE_SIGNING_KEY) { $env:ERP_RELEASE_SIGNING_KEY } else { Join-Path $env:USERPROFILE '.erp-release\signing.key' }
& git -C $repo cat-file -e "$($target):release/signing.pub" 2>$null
$pubCommitted = ($LASTEXITCODE -eq 0)
if (Test-Path -LiteralPath $signKey) {
    Note "release signing key: $signKey$(if (-not $pubCommitted) { ' (release/signing.pub not committed yet - commit it with the next release)' })"
} elseif ($pubCommitted) {
    $why = "the release signing key is not at $signKey but release/signing.pub is committed - restore the key from its safe copy (or set ERP_RELEASE_SIGNING_KEY)"
    if (-not $Check) { Stop-Deploy $why }
    Note "NOTE (would stop a real deploy): $why"
} else {
    Note "no release signing key yet: this deploy creates $signKey and writes release/signing.pub (commit it with the next release) - keep a safe copy of the key off this machine"
}
$ssl = (Remote "openssl version 2>&1 || true") -join ' '
if ($ssl -notmatch 'OpenSSL [3-9]\.') {
    $why = "the server's openssl ('$ssl') cannot check an ed25519 release signature - OpenSSL 3 is needed (Ubuntu 22.04+)"
    if (-not $Check) { Stop-Deploy $why }
    Note "NOTE (would stop a real deploy): $why"
} else { Note "server: $ssl" }
$pinState = (Remote "test -s /etc/erp/release-signing.pub && echo pinned || echo none") -join ''
Note $(if ($pinState -eq 'pinned') { 'server trusts the release key in /etc/erp/release-signing.pub' } else { 'server has no release key yet - this deploy pins the one it brings' })

# ------------------------------------------------------ D0d Upgrade channel
# Item 162.8: the host's UPGRADE_CHANNEL (recorded by installcheck, 47.12.8)
# against the build's channel (release/channel.txt, default stable). cmd/upgradegate
# decides: hold takes nothing, a stable host takes no candidate build. Only that
# one env line is read, never a secret.
Write-Gate 'D0d Upgrade channel'
$chEnv = ((Remote "grep -E '^[[:space:]]*(export[[:space:]]+)?UPGRADE_CHANNEL=' /etc/erp/erp.env || true") -join "`n")
$buildCh = (@(& git -C $repo show "$($target):release/channel.txt" 2>$null) | Select-Object -First 1)
if (-not $buildCh) { $buildCh = 'stable' }
Push-Location $repo
try { $chOut = @($chEnv | & $cfg.goBin run ./cmd/upgradegate -host-env - -build "$buildCh".Trim() 2>&1 | ForEach-Object { "$_" }); $chCode = $LASTEXITCODE } finally { Pop-Location }
Note "upgrade channel: $($chOut -join ' ')"
if ($chCode -ne 0) {
    $why = "the host's upgrade channel does not take this build - $($chOut -join ' ')"
    if (-not $Check) { Stop-Deploy $why }
    Note "NOTE (would stop a real deploy): $why"
}

# ------------------------------------------------ D0e Release-candidate record
# Items 47.17.3 / 49.17.2: Release's gate G10b wrote one evidence record for this exact
# commit; `releasegate verify` (the Test-CandidateRecord helper in ReleaseCommon.ps1)
# refuses a record for another commit or tree, a missing one, and one with a failing
# blocking check (release/gate-policy.json, docs/operations/release-candidate-gate.md).
# Runs before the backup, so a refused candidate changes nothing on the server.
Write-Gate 'D0e Release-candidate record'
$rcCheck = Test-CandidateRecord -Repo $repo -Target $target -ReportDir $reportDir -Go $cfg.goBin
foreach ($l in $rcCheck.Lines) { Note "release-candidate: $l" }
if (-not $rcCheck.Ok) {
    $why = "the release-candidate gate does not clear this commit - $($rcCheck.Lines -join '; ')"
    if (-not $Check) { Stop-Deploy $why }
    Note "NOTE (would stop a real deploy): $why"
}

# ------------------------------------------------- D1 what changes client data
Write-Gate 'D1 What this deploy changes in client data'
$newMig = @((Invoke-Git @('diff', '--name-only', '--diff-filter=A', $liveCommit, $target, '--', 'db/')) | Where-Object { $_ -like '*.sql' })
$tmpDir = Join-Path $env:TEMP "deploy_scan_$ts"
New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null
$files = foreach ($m in $newMig) {
    $p = Join-Path $tmpDir (Split-Path $m -Leaf)
    [IO.File]::WriteAllText($p, ((& git -C $repo show "$($target):$m") -join "`n"))
    $p
}
$goDiff = Invoke-Git @('diff', $liveCommit, $target, '--', '*.go')
$findings = Get-DataChangeFindings -MigrationFiles @($files) -AddedGoLines @(Get-AddedGoLines $goDiff)
Remove-Item $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
Note "$($newMig.Count) migration(s) not yet on production"
Format-Findings $findings | ForEach-Object { Note $_ }
$serious = @($findings | Where-Object { $_.Kind -ne 'metadata' })
$disk = (Remote "df -P / | awk 'NR==2{print `$5}'")[0]
Note "server disk: $disk used"
# Server configuration the deploy keeps in step (Stage 109.11): the droplet ran
# the first baseline systemd unit for weeks while the repo's sandbox sat unused.
$unitRepo = ((& git -C $repo show "$($target):deploy/erp.service") -join "`n").Trim()
$unitLive = ((Remote "cat /etc/systemd/system/erp.service") -join "`n").Trim()
if ($unitRepo -eq $unitLive) { Note 'service file: the live one matches the repo' }
else { Note 'service file: differs from the repo - this deploy installs it (and puts the old one back by itself if the ERP is not healthy on it)' }
# 480.3: the database's one-time rename (deploy/rename_database.sh) - named
# here so the owner sees it before YES. Only a line count leaves the server.
$oldDbLines = (Remote "grep -cE '^[^#]*DATABASE_URL[A-Z0-9_]*=.*/custom_erp([?`"]|`$)' /etc/erp/erp.env || true") -join ''
if ("$oldDbLines".Trim() -match '^[1-9]') { Note 'database: this deploy renames custom_erp to wholeops_erp once (480.3) - the ERP stops for a few seconds, erp.env is pointed at the new name, and it all goes back by itself if the ERP cannot connect' }
# Secret keys (135.14, learned at 0.13.0): a key the build reads that has no
# value in erp.env and no key file on the server is generated there at first
# start - outside every database backup. STORED_VALUE_KEY sealed the gift cards
# that way. Only variable names are read from erp.env, never values.
$keyFiles = [ordered]@{ JWT_SECRET = 'jwt_secret.local'; AUDIT_ARCHIVE_KEY = 'audit_archive_key.local' }
foreach ($line in @(Invoke-Git @('grep', '-h', '-o', '-E', 'loadVersionedKeyring\("[A-Z_]+", "[a-z_]+\.local"\)', $target, '--', 'engines/*.go', ':!engines/*_test.go'))) {
    foreach ($m in [regex]::Matches("$line", 'loadVersionedKeyring\("([A-Z_]+)", "([a-z_]+\.local)"\)')) { $keyFiles[$m.Groups[1].Value] = $m.Groups[2].Value }
}
# Remote returns its lines as one array object - no @() around it, or the
# list nests one level deep and -contains never matches.
$envNames = Remote "grep -E '^[A-Z0-9_]+=.' /etc/erp/erp.env | cut -d= -f1"
# 480.2: the old folder until the first build after the rename carries the keys over.
# 489.9: the folder is put together here, not as a shell $d inside this "..." string:
# PowerShell filled $d with nothing, so the check listed /custom_erp, found no key file
# and called AUDIT_ARCHIVE_KEY and WEB_PUSH_KEY missing although both files were there.
$cfgDir = "$($cfg.remoteDir)/.config"
$keyDir = (Remote "if [ -d $cfgDir/wholeops_erp ]; then echo $cfgDir/wholeops_erp; else echo $cfgDir/custom_erp; fi")[0]
$localFiles = Remote "ls -1 $keyDir 2>/dev/null || true"
$missingKeys = @()
foreach ($name in @($keyFiles.Keys)) {
    $file = $keyFiles[$name]
    if ($envNames -contains $name) { continue }
    if (@($envNames | Where-Object { $_ -match "^${name}_\d+$" }).Count) {
        # A numbered key without the plain one: the ring still reads the file.
        if ($localFiles -contains $file) { Note "key ${name}: in erp.env as ${name}_<n>, and the server still reads $keyDir/$file for what it sealed before - keep that file with the backups" }
        continue
    }
    if ($localFiles -contains $file) {
        # AUDIT_ARCHIVE_KEY is one key with no _<n> ring: any value set later
        # cannot open what the file sealed.
        $move = if ($name -eq 'AUDIT_ARCHIVE_KEY') { "never set $name now (it has no _<n> ring, so a new value cannot read the archives the file sealed)" } else { "to move it into erp.env add ${name}_1, never plain $name (that replaces the file's key and what it sealed can no longer be read)" }
        Note "key ${name}: only in $keyDir/$file on the server - keep that file with the backups; $move"
    } else { $missingKeys += $name }
}
if ($missingKeys.Count) {
    $why = "erp.env sets no $($missingKeys -join ', ') and the server has no key file for it - the new build would generate one at first start, outside every backup. Add it to /etc/erp/erp.env first (deploy/erp.env.example says how)"
    if (-not $Check) { Stop-Deploy $why }
    Note "NOTE (would stop a real deploy): $why"
} else { Note "secret keys ($($keyFiles.Count)): each is set in erp.env or already has its key file on the server" }
# 158.2: with no alert webhook, a panic, a failed or stale backup and a burst
# of errors reach only the server log (engines/alerting.go) and nobody is told.
# A warning, not a stop: the deploy itself is safe without it.
if ($envNames -contains 'OPS_ALERT_WEBHOOK_URL') { Note 'alerts: OPS_ALERT_WEBHOOK_URL is set in erp.env - panics, backup failures and error bursts are sent out' }
else { Note 'WARNING alerts: erp.env sets no OPS_ALERT_WEBHOOK_URL - panics, failed or stale backups and error bursts reach only the server log. Set it in /etc/erp/erp.env (docs/operations/incident-runbook.md section 3)' }
if ($Check) {
    $report | Set-Content -LiteralPath $reportPath -Encoding utf8
    Write-Host ''
    Write-Host "CHECK ONLY - nothing deployed. Report: $reportPath" -ForegroundColor Green
    exit 0
}
if ($serious.Count -and -not $Yes) {
    Write-Host ''
    Write-Host "The deploy will make the $($serious.Count) change(s) above to app and minn data." -ForegroundColor Yellow
    Send-PhoneNotice "ERP deploy of $short is waiting for you to type YES: $($serious.Count) change(s) to app and minn data" | Out-Null
    $answer = Read-Host 'Type YES to deploy, anything else to stop'
    if ($answer -cne 'YES') { Stop-Deploy 'not confirmed' }
    Note 'data changes confirmed (YES)'
}

# --------------------------------------------------- D2 backup + rollback copy
Write-Gate 'D2 Backup and rollback copy'
$rd = $cfg.remoteDir
$b = Remote "cd $rd && set -a && . /etc/erp/erp.env && set +a && sudo -u erp -E bash deploy/backup.sh 2>&1 | tail -n 3"
$dump = ($b | ForEach-Object { if ($_ -match 'backup complete:\s*(\S+)') { $Matches[1] } }) | Select-Object -Last 1
if (-not $dump) { Stop-Deploy "backup did not complete:`n$($b -join "`n")" }
$sum = Remote "cd `$(dirname $dump) && sha256sum -c `$(basename $dump).sha256"
if (-not ($sum -join ' ').Contains(': OK')) { Stop-Deploy "backup checksum did not verify: $($sum -join ' ')" }
Note "backup $dump (sha256 OK)"
$rb = "rollback_$(Get-Date -Format 'yyyyMMdd_HHmmss')"
Remote "cd $rd && mkdir -p $rb && cp -a erp-server public db $rb/" | Out-Null
Note "rollback copy $rd/$rb"

# ---------------------------------------------------------------- D3 deploy
Write-Gate "D3 Deploy $short"
$wt = Join-Path $env:TEMP "erp_deploy_$short`_$ts"
Invoke-Native -Exe 'git' -Arguments @('-C', $repo, '-c', 'core.autocrlf=false', 'worktree', 'add', '--detach', $wt, $target) | Out-Null
# Shown live and kept: deploy.ps1 writes with Write-Host (stream 6).
# The number Release.cmd wrote into internal/server/VERSION (gate G4b) is the
# number production reports - one number in the binary, the docs and the ledger.
$relVer = ((& git -C $repo show "$($target):internal/server/VERSION") -join '').Trim()
if ($relVer -notmatch '^\d+\.\d+\.\d+$') { Stop-Deploy "internal/server/VERSION at $short is '$relVer', not a release number" }
Note "release $relVer"
# 49.10.6b.3: -PubOut - the first signed deploy writes release/signing.pub into
# the main tree (not the throwaway worktree), so the next Release.cmd ships it.
# Only to a deploy.ps1 that has the parameter (a commit from before it has not).
$deployArgs = @{ Target = $cfg.target; Version = $relVer }
if ((Get-Content -LiteralPath (Join-Path $wt 'deploy\deploy.ps1') -Raw) -match '\[string\]\$PubOut') { $deployArgs.PubOut = Join-Path $repo 'release\signing.pub' }
$out = @(& (Join-Path $wt 'deploy\deploy.ps1') @deployArgs *>&1 | ForEach-Object { $s = "$_"; Write-Host "   $s"; $s })
$out | Where-Object { $_ -match 'Release |\[apply\]|Applied|\[sync|\[cost-center\]|WARN|DEPLOY-|RELEASE-|REFUSED|signing key|Signed|recorded|actions=' } | ForEach-Object { $report.Add("- $_") }
if (-not ($out | Where-Object { $_.Trim() -eq 'DEPLOY-OK' })) {
    # 49.17.6: a rollback that leaves a known, fixed vulnerability live is said
    # out loud, with the containment to use until a fixed build is live.
    $after = Get-Live $cfg.hosts[0]
    if ($after -and (Test-BelowFloor "$($after.version)" $floor)) {
        $report.Add("- **SECURITY:** production is back on $($after.version), below the security floor $($floor[0]) ($($floor[1])). Contain it now with Activity Log -> Security (sign out everyone / freeze exports) and record the security owner's decision here until a fixed build is live.")
    }
    Stop-Deploy "deploy.ps1 did not report DEPLOY-OK (production stays on the previous build, or rolled back):`n$(($out | Select-Object -Last 15) -join "`n")"
}

# ---------------------------------------------------------------- D4 verify
Write-Gate 'D4 Every host answers with the new build'
$ver = [regex]::Match(((& git -C $repo show "$($target):public/app.js") -join "`n"), "VIEW_MODULE_VERSION = '(\d+)'").Groups[1].Value
# Caddy answers 503 for the first seconds after the restart (0.9.0: every host 503
# at D4, all 200 twenty seconds later), so a host gets up to 90 s before it counts.
$bad = @()
foreach ($h in $cfg.hosts) {
    $until = (Get-Date).AddSeconds(90)
    do {
        $hostBad = @()
        foreach ($path in @('/', '/api/v1/health', "/app.js?v=$ver")) {
            $r = Invoke-WebRequest -Uri "https://$h$path" -TimeoutSec 20 -SkipHttpErrorCheck -UseBasicParsing
            if ($r.StatusCode -ne 200) { $hostBad += "$h$path -> $($r.StatusCode)" }
        }
        $v = Get-Live $h
        if (-not $v -or -not $target.StartsWith("$($v.git_commit)")) { $hostBad += "$h reports $($v.git_commit)" }
        if ($hostBad.Count -and (Get-Date) -lt $until) { Start-Sleep -Seconds 5 }
    } while ($hostBad.Count -and (Get-Date) -lt $until)
    if ($hostBad.Count) { $bad += $hostBad } else { Note "$h  200  $($v.version) ($($v.git_commit))" }
}
if ($bad.Count) { Stop-Deploy "deployed, but: $($bad -join '; ') - check the site now (rollback copy: $rd/$rb)" }
$disk = (Remote "df -P / | awk 'NR==2{print `$5}'")[0]
Note "server disk after cleanup: $disk"
# D4a (109.12): when the 10-day deep cleanup last ran - its stamp, written by
# server_cleanup.sh --deep. Over 11 days means the 04:15 cron is not running it.
# A note, never a stop.
$deepLast = "$((Remote 'cat /var/lib/erp-cleanup/deep.last 2>/dev/null || true')[0])".Trim()
if ($deepLast -match '^\d+$') {
    $deepAt = [DateTimeOffset]::FromUnixTimeSeconds([int64]$deepLast).ToLocalTime()
    $deepDays = [math]::Floor(((Get-Date) - $deepAt.LocalDateTime).TotalDays)
    Note ("deep cleanup last ran $($deepAt.ToString('yyyy-MM-dd HH:mm')) ($deepDays days ago)" + $(if ($deepDays -gt 11) { ' - **overdue**: check the 04:15 cron and /var/log/erp-cleanup.log' } else { '' }))
} else {
    Note 'deep cleanup has not run on this server yet (the 04:15 cron starts it)'
}
# D4b (49.6.3; owner, 2026-11-14: "all recommended"): days until each host's TLS
# certificate expires, read the way a browser reads it. Caddy renews 30 days out,
# so under 21 days means renewal is failing. The ops alert webhook (20.2) is meant
# to watch this; until it is set, this line is the watch. A note, never a stop.
foreach ($h in $cfg.hosts) { Note (Get-CertificateExpiryNote $h) }
# D5 (49.17.2): the restore drill's own record, for the next release's gate. A note, never a stop.
try {
    $drillLines = Remote "cat $rd/backups/restore-drill-evidence.json 2>/dev/null || true"
    Note (Import-RestoreDrillEvidence -Repo $repo -Go $cfg.goBin -RemoteLines $drillLines -Commit $target)
} catch { Note "restore-drill record not read: $($_.Exception.Message)" }
# D6 (177.5): the exact code map, redrawn by Release after its push. It goes into the
# shared tree for the records commit, only where nobody changed those files since HEAD.
# A note, never a stop.
try {
    $brain = Read-BrainRedraw
    if ($brain -and $brain.commit -eq $target -and $brain.state -eq 'running') {
        Write-Host '   waiting for the code map redraw...'
        $brain = Wait-BrainRedraw 10
    }
    if (-not $brain -or $brain.commit -ne $target) { Note "code map: no redraw of $short on this machine - run pwsh docs/brain/update-brain.ps1" }
    elseif ($brain.state -ne 'done') { Note "code map redraw $($brain.state): $($brain.why) - see $BrainRedrawDir\redraw.log" }
    else {
        $copied = @()
        foreach ($f in $BrainRedrawFiles) {
            & git -C $repo diff --quiet HEAD -- $f 2>$null
            if ($LASTEXITCODE -ne 0) { Note "code map: $f has changes in the shared tree - left as is"; continue }
            $src = Join-Path $BrainRedrawDir $f
            $dst = Join-Path $repo $f
            if (-not (Test-Path -LiteralPath $dst) -or (Get-FileHash -LiteralPath $src).Hash -ne (Get-FileHash -LiteralPath $dst).Hash) {
                Copy-Item -LiteralPath $src -Destination $dst -Force
                $copied += $f
            }
        }
        Note $(if ($copied.Count) { "code map redrawn in $($brain.why): $($copied -join ', ') - commit them with the working records" } else { "code map redrawn in $($brain.why); unchanged" })
    }
} catch { Note "code map not brought in: $($_.Exception.Message)" }
$report | Set-Content -LiteralPath $reportPath -Encoding utf8
Invoke-Native -Exe 'git' -Arguments @('-C', $repo, 'worktree', 'remove', '--force', $wt) -AllowFail | Out-Null
Write-Host ''
Write-Host "DEPLOYED $short to $($cfg.hosts -join ', ')" -ForegroundColor Green
Write-Host "Report: $reportPath"
Send-PhoneNotice "ERP $($v.version) DEPLOYED ($short) - live on $($cfg.hosts -join ', ')" | Out-Null
exit 0
} catch {
    Stop-Deploy "$($_.Exception.Message)"
}
