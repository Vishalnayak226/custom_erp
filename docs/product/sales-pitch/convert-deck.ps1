# convert-deck.ps1: builds the editable pitch PPTX from the Marp deck beside this script, through
# PowerPoint (items 414.2, 418.2, 418.4). convert-sales-files.cmd runs it; the PPTX is overwritten.
#
# Each slide names its layout with a Marp class; readme.md lists them: lead, split, columns,
# cards, stats and steps. A slide with no class is drawn as a plain list. The _header directive
# is the small label above the headline, and every other <!-- comment --> is the slide's
# speaker notes. <style> blocks are for Marp only.
#
# Kept to ASCII and Windows PowerShell 5.1 so it runs on any Windows PC with PowerPoint.

param([string]$Deck = (Join-Path $PSScriptRoot 'sales-pitch-deck.md'))

$ErrorActionPreference = 'Stop'

function ConvertTo-Bgr([string]$hex) {
    $r = [Convert]::ToInt32($hex.Substring(1, 2), 16)
    $g = [Convert]::ToInt32($hex.Substring(3, 2), 16)
    $b = [Convert]::ToInt32($hex.Substring(5, 2), 16)
    return $r + ($g * 256) + ($b * 65536)
}

# The same colours as the deck's <style> block. PowerShell names ignore case, so no local
# variable may reuse one of these names ($card would overwrite $Card).
$Navy  = ConvertTo-Bgr '#0f3a5f'
$Teal  = ConvertTo-Bgr '#0f766e'
$Mint  = ConvertTo-Bgr '#14b8a6'
$Glow  = ConvertTo-Bgr '#5eead4'
$Pale  = ConvertTo-Bgr '#e5e7eb'
$Ink   = ConvertTo-Bgr '#1f2937'
$Body  = ConvertTo-Bgr '#475569'
$Grey  = ConvertTo-Bgr '#94a3b8'
$Rule  = ConvertTo-Bgr '#cbd5e1'
$Edge  = ConvertTo-Bgr '#e2e8f0'
$Card  = ConvertTo-Bgr '#f8fafc'
$Soft  = ConvertTo-Bgr '#f1f5f9'
$White = ConvertTo-Bgr '#ffffff'
$Font  = 'Segoe UI'
$Semi  = 'Segoe UI Semibold'
$Arrow = [string][char]0x2192
$Dot   = [string][char]0x00B7

# The content area of a 960 x 540 slide.
$X0 = 56
$CW = 848
$Bottom = 492

# ---- Read the Markdown -------------------------------------------------------------------

function Get-Runs([string]$md) {
    # Plain text plus the 1-based (start, length) of each **bold** run.
    $md = [regex]::Replace($md, '\[([^\]]+)\]\([^)]*\)', '$1')
    $md = $md.Replace('`', '')
    $plain = New-Object System.Text.StringBuilder
    $bold = New-Object System.Collections.ArrayList
    $parts = $md -split '\*\*'
    for ($k = 0; $k -lt $parts.Count; $k++) {
        if (($k % 2) -eq 1 -and $parts[$k].Length -gt 0) {
            [void]$bold.Add(@(($plain.Length + 1), $parts[$k].Length))
        }
        [void]$plain.Append($parts[$k])
    }
    return @{ Text = $plain.ToString(); Bold = $bold }
}

function Split-Card([string]$md) {
    # "**Heading** detail" -> heading and detail; a ':' or '-' after the heading is dropped.
    if ($md -match '^\*\*(.+?)\*\*\s*[:-]?\s*(.*)$') { return @{ Head = $Matches[1]; Detail = $Matches[2] } }
    return @{ Head = ''; Detail = $md }
}

