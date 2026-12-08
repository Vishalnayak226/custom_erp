# -Check never refreshes the graph or copies outputs.
[CmdletBinding()]
param([switch]$Check, [switch]$SkipGraph)
# One heavy job at a time (468.5): unless a heavy-job turn holder started this, rerun it inside the turn.
if (-not $env:ERP_HEAVY_HOLDER -and -not $env:CI -and -not $env:GITHUB_ACTIONS) {
    . (Join-Path $PSScriptRoot '../../release/scripts/BoardCommon.ps1')
    if (Test-BoardHeavyTurnNeeded) { exit (Invoke-InHeavyTurn -By 'update-brain' -Script $PSCommandPath -Bound $PSBoundParameters) }
}
$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
if (-not $Check -and -not $SkipGraph) {
    Push-Location $repoRoot
    try {
        if (Get-Command graphify -ErrorAction SilentlyContinue) {
            & graphify update .
            if ($LASTEXITCODE -ne 0) { throw 'graphify update failed' }
        }
    } finally { Pop-Location }
}
& (Join-Path (Split-Path -Parent $PSScriptRoot) 'update-docs.ps1') -Group Brain -Check:$Check
