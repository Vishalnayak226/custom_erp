<#
The Telegram desk (ask 442). Text the bot that sends the release notices, and a Claude
session on this laptop works on it. The answer comes back in the same chat.

  pwsh release\scripts\Watch-Telegram.ps1               run the desk here (Ctrl+C stops it)
  pwsh release\scripts\Watch-Telegram.ps1 -Install      start it hidden at every logon, and now
  pwsh release\scripts\Watch-Telegram.ps1 -Uninstall    stop it; no more start at logon
  pwsh release\scripts\Watch-Telegram.ps1 -Status       running or not, turns, last log lines
  pwsh release\scripts\Watch-Telegram.ps1 -Try 'text'   one message as if sent from the phone
  pwsh release\scripts\Watch-Telegram.ps1 -Reply 'text' a session sends the owner one message

In the chat (442.1, 442.3):
  any message, photos and files too       a new session starts on it
  a reply to one of the desk's messages   that session carries on
  /board  /resume  /stop <why>  /go  /to <session> <text>  /cancel  /help
The desk also sends one line when a board card turns ready, verified, blocked or stopped,
and one when a session hits the usage limit (442.2).

It uses the bot Set-PhoneNotice.ps1 set up (.local\phone-notice.json) and obeys only that
private chat. The script has no AI in it, so it keeps running at the usage limit. Each
message runs one hidden `claude -p` turn; at most -MaxTurns run at once and the rest wait
(first principle). Its own files are in .local\telegram-desk\ (git-ignored); photos and
files from the phone go to %TEMP%\erp-telegram\.
#>
param(
    [switch]$Install,
    [switch]$Uninstall,
    [switch]$Status,
    [string]$Try = '',
    [string]$Reply = '',
    [ValidateRange(1, 4)][int]$MaxTurns = 2
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/BoardCommon.ps1"

$Repo = $script:BoardRepo
$DeskDir = Join-Path $Repo '.local/telegram-desk'
$StatePath = Join-Path $DeskDir 'state.json'
$LockPath = Join-Path $DeskDir 'desk.lock'
$LogPath = Join-Path $DeskDir 'desk.log'
$InboxDir = Join-Path $DeskDir 'inbox'
$OutboxDir = Join-Path $DeskDir 'outbox'
$TurnDir = Join-Path $DeskDir 'turns'
$SysPromptPath = Join-Path $DeskDir 'turn-prompt.md'
$FilesRoot = Join-Path ([IO.Path]::GetTempPath()) 'erp-telegram'
$SettingsPath = Join-Path $Repo '.local/phone-notice.json'
$TaskName = 'ERP Telegram desk'
$NotifyStates = @('ready', 'verified', 'blocked', 'stopped')

function Get-DeskPid {
    # The running desk's pid from its lock file, or 0.
    if (-not (Test-Path -LiteralPath $LockPath)) { return 0 }
    $n = 0
    [void][int]::TryParse("$(Get-Content -LiteralPath $LockPath -Raw -ErrorAction SilentlyContinue)".Trim(), [ref]$n)
    $p = if ($n) { Get-Process -Id $n -ErrorAction SilentlyContinue }
    if ($p -and $p.ProcessName -eq 'pwsh') { return $n }
    return 0
}

function Add-DeskDrop([string]$Dir, [hashtable]$Item) {
    # One file per message for the running desk, written whole and then renamed.
    New-Item -ItemType Directory -Force -Path $Dir | Out-Null
    $f = Join-Path $Dir ('{0:yyyyMMddHHmmssfff}-{1}.json' -f (Get-Date), $PID)
    $Item | ConvertTo-Json -Compress | Set-Content -LiteralPath "$f.part" -Encoding utf8
    Move-Item -LiteralPath "$f.part" -Destination $f -Force
}

if ($Reply) {
    # A session answers the owner (a /to message asks it to); the desk sends the line.
    Add-DeskDrop $OutboxDir @{ sid = (Get-BoardSessionId); text = $Reply }
    if (Get-DeskPid) { 'Sent to the Telegram desk.' } else { 'Saved. The Telegram desk is not running, so it goes when the desk starts.' }
    exit 0
}
if ($Try) {
    if (-not (Get-DeskPid)) { Write-Host 'The Telegram desk is not running. Start it: pwsh release\scripts\Watch-Telegram.ps1' -ForegroundColor Red; exit 1 }
    Add-DeskDrop $InboxDir @{ text = $Try }
    'Handed to the desk as if sent from the phone. The answer comes in Telegram.'
    exit 0
}
if ($Status) {
    $d = Get-DeskPid
    $t = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    "Desk: $(if ($d) { "running (pid $d)" } else { 'not running' }). Start at logon: $(if ($t) { "on ($($t.State))" } else { 'off' })."
    if (Test-Path -LiteralPath $StatePath) {
        $s = Get-Content -LiteralPath $StatePath -Raw | ConvertFrom-Json
        "Turns running: $((@($s.turns) | ForEach-Object { $_.label }) -join ', '). Waiting: $(@($s.queue).Count)."
    }
    if (Test-Path -LiteralPath $LogPath) { ''; Get-Content -LiteralPath $LogPath -Tail 8 }
    exit 0
}
if ($Uninstall) {
    if (Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue) { Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false }
    $d = Get-DeskPid
    if ($d) { Stop-Process -Id $d -Force }
    Remove-Item -LiteralPath $LockPath -Force -ErrorAction SilentlyContinue
    Write-Host 'The Telegram desk is stopped and no longer starts at logon. Turns already running finish by themselves.' -ForegroundColor Green
    exit 0
}
if (-not (Test-Path -LiteralPath $SettingsPath)) {
    Write-Host 'No bot yet. Set it up first: pwsh release\scripts\Set-PhoneNotice.ps1' -ForegroundColor Red
    exit 1
}
if ($Install) {
    # 442.4: a logon task runs the desk hidden. The app alias keeps its path when the Store
    # updates PowerShell; the running pwsh's own path does not.
    $pwsh = Join-Path $env:LOCALAPPDATA 'Microsoft/WindowsApps/pwsh.exe'
    if (-not (Test-Path -LiteralPath $pwsh)) { $pwsh = (Get-Process -Id $PID).Path }
    $action = New-ScheduledTaskAction -Execute $pwsh -Argument ('-NoProfile -WindowStyle Hidden -File "{0}"' -f $PSCommandPath) -WorkingDirectory $Repo
    $trigger = New-ScheduledTaskTrigger -AtLogOn -User ([Security.Principal.WindowsIdentity]::GetCurrent().Name)
    $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 5)
    Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger -Settings $settings -Description 'ERP Telegram desk (ask 442): release\scripts\Watch-Telegram.ps1' -Force | Out-Null
    if (-not (Get-DeskPid)) { Start-ScheduledTask -TaskName $TaskName }
    Write-Host "The Telegram desk starts at every logon and is starting now. Send your bot /help." -ForegroundColor Green
    exit 0
}

