<#
Build the Linux ERP binary on this Windows dev machine and ship it to the
Droplet, then migrate + restart. The Linux counterpart of promote.ps1's
build -> ship -> migrate -> restart loop, for redeploys after the one-time
box setup (see deploy/README.md).

Prereqs on the box (done once during setup, per README):
  - SSH key auth for the deploy user (so scp/ssh don't prompt for a password)
  - /opt/erp exists and is owned by the deploy user
  - deploy/ scripts, /etc/erp/erp.env, and the systemd unit are already in place
  - passwordless sudo for the restart, e.g. in /etc/sudoers.d/erp-deploy:
      <deployuser> ALL=(root) NOPASSWD: /bin/systemctl restart erp
  - OpenSSL 3 (Ubuntu 22.04+): remote_deploy.sh checks the binary's release
    signature with it (Stage 49.10.6b.3)

On this machine: the release signing key (Stage 49.10.6b.3) at
%USERPROFILE%\.erp-release\signing.key (or -SigningKey / ERP_RELEASE_SIGNING_KEY).
The first deploy without one creates it and writes release/signing.pub; keep a
safe copy of the key, and commit release/signing.pub with the next release.

Usage:
  .\deploy\deploy.ps1 -Target erp@203.0.113.10
  .\deploy\deploy.ps1 -Target erp@erp.yourdomain.com -RemoteDir /opt/erp
#>
param(
    [Parameter(Mandatory)][string]$Target,       # user@host
    [string]$RemoteDir = "/opt/erp",
    # Stage 90: the release number is worked out from what is live (see below).
    # Pass it only to override the rule - e.g. -Version 1.0.0 at go-live.
    [string]$Version = "",
    # Stage 109: Deploy.cmd passes the number Release.cmd wrote into
    # internal/server/VERSION, and says so in the ledger note.
    [string]$ReleaseNote = "",  # not $Notes: PowerShell names are case-insensitive and $notes below would wipe it
    # Stage 49.10.6b.3: the release signing key - a file on this machine, never
    # in the repo. Default: $env:ERP_RELEASE_SIGNING_KEY, else
    # %USERPROFILE%\.erp-release\signing.key (created on the first deploy).
    [string]$SigningKey = "",
    # Where to write release/signing.pub while the repo has none yet. Deploy.cmd
    # deploys from a temporary worktree, so it passes the main tree's path here
    # and the next Release.cmd ships the file.
    [string]$PubOut = ""
)
$ErrorActionPreference = "Stop"

$RepoRoot = Split-Path $PSScriptRoot -Parent
$GoBin = "$env:USERPROFILE\go-portable\go\bin\go.exe"
if (-not (Test-Path $GoBin)) { throw "go.exe not found at $GoBin" }

$commit    = (& git -C $RepoRoot rev-parse --short HEAD).Trim()
$buildTime = (Get-Date -AsUTC -Format "yyyy-MM-ddTHH:mm:ssZ")

# Stage 90: the release number. The live build reports its own version and
# commit; cmd/releasever applies the rule to the commits since then (a feat
# commit bumps MINOR, anything else PATCH; MAJOR only through -Version).
$live = $null
try { $live = (& ssh $Target "curl -s -m 5 http://127.0.0.1:8080/api/v1/version") | ConvertFrom-Json } catch { $live = $null }
$notes = ""
if ($Version) {
    $notes = if ($ReleaseNote) { $ReleaseNote } else { "version set by hand" }
} elseif ($live -and $live.version -and $live.git_commit -and $live.git_commit -ne "dev") {
    Push-Location $RepoRoot
    try {
        $Version = "$(& $GoBin run ./cmd/releasever -previous $live.version -since $live.git_commit | Select-Object -Last 1)".Trim()
        if ($LASTEXITCODE -ne 0) { throw "cmd/releasever could not number this release (reason above); pass -Version" }
    } finally { Pop-Location }
    $notes = "from $($live.version) ($($live.git_commit))"
} else {
    throw "Could not read the live build's version from $Target (/api/v1/version). Pass -Version to set the release number by hand."
}
if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw "Release version '$Version' is not MAJOR.MINOR.PATCH" }

