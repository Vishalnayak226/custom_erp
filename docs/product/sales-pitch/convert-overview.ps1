# convert-overview.ps1: makes wholeops-product-overview.pdf in this folder from
# product-overview.md, replacing the old one. Items 418.1, 418.2 and 438.1-438.3;
# convert-sales-files.cmd runs it. It needs only Microsoft Edge, which every Windows 10 and 11 PC has.
#
# The Markdown becomes an A4 book in %TEMP%: a cover, a contents page, one chapter per `##`
# heading (each starts a new page and is numbered 1, 2, 3, or lettered A, B, C in the appendix)
# and a back cover. Edge prints it twice: the first print shows which page each chapter starts
# on, and the second prints those page numbers in the contents. Edge writes the PDF in %TEMP% and
# this script copies it here, because Windows Controlled Folder Access can stop a browser writing
# under Documents.
#
# What the Markdown may use is listed in readme.md ("Change the overview").

param(
    [string]$Source = (Join-Path $PSScriptRoot 'product-overview.md'),
    [string]$Out = (Join-Path $PSScriptRoot 'wholeops-product-overview.pdf')
)
$ErrorActionPreference = 'Stop'
$Arrow = [string][char]0x2192
$Dot = [string][char]0x00B7

# Chapter icons, drawn on a 24 x 24 grid with lines only. `<!-- icon: name -->` above a `##` picks one.
$Icons = @{
    store    = '<path d="M4 10v10h16V10"/><path d="M2.5 10 4.5 4h15l2 6z"/><path d="M10 20v-5h4v5"/>'
    link     = '<circle cx="5" cy="12" r="2.5"/><circle cx="19" cy="5.5" r="2.5"/><circle cx="19" cy="18.5" r="2.5"/><path d="m7.3 11 9.4-4.3M7.3 13l9.4 4.3"/>'
    people   = '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20c0-3.6 2.9-6 6.5-6s6.5 2.4 6.5 6"/><circle cx="17" cy="9" r="2.5"/><path d="M16.5 14c2.8.2 5 2.2 5 5"/>'
    till     = '<rect x="3" y="11" width="18" height="9" rx="1.5"/><path d="M7 11V4h10v7"/><path d="M9.5 7h5M7 15.5h2M11 15.5h2M15 15.5h2"/>'
    phone    = '<rect x="7" y="2.5" width="10" height="19" rx="2"/><path d="M11 18.5h2"/>'
    truck    = '<path d="M2 6h12v10H2z"/><path d="M14 9h4l3 3.5V16h-7z"/><circle cx="6" cy="18" r="2"/><circle cx="17" cy="18" r="2"/>'
    rack     = '<path d="M3 21V4M21 21V4M3 10h18M3 16h18"/><rect x="6" y="6" width="4" height="4"/><rect x="12" y="12" width="5" height="4"/>'
    parcel   = '<path d="M3 7.5 12 3l9 4.5v9L12 21l-9-4.5z"/><path d="m3 7.5 9 4.5 9-4.5M12 12v9"/>'
    tag      = '<path d="M3 12.5V4a1 1 0 0 1 1-1h8.5l8.5 8.5-8.5 8.5z"/><circle cx="7.5" cy="7.5" r="1.5"/>'
    book     = '<path d="M3 5h6a3 3 0 0 1 3 3v12a2 2 0 0 0-2-2H3z"/><path d="M21 5h-6a3 3 0 0 0-3 3v12a2 2 0 0 1 2-2h7z"/>'
    badge    = '<rect x="4" y="3" width="16" height="18" rx="2"/><circle cx="12" cy="10" r="3"/><path d="M7.5 17.5c.8-2 2.5-3 4.5-3s3.7 1 4.5 3"/>'
    heart    = '<path d="M12 20s-7.5-4.5-7.5-10a4.2 4.2 0 0 1 7.5-2.4 4.2 4.2 0 0 1 7.5 2.4c0 5.5-7.5 10-7.5 10z"/>'
    ticket   = '<path d="M3 7h18v3a2 2 0 0 0 0 4v3H3v-3a2 2 0 0 0 0-4z"/><path d="M14 8v2M14 12v2M14 16v.5"/>'
    chart    = '<path d="M3 21h18"/><rect x="5" y="12" width="3" height="7"/><rect x="10.5" y="7" width="3" height="12"/><rect x="16" y="4" width="3" height="15"/>'
    printer  = '<path d="M7 9V3h10v6"/><rect x="3" y="9" width="18" height="8" rx="1.5"/><path d="M7 14h10v7H7z"/>'
    shield   = '<path d="M12 3 20 6v6c0 4.5-3.4 7.8-8 9-4.6-1.2-8-4.5-8-9V6z"/><path d="m8.5 12 2.5 2.5 4.5-5"/>'
    layers   = '<path d="m12 3 9 4.5-9 4.5-9-4.5z"/><path d="m3 12 9 4.5 9-4.5"/><path d="m3 16.5 9 4.5 9-4.5"/>'
    flag     = '<path d="M5 21V4"/><path d="M5 4h12l-2.5 4L17 12H5"/>'
    star     = '<path d="m12 3 2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1-4.4-4.3 6.1-.9z"/>'
    question = '<circle cx="12" cy="12" r="9"/><path d="M9.5 9.5a2.5 2.5 0 1 1 3.5 2.3c-.6.3-1 .9-1 1.6v.6"/><path d="M12 17h.01"/>'
    words    = '<path d="M3 19 7.5 5h1L13 19M4.8 14h6.4"/><path d="M15.5 19v-6a2.75 2.75 0 0 1 5.5 0v6M15.5 16h5.5"/>'
}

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
    if ($mark -eq 'plain') { $cls = ' class="plain"' }
    elseif ($all[0].Count -eq 2) { $cls = ' class="split"' }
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

