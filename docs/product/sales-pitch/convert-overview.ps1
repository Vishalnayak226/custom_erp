# convert-overview.ps1: makes wholeops-product-overview.pdf in this folder from
# product-overview.md, replacing the old one. Items 418.1 and 418.2; convert-sales-files.cmd
# runs it. It needs only Microsoft Edge, which every Windows 10 and 11 PC has.
#
# The Markdown becomes a styled A4 page in %TEMP%, and Edge prints that page to PDF. Edge writes
# the PDF in %TEMP% and this script copies it here, because Windows Controlled Folder Access can
# stop a browser writing under Documents.
#
# What the Markdown may use is listed in readme.md ("Change the overview").

param(
    [string]$Source = (Join-Path $PSScriptRoot 'product-overview.md'),
    [string]$Out = (Join-Path $PSScriptRoot 'wholeops-product-overview.pdf')
)
$ErrorActionPreference = 'Stop'
$Arrow = [string][char]0x2192
$Dot = [string][char]0x00B7

function ConvertTo-Inline([string]$md) {
    $t = [System.Net.WebUtility]::HtmlEncode($md)
    $t = [regex]::Replace($t, '\*\*(.+?)\*\*', '<strong>$1</strong>')
    $t = [regex]::Replace($t, '`([^`]+)`', '<code>$1</code>')
    $t = [regex]::Replace($t, '\[([^\]]+)\]\(([^)\s]+)\)', '<a href="$2">$1</a>')
    return $t
}

function Split-Card([string]$text) {
    if ($text -match '^\*\*(.+?)\*\*\s*[:-]?\s*(.*)$') { return @{ Head = $matches[1]; Detail = $matches[2] } }
    return @{ Head = ''; Detail = $text }
}

function Get-Cells([string]$row) {
    $r = $row.Trim()
    if ($r.StartsWith('|')) { $r = $r.Substring(1) }
    if ($r.EndsWith('|')) { $r = $r.Substring(0, $r.Length - 1) }
    return , @($r -split '\|' | ForEach-Object { $_.Trim() })
}

function Get-Rows($rows) {
    # The table's rows without the |---| line under the header.
    return , @($rows | Where-Object { $_ -notmatch '^\|?\s*:?-{3,}' } | ForEach-Object { , (Get-Cells $_) })
}

function Format-Muted([string]$html) {
    # Text in brackets, such as "(pilot)", is greyed.
    return [regex]::Replace($html, '\(([^)]*)\)', '<span class="muted">($1)</span>')
}

function ConvertTo-Table($rows, $mark) {
    $all = Get-Rows $rows
    $cls = ''
    if ($all[0].Count -eq 2 -and $mark -ne 'plain') { $cls = ' class="split"' }
    $h = "<table$cls><thead><tr>" + (($all[0] | ForEach-Object { '<th>' + (ConvertTo-Inline $_) + '</th>' }) -join '') + '</tr></thead><tbody>'
    for ($r = 1; $r -lt $all.Count; $r++) {
        $h += '<tr>' + (($all[$r] | ForEach-Object { '<td>' + (Format-Muted (ConvertTo-Inline $_)) + '</td>' }) -join '') + '</tr>'
    }
    return $h + '</tbody></table>'
}

function ConvertTo-Columns($rows) {
    # One panel per column: the header in a band, the filled cells as a list.
    $all = Get-Rows $rows
    $h = '<div class="columns">'
    for ($c = 0; $c -lt $all[0].Count; $c++) {
        $h += '<div class="col"><h4>' + (ConvertTo-Inline $all[0][$c]) + '</h4><ul>'
        for ($r = 1; $r -lt $all.Count; $r++) {
            if ($c -lt $all[$r].Count -and $all[$r][$c] -ne '') { $h += '<li>' + (Format-Muted (ConvertTo-Inline $all[$r][$c])) + '</li>' }
        }
        $h += '</ul></div>'
    }
    return $h + '</div>'
}