# Stage 90.5: the ledger note says what changed, not which number. Release.cmd
# writes each release commit's titles as "- " lines in its body; a hand commit
# has only its subject. One line per change since the live commit, without the
# stage number - the Control Panel's Releases table shows them.
function Get-ReleaseSummary([string]$Repo, [string]$Since) {
    $enc = [Console]::OutputEncoding
    [Console]::OutputEncoding = [Text.Encoding]::UTF8   # git writes UTF-8; the default code page garbles the dashes
    try { $log = (& git -C $Repo log --no-merges --format='%s%x1f%b%x1e' "$Since..HEAD" 2>$null) -join "`n"; $code = $LASTEXITCODE }
    finally { [Console]::OutputEncoding = $enc }
    if ($code -ne 0) { return "" }
    $lines = foreach ($c in ($log -split '\x1e')) {
        $subject, $body = $c.Trim() -split '\x1f', 2
        if (-not $subject) { continue }
        if ($subject -match '^(\w+): release \d+\.\d+\.\d+ - (\d+) file\(s\)$') {
            # No titles: a docs-only release adds nothing; 0.6.0 said only "39 file(s)".
            if ($Matches[1] -ne 'docs') { "$($Matches[2]) files changed" }
        } elseif ($subject -match '^\w+: release \d+\.\d+\.\d+ - ') {
            "$body" -split "`n" | Where-Object { $_ -match '^- ' } | ForEach-Object { $_.Substring(2) }
        } elseif ($subject -notmatch '^(docs|chore|test|ci|build|style)(\([^)]*\))?!?:') {
            # A hand commit: features and fixes say what changed; "docs: release 0.2.0 deployed ..." does not.
            $subject -replace '^\w+(\([^)]*\))?!?:\s*', ''
        }
    }
    $emDash = [string][char]0x2014
    $garbled = [string][char]0x393 + [char]0xC7 + [char]0xF6   # an em dash as 0.11.0's commit stored it
    # "Stage 88 (88.2-88.6) - OMS ...", "Stages 110-112 - ...", "Stages 114 and 115 - ..." -> "OMS ...", "..."
    $stage = '(^|;\s*)Stages?\s+[\d.]+[A-Za-z]?(\s*(?:-|,|and)\s*[\d.]+[A-Za-z]?)*(\s*\([^)]*\))?\s*[' + $emDash + [char]0x2013 + ':-]\s*'
    # Very small (user, 2026-10-24): each change's headline - the words before
    # its first colon, semicolon or comma, 32 characters at most - and the
    # first three on one line.
    $out = foreach ($l in $lines) {
        $t = (($l -replace $garbled, $emDash) -replace $stage, '$1') -replace '"', ''
        $t = ($t -split '[:;,]', 2)[0].Trim()
        if (-not $t) { continue }
        if ($t.Length -gt 32) { $t = $t.Substring(0, 32); $t = $t.Substring(0, [Math]::Max($t.LastIndexOf(' '), 1)).TrimEnd() + [char]0x2026 }
        $t.Substring(0, 1).ToUpper() + $t.Substring(1)
    }
    $out = @($out | Select-Object -Unique)
    if (-not $out.Count) { return "Guides and records only" }
    $note = ($out | Select-Object -First 3) -join " $([char]0xB7) "
    if ($out.Count -gt 3) { $note += " +$($out.Count - 3) more" }
    return $note
}
if (-not $ReleaseNote -and $live -and $live.git_commit -and $live.git_commit -ne "dev") {
    $summary = Get-ReleaseSummary $RepoRoot $live.git_commit
    if ($summary) { $notes = $summary }
}
$by = (& git -C $RepoRoot config user.name)
if (-not $by) { $by = $env:USERNAME }
$by = ($by -replace "[^A-Za-z0-9 ._-]", "").Trim()
Write-Host "Release $Version - $($notes -replace "`n", '; ')" -ForegroundColor Cyan

# Stage 49.10.6b.3: the binary is signed here with the release key, and the
# server checks the signature (remote_deploy.sh, with its own openssl) before
# the binary runs. The key is found - or, the very first time, made - before
# the slow build, so a missing key stops the deploy before anything is shipped.
# The signing tool is built for this machine into deploy/build (git-ignored,
# replaced each deploy); it prints what it makes and this script writes the
# files (Controlled Folder Access stops a freshly built binary from writing
# under Documents).
New-Item -ItemType Directory -Force -Path (Join-Path $PSScriptRoot "build") | Out-Null
$signTool = Join-Path $PSScriptRoot "build\releasesign.exe"
Push-Location $RepoRoot
try {
    & $GoBin build -o $signTool ./cmd/releasesign
    if ($LASTEXITCODE -ne 0) { throw "go build ./cmd/releasesign failed" }
} finally { Pop-Location }
if (-not $SigningKey) {
    $SigningKey = if ($env:ERP_RELEASE_SIGNING_KEY) { $env:ERP_RELEASE_SIGNING_KEY } else { Join-Path $env:USERPROFILE '.erp-release\signing.key' }
}
$committedPub = Join-Path $RepoRoot 'release\signing.pub'
if (-not (Test-Path -LiteralPath $SigningKey)) {
    if (Test-Path -LiteralPath $committedPub) {
        throw "The release signing key is not at $SigningKey, but release/signing.pub is committed - restore the key from its safe copy (or point ERP_RELEASE_SIGNING_KEY at it). A new key would be refused: the server trusts the committed one."
    }
    & $signTool keygen -key $SigningKey
    if ($LASTEXITCODE -ne 0) { throw "could not create the release signing key at $SigningKey" }
    Write-Host "Created the release signing key at $SigningKey. Keep a copy somewhere safe off this machine (password manager or encrypted USB); never commit it or send it anywhere." -ForegroundColor Yellow
}
$pubPem = ((& $signTool pub -key $SigningKey) -join "`n") + "`n"
if ($LASTEXITCODE -ne 0) { throw "the release signing key at $SigningKey could not be read" }
if (-not (Test-Path -LiteralPath $committedPub)) {
    # First signed deploy: the server pins this key; the repo should carry it too.
    if (-not $PubOut) { $PubOut = $committedPub }
    if ((Test-Path -LiteralPath $PubOut) -and (((Get-Content -LiteralPath $PubOut -Raw) -replace '\s', '') -ne ($pubPem -replace '\s', ''))) {
        throw "$PubOut names another release key than $SigningKey - sort out which key is the release key before deploying"
    }
    [IO.File]::WriteAllText($PubOut, $pubPem)
    Write-Host "Wrote $PubOut - commit it with the next release (the server pins this key on this deploy)." -ForegroundColor Yellow
}

$ldflags   = "-s -w -X wholeops_erp/internal/server.gitCommit=$commit -X wholeops_erp/internal/server.buildTime=$buildTime -X wholeops_erp/internal/server.releaseVersion=$Version"

$buildDir = Join-Path $PSScriptRoot "build"
New-Item -ItemType Directory -Force -Path $buildDir | Out-Null
$out = Join-Path $buildDir "erp-server"

Write-Host "Cross-compiling erp-server (linux/amd64) @ $commit..." -ForegroundColor Cyan
$env:GOOS = "linux"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
Push-Location $RepoRoot
try {
    & $GoBin build -ldflags="$ldflags" -o $out ./cmd/server
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
    Remove-Item Env:\GOOS, Env:\GOARCH, Env:\CGO_ENABLED -ErrorAction SilentlyContinue
}

# Stage 49.10.6b.3: sign the binary, and check the signature against the
# committed release/signing.pub before anything leaves this machine - a key
# that is not the committed one would only be refused on the server.
$sigB64 = "$(& $signTool sign -key $SigningKey -in $out)".Trim()
if ($LASTEXITCODE -ne 0 -or -not $sigB64) { throw "could not sign $out with $SigningKey" }
[IO.File]::WriteAllBytes("$out.sig", [Convert]::FromBase64String($sigB64))
$shipPub = Join-Path $buildDir 'release-signing.pub'
[IO.File]::WriteAllText($shipPub, $pubPem)
$checkPub = if (Test-Path -LiteralPath $committedPub) { $committedPub } else { $shipPub }
& $signTool verify -pub $checkPub -in $out -sig "$out.sig" | Out-Null
if ($LASTEXITCODE -ne 0) { throw "the signing key at $SigningKey is not the key release/signing.pub names - nothing was shipped" }
Write-Host "Signed erp-server with release key $((& $signTool fingerprint -pub $checkPub) -join '')" -ForegroundColor Cyan

Write-Host "Shipping binary, public/, and db/ to $Target`:$RemoteDir ..." -ForegroundColor Cyan
# Upload the new binary under a temp name so a failed transfer never leaves a
# half-copied binary in place of the running one.
& scp $out "${Target}:$RemoteDir/erp-server.new"
if ($LASTEXITCODE -ne 0) { throw "scp of binary failed" }
# Stage 49.10.6b.3: its signature and the release public key; remote_deploy.sh
# refuses the binary without them.
& scp "$out.sig" "${Target}:$RemoteDir/erp-server.new.sig"
if ($LASTEXITCODE -ne 0) { throw "scp of the binary's signature failed" }
# Stage 50/BLD-005: this used to scp straight over the LIVE $RemoteDir/public,
# overwriting the running frontend before remote_deploy.sh ever got a chance
# to snapshot the pre-deploy one for rollback - its "pre-deploy snapshot" was
# actually a snapshot of the NEW release, so a rollback never actually
# restored the old frontend (confirmed via docs/qa/audit_deploy_mock.py:
# release_consistent was false on every failure case). Ship to a staging
# name instead, exactly like erp-server.new already does, so the real
# activation - and the real snapshot before it - happens inside
# remote_deploy.sh alongside the binary swap. A stale public.new from an
# interrupted previous attempt is removed first so scp -r recreates it fresh
# rather than nesting a copy inside it.
& ssh $Target "rm -rf $RemoteDir/public.new"
if ($LASTEXITCODE -ne 0) { throw "could not clear stale public.new on remote" }
& scp -r "$RepoRoot\public" "${Target}:$RemoteDir/public.new"
if ($LASTEXITCODE -ne 0) { throw "scp of public/ failed" }
& scp -r "$RepoRoot\db" "${Target}:$RemoteDir/"
if ($LASTEXITCODE -ne 0) { throw "scp of db/ failed" }
# Shipped fresh every deploy, not assumed pre-installed like migrate.sh --
# this carries the auto-rollback safety net itself, so a stale remote copy
# missing a fix would silently defeat the whole point.
& ssh $Target "mkdir -p $RemoteDir/deploy"
if ($LASTEXITCODE -ne 0) { throw "could not create $RemoteDir/deploy on remote" }
& scp "$RepoRoot\deploy\remote_deploy.sh" "${Target}:$RemoteDir/deploy/remote_deploy.sh"
if ($LASTEXITCODE -ne 0) { throw "scp of deploy/remote_deploy.sh failed" }
& scp $shipPub "${Target}:$RemoteDir/deploy/release-signing.pub"
if ($LASTEXITCODE -ne 0) { throw "scp of the release public key failed" }
# Stage 56.9: backup.sh is shipped fresh too. The server's backup monitor reads
# the run row this script writes to public.backup_runs; a stale remote copy
# from before 56.9 writes no row, so the monitor would report every nightly as
# missing. Executable, because the cron line invokes it directly.
& scp "$RepoRoot\deploy\backup.sh" "${Target}:$RemoteDir/deploy/backup.sh"
if ($LASTEXITCODE -ne 0) { throw "scp of deploy/backup.sh failed" }
& ssh $Target "chmod 755 $RemoteDir/deploy/backup.sh"
if ($LASTEXITCODE -ne 0) { throw "could not mark deploy/backup.sh executable on remote" }
# Stage 109.3: the daily server cleanup and its cron installer ride every
# deploy too; remote_deploy.sh installs the schedule once the build is healthy.
# Stage 109.11: so do the systemd unit and its installer - remote_deploy.sh
# installs the unit whenever it differs from the live one, with rollback.
# 2026-10-26: restore_drill.sh too - 0.15.0 changed it (erp-server -verify-restore) and the
# server kept the August copy (Release gate G9b now names any deploy/ script left out here).
# Stage 49.10.6a: restore_media.sh, the only way back from the encrypted media copy.
# Item 290.2: pitr.sh and its installer; remote_deploy.sh refreshes the copy Postgres
# calls only on a box where point-in-time recovery is already on.
foreach ($script in @("server_cleanup.sh", "install_cleanup_cron.sh", "erp.service", "install_service_unit.sh", "restore_drill.sh", "restore_media.sh", "pitr.sh", "install_pitr.sh", "rename_database.sh")) {
    & scp "$RepoRoot\deploy\$script" "${Target}:$RemoteDir/deploy/$script"
    if ($LASTEXITCODE -ne 0) { throw "scp of deploy/$script failed" }
}