# ---- the desk -------------------------------------------------------------------------

$cfg = Get-Content -LiteralPath $SettingsPath -Raw | ConvertFrom-Json
$Token = [string]$cfg.token
$Chat = [string]$cfg.chat_id
$Api = "https://api.telegram.org/bot$Token"
foreach ($d in $DeskDir, $InboxDir, $OutboxDir, $TurnDir, $FilesRoot) { New-Item -ItemType Directory -Force -Path $d | Out-Null }
$other = Get-DeskPid
if ($other) { Write-Host "The Telegram desk already runs (pid $other)."; exit 0 }
Set-Content -LiteralPath $LockPath -Value $PID -Encoding ascii

# Started from a Claude session, a turn would inherit that session's variables and keep no
# transcript (Show-Board.ps1 found this, 392.1). Clear them as -Resume does; a variable the
# user set for the account or the machine stays.
$keep = @([Environment]::GetEnvironmentVariables('User').Keys) + @([Environment]::GetEnvironmentVariables('Machine').Keys)
foreach ($v in @(Get-ChildItem env: | Where-Object { $_.Name -match '^(CLAUDE|VSCODE_|ELECTRON_|MCP_CONNECTION)' -and $keep -notcontains $_.Name })) {
    Remove-Item -LiteralPath "env:$($v.Name)"
}
# claude keeps the folder-trust answer under c:/..., so a turn must start in the c:\ folder.
# Start-Process turns it into C:\ (442.1's test), so turns start through ProcessStartInfo.
$RunDir = $Repo -replace '^[A-Z]:', { $_.Value.ToLower() }

if ((Test-Path -LiteralPath $LogPath) -and (Get-Item -LiteralPath $LogPath).Length -gt 1MB) {
    Move-Item -LiteralPath $LogPath -Destination "$LogPath.1" -Force
}
function Hide-Token([string]$s) { "$s".Replace($Token, '<token>') }
function Write-DeskLog([string]$Line) {
    $l = '{0:yyyy-MM-dd HH:mm:ss} {1}' -f (Get-Date), (Hide-Token $Line)
    try { Add-Content -LiteralPath $LogPath -Value $l -Encoding utf8 } catch { }
    Write-Host $l
}
function Invoke-DeskSafely([scriptblock]$Work) {
    # One bad message or a Telegram hiccup never stops the desk.
    try { & $Work } catch { Write-DeskLog "error at line $($_.InvocationInfo.ScriptLineNumber): $($_.Exception.Message)" }
}

Set-Content -LiteralPath $SysPromptPath -Encoding utf8 -Value @'
This session was started from the owner's Telegram chat by the Telegram desk (release/scripts/Watch-Telegram.ps1, ask 442). The owner is on the phone, not at this laptop.
- Your last message goes to Telegram as plain text. Keep it short: what you did, what you found, what is left. No tables, no headings.
- There are no question dialogs here. When you need the owner's decision, end your turn with the question and your recommended answer; the owner's reply continues this session.
- Files the owner sent are listed at the end of the message with their full paths. Read them.
- Everything else is as in any session in this repo: CLAUDE.md, the tracker, your board card, the first principle.
'@