function ConvertTo-List($kind, $items, $mark) {
    if ($mark -eq 'cards') {
        $h = '<div class="cards">'
        foreach ($it in $items) {
            $c = Split-Card $it
            $h += '<div class="card"><h3>' + (ConvertTo-Inline $c.Head) + '</h3><p>' + (ConvertTo-Inline $c.Detail) + '</p></div>'
        }
        return $h + '</div>'
    }
    if ($mark -eq 'stats') {
        $h = '<div class="stats">'
        foreach ($it in $items) {
            $c = Split-Card $it
            $h += '<div class="stat"><b>' + (ConvertTo-Inline $c.Head) + '</b><span>' + (ConvertTo-Inline $c.Detail) + '</span></div>'
        }
        return $h + '</div>'
    }
    if ($mark -eq 'steps') {
        $h = '<ol class="steps">'
        $n = 0
        foreach ($it in $items) {
            $n++
            $c = Split-Card $it
            $h += "<li><i>$n</i><b>" + (ConvertTo-Inline $c.Head) + '</b><span>' + (ConvertTo-Inline $c.Detail) + '</span></li>'
        }
        return $h + '</ol>'
    }
    if ($mark -eq 'faq') {
        # A question in bold, then its answer.
        $h = '<div class="faq">'
        foreach ($it in $items) {
            $c = Split-Card $it
            $h += '<div class="q"><b>' + (ConvertTo-Inline $c.Head) + '</b><p>' + (Format-Muted (ConvertTo-Inline $c.Detail)) + '</p></div>'
        }
        return $h + '</div>'
    }
    return "<$kind>" + (($items | ForEach-Object { '<li>' + (Format-Muted (ConvertTo-Inline $_)) + '</li>' }) -join '') + "</$kind>"
}

# ---- Read the Markdown into blocks ----------------------------------------------------------
if (-not (Test-Path -LiteralPath $Source)) { Write-Host "Not found: $Source"; exit 1 }
$lines = (Get-Content -LiteralPath $Source -Raw -Encoding UTF8) -split "`r?`n"
$meta = @{}
$i = 0
if ($lines[0] -eq '---') {
    for ($i = 1; $i -lt $lines.Count -and $lines[$i] -ne '---'; $i++) {
        if ($lines[$i] -match '^(\w+):\s*(.*)$') { $meta[$matches[1]] = $matches[2] }
    }
    $i++
}

$blocks = New-Object System.Collections.ArrayList
$cur = $null
$inNote = $false
for (; $i -lt $lines.Count; $i++) {
    $line = $lines[$i]
    if ($inNote) { if ($line -match '-->') { $inNote = $false }; continue }
    if ($line -match '^\s*<!--\s*(\w+)\s*-->\s*$') {
        # A one-word comment is a layout mark for the next block.
        if ($cur) { [void]$blocks.Add($cur); $cur = $null }
        [void]$blocks.Add(@{ Kind = 'mark'; Text = $matches[1] })
        continue
    }
    if ($line -match '^\s*<!--') { if ($line -notmatch '-->') { $inNote = $true }; continue }
    if ($line.Trim() -eq '') { if ($cur) { [void]$blocks.Add($cur); $cur = $null }; continue }
    if ($line -match '^(#{1,3})\s+(.*)$') {
        if ($cur) { [void]$blocks.Add($cur); $cur = $null }
        [void]$blocks.Add(@{ Kind = 'h' + $matches[1].Length; Text = $matches[2].Trim() })
        continue
    }
    $kind = 'p'
    $text = $line.Trim()
    if ($line -match '^\s*\|') { $kind = 'table' }
    elseif ($line -match '^[-*]\s+(.*)$') { $kind = 'ul'; $text = $matches[1] }
    elseif ($line -match '^\d+\.\s+(.*)$') { $kind = 'ol'; $text = $matches[1] }
    elseif ($cur -and ($cur.Kind -eq 'ul' -or $cur.Kind -eq 'ol') -and $line -match '^\s+\S') {
        $last = $cur.Items.Count - 1
        $cur.Items[$last] = $cur.Items[$last] + ' ' + $text
        continue
    }
    if ($cur -and $cur.Kind -eq $kind) {
        if ($kind -eq 'p') { $cur.Items[0] = $cur.Items[0] + ' ' + $text } else { [void]$cur.Items.Add($text) }
        continue
    }
    if ($cur) { [void]$blocks.Add($cur) }
    $cur = @{ Kind = $kind; Items = (New-Object System.Collections.ArrayList) }
    [void]$cur.Items.Add($text)
}
if ($cur) { [void]$blocks.Add($cur) }