Write-Host "Migrating + swapping binary + health-checking + restarting on the box..." -ForegroundColor Cyan
# The actual migrate/swap/restart/health-check/rollback logic lives in
# deploy/remote_deploy.sh, not here -- see that file's header for why (in
# short: bash logic inside a PowerShell here-string bit this script twice
# already, via CRLF line endings and via `$var` being eaten by PowerShell
# interpolation before bash ever saw it; a real LF-normalized file sidesteps
# both). This wrapper only has to get two things right: `set -a` around the
# env source (a systemd EnvironmentFile has no `export`, so a plain `source`
# leaves DATABASE_URL as a shell variable the child process never inherits --
# verified the hard way during the 2026-08-04 deploy) and forcing LF on what
# little bash text remains here.
$remote = @"
set -e
set -a; source /etc/erp/erp.env; set +a
REMOTE_DIR=$RemoteDir DEPLOY_COMMIT=$commit DEPLOY_BY='$by' DEPLOY_NOTES_B64='$([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($notes)))' bash $RemoteDir/deploy/remote_deploy.sh
"@
$remote = $remote -replace "`r`n", "`n"

$remoteOut = & ssh $Target $remote 2>&1
$remoteOut | ForEach-Object { Write-Host $_ }
# remote_deploy.sh's exit code is authoritative (ssh propagates it), but the
# end-state marker it prints last is what tells us WHICH failure this was --
# a deploy that reports success and changed nothing is worse than one that
# fails loudly, so this branches on the marker rather than trusting a 0 exit
# code alone.
if ($remoteOut -contains "DEPLOY-OK") {
    Write-Host "Deployed $Version ($commit) to $Target." -ForegroundColor Green
} elseif ($remoteOut -contains "DEPLOY-REFUSED") {
    throw "Deploy of $commit REFUSED on $Target before the swap: the binary's release signature did not check out (reason above). Nothing ran; production stays on the live build."
} elseif ($remoteOut -contains "DEPLOY-ROLLED-BACK") {
    throw "Deploy of $commit FAILED its health check and was automatically rolled back -- $Target is back on the previous build and confirmed healthy. See the journalctl tail above for why the new build didn't come up."
} elseif ($remoteOut -contains "DEPLOY-ROLLBACK-FAILED") {
    throw "CRITICAL: deploy of $commit failed its health check AND the automatic rollback did not restore a healthy service on $Target. This needs a human on the box right now -- see output above."
} else {
    throw "remote deploy script did not reach any recognized end state (DEPLOY-OK / DEPLOY-ROLLED-BACK / DEPLOY-ROLLBACK-FAILED) -- nothing confirmed. Output above."
}