$HelpText = @'
ERP desk on the laptop.
Any message, photos too: a new session works on it.
Reply to my message: that session carries on.
/board - who is doing what
/resume - reopen sessions after a limit
/stop <why> - every session stands still
/go - lift the stop and carry on
/to <session> <text> - message a laptop session
/cancel - reply it to a turn to stop that turn
'@

# ---- state ----------------------------------------------------------------------------

function Read-DeskState {
    $s = $null
    if (Test-Path -LiteralPath $StatePath) { try { $s = Get-Content -LiteralPath $StatePath -Raw | ConvertFrom-Json -AsHashtable } catch { $s = $null } }
    if (-not $s) { $s = @{} }
    foreach ($k in 'routes', 'threads', 'cards', 'limits') { if ($s[$k] -isnot [Collections.IDictionary]) { $s[$k] = @{} } }
    foreach ($k in 'turns', 'queue') { $s[$k] = @($s[$k] | Where-Object { $_ }) }
    if (-not $s.next) { $s.next = 1 }
    if ($null -eq $s.offset) { $s.offset = 0 }
    return $s
}
function Save-DeskState {
    # routes: Telegram message id -> the session it belongs to, so a reply finds its session.
    if ($State.routes.Count -gt 3000) {
        $r = @{}
        foreach ($k in @($State.routes.Keys | Sort-Object { [long]$_ } -Descending | Select-Object -First 2000)) { $r[$k] = $State.routes[$k] }
        $State.routes = $r
    }
    $old = [DateTimeOffset]::UtcNow.AddHours(-12).ToUnixTimeSeconds()
    foreach ($k in @($State.limits.Keys)) { if ([long]$State.limits[$k] -lt $old) { $State.limits.Remove($k) } }
    $tmp = "$StatePath.tmp"
    $State | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath $tmp -Encoding utf8
    Move-Item -LiteralPath $tmp -Destination $StatePath -Force
    $script:Dirty = $false
}
function Set-DeskRoute($MessageId, [string]$Sid, [string]$Kind) {
    $State.routes["$MessageId"] = @{ sid = $Sid; kind = $Kind }
    $script:Dirty = $true
}
function Set-DeskLimitSeen([string]$Text) {
    $State.limits[$Text] = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
    $script:Dirty = $true
}
function Get-DeskLabel([string]$Sid) {
    # t7 for the desk's own threads, the card's name for a laptop session.
    if ($State.threads[$Sid]) { return "t$($State.threads[$Sid].n)" }
    $c = Read-BoardCard $Sid
    if ($c -and $c.name) { return "$($c.name)" }
    return $Sid.Substring(0, [Math]::Min(8, $Sid.Length))
}

# ---- Telegram -------------------------------------------------------------------------

function Invoke-Tg([string]$Method, [hashtable]$Body, [int]$TimeoutSec = 30) {
    $json = $Body | ConvertTo-Json -Depth 6 -Compress
    $r = Invoke-RestMethod -Method Post -Uri "$Api/$Method" -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes($json)) -TimeoutSec $TimeoutSec
    return $r.result
}
function Split-TgText([string]$Text, [int]$Max) {
    # Telegram takes 4096 characters a message; cut at line ends where possible.
    $out = [Collections.Generic.List[string]]::new()
    $cur = ''
    foreach ($line in ($Text -split "`r?`n")) {
        while ($line.Length -gt $Max) {
            if ($cur) { $out.Add($cur); $cur = '' }
            $out.Add($line.Substring(0, $Max)); $line = $line.Substring($Max)
        }
        if ($cur -and ($cur.Length + $line.Length + 1) -gt $Max) { $out.Add($cur); $cur = $line }
        elseif ($cur) { $cur += "`n" + $line }
        else { $cur = $line }
    }
    if ($cur) { $out.Add($cur) }
    return $out.ToArray()
}
function Send-Tg {
    # Sends text to the owner; every message sent for a session is routed back to it.
    # A long answer goes as its first part plus the whole text as a file.
    param([string]$Text, [long]$ReplyTo = 0, [string]$Sid = '', [string]$Kind = 'thread', [switch]$Pre)
    $Text = "$Text".Trim()
    if (-not $Text) { $Text = '(no text)' }
    $chunks = @(Split-TgText $Text $(if ($Pre) { 3000 } else { 3900 }))
    $whole = $null
    if ($chunks.Count -gt 3) {
        $whole = Join-Path $TurnDir ('answer-{0:yyyyMMdd-HHmmss}.txt' -f (Get-Date))
        Set-Content -LiteralPath $whole -Value $Text -Encoding utf8
        $chunks = @($chunks[0] + "`n... the whole answer is in the file below.")
    }
    $first = 0
    foreach ($c in $chunks) {
        $b = @{ chat_id = $Chat; text = $c; link_preview_options = @{ is_disabled = $true } }
        if ($Pre) { $b.text = '<pre>' + [Net.WebUtility]::HtmlEncode($c) + '</pre>'; $b.parse_mode = 'HTML' }
        if ($ReplyTo) { $b.reply_parameters = @{ message_id = $ReplyTo; allow_sending_without_reply = $true } }
        try {
            $m = Invoke-Tg 'sendMessage' $b
            if (-not $first) { $first = [long]$m.message_id }
            if ($Sid) { Set-DeskRoute $m.message_id $Sid $Kind }
        } catch { Write-DeskLog "not sent: $($_.Exception.Message)" }
    }
    if ($whole) {
        try {
            $m = (Invoke-RestMethod -Method Post -Uri "$Api/sendDocument" -Form @{ chat_id = $Chat; document = Get-Item -LiteralPath $whole } -TimeoutSec 60).result
            if ($Sid) { Set-DeskRoute $m.message_id $Sid $Kind }
        } catch { Write-DeskLog "file not sent: $($_.Exception.Message)" }
    }
    return $first
}
function Save-DeskFiles($Msgs, [string]$Sid) {
    # Photos and files from the phone go to %TEMP%\erp-telegram\<session>\; the turn gets their paths.
    $dir = Join-Path $FilesRoot $Sid.Substring(0, 8)
    $out = @()
    foreach ($x in @($Msgs)) {
        $id = $null; $name = $null
        if ($x.photo) { $id = @($x.photo)[-1].file_id; $name = "photo-$($x.message_id).jpg" }
        elseif ($x.document) { $id = $x.document.file_id; $name = "$($x.message_id)-" + ("$($x.document.file_name)" -replace '[^\w.\-]', '_') }
        elseif ($x.voice -or $x.video -or $x.video_note -or $x.audio) {
            Send-Tg 'Voice and video are not read. Send text or photos.' $x.message_id | Out-Null
            continue
        }
        if (-not $id) { continue }
        try {
            New-Item -ItemType Directory -Force -Path $dir | Out-Null
            $f = Invoke-Tg 'getFile' @{ file_id = $id }
            $dest = Join-Path $dir $name
            Invoke-WebRequest -Uri "https://api.telegram.org/file/bot$Token/$($f.file_path)" -OutFile $dest -TimeoutSec 120 | Out-Null
            $out += $dest
        } catch {
            Write-DeskLog "file $name not fetched: $($_.Exception.Message)"
            Send-Tg "Could not fetch $name. A bot can fetch files up to 20 MB." $x.message_id | Out-Null
        }
    }
    return $out
}