function ConvertTo-Hub($items) {
    # The first item sits in the middle; the others sit around it, each joined to it by a line.
    $plain = @($items | ForEach-Object { ($_ -replace '\*\*', '').Trim() })
    $words = @($plain[0] -split '\s+')
    $half = [math]::Ceiling($words.Count / 2)
    $centre = @(($words[0..($half - 1)] -join ' '))
    if ($words.Count -gt 1) { $centre += ($words[$half..($words.Count - 1)] -join ' ') }
    $sats = @($plain | Select-Object -Skip 1)
    $n = $sats.Count
    $cx = 320; $cy = 165; $rx = 245; $ry = 125
    $pts = @()
    for ($j = 0; $j -lt $n; $j++) {
        $a = (-90 + 360 * $j / $n) * [math]::PI / 180
        $pts += , @([math]::Round($cx + $rx * [math]::Cos($a), 1), [math]::Round($cy + $ry * [math]::Sin($a), 1))
    }
    $h = '<svg class="hub" viewBox="0 0 640 330" xmlns="http://www.w3.org/2000/svg">'
    foreach ($p in $pts) { $h += "<line x1=""$cx"" y1=""$cy"" x2=""$($p[0])"" y2=""$($p[1])""/>" }
    for ($j = 0; $j -lt $n; $j++) {
        $x = $pts[$j][0]; $y = $pts[$j][1]
        $h += "<rect x=""$($x - 64)"" y=""$($y - 17)"" width=""128"" height=""34"" rx=""17""/>"
        $h += "<text x=""$x"" y=""$($y + 4.5)"">" + [System.Net.WebUtility]::HtmlEncode($sats[$j]) + '</text>'
    }
    $h += "<circle cx=""$cx"" cy=""$cy"" r=""62""/>"
    $top = $cy + 6 - 10 * ($centre.Count - 1)
    for ($j = 0; $j -lt $centre.Count; $j++) {
        $h += "<text class=""c"" x=""$cx"" y=""$($top + 20 * $j)"">" + [System.Net.WebUtility]::HtmlEncode($centre[$j]) + '</text>'
    }
    return $h + '</svg>'
}