function Read-Slide([string]$src) {
    $slide = @{
        Title = ''; Class = ''; Header = ''; Table = $null
        Items = New-Object System.Collections.ArrayList
        Notes = New-Object System.Collections.ArrayList
    }
    $src = [regex]::Replace($src, '(?s)<style.*?</style>', '')
    foreach ($m in [regex]::Matches($src, '(?s)<!--(.*?)-->')) {
        $lines = @($m.Groups[1].Value -split "`n" | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne '' })
        if ($lines.Count -eq 0) { continue }
        $directive = $true
        foreach ($l in $lines) {
            if ($l -notmatch '^_?(class|paginate|footer|header|backgroundColor|backgroundImage|color)\s*:') { $directive = $false }
        }
        if ($directive) {
            foreach ($l in $lines) {
                if ($l -match '^_?(\w+)\s*:\s*(.*)$') {
                    $value = $Matches[2].Trim().Trim('"', "'")
                    if ($Matches[1] -eq 'class') { $slide.Class = $value }
                    elseif ($Matches[1] -eq 'header') { $slide.Header = $value }
                }
            }
        } else {
            [void]$slide.Notes.Add($lines -join "`r")
        }
    }
    $src = [regex]::Replace($src, '(?s)<!--.*?-->', '')
    $rows = New-Object System.Collections.ArrayList
    foreach ($line in ($src -split "`n")) {
        $t = $line.TrimEnd()
        if ($t.Trim() -eq '') { continue }
        if ($t -match '^#{1,6}\s+(.*)$') {
            if ($slide.Title -eq '') { $slide.Title = $Matches[1] }
            else { [void]$slide.Items.Add(@{ Kind = 'text'; Text = $Matches[1]; Level = 0 }) }
        } elseif ($t -match '^\s*\|') {
            if ($t -notmatch '^\s*\|[\s:|-]+\|\s*$') {
                $cells = @($t.Trim().Trim('|') -split '\|' | ForEach-Object { $_.Trim() })
                [void]$rows.Add($cells)
            }
        } elseif ($t -match '^(\s*)[-*]\s+(.*)$') {
            $level = [Math]::Min(1, [int][Math]::Floor($Matches[1].Length / 2))
            [void]$slide.Items.Add(@{ Kind = 'bullet'; Text = $Matches[2]; Level = $level })
        } elseif ($t -match '^\s*(\d+)\.\s+(.*)$') {
            [void]$slide.Items.Add(@{ Kind = 'number'; Text = $Matches[2]; Level = 0; Start = [int]$Matches[1] })
        } else {
            [void]$slide.Items.Add(@{ Kind = 'text'; Text = $t.Trim(); Level = 0 })
        }
    }
    if ($rows.Count -gt 0) { $slide.Table = $rows }
    return $slide
}

if (-not (Test-Path -LiteralPath $Deck)) { throw "Deck not found: $Deck" }
$text = [IO.File]::ReadAllText($Deck, [Text.Encoding]::UTF8).Replace("`r`n", "`n")
$lines = $text -split "`n"
$meta = @{}
$i = 0
if ($lines.Count -gt 0 -and $lines[0].Trim() -eq '---') {
    $i = 1
    while ($i -lt $lines.Count -and $lines[$i].Trim() -ne '---') {
        if ($lines[$i] -match '^([A-Za-z_]+):\s*(.*)$') { $meta[$Matches[1]] = $Matches[2].Trim().Trim('"', "'") }
        $i++
    }
    $i++
}
$slides = New-Object System.Collections.ArrayList
$buf = New-Object System.Collections.ArrayList
for (; $i -lt $lines.Count; $i++) {
    if ($lines[$i] -match '^---\s*$') {
        [void]$slides.Add((Read-Slide ($buf -join "`n")))
        $buf.Clear()
    } else {
        [void]$buf.Add($lines[$i])
    }
}
[void]$slides.Add((Read-Slide ($buf -join "`n")))
$slides = @($slides | Where-Object { $_.Title -ne '' -or $_.Items.Count -gt 0 -or $_.Table })
if ($slides.Count -eq 0) { throw "No slides found in $Deck" }
$footer = ''
if ($meta.ContainsKey('footer')) { $footer = $meta['footer'] }

# ---- Shapes and text ---------------------------------------------------------------------

function Add-Box($slide, [double]$left, [double]$top, [double]$width, [double]$height, [int]$fill, [int]$type = 1) {
    $box = $slide.Shapes.AddShape($type, $left, $top, $width, $height)
    $box.Fill.Solid()
    $box.Fill.ForeColor.RGB = $fill
    $box.Line.Visible = 0
    $box.Shadow.Visible = 0
    return $box
}

function Set-Outline($shape, [int]$color, [double]$weight) {
    $shape.Line.Visible = -1
    $shape.Line.ForeColor.RGB = $color
    $shape.Line.Weight = $weight
}