# ---- turns ----------------------------------------------------------------------------

function Start-DeskTurn($Job) {
    # One hidden `claude -p` turn. cmd does the redirection, so the desk holds no pipe and a
    # turn outlives a desk restart; the next desk picks up its answer from the files.
    $exe = Get-BoardClaudeExe
    if (-not $exe) { Send-Tg "$($Job.label) · claude.exe not found on this laptop." $Job.replyTo $Job.sid $Job.kind | Out-Null; return }
    $open = @(Get-BoardClaudeProcesses | Where-Object { $_.Sid -eq $Job.sid })
    if ($open.Count) {
        Send-Tg "$($Job.label) · this session is open on the laptop. Message it there, or close it there and reply again." $Job.replyTo $Job.sid $Job.kind | Out-Null
        return
    }
    $base = Join-Path $TurnDir ('{0:yyyyMMdd-HHmmss}-{1}' -f (Get-Date), $Job.sid.Substring(0, 8))
    $prompt = "$($Job.text)"
    if (@($Job.files).Count) { $prompt += "`n`nFiles the owner sent from the phone (read them):`n" + ((@($Job.files) | ForEach-Object { "- $_" }) -join "`n") }
    Set-Content -LiteralPath "$base.in.txt" -Value $prompt -Encoding utf8
    # A session with no transcript yet (a new thread, a relay) starts; any other resumes.
    $how = if (Test-Path -LiteralPath (Join-Path (Get-BoardTranscriptDir) "$($Job.sid).jsonl")) { '--resume' } else { '--session-id' }
    $cmd = '""{0}" -p {1} {2} --permission-mode auto --output-format json --disallowedTools AskUserQuestion --add-dir "{3}" --append-system-prompt-file "{4}" < "{5}.in.txt" > "{5}.out.json" 2> "{5}.err.txt""' -f $exe, $how, $Job.sid, $FilesRoot, $SysPromptPath, $base
    $si = [Diagnostics.ProcessStartInfo]::new($env:ComSpec, "/d /s /c $cmd")
    $si.WorkingDirectory = $RunDir
    $si.UseShellExecute = $false
    $si.CreateNoWindow = $true
    $p = [Diagnostics.Process]::Start($si)
    $State.turns = @($State.turns) + @(@{ sid = $Job.sid; label = $Job.label; kind = $Job.kind; replyTo = $Job.replyTo; base = $base; pid = $p.Id; start = $p.StartTime.ToFileTimeUtc() })
    $script:Dirty = $true
    Write-DeskLog "turn $($Job.label) started ($how, pid $($p.Id))"
}
function Test-DeskTurnDone($T) {
    $p = Get-Process -Id ([int]$T.pid) -ErrorAction SilentlyContinue
    if (-not $p -or $p.ProcessName -ne 'cmd') { return $true }
    try { if ($p.StartTime.ToFileTimeUtc() -ne [long]$T.start) { return $true } } catch { }   # a reused pid
    return $false
}
function Complete-DeskTurn($T) {
    $o = $null
    try { $o = Get-Content -LiteralPath "$($T.base).out.json" -Raw -ErrorAction Stop | ConvertFrom-Json } catch { }
    if ($o -and $null -ne $o.result) {
        $text = "$($o.result)".Trim()
        if ($text -match 'hit your .*limit' -or "$($o.api_error_status)" -eq '429') {
            Set-DeskLimitSeen $text
            $msg = "$($T.label) · usage limit: $text`nReply 'continue' to this message after the reset."
        } elseif ($o.is_error) { $msg = "$($T.label) · stopped: $text" }
        else { $msg = "$($T.label) · $text" }
    } else {
        $err = (@(Get-Content -LiteralPath "$($T.base).err.txt" -Tail 4 -ErrorAction SilentlyContinue) -join ' ').Trim()
        $msg = "$($T.label) · the session ended without an answer. $err"
    }
    Send-Tg $msg $T.replyTo $T.sid $T.kind | Out-Null
    Write-DeskLog "turn $($T.label) ended"
}
function Update-DeskTurns {
    $left = @()
    foreach ($t in @($State.turns)) {
        if (Test-DeskTurnDone $t) {
            if (-not $t.cancelled) { Complete-DeskTurn $t }
            $script:Dirty = $true
        } else { $left += $t }
    }
    $State.turns = $left
    if (-not @($State.queue).Count) { return }
    $f = Read-Freeze
    if ($f -and -not $f.stale) { return }   # nothing starts while a stop is on; /go lifts it
    $busy = @($State.turns | ForEach-Object { $_.sid })
    $wait = @()
    foreach ($j in @($State.queue)) {
        if (@($State.turns).Count -lt $MaxTurns -and $busy -notcontains $j.sid) {
            $busy += $j.sid
            try { Start-DeskTurn $j } catch {
                Write-DeskLog "turn $($j.label) not started: $($_.Exception.Message)"
                Send-Tg "$($j.label) · could not start: $($_.Exception.Message)" $j.replyTo $j.sid $j.kind | Out-Null
            }
        } else { $wait += $j }
    }
    $State.queue = $wait
    $script:Dirty = $true
}
function Add-DeskJob($Job) {
    # Queues one turn and says where it stands, for the acknowledgement.
    $State.queue = @($State.queue) + @($Job)
    $script:Dirty = $true
    Update-DeskTurns
    if (-not @(@($State.queue) | Where-Object { $_.sid -eq $Job.sid }).Count) { return 'on it' }
    $f = Read-Freeze
    if ($f -and -not $f.stale) { return "waiting: STOP is on ($($f.reason)). /go lifts it." }
    if (@(@($State.turns) | Where-Object { $_.sid -eq $Job.sid }).Count) { return 'next, after the turn that is running' }
    return "waiting: $(@($State.turns).Count) turns running"
}
function Start-DeskRelay([string]$Text, [string]$Label, [long]$ReplyTo) {
    # A short turn for what only a Claude session can do (/resume-all, /unfreeze, SendMessage).
    $sid = [guid]::NewGuid().ToString()
    $status = Add-DeskJob @{ sid = $sid; label = $Label; kind = 'relay'; replyTo = $ReplyTo; text = $Text; files = @() }
    Send-Tg "$Label · $status" $ReplyTo $sid 'relay' | Out-Null
}
function Send-ToSession([string]$Sid, [string]$Name, [string]$Text, $Msgs, [long]$ReplyTo) {
    # A laptop session that has ended carries on here with the text. A live one cannot be
    # typed into from outside, so a relay turn hands it over with SendMessage, the way
    # /resume-all reaches live sessions; it answers through -Reply.
    $files = if ($Msgs -and $Sid) { @(Save-DeskFiles $Msgs $Sid) } else { @() }
    $live = $false
    if ($Sid) {
        $liveSet = Get-BoardLiveSessions @(Read-BoardCards)
        $live = [bool]$liveSet[$Sid.ToLower()]
    }
    if ($Sid -and -not $live) {
        $label = Get-DeskLabel $Sid
        $status = Add-DeskJob @{ sid = $Sid; label = $label; kind = 'card'; replyTo = $ReplyTo; text = "From the owner on Telegram: $Text"; files = $files }
        Send-Tg "$label · $status" $ReplyTo $Sid 'card' | Out-Null
        return
    }
    if (-not $Name) { $Name = Get-DeskLabel $Sid }
    $fileLines = if ($files.Count) { "`nFiles the owner sent (read them):`n" + (($files | ForEach-Object { "- $_" }) -join "`n") } else { '' }
    $relay = @"
Relay only; do not work on this yourself. Call ListAgents, then send the message below with SendMessage to the local session named $Name, word for word. If no session has that name, send nothing and list the erp- names ListAgents shows. End with one line saying what you did.

Message:
From the owner on Telegram: $Text$fileLines
When you have an answer for the owner, send it with: pwsh -NoProfile -File release/scripts/Watch-Telegram.ps1 -Reply "<short answer>"
"@
    Start-DeskRelay $relay "to $Name" $ReplyTo
}