function ConvertTo-List($kind, $items, $mark) {
    if ($mark -eq 'hub') { return (ConvertTo-Hub $items) }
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
    if ($line -match '^\s*<!--\s*(\w+)(?:\s*:\s*(.+?))?\s*-->\s*$') {
        # A one-word comment is a mark for the next block; `icon: name` and `part: name` carry a value.
        if ($cur) { [void]$blocks.Add($cur); $cur = $null }
        [void]$blocks.Add(@{ Kind = 'mark'; Text = $matches[1]; Value = $matches[2] })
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

# ---- The cover: the title, the tagline and the chips; later paragraphs open the contents ------
$title = ''
$tagline = ''
$chips = @()
$intro = @()
$k = 0
while ($k -lt $blocks.Count -and $blocks[$k].Kind -ne 'h2' -and $blocks[$k].Kind -ne 'mark' -and -not ($blocks[$k].Kind -eq 'h1' -and $title -ne '')) {
    $b = $blocks[$k]
    if ($b.Kind -eq 'h1') { $title = $b.Text }
    elseif ($b.Kind -eq 'p') {
        $t = $b.Items[0]
        if ($t.Contains($Dot) -and $chips.Count -eq 0) { $chips = @($t -split [regex]::Escape($Dot) | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne '' }) }
        elseif ($tagline -eq '') { $tagline = $t }
        else { $intro += $t }
    }
    $k++
}
$label = 'Product overview'
$month = ''
try { $month = ([datetime]::ParseExact($meta['last_verified'], 'yyyy-MM-dd', $null)).ToString('MMMM yyyy', [Globalization.CultureInfo]'en-GB') } catch { }

$cover = New-Object System.Text.StringBuilder
[void]$cover.Append('<div class="cover"><div class="ring r1"></div><div class="ring r2"></div><div class="ring r3"></div><div class="cover-body"><div class="bar"></div>')
[void]$cover.Append('<h1>' + (ConvertTo-Inline $title) + '</h1><p class="tagline">' + (ConvertTo-Inline $tagline) + '</p><div class="chips">')
foreach ($c in $chips) { [void]$cover.Append('<span>' + (ConvertTo-Inline $c) + '</span>') }
$foot = $label
if ($month -ne '') { $foot = "$label $Dot $month" }
[void]$cover.Append('</div></div><div class="cover-foot">' + (ConvertTo-Inline $foot) + '</div></div>')

# ---- The chapters ----------------------------------------------------------------------------
# `<!-- part: name -->` starts a part; `<!-- appendix -->` starts the appendix, whose chapters are
# lettered A, B, C. Each `##` heading is a chapter on a new page; `<!-- lead -->` above one makes
# it the back cover. The cover's `#` heading stays the document's only H1.
$body = New-Object System.Text.StringBuilder
$toc = New-Object System.Collections.ArrayList
$mark = ''
$icon = ''
$appendix = $false
$part = ''
$chapter = 0
$letter = 0
$close = ''
$lede = $false
for (; $k -lt $blocks.Count; $k++) {
    $b = $blocks[$k]
    if ($b.Kind -eq 'mark') {
        if ($b.Text -eq 'icon') { $icon = [string]$b.Value }
        elseif ($b.Text -eq 'part') { $part = [string]$b.Value }
        elseif ($b.Text -eq 'appendix') { $appendix = $true; $part = 'Appendix'; if ($b.Value) { $part = [string]$b.Value } }
        else { $mark = $b.Text }
        continue
    }
    if ($b.Kind -eq 'h1') {
        [void]$body.Append($close); $close = ''
        $part = $b.Text
        $mark = ''; $icon = ''
        continue
    }
    if ($b.Kind -eq 'h2') {
        [void]$body.Append($close)
        if ($mark -eq 'lead') {
            [void]$body.Append('<section class="back"><div class="ring r1"></div><div class="ring r2"></div><div class="back-body"><div class="bar"></div><h2>' + (ConvertTo-Inline $b.Text) + '</h2>')
            $close = '</div></section>'
        } else {
            if ($appendix) { $no = [string][char](65 + $letter); $letter++ } else { $chapter++; $no = [string]$chapter }
            $id = "ch$no"
            [void]$toc.Add(@{ Id = $id; No = $no; Title = $b.Text; Part = $part })
            $svg = ''
            if ($icon -ne '' -and $Icons.ContainsKey($icon)) {
                $svg = '<div class="ic"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">' + $Icons[$icon] + '</svg></div>'
            }
            $kicker = $part
            if ($kicker -eq '') { $kicker = 'Chapter' }
            [void]$body.Append("<section class=""chapter"" id=""$id""><header class=""opener""><div class=""no"">$no</div><div class=""t""><div class=""kicker"">" + (ConvertTo-Inline $kicker) + '</div><h2>' + (Format-Muted (ConvertTo-Inline $b.Text)) + "</h2></div>$svg</header>")
            $close = '</section>'
            $lede = $true
        }
        $mark = ''; $icon = ''
        continue
    }
    if ($b.Kind -eq 'h3') { [void]$body.Append('<h3>' + (ConvertTo-Inline $b.Text) + '</h3>'); $lede = $false; $mark = ''; continue }
    if ($b.Kind -eq 'p') {
        $t = $b.Items[0]
        if ($t.Contains($Arrow)) {
            $parts = @($t -split [regex]::Escape($Arrow) | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne '' })
            [void]$body.Append('<div class="flow">' + (($parts | ForEach-Object { '<span>' + (ConvertTo-Inline $_) + '</span>' }) -join '') + '</div>')
        } elseif ($mark -eq 'note') {
            [void]$body.Append('<div class="note">' + (Format-Muted (ConvertTo-Inline $t)) + '</div>')
        } elseif ($mark -eq 'example') {
            [void]$body.Append('<div class="example">' + (ConvertTo-Inline $t) + '</div>')
        } elseif ($lede) {
            [void]$body.Append('<p class="lede">' + (ConvertTo-Inline $t) + '</p>')
        } else {
            [void]$body.Append('<p>' + (ConvertTo-Inline $t) + '</p>')
        }
    }
    elseif ($b.Kind -eq 'table') {
        if ($mark -eq 'columns') { [void]$body.Append((ConvertTo-Columns $b.Items)) }
        else { [void]$body.Append((ConvertTo-Table $b.Items $mark)) }
    }
    else { [void]$body.Append((ConvertTo-List $b.Kind $b.Items $mark)) }
    $mark = ''
    $lede = $false
}
[void]$body.Append($close)