function Set-Text($shape, [string]$md, [double]$size, [int]$color, [bool]$bold, [int]$align, [int]$strong, [string]$font) {
    # Writes Markdown text into a shape; **bold** runs are bold and take the $strong colour.
    $runs = Get-Runs $md
    $tf = $shape.TextFrame2
    $tf.WordWrap = -1
    $tf.TextRange.Text = $runs.Text
    $f = $tf.TextRange.Font
    $f.Name = $font
    $f.Size = $size
    $f.Bold = [int]$bold * -1
    $f.Fill.ForeColor.RGB = $color
    $tf.TextRange.ParagraphFormat.Alignment = $align
    foreach ($b in $runs.Bold) {
        $chars = $tf.TextRange.Characters($b[0], $b[1])
        $chars.Font.Bold = -1
        $chars.Font.Fill.ForeColor.RGB = $strong
    }
}

function Add-Text($slide, [string]$md, [double]$left, [double]$top, [double]$width, [double]$height, [double]$size, [int]$color,
                  [bool]$bold = $false, [int]$align = 1, [int]$strong = -1, [string]$font = $Font) {
    $shape = $slide.Shapes.AddTextbox(1, $left, $top, $width, $height)
    $shape.TextFrame2.AutoSize = 0
    if ($strong -lt 0) { $strong = $color }
    Set-Text $shape $md $size $color $bold $align $strong $font
    return $shape
}

function Set-Inset($shape, [double]$side) {
    $tf = $shape.TextFrame2
    $tf.MarginLeft = $side
    $tf.MarginRight = $side
    $tf.MarginTop = 2
    $tf.MarginBottom = 2
    $tf.VerticalAnchor = 3     # middle
}

function Add-Body($slide, $items, [double]$left, [double]$top, [double]$width, [double]$height, [double]$size, [int]$color, [int]$strong, [int]$bullet) {
    $runs = @($items | ForEach-Object { Get-Runs $_.Text })
    $shape = Add-Text $slide (($runs | ForEach-Object { $_.Text }) -join "`r") $left $top $width $height $size $color
    $tr = $shape.TextFrame2.TextRange
    for ($p = 1; $p -le $items.Count; $p++) {
        $item = $items[$p - 1]
        $para = $tr.Paragraphs($p)
        $pf = $para.ParagraphFormat
        $pf.SpaceAfter = [Math]::Round($size * 0.6)
        if ($item.Kind -eq 'text') {
            $pf.Bullet.Visible = 0
        } else {
            $pf.Bullet.Visible = -1
            if ($item.Kind -eq 'number') {
                $pf.Bullet.Type = 2      # msoBulletNumbered
                $pf.Bullet.Style = 3     # msoBulletArabicPeriod
                $pf.Bullet.StartValue = $item.Start
            } else {
                $pf.Bullet.Character = 8226
            }
            $pf.Bullet.UseTextColor = 0
            $pf.Bullet.Font.Fill.ForeColor.RGB = $bullet
            $pf.LeftIndent = 26 + (26 * $item.Level)
            $pf.FirstLineIndent = -26
        }
        foreach ($b in $runs[$p - 1].Bold) {
            $chars = $para.Characters($b[0], $b[1])
            $chars.Font.Bold = -1
            $chars.Font.Fill.ForeColor.RGB = $strong
        }
    }
    return $shape
}

# ---- Layouts -----------------------------------------------------------------------------

function Add-Flow($slide, [string]$line, [double]$top) {
    # "A -> B -> C" as a row of arrows.
    $steps = @($line -split [regex]::Escape($Arrow) | ForEach-Object { (Get-Runs $_).Text.Trim() } | Where-Object { $_ -ne '' })
    $n = $steps.Count
    $h = 36; $d = 18; $gap = 4
    $w = ($CW + ($n - 1) * ($d - $gap)) / $n
    for ($k = 0; $k -lt $n; $k++) {
        $type = 52                       # msoShapeChevron
        if ($k -eq 0) { $type = 51 }     # msoShapePentagon: flat start
        $fill = $Teal
        if ($k -eq ($n - 1)) { $fill = $Navy }
        $shape = Add-Box $slide ($X0 + $k * ($w - $d + $gap)) $top $w $h $fill $type
        Set-Text $shape $steps[$k] 12 $White $true 2 $White $Font
        Set-Inset $shape 4
    }
}