# ---- messages and commands ------------------------------------------------------------

function Get-DeskBoard {
    # The board, short enough for a phone: live sessions, then ended ones with work open.
    $cards = Read-BoardCards
    $live = Get-BoardLiveSessions $cards
    $times = Get-BoardTranscripts
    $lines = @()
    $f = Read-Freeze
    $lines += if ($f -and -not $f.stale) { "STOP on: $($f.reason) (by $($f.by))" } else { 'No stop.' }
    $heavy = @(Get-BoardHeavyProcesses).Count
    if ($heavy) { $lines += "Go jobs running: $heavy" }
    $rows = foreach ($c in $cards) {
        $sid = "$($c.sid)".ToLower()
        $isLive = [bool]$live[$sid]
        if (-not $isLive -and "$($c.state)" -notin 'building', 'built', 'stopped', 'blocked', 'held') { continue }
        $ago = if ($times[$sid]) { [int]((Get-Date) - $times[$sid]).TotalMinutes } else { 99999 }
        $act = if (-not $isLive) { 'GONE' } elseif ($ago -lt 2) { 'now' } elseif ($ago -lt 120) { "${ago}m ago" } else { "$([int]($ago / 60))h ago" }
        $name = if ($c.name) { $c.name } else { $sid.Substring(0, 8) }
        $eta = if ($c.eta) { " eta $($c.eta)" } else { '' }
        [pscustomobject]@{ Live = $isLive; Ago = $ago; Line = "$name · $($c.ask) · $($c.state)$eta · $act" }
    }
    $rows = @($rows | Sort-Object @{ e = { -not $_.Live } }, @{ e = { $_.Ago } })
    $lines += ''
    $lines += if ($rows.Count) { @($rows | Select-Object -First 20 | ForEach-Object { $_.Line }) } else { 'No session has work open.' }
    $lines += ''
    $run = (@($State.turns) | ForEach-Object { $_.label }) -join ', '
    $lines += "Desk: $(if ($run) { "running $run" } else { 'no turn running' }), $(@($State.queue).Count) waiting."
    return ($lines -join "`n")
}
function Invoke-DeskCommand([string]$Cmd, [string]$Arg, $M, $Route) {
    $id = [long]$M.message_id
    switch ($Cmd) {
        { $_ -in 'start', 'help' } { Send-Tg $HelpText $id | Out-Null; break }
        'board' { Send-Tg (Get-DeskBoard) $id -Pre | Out-Null; break }
        'resume' {
            Start-DeskRelay 'The owner asked from Telegram: follow .claude/commands/resume-all.md step by step, then end with its short report in a few plain lines.' 'resume' $id
            break
        }
        'stop' {
            $f = Read-Freeze
            if ($f -and -not $f.stale) { Send-Tg "STOP is already on (by $($f.by): $($f.reason)). /go lifts it." $id | Out-Null; break }
            $why = if ($Arg) { $Arg } else { 'the owner, from Telegram' }
            # The stop belongs to this desk's process: it holds until /go, or until the desk ends.
            Write-Freeze -by 'owner (Telegram)' -reason $why -kind 'stop' -ownerPid $PID -sid 'telegram-desk'
            Send-Tg "STOP is on: $why. Every session stops at its next step. /go lifts it." $id | Out-Null
            break
        }
        'go' {
            $f = Read-Freeze
            if (-not $f -or $f.stale) { Send-Tg 'No stop is on. /resume reopens sessions that ended.' $id | Out-Null; break }
            if ($f.kind -eq 'snapshot') { Send-Tg 'A release is copying its snapshot, about a minute. Send /go after that.' $id | Out-Null; break }
            Clear-Freeze
            Start-DeskRelay 'The owner lifted the stop from Telegram, and the stop file is already gone. Follow .claude/commands/unfreeze.md step by step, then end with its short report in a few plain lines.' 'go' $id
            break
        }
        'to' {
            if ($Arg -notmatch '^(\S+)\s+([\s\S]+)$') { Send-Tg 'Write /to <session> <message>, for example: /to erp-45 check the minn log' $id | Out-Null; break }
            $name = $Matches[1]; $text = $Matches[2].Trim()
            $card = @(Read-BoardCards | Where-Object { "$($_.name)" -eq $name -or ($name.Length -ge 6 -and "$($_.sid)".StartsWith($name.ToLower())) } |
                Sort-Object { try { [datetime]$_.updated } catch { [datetime]::MinValue } } -Descending) | Select-Object -First 1
            Send-ToSession $(if ($card) { "$($card.sid)" } else { '' }) $name $text $null $id
            break
        }
        'cancel' {
            if (-not $Route) { Send-Tg 'Reply /cancel to a message of the turn you want to stop.' $id | Out-Null; break }
            $sid = $Route.sid
            $n = 0
            $State.queue = @(@($State.queue) | Where-Object { $_.sid -ne $sid })
            foreach ($t in @(@($State.turns) | Where-Object { $_.sid -eq $sid })) {
                $t.cancelled = $true
                & taskkill.exe /PID $t.pid /T /F 2>&1 | Out-Null
                $n++
            }
            $script:Dirty = $true
            Send-Tg "$(Get-DeskLabel $sid) · $(if ($n) { 'stopped' } else { 'nothing was running' })." $id $sid $Route.kind | Out-Null
            break
        }
        default { Send-Tg "No command /$Cmd. /help lists them." $id | Out-Null }
    }
}
function Receive-DeskMessage($Msgs) {
    # $Msgs is one message, or every photo of one album (they share a media_group_id).
    $Msgs = @($Msgs)
    $m = $Msgs[0]
    if ("$($m.chat.id)" -ne $Chat -or "$($m.chat.type)" -ne 'private') {
        Write-DeskLog "ignored a message from chat $($m.chat.id)"
        return
    }
    $text = (@($Msgs | ForEach-Object { "$($_.text)$($_.caption)".Trim() } | Where-Object { $_ }) -join "`n").Trim()
    $rt = @($Msgs | Where-Object { $_.reply_to_message } | Select-Object -First 1)
    $route = if ($rt.Count) { $State.routes["$($rt[0].reply_to_message.message_id)"] } else { $null }
    $id = [long]$m.message_id
    if ($text -match '^/(\w+)(?:@\w+)?\s*([\s\S]*)$') { Invoke-DeskCommand $Matches[1].ToLower() $Matches[2].Trim() $m $route; return }
    $media = @($Msgs | Where-Object { $_.photo -or $_.document -or $_.voice -or $_.video -or $_.audio -or $_.video_note }).Count
    if (-not $text -and -not $media) { Send-Tg 'Send text, photos or files. /help lists the commands.' $id | Out-Null; return }
    if ($route -and $route.kind -eq 'card') { Send-ToSession $route.sid '' $text $Msgs $id; return }
    if ($route) { $sid = "$($route.sid)" }
    else {
        $sid = [guid]::NewGuid().ToString()
        $State.threads[$sid] = @{ n = $State.next; at = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds() }
        $State.next = [int]$State.next + 1
        $script:Dirty = $true
    }
    $label = Get-DeskLabel $sid
    $files = @(Save-DeskFiles $Msgs $sid)
    if (-not $text -and -not $files.Count) { return }
    if (-not $text) { $text = 'The owner sent these files from the phone with no message. Say what you see and what you would do.' }
    $status = Add-DeskJob @{ sid = $sid; label = $label; kind = 'thread'; replyTo = $id; text = $text; files = $files }
    Send-Tg "$label · $status" $id $sid 'thread' | Out-Null
}
function Receive-DeskDrops {
    # -Try puts a message in the inbox as if from the phone; -Reply puts a session's answer in the outbox.
    foreach ($f in @(Get-ChildItem -LiteralPath $InboxDir -Filter '*.json' -File | Sort-Object Name)) {
        $o = Get-Content -LiteralPath $f.FullName -Raw | ConvertFrom-Json
        Remove-Item -LiteralPath $f.FullName -Force
        Receive-DeskMessage @([pscustomobject]@{ message_id = 0; chat = [pscustomobject]@{ id = $Chat; type = 'private' }; text = "$($o.text)" })
    }
    foreach ($f in @(Get-ChildItem -LiteralPath $OutboxDir -Filter '*.json' -File | Sort-Object Name)) {
        $o = Get-Content -LiteralPath $f.FullName -Raw | ConvertFrom-Json
        Remove-Item -LiteralPath $f.FullName -Force
        $sid = if ("$($o.sid)" -and "$($o.sid)" -ne 'manual') { "$($o.sid)".ToLower() } else { '' }
        Send-Tg "$(if ($sid) { Get-DeskLabel $sid } else { 'laptop' }) · $($o.text)" 0 $sid 'card' | Out-Null
    }
}

