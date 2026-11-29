<#
Phone notices for the release clicks (334.1). Release and Deploy send one Telegram
line to your phone when they finish, stop, or wait for you to type YES. This script
sets up where that line goes. Run it in your own terminal: it asks for the bot token.

  pwsh release\scripts\Set-PhoneNotice.ps1          # set up
  pwsh release\scripts\Set-PhoneNotice.ps1 -Test    # send a test line
  pwsh release\scripts\Set-PhoneNotice.ps1 -Off     # no more notices from this laptop

Before you set up: in Telegram open @BotFather, send /newbot, answer its two
questions (a name, then a username ending in "bot") and copy the token it gives you.
Then send your new bot any message, such as "hi".

The token and your chat id are saved in .local\phone-notice.json on this laptop.
.local\ is git-ignored, so they never reach the repo.
#>
param([switch]$Test, [switch]$Off)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\ReleaseCommon.ps1"

# The first version saved Windows user variables, which the Store build of pwsh keeps to
# itself (see ReleaseCommon.ps1). Clear them wherever this runs.
foreach ($n in @('RELEASE_TELEGRAM_TOKEN', 'RELEASE_TELEGRAM_CHAT_ID')) {
    if ([Environment]::GetEnvironmentVariable($n, 'User')) { [Environment]::SetEnvironmentVariable($n, $null, 'User') }
}

if ($Off) {
    Remove-Item -LiteralPath $PhoneNoticeFile -ErrorAction SilentlyContinue
    Write-Host 'Phone notices are off on this laptop.' -ForegroundColor Green
    exit 0
}
if ($Test) {
    if (Send-PhoneNotice 'ERP test: phone notices from Release and Deploy work' -NoTime) { exit 0 }
    Write-Host 'Not sent. Run pwsh release\scripts\Set-PhoneNotice.ps1 to set it up.' -ForegroundColor Red
    exit 1
}

$token = "$(Read-Host 'Bot token from @BotFather' -MaskInput)".Trim()
if ($token -notmatch '^\d+:[A-Za-z0-9_-]{30,}$') {
    Write-Host 'That is not a bot token. It looks like 123456789:AAH... (digits, a colon, then about 35 letters).' -ForegroundColor Red
    exit 1
}
$api = "https://api.telegram.org/bot$token"
try { $bot = (Invoke-RestMethod -Uri "$api/getMe" -TimeoutSec 15).result.username }
catch { Write-Host 'Telegram did not accept that token. Copy it again from @BotFather.' -ForegroundColor Red; exit 1 }

# Your chat id is on the last message you sent the bot directly.
$chat = ''
for ($look = 1; $look -le 2 -and -not $chat; $look++) {
    $updates = Invoke-RestMethod -Uri "$api/getUpdates" -TimeoutSec 15
    $last = @($updates.result | Where-Object { $_.message.chat.type -eq 'private' }) | Select-Object -Last 1
    if ($last) { $chat = [string]$last.message.chat.id }
    elseif ($look -eq 1) { Read-Host "In Telegram, send @$bot any message, then press Enter here" | Out-Null }
}
if (-not $chat) {
    Write-Host "No message from you has reached @$bot. Send it one, then run this again." -ForegroundColor Red
    exit 1
}

New-Item -ItemType Directory -Force -Path (Split-Path $PhoneNoticeFile -Parent) | Out-Null
[ordered]@{ token = $token; chat_id = $chat; bot = $bot } | ConvertTo-Json | Set-Content -LiteralPath $PhoneNoticeFile -Encoding utf8
if (Send-PhoneNotice 'ERP: phone notices are on. Release and Deploy will message you here.' -NoTime) {
    Write-Host "Done. Check Telegram for a message from @$bot." -ForegroundColor Green
    exit 0
}
Write-Host 'Saved, but the test message did not go through (see the line above).' -ForegroundColor Red
exit 1