function Add-Cards($slide, $items, [double]$top) {
    # One card per point: a teal strip, a short heading and one or two lines of detail.
    $n = $items.Count
    if ($n -eq 0) { return }
    if ($n -le 3) { $cols = $n } elseif ($n -eq 4) { $cols = 2 } elseif ($n -le 6) { $cols = 3 } else { $cols = 4 }
    $rows = [int][Math]::Ceiling($n / $cols)
    $gap = 16
    $w = ($CW - $gap * ($cols - 1)) / $cols
    $h = [Math]::Min(150, ($Bottom - $top - $gap * ($rows - 1)) / $rows)
    $top += [Math]::Max(0, ($Bottom - $top - $rows * $h - $gap * ($rows - 1)) / 2)
    for ($k = 0; $k -lt $n; $k++) {
        $x = $X0 + ($k % $cols) * ($w + $gap)
        $y = $top + [Math]::Floor($k / $cols) * ($h + $gap)
        $tile = Add-Box $slide $x $y $w $h $Card
        Set-Outline $tile $Edge 0.75
        [void](Add-Box $slide $x $y $w 5 $Teal)
        $c = Split-Card $items[$k].Text
        [void](Add-Text $slide $c.Head ($x + 16) ($y + 20) ($w - 32) 30 20 $Navy $false 1 $Navy $Semi)
        [void](Add-Text $slide $c.Detail ($x + 16) ($y + 58) ($w - 32) ($h - 66) 16 $Body $false 1 $Navy $Font)
    }
}

function Add-Stats($slide, $items, [double]$top) {
    # One big figure per point.
    $n = $items.Count
    if ($n -eq 0) { return }
    $gap = 20
    $w = ($CW - $gap * ($n - 1)) / $n
    $h = 220
    $y = $top + [Math]::Max(0, ($Bottom - $top - $h) / 2) - 8
    for ($k = 0; $k -lt $n; $k++) {
        $x = $X0 + $k * ($w + $gap)
        $c = Split-Card $items[$k].Text
        [void](Add-Box $slide $x $y $w $h $Navy)
        [void](Add-Text $slide $c.Head $x ($y + 34) $w 84 60 $Glow $true 2 $Glow $Font)
        [void](Add-Box $slide ($x + $w / 2 - 20) ($y + 124) 40 4 $Mint)
        [void](Add-Text $slide $c.Detail ($x + 20) ($y + 140) ($w - 40) 70 17 $Pale $false 2 $White $Font)
    }
}

function Add-Steps($slide, $items, [double]$top) {
    # Numbered steps on a timeline; the last circle is teal, for "live".
    $n = $items.Count
    if ($n -eq 0) { return }
    $col = $CW / $n
    $cy = $top + 100
    $r = 28
    [void](Add-Box $slide ($X0 + $col / 2) ($cy - 1.5) ($CW - $col) 3 $Rule)
    for ($k = 0; $k -lt $n; $k++) {
        $cx = $X0 + $col * ($k + 0.5)
        $fill = $Navy
        if ($k -eq ($n - 1)) { $fill = $Teal }
        $disc = Add-Box $slide ($cx - $r) ($cy - $r) (2 * $r) (2 * $r) $fill 9     # msoShapeOval
        Set-Outline $disc $White 4
        Set-Text $disc ([string]($k + 1)) 22 $White $true 2 $White $Font
        Set-Inset $disc 0
        $c = Split-Card $items[$k].Text
        [void](Add-Text $slide $c.Head ($cx - $col / 2 + 6) ($cy + 46) ($col - 12) 30 19 $Navy $false 2 $Navy $Semi)
        [void](Add-Text $slide $c.Detail ($cx - $col / 2 + 8) ($cy + 82) ($col - 16) 150 15 $Body $false 2 $Navy $Font)
    }
}

function Add-Split($slide, $rows, [double]$top) {
    # A two-column table as "before -> after" rows.
    $lw = 372; $aw = 44
    $rw = $CW - $lw - $aw
    $xa = $X0 + $lw
    $xr = $xa + $aw
    $label = Add-Text $slide $rows[0][0].ToUpper() $X0 $top $lw 18 11 $Grey $true
    $label.TextFrame2.TextRange.Font.Spacing = 1.5
    $label = Add-Text $slide $rows[0][1].ToUpper() $xr $top $rw 18 11 $Teal $true
    $label.TextFrame2.TextRange.Font.Spacing = 1.5
    $data = @($rows | Select-Object -Skip 1)
    $n = $data.Count
    if ($n -eq 0) { return }
    $gap = 8
    $y0 = $top + 26
    $h = [Math]::Min(64, ($Bottom - $y0 - $gap * ($n - 1)) / $n)
    for ($k = 0; $k -lt $n; $k++) {
        $y = $y0 + $k * ($h + $gap)
        $left = Add-Box $slide $X0 $y $lw $h $Soft
        Set-Text $left $data[$k][0] 14.5 $Ink $false 1 $Ink $Font
        Set-Inset $left 16
        [void](Add-Box $slide ($xa + 10) ($y + $h / 2 - 10) 24 20 $Mint 33)     # msoShapeRightArrow
        $right = Add-Box $slide $xr $y $rw $h $Teal
        Set-Text $right $data[$k][1] 14.5 $White $false 1 $White $Semi
        Set-Inset $right 16
    }
}