# ---- board news and usage limits (442.2) -----------------------------------------------

function Watch-DeskBoard {
    # One line when a card turns ready, verified, blocked or stopped; several at once go as one message.
    $seen = @{}
    $news = @()
    foreach ($c in Read-BoardCards) {
        $sid = "$($c.sid)".ToLower()
        $seen[$sid] = $true
        $now = "$($c.state)"
        if ($State.cards.Contains($sid) -and "$($State.cards[$sid])" -eq $now) { continue }
        $State.cards[$sid] = $now
        $script:Dirty = $true
        if (-not $State.seeded -or $State.threads[$sid] -or $NotifyStates -notcontains $now) { continue }
        $name = if ($c.name) { $c.name } else { $sid.Substring(0, 8) }
        $line = "$name · ask $($c.ask) · $now"
        if ($c.next -and $now -in 'blocked', 'stopped') { $line += " · next: $($c.next)" }
        $news += @{ sid = $sid; line = $line }
    }
    foreach ($k in @($State.cards.Keys)) { if (-not $seen[$k]) { $State.cards.Remove($k); $script:Dirty = $true } }
    if (-not $State.seeded) { $State.seeded = $true; $script:Dirty = $true }
    if ($news.Count -eq 1) { Send-Tg $news[0].line 0 $news[0].sid 'card' | Out-Null }
    elseif ($news.Count) { Send-Tg (($news | ForEach-Object { $_.line }) -join "`n") | Out-Null }
}
function Watch-DeskLimits {
    # A session at the usage limit writes an API error line ("rate_limit") to its transcript.
    $dir = Get-BoardTranscriptDir
    if (-not (Test-Path -LiteralPath $dir)) { return }
    $cut = [DateTimeOffset]::UtcNow.AddMinutes(-15)
    $hits = [ordered]@{}
    foreach ($f in @(Get-ChildItem -LiteralPath $dir -Filter '*.jsonl' -File | Where-Object { $_.LastWriteTimeUtc -gt $cut.UtcDateTime })) {
        foreach ($l in @(Get-Content -LiteralPath $f.FullName -Tail 15 -ErrorAction SilentlyContinue)) {
            if ($l -notmatch '"error":"rate_limit"' -or $l -notmatch '"isApiErrorMessage":true') { continue }
            $when = [DateTimeOffset]::MinValue
            $stamp = if ($l -match '"timestamp":"([^"]+)"') { $Matches[1] } else { '' }
            if (-not [DateTimeOffset]::TryParse($stamp, [Globalization.CultureInfo]::InvariantCulture, [Globalization.DateTimeStyles]::AssumeUniversal, [ref]$when) -or $when -lt $cut) { continue }
            try { $o = $l | ConvertFrom-Json } catch { continue }
            if ($o.isApiErrorMessage -ne $true) { continue }
            $text = "$(@($o.message.content)[0].text)".Trim()
            if (-not $text -or $State.limits.Contains($text)) { continue }
            if (-not $hits.Contains($text)) { $hits[$text] = @() }
            $hits[$text] += (Get-DeskLabel $f.BaseName)
        }
    }
    foreach ($text in @($hits.Keys)) {
        Set-DeskLimitSeen $text
        $who = (@($hits[$text] | Select-Object -Unique)) -join ', '
        Send-Tg "Usage limit: $text`nWaiting: $who`nSend /resume after the reset." | Out-Null
    }
}