# ---- The contents page: every chapter, grouped by part, with the page it starts on ------------
function Get-Contents($pages) {
    $h = '<section class="contents" id="contents"><h2>Contents</h2>'
    foreach ($t in $intro) { $h += '<p class="howto">' + (Format-Muted (ConvertTo-Inline $t)) + '</p>' }
    $last = $null
    foreach ($e in $toc) {
        if ($e.Part -ne $last) { if ($e.Part -ne '') { $h += '<div class="toc-part">' + (ConvertTo-Inline $e.Part) + '</div>' }; $last = $e.Part }
        $pg = '00'
        if ($pages -and $pages.ContainsKey($e.Id)) { $pg = [string]$pages[$e.Id] }
        $h += "<a class=""toc"" href=""#$($e.Id)""><span class=""n"">$($e.No)</span><span class=""t"">" + (Format-Muted (ConvertTo-Inline $e.Title)) + "</span><span class=""dots""></span><span class=""pg"">$pg</span></a>"
    }
    return $h + '</section>'
}

# ---- The page --------------------------------------------------------------------------------
$css = @'
@page { size: A4; margin: 17mm 18mm 19mm;
  @bottom-left { content: "{{FOOT}}"; font-family: 'Segoe UI', Arial, sans-serif; font-size: 8pt; color: #94a3b8; }
  @bottom-right { content: counter(page); font-family: Georgia, serif; font-size: 10pt; color: #0f766e; } }
@page :first { margin: 0; @bottom-left { content: none; } @bottom-right { content: none; } }
@page back { margin: 0; @bottom-left { content: none; } @bottom-right { content: none; } }
html { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
body { margin: 0; font-family: 'Segoe UI', Arial, sans-serif; font-size: 11pt; line-height: 1.55; color: #1f2937; }
strong { color: #0f3a5f; font-weight: 600; }
a { color: #0f766e; }
p { margin: 7px 0; }
ul, ol { padding-left: 20px; margin: 7px 0; }
li { margin: 4px 0; break-inside: avoid; }
li::marker { color: #14b8a6; }
.muted { color: #94a3b8; }

.cover, .back { position: relative; width: 210mm; height: 297mm; overflow: hidden; background: #0f3a5f; color: #e5e7eb; }
.cover { break-after: page; }
.back { page: back; break-before: page; }
.ring { position: absolute; border-radius: 50%; }
.r1 { width: 150mm; height: 150mm; right: -50mm; top: -55mm; background: rgba(15, 118, 110, 0.55); }
.r2 { width: 110mm; height: 110mm; right: -38mm; bottom: -34mm; background: rgba(20, 184, 166, 0.32); }
.r3 { width: 42mm; height: 42mm; right: 78mm; bottom: 44mm; background: rgba(94, 234, 212, 0.14); }
.cover-body { position: absolute; left: 22mm; right: 22mm; top: 104mm; }
.bar { width: 20mm; height: 1.8mm; background: #5eead4; margin-bottom: 7mm; }
.cover h1 { font-family: Georgia, serif; font-size: 58pt; line-height: 1.05; color: #ffffff; margin: 0; font-weight: 700; }
.tagline { font-size: 17pt; line-height: 1.3; color: #5eead4; font-weight: 600; margin: 7mm 0 7mm; }
.chips span { display: inline-block; border: 1px solid #5eead4; border-radius: 999px; padding: 3px 13px; margin: 0 5px 8px 0; font-size: 10pt; color: #e5e7eb; }
.cover-foot { position: absolute; left: 22mm; bottom: 20mm; font-size: 9.5pt; letter-spacing: 1.5px; text-transform: uppercase; color: #94a3b8; }
.back-body { position: absolute; left: 22mm; right: 22mm; top: 92mm; }
.back h2 { font-family: Georgia, serif; font-size: 34pt; line-height: 1.15; color: #ffffff; margin: 0 0 7mm; }
.back ul { font-size: 14pt; line-height: 1.8; padding-left: 22px; }
.back strong { color: #5eead4; }
.back li::marker { color: #5eead4; }

.contents h2 { font-family: Georgia, serif; font-size: 28pt; color: #0f3a5f; margin: 2mm 0 4mm; font-weight: 700; }
.contents h2::before { content: ''; display: block; width: 32px; height: 4px; border-radius: 2px; background: #0f766e; margin-bottom: 9px; }
.howto { background: #f0fdfa; border-left: 3px solid #14b8a6; padding: 8px 14px; font-size: 10pt; color: #334155; margin: 0 0 3mm; }
.toc-part { font-size: 8.5pt; letter-spacing: 1.5px; text-transform: uppercase; color: #0f766e; font-weight: 700; margin: 3.5mm 0 0.5mm; }
a.toc { display: flex; align-items: baseline; gap: 9px; text-decoration: none; color: #1f2937; padding: 0.7mm 0; line-height: 1.4; }
a.toc .n { width: 8mm; font-family: Georgia, serif; font-weight: 700; color: #14b8a6; font-size: 12pt; }
a.toc .t { font-size: 11pt; color: #0f3a5f; }
a.toc .dots { flex: 1; border-bottom: 1.5px dotted #cbd5e1; }
a.toc .pg { font-family: Georgia, serif; font-size: 11pt; color: #0f3a5f; min-width: 7mm; text-align: right; }

section.chapter { break-before: page; }
.opener { display: flex; align-items: center; gap: 5mm; padding: 0 0 4.5mm; border-bottom: 2px solid #0f766e; margin: 1mm 0 6mm; break-inside: avoid; break-after: avoid; }
.opener .no { font-family: Georgia, serif; font-size: 48pt; line-height: 1; color: #14b8a6; font-weight: 700; min-width: 15mm; }
.opener .t { flex: 1; }
.kicker { font-size: 8.5pt; letter-spacing: 1.6px; text-transform: uppercase; color: #64748b; font-weight: 600; }
.opener h2 { font-family: Georgia, serif; font-size: 24pt; line-height: 1.15; color: #0f3a5f; margin: 1mm 0 0; font-weight: 700; }
.opener h2 .muted { font-weight: 400; }
.opener .ic { width: 19mm; height: 19mm; flex: none; border-radius: 50%; background: #f0fdfa; border: 1.5px solid #99f6e4; display: flex; align-items: center; justify-content: center; color: #0f766e; }
.opener .ic svg { width: 10mm; height: 10mm; }
p.lede { font-size: 13pt; line-height: 1.5; color: #334155; margin: 0 0 5mm; }
section > p { break-inside: avoid; }
section > p:has(+ .cards, + .columns, + .stats, + .flow, + ol.steps, + ul, + table, + .faq, + .hub) { break-after: avoid; }
section > h3 { font-family: Georgia, serif; font-size: 14pt; color: #0f3a5f; margin: 7mm 0 2mm; break-after: avoid; }

.note { background: #f0fdfa; border-left: 3px solid #14b8a6; padding: 8px 12px; margin: 12px 0; font-size: 10pt; color: #334155; break-inside: avoid; }
.example { background: #fffbeb; border: 1px solid #fde68a; border-radius: 6px; padding: 9px 14px 10px; margin: 12px 0; font-size: 10.5pt; color: #3f3f46; break-inside: avoid; }
.example::before { content: 'For example'; display: block; font-size: 8pt; letter-spacing: 1.4px; text-transform: uppercase; color: #b45309; font-weight: 700; margin-bottom: 3px; }
.faq .q { padding: 8px 0 9px; border-bottom: 1px solid #e2e8f0; break-inside: avoid; }
.faq b { display: block; color: #0f3a5f; font-size: 11pt; font-weight: 600; }
.faq p { margin: 3px 0 0; font-size: 10pt; color: #475569; }

.hub { display: block; width: 100%; height: auto; margin: 4mm 0 5mm; break-inside: avoid; }
.hub line { stroke: #99f6e4; stroke-width: 2; }
.hub rect { fill: #f0fdfa; stroke: #14b8a6; stroke-width: 1.5; }
.hub text { font-family: 'Segoe UI', Arial, sans-serif; font-size: 13px; font-weight: 600; fill: #0f3a5f; text-anchor: middle; }
.hub circle { fill: #0f3a5f; }
.hub text.c { fill: #ffffff; font-size: 16px; font-weight: 700; }

.stats { display: flex; gap: 10px; margin: 12px 0; break-inside: avoid; }
.stat { flex: 1; background: #0f3a5f; color: #e5e7eb; text-align: center; padding: 16px 10px 14px; border-radius: 4px; }
.stat b { display: block; color: #5eead4; font-size: 28pt; line-height: 1.1; font-weight: 700; }
.stat b::after { content: ''; display: block; width: 26px; height: 3px; background: #14b8a6; margin: 8px auto; }
.stat span { font-size: 9.5pt; }

table { width: 100%; border-collapse: collapse; margin: 10px 0 12px; font-size: 10pt; }
th { background: #0f3a5f; color: #ffffff; text-align: left; padding: 7px 10px; font-weight: 600; }
td { padding: 5.5px 10px; border-bottom: 1px solid #e2e8f0; vertical-align: top; }
tr { break-inside: avoid; }
tbody tr:nth-child(even) td { background: #f8fafc; }
table.split td:last-child { color: #0f766e; font-weight: 600; }
table.plain td:first-child { width: 30%; }

.columns { display: flex; gap: 8px; margin: 10px 0 12px; break-inside: avoid; }
.col { flex: 1; background: #f8fafc; border: 1px solid #e2e8f0; }
.col:nth-child(even) h4 { background: #0f766e; }
.col h4 { margin: 0; background: #0f3a5f; color: #ffffff; text-align: center; padding: 7px 6px; font-size: 10.5pt; font-weight: 600; }
.col ul { margin: 8px 0 10px; padding-left: 24px; }
.col li { font-size: 10pt; margin: 4px 0; }

.cards { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; margin: 10px 0 12px; }
.card { background: #f8fafc; border: 1px solid #e2e8f0; border-top: 3px solid #0f766e; padding: 9px 12px 10px; break-inside: avoid; }
.card h3 { margin: 0 0 3px; font-size: 11pt; font-weight: 600; color: #0f3a5f; }
.card p { margin: 0; font-size: 10pt; line-height: 1.45; color: #475569; }

.flow { display: flex; gap: 3px; margin: 10px 0 14px; break-inside: avoid; }
.flow span { flex: 1; background: #0f766e; color: #ffffff; font-weight: 600; font-size: 8.5pt; line-height: 1.2; text-align: center;
  padding: 8px 6px 8px 14px; display: flex; align-items: center; justify-content: center;
  clip-path: polygon(0 0, calc(100% - 9px) 0, 100% 50%, calc(100% - 9px) 100%, 0 100%, 9px 50%); }
.flow span:first-child { padding-left: 8px; clip-path: polygon(0 0, calc(100% - 9px) 0, 100% 50%, calc(100% - 9px) 100%, 0 100%); }
.flow span:last-child { background: #0f3a5f; }
.flow:has(+ p) { break-after: avoid; }

ol.steps { display: flex; list-style: none; padding: 0; margin: 14px 0 10px; break-inside: avoid; }
ol.steps li { flex: 1; position: relative; text-align: center; padding: 0 5px; margin: 0; }
ol.steps li::before { content: ''; position: absolute; top: 16px; left: -50%; width: 100%; height: 2px; background: #cbd5e1; z-index: 0; }
ol.steps li:first-child::before { display: none; }
ol.steps i { position: relative; z-index: 1; display: inline-flex; width: 34px; height: 34px; border-radius: 50%; background: #0f3a5f; color: #ffffff;
  font-style: normal; font-weight: 700; align-items: center; justify-content: center; }
ol.steps li:last-child i { background: #0f766e; }
ol.steps b { display: block; margin-top: 7px; font-size: 10.5pt; color: #0f3a5f; }
ol.steps span { display: block; margin-top: 3px; font-size: 9pt; line-height: 1.4; color: #475569; }
'@
$css = $css.Replace('{{FOOT}}', "$title $Dot $label")
$pageTitle = [System.Net.WebUtility]::HtmlEncode([string]$meta['title'])
if ($pageTitle -eq '') { $pageTitle = 'Wholeops' }

function Get-Page($pages) {
    return "<!doctype html><html lang=""en""><head><meta charset=""utf-8""><title>$pageTitle</title><style>$css</style></head><body>" +
        $cover.ToString() + (Get-Contents $pages) + $body.ToString() + '</body></html>'
}

# ---- Print it with Edge ----------------------------------------------------------------------
$edge = @("${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe", "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe") |
    Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $edge) { Write-Host 'Microsoft Edge was not found, so the PDF was not made.'; exit 1 }

$work = Join-Path $env:TEMP ('wholeops-overview-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
[void](New-Item -ItemType Directory -Path $work)

function Invoke-EdgePrint([string]$page, [string]$name) {
    $htmlFile = Join-Path $work "$name.html"
    $pdfFile = Join-Path $work "$name.pdf"
    [System.IO.File]::WriteAllText($htmlFile, $page, (New-Object System.Text.UTF8Encoding $false))
    $edgeArgs = @('--headless', '--disable-gpu', '--no-first-run', '--no-default-browser-check', '--disable-extensions',
        "--user-data-dir=$work\edge", '--no-pdf-header-footer', '--print-to-pdf-no-header', '--generate-pdf-document-outline',
        "--print-to-pdf=$pdfFile", ('file:///' + ($htmlFile -replace '\\', '/')))
    $proc = Start-Process -FilePath $edge -ArgumentList $edgeArgs -PassThru -WindowStyle Hidden
    if (-not $proc.WaitForExit(120000)) { try { $proc.Kill() } catch { }; return $null }
    for ($w = 0; $w -lt 20 -and -not (Test-Path $pdfFile); $w++) { Start-Sleep -Milliseconds 250 }
    if (Test-Path $pdfFile) { return $pdfFile }
    return $null
}

function Get-ChapterPages([string]$pdf) {
    # Edge records each linked chapter as a named destination on its page; the page tree gives
    # the page order. Both are plain text in the PDF.
    $t = [System.IO.File]::ReadAllText($pdf, [System.Text.Encoding]::GetEncoding(28591))
    $objs = @{}
    foreach ($m in [regex]::Matches($t, '(?s)(\d+) 0 obj\b(.*?)\bendobj')) { $objs[[int]$m.Groups[1].Value] = $m.Groups[2].Value }
    $cat = $objs.Values | Where-Object { $_ -match '/Type\s*/Catalog' } | Select-Object -First 1
    $pages = @{}
    if (-not $cat -or $cat -notmatch '/Pages\s+(\d+)\s+0\s+R') { return $pages }
    $root = [int]$matches[1]
    $order = New-Object System.Collections.ArrayList
    $walk = {
        param($n)
        $o = [string]$objs[$n]
        if ($o -match '/Type\s*/Pages\b') {
            if ($o -match '/Kids\s*\[([^\]]*)\]') {
                $kids = $matches[1]
                foreach ($kid in [regex]::Matches($kids, '(\d+)\s+0\s+R')) { & $walk ([int]$kid.Groups[1].Value) }
            }
        } else { [void]$order.Add($n) }
    }
    & $walk $root
    if ($cat -notmatch '/Dests\s+(\d+)\s+0\s+R') { return $pages }
    foreach ($d in [regex]::Matches([string]$objs[[int]$matches[1]], '/([\w.-]+)\s*\[\s*(\d+)\s+0\s+R')) {
        $at = $order.IndexOf([int]$d.Groups[2].Value)
        if ($at -ge 0) { $pages[$d.Groups[1].Value] = $at + 1 }
    }
    return $pages
}

$first = Invoke-EdgePrint (Get-Page $null) 'draft'
if (-not $first) { Write-Host 'Edge did not print the PDF.'; exit 1 }
$pages = Get-ChapterPages $first
$pdfFile = $first
if ($pages.Count -gt 0) {
    $final = Invoke-EdgePrint (Get-Page $pages) 'overview'
    if (-not $final) { Write-Host 'Edge did not print the PDF.'; exit 1 }
    $pdfFile = $final
} else {
    Write-Host 'Could not read the chapter pages, so the contents page shows no page numbers.'
}

try { Copy-Item -LiteralPath $pdfFile -Destination $Out -Force }
catch { Write-Host "Could not replace $Out. Close it if it is open, then run this again."; exit 1 }
try { Remove-Item -LiteralPath $work -Recurse -Force } catch { }
Write-Host "Done: $Out"
exit 0