function Add-Columns($slide, $rows, [double]$top) {
    # A table as one card per column: the header row names the cards, the other rows fill them.
    $head = $rows[0]
    $n = $head.Count
    $gap = 14
    $w = ($CW - $gap * ($n - 1)) / $n
    $h = $Bottom - $top
    $panels = New-Object System.Collections.ArrayList
    $tallest = 0
    for ($c = 0; $c -lt $n; $c++) {
        $x = $X0 + $c * ($w + $gap)
        $panel = Add-Box $slide $x $top $w $h $Card
        Set-Outline $panel $Edge 0.75
        [void]$panels.Add($panel)
        $fill = $Navy
        if (($c % 2) -eq 1) { $fill = $Teal }
        $band = Add-Box $slide $x $top $w 44 $fill
        Set-Text $band $head[$c] 15 $White $true 2 $White $Font
        Set-Inset $band 8
        $cells = @($rows | Select-Object -Skip 1 | ForEach-Object { if ($c -lt $_.Count) { $_[$c] } } | Where-Object { $_ -ne '' -and $_ -ne $null })
        if ($cells.Count -eq 0) { continue }
        $box = Add-Text $slide (($cells | ForEach-Object { (Get-Runs $_).Text }) -join "`r") ($x + 14) ($top + 60) ($w - 28) ($h - 70) 16 $Ink
        $tr = $box.TextFrame2.TextRange
        for ($p = 1; $p -le $cells.Count; $p++) {
            $pf = $tr.Paragraphs($p).ParagraphFormat
            $pf.SpaceAfter = 12
            $pf.Bullet.Visible = -1
            $pf.Bullet.Character = 8226
            $pf.Bullet.UseTextColor = 0
            $pf.Bullet.Font.Fill.ForeColor.RGB = $Mint
            $pf.LeftIndent = 16
            $pf.FirstLineIndent = -16
            # "(pilot)" and other bracketed notes are greyed.
            $para = $tr.Paragraphs($p)
            $open = $para.Text.IndexOf('(')
            if ($open -ge 0) { $para.Characters($open + 1, $para.Text.TrimEnd().Length - $open).Font.Fill.ForeColor.RGB = $Grey }
        }
        $tallest = [Math]::Max($tallest, $tr.BoundHeight)
    }
    # Every card ends just below the longest list, not at the foot of the slide.
    $fit = [Math]::Min($h, 60 + $tallest + 22)
    foreach ($pnl in $panels) { $pnl.Height = [single]$fit }
}

# ---- Slides ------------------------------------------------------------------------------

function Add-Lead($slide, $s, [int]$number) {
    $slide.FollowMasterBackground = 0
    $slide.Background.Fill.Solid()
    $slide.Background.Fill.ForeColor.RGB = $Navy
    $ring = Add-Box $slide 640 (-130) 470 470 $Teal 9
    $ring.Fill.Transparency = 0.55
    $ring = Add-Box $slide 770 250 340 340 $Mint 9
    $ring.Fill.Transparency = 0.7
    $ring = Add-Box $slide 600 370 150 150 $Glow 9
    $ring.Fill.Transparency = 0.85
    [void](Add-Box $slide 72 128 64 6 $Glow)
    $titleSize = 40
    if ($number -eq 1) { $titleSize = 66 }
    [void](Add-Text $slide (Get-Runs $s.Title).Text 64 146 580 96 $titleSize $White $true)
    $y = 164 + $titleSize * 1.5
    $points = @($s.Items | Where-Object { $_.Kind -ne 'text' })
    if ($points.Count -gt 0) {
        [void](Add-Body $slide $points 72 $y 560 200 24 $Pale $Glow $Glow)
        return
    }
    foreach ($item in $s.Items) {
        if ($item.Text.Contains($Dot)) {
            # "A . B . C" as a row of outlined chips.
            $x = 72
            foreach ($part in ($item.Text -split [regex]::Escape($Dot))) {
                $label = $part.Trim()
                if ($label -eq '') { continue }
                $chip = Add-Box $slide $x $y 200 30 $Navy 5    # msoShapeRoundedRectangle
                Set-Outline $chip $Glow 1
                Set-Text $chip $label 13 $Pale $false 2 $Pale $Font
                Set-Inset $chip 0
                $chip.TextFrame2.WordWrap = 0
                $chip.Width = [single]($chip.TextFrame2.TextRange.BoundWidth + 30)
                $chip.Left = [single]$x
                try { $chip.Adjustments.Item(1) = 0.5 } catch { }
                $x += $chip.Width + 10
                if ($x -gt 600) { $x = 72; $y += 40 }
            }
            $y += 44
        } else {
            [void](Add-Text $slide $item.Text 64 $y 620 70 21 $Pale $false 1 $Glow)
            $y += 62
        }
    }
}