# ---- main loop ------------------------------------------------------------------------

$State = Read-DeskState
$script:Dirty = $false
$Pending = [ordered]@{}   # media_group_id -> the album's messages so far
$polls = 0
try {
    if (-not $State.primed) {
        # First start only: what is already in the chat (the "hi" from the bot setup) is not
        # a task. Later starts keep their offset, so messages sent while the laptop was off run.
        $last = @(Invoke-Tg 'getUpdates' @{ offset = -1; timeout = 0 })
        if ($last.Count) { $State.offset = [long]$last[-1].update_id + 1 }
        $State.primed = $true
        $script:Dirty = $true
    }
    Invoke-DeskSafely { Watch-DeskBoard }   # the first start only learns the cards
    Write-DeskLog "desk started (pid $PID)"
    Send-Tg "ERP desk is on. $(@($State.turns).Count) turns running, $(@($State.queue).Count) waiting. /help" | Out-Null
    $nextWatch = (Get-Date).AddSeconds(60)
    while ($true) {
        try {
            $wait = if ($Pending.Count) { 1 } else { 10 }
            foreach ($u in @(Invoke-Tg 'getUpdates' @{ offset = $State.offset; timeout = $wait; allowed_updates = @('message') } ($wait + 20))) {
                $State.offset = [long]$u.update_id + 1
                $script:Dirty = $true
                $m = $u.message
                if (-not $m) { continue }
                if ($m.media_group_id) {
                    $g = "$($m.media_group_id)"
                    if (-not $Pending.Contains($g)) { $Pending[$g] = @{ msgs = @(); at = Get-Date } }
                    $Pending[$g].msgs += $m
                    $Pending[$g].at = Get-Date
                } else {
                    $one = $m
                    Invoke-DeskSafely { Receive-DeskMessage @($one) }
                }
            }
            $polls = 0
        } catch {
            $polls++
            Write-DeskLog "poll failed: $($_.Exception.Message)"
            Start-Sleep -Seconds ([Math]::Min(60, 5 * $polls))
        }
        foreach ($g in @($Pending.Keys)) {
            if (((Get-Date) - $Pending[$g].at).TotalSeconds -lt 2) { continue }
            $album = $Pending[$g].msgs
            $Pending.Remove($g)
            Invoke-DeskSafely { Receive-DeskMessage $album }
        }
        Invoke-DeskSafely { Receive-DeskDrops }
        Invoke-DeskSafely { Update-DeskTurns }
        if ((Get-Date) -ge $nextWatch) {
            Invoke-DeskSafely { Watch-DeskBoard }
            Invoke-DeskSafely { Watch-DeskLimits }
            $nextWatch = (Get-Date).AddSeconds(60)
        }
        if ($script:Dirty) { Invoke-DeskSafely { Save-DeskState } }
    }
} finally {
    if ($script:Dirty) { try { Save-DeskState } catch { } }
    if ((Get-DeskPid) -eq $PID) { Remove-Item -LiteralPath $LockPath -Force -ErrorAction SilentlyContinue }
    Write-DeskLog 'desk stopped'
}