# ---- The cover: the title, the tagline and the chips -----------------------------------------
$title = ''
$tagline = ''
$chips = @()
$k = 0
while ($k -lt $blocks.Count -and $blocks[$k].Kind -ne 'h2') {
    $b = $blocks[$k]
    if ($b.Kind -eq 'h1') { $title = $b.Text }
    elseif ($b.Kind -eq 'p') {
        $t = $b.Items[0]
        if ($t.Contains($Dot)) { $chips = @($t -split [regex]::Escape($Dot) | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne '' }) }
        elseif ($tagline -eq '') { $tagline = $t }
    }
    $k++
}
$label = 'Product overview'
$month = ''
try { $month = ([datetime]::ParseExact($meta['last_verified'], 'yyyy-MM-dd', $null)).ToString('MMMM yyyy', [Globalization.CultureInfo]'en-GB') } catch { }

$html = New-Object System.Text.StringBuilder
[void]$html.Append('<div class="cover"><div class="ring r1"></div><div class="ring r2"></div><div class="ring r3"></div><div class="cover-body"><div class="bar"></div>')
[void]$html.Append('<h1>' + (ConvertTo-Inline $title) + '</h1><p class="tagline">' + (ConvertTo-Inline $tagline) + '</p><div class="chips">')
foreach ($c in $chips) { [void]$html.Append('<span>' + (ConvertTo-Inline $c) + '</span>') }
$foot = $label
if ($month -ne '') { $foot = "$label $Dot $month" }
[void]$html.Append('</div></div><div class="cover-foot">' + (ConvertTo-Inline $foot) + '</div></div>')

# ---- The sections ----------------------------------------------------------------------------
$mark = ''
$open = $false
for (; $k -lt $blocks.Count; $k++) {
    $b = $blocks[$k]
    if ($b.Kind -eq 'mark') { $mark = $b.Text; continue }
    if ($b.Kind -eq 'h2') {
        if ($open) { [void]$html.Append('</section>') }
        $cls = ''
        if ($mark -eq 'lead') { $cls = ' class="lead"' }
        if ($mark -eq 'newpage') { $cls = ' class="newpage"' }
        [void]$html.Append("<section$cls><h2>" + (ConvertTo-Inline $b.Text) + '</h2>')
        $open = $true
    }
    elseif ($b.Kind -eq 'h3') { [void]$html.Append('<h3>' + (ConvertTo-Inline $b.Text) + '</h3>') }
    elseif ($b.Kind -eq 'p') {
        $t = $b.Items[0]
        if ($t.Contains($Arrow)) {
            $parts = @($t -split [regex]::Escape($Arrow) | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne '' })
            [void]$html.Append('<div class="flow">' + (($parts | ForEach-Object { '<span>' + (ConvertTo-Inline $_) + '</span>' }) -join '') + '</div>')
        } elseif ($mark -eq 'note') {
            [void]$html.Append('<div class="note">' + (Format-Muted (ConvertTo-Inline $t)) + '</div>')
        } else {
            [void]$html.Append('<p>' + (ConvertTo-Inline $t) + '</p>')
        }
    }
    elseif ($b.Kind -eq 'table') {
        if ($mark -eq 'columns') { [void]$html.Append((ConvertTo-Columns $b.Items)) }
        else { [void]$html.Append((ConvertTo-Table $b.Items $mark)) }
    }
    else { [void]$html.Append((ConvertTo-List $b.Kind $b.Items $mark)) }
    $mark = ''
}
if ($open) { [void]$html.Append('</section>') }