function Add-Content($slide, $s, [int]$number) {
    # The frame: label, headline and footer.
    if ($s.Header -ne '') {
        $kicker = Add-Text $slide $s.Header.ToUpper() $X0 28 700 20 11 $Teal $true
        $kicker.TextFrame2.TextRange.Font.Spacing = 1.5
    }
    [void](Add-Text $slide (Get-Runs $s.Title).Text $X0 46 $CW 50 28 $Navy $true)
    [void](Add-Box $slide $X0 507 $CW 0.75 $Edge)
    if ($footer -ne '') { [void](Add-Text $slide $footer $X0 511 300 20 10 $Grey) }
    [void](Add-Text $slide ([string]$number) 804 511 100 20 10 $Grey $false 3)

    $top = 110
    foreach ($item in @($s.Items | Where-Object { $_.Kind -eq 'text' })) {
        if ($item.Text.Contains($Arrow)) {
            Add-Flow $slide $item.Text $top
            $top += 54
        } else {
            [void](Add-Text $slide $item.Text $X0 $top $CW 28 16 $Body $false 1 $Teal)
            $top += 40
        }
    }
    $points = @($s.Items | Where-Object { $_.Kind -ne 'text' })
    switch ($s.Class) {
        'cards' { Add-Cards $slide $points $top }
        'stats' { Add-Stats $slide $points $top }
        'steps' { Add-Steps $slide $points $top }
        'split' { if ($s.Table) { Add-Split $slide $s.Table $top } }
        'columns' { if ($s.Table) { Add-Columns $slide $s.Table $top } }
        default {
            if ($points.Count -gt 0) { [void](Add-Body $slide $points $X0 $top $CW ($Bottom - $top) 20 $Ink $Teal $Teal) }
            elseif ($s.Table) { Add-Columns $slide $s.Table $top }
        }
    }
}

function Add-Slide($pres, $s, [int]$number) {
    $slide = $pres.Slides.Add($number, 12)   # ppLayoutBlank
    if ($s.Class -eq 'lead') { Add-Lead $slide $s $number } else { Add-Content $slide $s $number }
    if ($s.Notes.Count -gt 0) {
        $slide.NotesPage.Shapes.Placeholders.Item(2).TextFrame.TextRange.Text = ($s.Notes -join "`r`r")
    }
}

# ---- Save --------------------------------------------------------------------------------

$pptx = [IO.Path]::ChangeExtension($Deck, '.pptx')
if (Test-Path -LiteralPath $pptx) {
    try { Remove-Item -LiteralPath $pptx -Force }
    catch { throw "$(Split-Path $pptx -Leaf) is open in another program. Close it and run again." }
}

$wasRunning = [bool](Get-Process POWERPNT -ErrorAction SilentlyContinue)
try { $app = New-Object -ComObject PowerPoint.Application }
catch { throw 'PowerPoint is not installed on this PC. Use the Marp extension in VS Code instead (see readme.md).' }
$pres = $null
try {
    $pres = $app.Presentations.Add(0)        # no window
    $pres.PageSetup.SlideWidth = 960
    $pres.PageSetup.SlideHeight = 540
    for ($n = 0; $n -lt $slides.Count; $n++) { Add-Slide $pres $slides[$n] ($n + 1) }
    $pres.SaveAs($pptx, 24)                  # ppSaveAsOpenXMLPresentation
} finally {
    if ($pres) { $pres.Close() }
    if (-not $wasRunning) { $app.Quit() }
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($app)
}

Write-Host "Done: $($slides.Count) slides."
Write-Host "  $pptx"