# ---- The page --------------------------------------------------------------------------------
$css = @'
@page { size: A4; margin: 16mm 16mm 18mm;
  @bottom-left { content: "{{FOOT}}"; font-family: 'Segoe UI', Arial, sans-serif; font-size: 8pt; color: #94a3b8; }
  @bottom-right { content: counter(page) " / " counter(pages); font-family: 'Segoe UI', Arial, sans-serif; font-size: 8pt; color: #94a3b8; } }
@page :first { margin: 0; @bottom-left { content: none; } @bottom-right { content: none; } }
html { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
body { margin: 0; font-family: 'Segoe UI', Arial, sans-serif; font-size: 10.5pt; line-height: 1.5; color: #1f2937; }
strong { color: #0f3a5f; font-weight: 600; }
a { color: #0f766e; }
p { margin: 6px 0; }
ul, ol { padding-left: 20px; margin: 6px 0; }
li { margin: 3px 0; }
li::marker { color: #14b8a6; }
.muted { color: #94a3b8; }

.cover { position: relative; width: 210mm; height: 297mm; overflow: hidden; background: #0f3a5f; color: #e5e7eb; break-after: page; }
.ring { position: absolute; border-radius: 50%; }
.r1 { width: 150mm; height: 150mm; right: -50mm; top: -55mm; background: rgba(15, 118, 110, 0.55); }
.r2 { width: 110mm; height: 110mm; right: -38mm; bottom: -34mm; background: rgba(20, 184, 166, 0.32); }
.r3 { width: 42mm; height: 42mm; right: 78mm; bottom: 44mm; background: rgba(94, 234, 212, 0.14); }
.cover-body { position: absolute; left: 22mm; right: 22mm; top: 104mm; }
.bar { width: 20mm; height: 1.8mm; background: #5eead4; margin-bottom: 7mm; }
.cover h1 { font-size: 56pt; line-height: 1.05; color: #ffffff; margin: 0; font-weight: 700; }
.tagline { font-size: 17pt; line-height: 1.3; color: #5eead4; font-weight: 600; margin: 7mm 0 7mm; }
.chips span { display: inline-block; border: 1px solid #5eead4; border-radius: 999px; padding: 3px 13px; margin: 0 5px 8px 0; font-size: 10pt; color: #e5e7eb; }
.cover-foot { position: absolute; left: 22mm; bottom: 20mm; font-size: 9.5pt; letter-spacing: 1.5px; text-transform: uppercase; color: #94a3b8; }

section { margin: 0 0 18px; }
h2 { font-size: 17pt; line-height: 1.25; color: #0f3a5f; margin: 0 0 8px; break-inside: avoid; break-after: avoid; }
section.newpage { break-before: page; }
section > p { break-inside: avoid; }
section > p:has(+ .cards, + .columns, + .stats, + .flow, + ol.steps, + ul, + table, + .faq) { break-after: avoid; }
h2 + p { font-size: 11.5pt; color: #334155; }
h2::before { content: ''; display: block; width: 32px; height: 4px; border-radius: 2px; background: #0f766e; margin-bottom: 8px; }
h3 { font-size: 11pt; color: #0f3a5f; margin: 10px 0 4px; }
section > h3 { font-size: 9pt; letter-spacing: 1.2px; text-transform: uppercase; color: #0f766e; margin: 16px 0 5px; break-after: avoid; }
li { break-inside: avoid; }

.note { background: #f0fdfa; border-left: 3px solid #14b8a6; padding: 8px 12px; margin: 10px 0 12px; font-size: 9.5pt; color: #334155; break-inside: avoid; }
.faq .q { padding: 8px 0 9px; border-bottom: 1px solid #e2e8f0; break-inside: avoid; }
.faq b { display: block; color: #0f3a5f; font-size: 10.5pt; font-weight: 600; }
.faq p { margin: 3px 0 0; font-size: 9.5pt; color: #475569; }

.stats { display: flex; gap: 10px; margin: 12px 0; break-inside: avoid; }
.stat { flex: 1; background: #0f3a5f; color: #e5e7eb; text-align: center; padding: 16px 10px 14px; border-radius: 4px; }
.stat b { display: block; color: #5eead4; font-size: 28pt; line-height: 1.1; font-weight: 700; }
.stat b::after { content: ''; display: block; width: 26px; height: 3px; background: #14b8a6; margin: 8px auto; }
.stat span { font-size: 9.5pt; }

table { width: 100%; border-collapse: collapse; margin: 10px 0 12px; font-size: 9.5pt; }
th { background: #0f3a5f; color: #ffffff; text-align: left; padding: 7px 10px; font-weight: 600; }
td { padding: 7px 10px; border-bottom: 1px solid #e2e8f0; vertical-align: top; }
tr { break-inside: avoid; }
tbody tr:nth-child(even) td { background: #f8fafc; }
table.split td:last-child { color: #0f766e; font-weight: 600; }

.columns { display: flex; gap: 8px; margin: 10px 0 12px; break-inside: avoid; }
.col { flex: 1; background: #f8fafc; border: 1px solid #e2e8f0; }
.col:nth-child(even) h4 { background: #0f766e; }
.col h4 { margin: 0; background: #0f3a5f; color: #ffffff; text-align: center; padding: 7px 6px; font-size: 10.5pt; font-weight: 600; }
.col ul { margin: 8px 0 10px; padding-left: 24px; }
.col li { font-size: 9.5pt; margin: 4px 0; }

.cards { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; margin: 10px 0 12px; }
.card { background: #f8fafc; border: 1px solid #e2e8f0; border-top: 3px solid #0f766e; padding: 9px 12px 10px; break-inside: avoid; }
.card h3 { margin: 0 0 3px; font-size: 11pt; font-weight: 600; }
.card p { margin: 0; font-size: 9.5pt; line-height: 1.45; color: #475569; }

.flow { display: flex; gap: 3px; margin: 10px 0 14px; break-inside: avoid; }
.flow span { flex: 1; background: #0f766e; color: #ffffff; font-weight: 600; font-size: 8.5pt; line-height: 1.2; text-align: center;
  padding: 8px 6px 8px 14px; display: flex; align-items: center; justify-content: center;
  clip-path: polygon(0 0, calc(100% - 9px) 0, 100% 50%, calc(100% - 9px) 100%, 0 100%, 9px 50%); }
.flow span:first-child { padding-left: 8px; clip-path: polygon(0 0, calc(100% - 9px) 0, 100% 50%, calc(100% - 9px) 100%, 0 100%); }
.flow span:last-child { background: #0f3a5f; }

ol.steps { display: flex; list-style: none; padding: 0; margin: 14px 0 8px; break-inside: avoid; }
ol.steps li { flex: 1; position: relative; text-align: center; padding: 0 5px; margin: 0; }
ol.steps li::before { content: ''; position: absolute; top: 16px; left: -50%; width: 100%; height: 2px; background: #cbd5e1; z-index: 0; }
ol.steps li:first-child::before { display: none; }
ol.steps i { position: relative; z-index: 1; display: inline-flex; width: 34px; height: 34px; border-radius: 50%; background: #0f3a5f; color: #ffffff;
  font-style: normal; font-weight: 700; align-items: center; justify-content: center; }
ol.steps li:last-child i { background: #0f766e; }
ol.steps b { display: block; margin-top: 7px; font-size: 10.5pt; color: #0f3a5f; }
ol.steps span { display: block; margin-top: 3px; font-size: 9pt; line-height: 1.4; color: #475569; }

section.lead { background: #0f3a5f; color: #e5e7eb; padding: 18px 24px 16px; border-radius: 6px; break-inside: avoid; }
section.lead h2 { color: #ffffff; }
section.lead h2::before { background: #5eead4; }
section.lead strong { color: #5eead4; }
section.lead li::marker { color: #5eead4; }
'@
$css = $css.Replace('{{FOOT}}', "$title $Dot $label")
$pageTitle = [System.Net.WebUtility]::HtmlEncode([string]$meta['title'])
if ($pageTitle -eq '') { $pageTitle = 'Wholeops' }
$page = "<!doctype html><html lang=""en""><head><meta charset=""utf-8""><title>$pageTitle</title><style>$css</style></head><body>" + $html.ToString() + '</body></html>'

# ---- Print it with Edge ----------------------------------------------------------------------
$edge = @("${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe", "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe") |
    Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $edge) { Write-Host 'Microsoft Edge was not found, so the PDF was not made.'; exit 1 }

$work = Join-Path $env:TEMP ('wholeops-overview-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
[void](New-Item -ItemType Directory -Path $work)
$htmlFile = Join-Path $work 'overview.html'
$pdfFile = Join-Path $work 'overview.pdf'
[System.IO.File]::WriteAllText($htmlFile, $page, (New-Object System.Text.UTF8Encoding $false))
$edgeArgs = @('--headless', '--disable-gpu', '--no-first-run', '--no-default-browser-check', '--disable-extensions',
    "--user-data-dir=$work\edge", '--no-pdf-header-footer', '--print-to-pdf-no-header', "--print-to-pdf=$pdfFile",
    ('file:///' + ($htmlFile -replace '\\', '/')))
$proc = Start-Process -FilePath $edge -ArgumentList $edgeArgs -PassThru -WindowStyle Hidden
if (-not $proc.WaitForExit(120000)) { try { $proc.Kill() } catch { }; Write-Host 'Edge did not finish printing in two minutes.'; exit 1 }
for ($w = 0; $w -lt 20 -and -not (Test-Path $pdfFile); $w++) { Start-Sleep -Milliseconds 250 }
if (-not (Test-Path $pdfFile)) { Write-Host 'Edge did not write the PDF.'; exit 1 }

try { Copy-Item -LiteralPath $pdfFile -Destination $Out -Force }
catch { Write-Host "Could not replace $Out. Close it if it is open, then run this again."; exit 1 }
try { Remove-Item -LiteralPath $work -Recurse -Force } catch { }
Write-Host "Done: $Out"
exit 0
