---
doc_id: DOC-117E4D23E1
title: Release, Deploy, Cleanup - the three clicks
type: reference
status: draft
owner: engineering-owner
approvers: [documentation-maintainer, engineering-owner]
audience: [maintainers, engineering-owner]
applies_to: source documentation; scoped release acceptance required
authority: source
confidentiality: internal
last_verified: 2026-10-19
review_by: 2027-01-19
supersedes: none
superseded_by: none
verification_scope: release tooling built and run live on 2026-10-19 (release 0.5.0)
---

# Release, Deploy, Cleanup - the three clicks

Everything needed to ship the ERP lives in this folder (Stage 109). Double-click
in this order:

| Click | What it does |
|---|---|
| **`Release.cmd`** | Runs every gate below on a snapshot of the tree, then commits and pushes - only if all pass. About 15 minutes. |
| **`Deploy.cmd`** | Puts the released commit on production (app and minn): lists any change to client data and waits for you to type YES, takes a backup (checked against its sha256) and a rollback copy, deploys, checks every site (each gets up to 90 s after the restart - Caddy answers 503 for the first seconds, 0.9.0). A few minutes. |
| **`Cleanup.cmd`** | Cleans the server now (`Cleanup.cmd -Deep` adds the deep pass). Not needed day to day: the server cleans itself every night at 03:30, and every 10 days a deep pass at 04:15. |
| **`Approve.cmd`** | Your reason for each high-risk security change a dry run found (G6b). Shows each change with the reason a session drafted in `reports\security-ack-draft.txt`; **Y** adds it to `security-ack.txt`, **E** lets you type your own, **N** skips. Nothing is written without your key press (440.3). |

Each run writes a report to `reports\` (kept on this machine, never committed).
If a click stops, its last line says why.

## The folder

```
release\
  Release.cmd  Deploy.cmd  Cleanup.cmd   the three clicks
  Approve.cmd                            your security reasons, one key each (440.3)
  README.md                              this page
  config.json                            server, sites, local Postgres, Go
  hold.txt                               work that must not ship yet (you create it; not committed)
  security-ack.txt                       your reason for each high-risk security change (G6b; not committed)
  reports\                               one report per run, last-release.json (not committed)
  scripts\
    Invoke-Release.ps1                   gates G0-G13
    Invoke-Deploy.ps1                    the deploy click (calls deploy\deploy.ps1)
    Invoke-Cleanup.ps1                   runs deploy/server_cleanup.sh on the server now
    Approve-SecurityAck.ps1              the approve click: your reason for each security change
    ReleaseCommon.ps1                    shared: config, the client-data scan, the phone notice
    Set-PhoneNotice.ps1                  sets up the phone notices (below)
    Watch-Telegram.ps1                   the Telegram desk: work from the phone (below)
    Set-Card.ps1  Show-Board.ps1         the session board (below)
    Set-Freeze.ps1  board-guard.js       the stop switch and the hook that enforces it
    Invoke-ReadyCheck.ps1                is one ask ready to ship?
    BoardCommon.ps1                      shared by the four above
  board\  freeze.txt                     session cards, ready reports, the stop (not committed)
  exceptions.json  gate-policy.json      open defects and their approvals; which release-candidate checks block
  evidence\                              dated proof of backup, outbox, rollback, budget and journey runs
```

The server side stays in `deploy\`, next to `backup.sh`, because that folder is
what lands in `/opt/erp/deploy` on the box: `server_cleanup.sh` (the cleanup) and
`install_cleanup_cron.sh` (its 03:30 and 04:15 root cron lines, refreshed by every deploy), and
`erp.service` (the systemd unit) with `install_service_unit.sh`, which every
deploy runs: it installs the unit whenever it differs from the live one and puts
the old one back by itself if the ERP is not healthy on it. The Deploy click
(and `-Check`) says whether the live unit matches the repo.

From a terminal the same scripts take options:

```powershell
pwsh release\scripts\Invoke-Release.ps1 -DryRun       # every gate, nothing committed
pwsh release\scripts\Invoke-Release.ps1 -DryRun -HoldExtra $env:TEMP\unfinished.txt  # also hold these paths, this run only
pwsh release\scripts\Invoke-Release.ps1 -DryRun -WholeTree  # ignore hold.txt: preview the "0 pending" release of the whole tree
pwsh release\scripts\Invoke-Release.ps1 -NoPush       # gates + local commit (push it yourself; Deploy then takes it)
pwsh release\scripts\Invoke-Release.ps1 -Wait         # and wait for the GitHub run to pass and move main
pwsh release\scripts\Invoke-Release.ps1 -LocalTests   # build, vet, the full tests and the smoke run on this laptop, then push main
pwsh release\scripts\Invoke-Deploy.ps1 -Check         # what a deploy would change; nothing done
pwsh release\scripts\Invoke-Cleanup.ps1 -DryRun       # what the cleanup would remove
pwsh release\scripts\Invoke-Cleanup.ps1 -Deep -DryRun # the same with the deep pass, and what is growing
```

## Holding work back

Add the paths of unfinished work to `hold.txt`, one per line (globs work; a
trailing `/` holds a whole folder; `#` starts a reason). Release leaves those
paths out and lists them in its report. Remove the lines when the work is done.

To check the finished work while other sessions are still building, list their
unfinished paths in a file of your own (same format) and pass it with `-HoldExtra`
on a `-DryRun`. The shared `hold.txt` stays as it is; the final release can then
fail only on work that was still being built (351.3).

Finished work often depends on files that an unfinished ask still holds, so a
`-HoldExtra` run can fail on those ties. `-DryRun -WholeTree` ignores `hold.txt`
and checks the whole tree as one commit would ship it. A real release refuses
`-WholeTree` (351).

## Many sessions: board, ready check, stop, resume (ask 352)

Several Claude sessions build on this tree at once. Four tools keep them in step.
The slash commands work in any session in this folder.

| Need | Command | What happens |
|---|---|---|
| Who is doing what, and when it ends | `/board` (`Show-Board.ps1 [-Detail]`) | Open work only (487.1): each ask building, built or stopped, then blocked or held ones under Waiting, with its objective (the card's title, else its first item's title from the tracker, else its run header), what is pending (open items from the tracker and archive, and the card's next step), its ETA as a time (overdue once passed) and who has it; a waiting card whose items are all Done is left out. Finished cards are one count line. Telegram's `/board` shows the same, wrapped for a phone (`-Width 42`). `-Detail` keeps the full table: one row per card with items, state, ETA, last active, **STALE** (the card has not changed for 30 min while work is open) and **GONE** (no claude process runs for the session; those with open work are listed under the table). A session is live while a running `claude.exe` carries its id on its command line (VS Code starts a new process with `--resume=<id>` when it reloads) or still has the pid on its card (392.1) |
| Is my ask ready to ship? | `Invoke-ReadyCheck.ps1 -Ask <n>` | Checks the ask's files on a clean worktree at HEAD in `%TEMP%` (fixed folders `erp-ready-ask` and `erp-ready-head`, so Go's build cache hits from one check to the next, 425.3), so other sessions' half-done work cannot break or hide anything: tracker status, gofmt, build and vet, the tests in the touched test files, new migrations recorded in the test database, the guard tests (when one fails, it runs again on two databases migrated from empty, the ask's and plain HEAD's; only a guard failing on the ask's alone is this ask's, 351.8; plain HEAD's result is kept per commit in `board\cache\`, 425.1; HEAD's database is migrated from empty once per commit and copied, unless the ask adds or changes a migration or the runner, and a failure the copy blames on the ask runs again from empty, 425.2), layout, every file claimed in the code map (list `docs/brain/brain.map.json` among the files when the ask adds its claim), doclint, `node --check` (a module again as a `.mjs` copy, 378.3), hold lines. A file other asks also edit (`routes.go`, a guide) is not copied whole: save `git diff -U3 -- <file>` to `%TEMP%`, delete the other asks' `@@` blocks, and pass it with `-Patch`. Always `-U3`, never `-U0` (428.5): a context patch lands by its context and fails loudly when that is wrong, while a `-U0` insertion lands by a line number that still counts the deleted blocks (419's route line went into another loop). Where another ask's lines share your block, drop their `+` lines and make their `-` lines context. It waits while any Go job runs, and two never run at once; waiting checks take turns in the order they started (a ticket each in `board\queue\`, 423.4), and the wait line says how many are ahead. A check that gives up waiting (exit 3) and is run again within 60 min keeps its place in line (425.4). Green marks the card **ready**; green but still listed in `hold.txt` marks it **verified**: remove the lines, then `-HoldOnly` (seconds). Report: `board\ready-<ask>.md` |
| Stop every other session | `/freeze <reason>` (`Set-Freeze.ps1 -Reason`) | Writes `freeze.txt` and messages every live session. Until it is lifted, the `board-guard.js` hook refuses every other session's edits and commands with the reason; reads, the board scripts and messages still work. Each session writes its next step on its card and ends its turn. Only the session that raised it, or the owner with `/unfreeze`, lifts it. A stop whose session has ended stops counting by itself |
| Carry on | `/unfreeze` | Lifts the stop, reopens ended sessions as `/resume-all` does, and tells each live session "GO": read your card and carry on |
| After a usage limit | `/resume-all` (`Show-Board.ps1 -Resume [-DryRun] [-Skip <names>]`) | Reopens every ended session whose card is building, built or stopped as a tab of one Windows Terminal window, `erp`, each told "continue: <next step from its card>" (`claude.exe --resume <id> --permission-mode auto`, the copy VS Code runs). Then tells every live `erp-` session to read its own card (`Set-Card.ps1 -Show`) and carry on if work is open: ListAgents names change when a session restarts, so a message is never matched to a card by name. Do not open a reopened session in VS Code while its tab runs. The first tab opens alone, and the rest follow once its transcript shows it took its prompt; if it stops on one of the claude CLI's once-per-machine questions (text style, Chrome browser tools), the script names the tab: answer it there and run again. At the end it lists any tab still waiting. The tabs start without the calling session's `CLAUDE*` and `VSCODE_*` variables: run from a Claude session, a reopened session would otherwise keep no transcript and never show on the board. A tab closes itself once its session is done: about 2 minutes after its card says ready, verified or idle and its turn has ended (434.1). A blocked session, or one that ends by itself with work open, keeps its tab |

Each session keeps its card current: `Set-Card.ps1 -Name <session> -Ask <n> -Title "<objective in a few words>" -Items ... -Files ... -State building -Eta 1h -Next "<next step>"` when it starts, when its state changes, and before it ends a turn. Give the ETA as a time (`13:30`, `1h`, `45m`), or as words saying what it waits on. States: building, built, verified, ready, held, blocked, stopped, idle. Changing the ask clears the old items, files and ready check. A session that hands its ask to another sets its card to idle, so `/resume-all` does not reopen it. `Set-Card.ps1 -Show` prints the card without changing it.

The same heavy-job turn covers the code-map redraw (`docs/brain/update-brain.ps1`), the doc regeneration (`docs/update-docs.ps1`) and Guide runs (468.5, owner: "why it is reheating so much"). Run as usual, each waits like a ready check, holds `heavy.lock` with an end time (60 min, Guide 120) so a stalled run cannot hold the line, and then runs; a Guide run the owner watches (`-Headed`, `-Recording`) goes ahead of the line. Started by a turn holder (the release, a ready check, or another of these), it runs at once: taking the lock sets `ERP_HEAVY_HOLDER` for the holder's children. CI never waits. A bare `graphify update .` and the SOP video recorder do not wait yet.

The Release click takes the stop itself for about a minute, while it reads the ship list and copies the snapshot (G0b); a session that tries to edit then is told to retry in a minute. A `-DryRun` commits nothing, so it never takes this stop (owner, 2026-11-29: "Donot ask anyone to stop building").

The hook is the first `PreToolUse` entry in `.claude/settings.json`: a file test in bash, so it costs nothing while no stop is on; it starts `node` only when `freeze.txt` exists, and lets everything through on any error of its own.

The ready check also runs, after the touched tests: **readers** (428.10), every test in another `_test.go` that names one of the ask's files by its file name (the tests whose own body names it, or every test of a file that names it in a helper or a list), so a test that reads a changed screen, script, register or doc as source runs before Done, not first at G10; and **secrets** (428.8), only with `-InTree` or `-SkipGuards`: the secret guard (`TestNoUnreviewedCommittedSecret`) over HEAD's files plus this ask's, through a scratch copy of git's index, never another session's untracked files. Without those switches the guard step already sees the ask's new files, staged in the worktree's own index.

## Phone notices (item 334.1)

Release and Deploy send one Telegram message to your phone when they finish, when
they stop (with the gate and the reason), and when Deploy waits for you to type YES.
This works whoever starts the click. Release with `-Wait` sends its message after the
GitHub run, so a failed run on GitHub reaches the phone too. `Deploy -Check` sends nothing.

One-time setup on this laptop:

1. In Telegram, open **@BotFather**, send `/newbot`, answer its two questions and copy the token.
2. Send your new bot any message.
3. Run `pwsh release\scripts\Set-PhoneNotice.ps1` and paste the token. It finds your chat,
   saves both in `.local\phone-notice.json` (git-ignored, so never in the repo) and sends a
   test message. Not Windows user variables: the Store build of pwsh keeps those in its own
   copy of the registry, where a click started any other way never sees them.

`Set-PhoneNotice.ps1 -Test` sends a test message; `-Off` stops the notices. With nothing set
up, the clicks send nothing. A message that cannot be sent is one line in the click's
output and never stops a release or a deploy.

## Telegram desk: work from the phone (ask 442)

Text the same bot from your phone and a Claude session on this laptop works on it. The
answer comes back in the chat. The desk is `release\scripts\Watch-Telegram.ps1`. It runs
hidden from a logon task and obeys only your private chat with the bot.

| You send | What happens |
|---|---|
| Any message; photos and files too | A new session (thread `t1`, `t2`, ...) works on it in one hidden `claude -p` turn and replies. Photos and files go to `%TEMP%\erp-telegram\` and their paths go into the message |
| A reply to any of the desk's messages | That session carries on. After a usage limit, reply `continue` |
| `/board` | The board, short enough for a phone |
| `/resume` | What `/resume-all` does, through a short relay turn |
| `/stop <why>` | The stop switch (as `/freeze`). It holds until `/go` or until the desk ends |
| `/go` | Lifts the stop and runs `/unfreeze`. A release's snapshot stop is left alone |
| `/to <session> <text>` | A session that has ended carries on here with the text. A live one gets it by SendMessage through a relay turn and answers with `Watch-Telegram.ps1 -Reply "<answer>"` |
| `/cancel` (as a reply) | Stops that turn |

The desk also sends one line when a card turns ready, verified, blocked or stopped (a
reply to it reaches that session, as `/to` does), and one when a session hits the usage
limit, with the reset time. The script has no AI in it, so it still runs at the limit.
At most two turns run at once and the rest wait (`-MaxTurns`); nothing starts while a stop
is on. Each turn follows CLAUDE.md like any session; it cannot open a question dialog, so
it ends with the question and the owner's reply answers it.

| Command | Does |
|---|---|
| `Watch-Telegram.ps1 -Install` / `-Uninstall` | Starts at every logon (task "ERP Telegram desk"), and now / stops it and removes the task |
| `Watch-Telegram.ps1 -Status` | Running or not, turns, the last log lines |
| `Watch-Telegram.ps1 -Try "<text>"` | Hands the running desk one message as if sent from the phone |
| `Watch-Telegram.ps1` | Runs the desk in this window (Ctrl+C stops it) |

Its own files are in `.local\telegram-desk\` (git-ignored): `state.json` (which message
belongs to which session), `desk.log` and `turns\` (each turn's prompt, answer and errors).
A turn starts in the `c:\` folder through `cmd`, not `Start-Process`, which changes the
folder to `C:\` and loses the folder trust. A turn outlives a desk restart: the next desk
picks up its answer. Only one program may read the bot's messages: run `-Uninstall` before
`Set-PhoneNotice.ps1` sets up a new bot, then `-Install` again.

## Where the tests run (item 177)

With `config.json` `"testsOn": "github"` (the default since 2026-11-14), the click
runs the quick gates, commits, and pushes the release commit to `candidate/<version>`,
not to main. Before the push it runs the guard tests on the laptop (335.1).
`.github/workflows/release.yml` then builds, vets and migrates an empty
database on GitHub's machines and runs every test of that exact commit. Its first job
runs the guard tests (`guard-tests.txt`: tests that read the code and registers, in
seconds) and cancels the whole run when one fails (177.7). Then engines and
internal/server in 16 shards split by last run's times (`test-times.json`, the same
split as the laptop's G10), the other packages in one job. A failed test is rerun
alone twice; a pass then counts as flaky. Beside the tests, each run of each
browser-budget profile (`perf-budget.cjs --profiles <one> --part <i>/3 --no-server`)
and the seven journeys (`journeylab journey`) run in their own jobs, each on its own
fresh candidate server, side by side (335.3: one after another they took ~45 minutes;
365.7: one job per run takes ~5 minutes, a profile's three runs in one job took ~11).
The evidence job joins the parts (`perf-budget.cjs --merge`: each profile's runs put
back together, one server probe over every URL they called, the ratchet and the gate
record; a profile missing a run is not recorded), takes the journeys' record, and judges both with
`releasegate judge` by `release/gate-policy.json` (47.9.4, 47.17.2): a kind warns until
its first pass, then a miss fails the job. Only when every job passes does it
fast-forward main to the commit. Deploy waits for that run (D0f), so it can only ship
a commit GitHub passed. `trial/<name>` branches run the same checks without moving main.

Do not push main yourself while a candidate run is open: the promotion would find main
moved and stop, and the release has to be cut again. `-LocalTests` (or `"testsOn":
"local"`) runs everything on the laptop as before and pushes main directly.

## The release gates, and what taught each one

A release problem these did not catch is a missing gate: add it to
`scripts\Invoke-Release.ps1` and a row here in the same session.

| Gate | Checks or does | Learned from |
|---|---|---|
| G0a Lock | one release at a time: `reports\release.lock` (pid + start time) taken atomically, freed on every exit; a lock whose process is gone is taken over | 2026-10-26: two queued runs went G0-G10 side by side and each stopped at G11 on the other's `index.lock` |
| G0a Stay awake | the Release and Deploy clicks ask Windows not to sleep while they run (`Set-StayAwake` in `ReleaseCommon.ps1`; the screen may still turn off) | 489.4 (2026-12-08): the laptop slept for idleness at 06:45 in the middle of release 489's G10 and woke at 08:25; Go's 60-minute test timer counted the time asleep and killed a passing internal/server part |
| G0 Preflight | on main, nothing staged, not behind origin, Postgres up | 2026-10-18/19: sessions still writing files during a release |
| G0 Handover budget | `docs/ai_handover.md` (unless held) has at most 150 lines, as doclint's handover-budget rule wants; **stops** before the quiet wait and names the fix (move released §6 entries, word for word, to the newest dated file under `docs/archive/handovers/`); counted again on the snapshot right after it is copied | 351.7 (2026-11-30): the 09:31 click stopped at G7 doclint, 4 minutes in, on a 151-line handover page; 2026-12-08 01:41: an entry written during the quiet wait took the page over after G0 counted it |
| G0 Quiet tree | **waits** until no file that ships (held paths, deletions and the records every session writes - tracker, its archive, ledger, handover - skipped) changed in the last `quietMinutes` (config 10, `-QuietMinutes`), printing the newest busy files every 2 min. After one such window, what is still being written is **held for this run**, a whole ask at a time: every file of the board card that names a busy file (a file on no card alone). The report and the phone name each held ask and any held file another card also changes; `hold.txt` is not touched, so the next release looks again. A dry run does not wait. Runs before G0b, so no session is held while it waits | 351.5 (2026-11-30): the click stopped at 09:26 on two tracker/handover status lines written a minute before; 428.4 (0.35.0, 2026-12-02): ask 427 was written from 18:02 to 18:20, so the wait ran to its 30-min cap and the release never started |
| G0 GitHub runner load | with tests on GitHub: `ReleaseCommon.ps1` loads in a child `pwsh` with `TEMP`/`TMP`/`USERPROFILE` removed, as on the Linux runner; **stops** if it fails | 204.1 (2026-11-15): 0.25.0's GitHub run died on `Join-Path $env:TEMP` in `ReleaseCommon.ps1` before any test ran; the push had already happened |
| G0 GitHub promote | with tests on GitHub: `release.yml`'s promote job must not `git push` main from a depth-1 checkout (it moves main through the API, `force=false`), and must need the `evidence` job; **stops** if either fails | 204.1 (2026-11-15): 0.25.0 passed every test on GitHub, then "Move main" failed with "fetch first"; trial runs never reach promote. 47.9.4/47.17.2 (ask 241): G10b defers browser budgets and journeys to the evidence job |
| G0c Heavy-job turn | **waits** for the Go job or ready check that is running, then holds `release\board\heavy.lock` until the release ends, so no ready check compiles alongside it; a real release goes ahead of the checks queued in `board\queue\` (its ticket, `00000000000000000-<pid>.json`, sorts before every other, so a queued check sees it waiting), a dry run takes its turn; **stops** after 180 min. The wait is `Wait-BoardHeavyTurn` in `BoardCommon.ps1`, shared with the ready check | 423.5 (2026-12-02): with about 10 ready checks queued for an 18:00 release, the release took only its own lock and would have built and tested beside them; 489.2 (2026-12-08): the release left no ticket, so when the running check ended, ask 487's and then 488's queued checks each took the turn first and the release waited 20 min |
| G0b Snapshot stop | `release\freeze.txt` (kind `snapshot`, this run's pid) from just before the ship list is read until the snapshot is copied, about a minute: the `board-guard.js` hook makes every Claude session wait instead of editing; freed on every exit, and void by itself if the run dies. A stop someone else raised is left as it is. Skipped on `-DryRun` | ask 351/352 (2026-11-29): about 14 sessions were editing the tree while releases ran, and nothing stopped an edit landing in the middle of the snapshot |
| G0d Unpromoted candidate | **stops** when main is ahead of origin/main (a candidate GitHub failed or has not finished) and the run has neither `-SameSnapshot` nor `-HoldExtra`: a rerun from the tree would also ship everything sessions changed after that candidate's snapshot. Ship only the fix: `-SameSnapshot -Refresh <paths>` while `%TEMP%\erp_release` holds the snapshot, else `-HoldExtra` with a file of every other changed path. Skipped on `-DryRun` | 497.1 (0.41.0, 2026-12-10): candidate 52cd46b failed GitHub's phone-2G budget on 472.6's heal strip; by the fix's rerun the snapshot folder was gone and 77 files from other sessions' work sat in the tree, so the rerun used `-HoldExtra` |
| G1 Snapshot | waits (up to 10 min) for the last release's code map redraw, which works in the same folder; `%TEMP%\erp_release` worktree at HEAD + shipped files (always that folder: Go's build cache is keyed by it, so a new folder each run recompiled everything - 177.5); held paths left out; with anything held, the guides / KB / manuals manifests start from HEAD (G7 regenerates them), less any output the tree retired whose file the snapshot no longer has (428.1); `-SameSnapshot` reruns a stopped release on that run's worktree instead of the tree, with no quiet wait and no snapshot stop, and `-Refresh <paths>` takes the fix from the tree; G12 then syncs back only files not written since that snapshot (428.2), whose time and file hashes `%TEMP%\erp_release.snapshot.json` keeps across reruns, because each run rebuilds the folder | half-built report catalog nearly shipped (0.2.0); a manifest written with held work in the tree stopped G7 as "orphaned" (0.19.0, 2026-10-29); 0.35.0's 18:41 run stopped in G7 on release-notes-2/-3, which 366.2 had retired, after the waiting sessions had gone back to work (428.1, 428.2) |
| G2 Line endings | LF for text, never binaries, `i/mixed` manifests or `eol=crlf` files (one `git check-attr` per 200 paths, not one per file) | `git apply` writes CRLF; four PNGs nearly corrupted (0.3.0); 71 s of per-file git calls (177.5) |
| G3 gofmt | formats files whose HEAD copy was clean (one `gofmt -l` per 200 files; only the files it names are checked against HEAD) | 0.2.0 / 0.4.0 |
| G4 Cache versions | bumps `VIEW_MODULE_VERSION` + `app.js?v=` + `db.js?v=` (297.1), `styles.css?v=`, `print-agent.js?v=` (when index.html names it; since 234.5 it loads through `VIEW_MODULE_VERSION`), `theme-boot.js?v=`, `erp-typeahead.js?v=`; the store app's one stamp (every `?v=` in `public/store/` and its service worker's `store-app-vN`) when a store file or `sticker-engine.js` changed (297.1). Modules import each other with their own `?v=` (`new URL(import.meta.url).search`), and a test fails on an unstamped script | browsers kept old screens after a deploy (Stage 53.17); db.js and 16 static imports had no `?v=`, and the store app stayed at `?v=2` from 0.12.0, so a deploy needed a hard refresh (297.1); `qz-print.js` changed in 06547bb with no new `?v=` (Stage 137); `theme-boot.js` was bumped by hand in 234.2 (234.6) |
| G4b Release number | reads the live number, applies the feat→MINOR / docs→PATCH rule, writes `internal/server/VERSION`; Deploy ships that number. The rule is in `internal/releasever`, so `cmd/releasever` builds without engines | prod said 0.4.0 while VERSION and the manuals said 0.1.0 (2026-10-19); compiling engines for it took 130 s of every click (177.5) |
| G4c Budget | release budget: the cold core (incl. `view-pos.js`) judged right after G4, before the slow gates; the stripped Linux server binary (built as CI builds it, limit 48 MiB since 351.4) builds in the background at below-normal priority from G7's KB step - the last step that rewrites an embedded file - and is judged before G7's register. Any metric at 90% of its limit or more prints a budget warning (351.6) | 0.11.0 stopped at G8 at 5:52 for 983 bytes; 351.4/351.6 (2026-11-30): the binary went 8 KB over 40 MiB after about 30 asks with no warning; G4-final files make it exact this early. G4c never measured the binary, so CI was red on every push at the old 25 MiB limit while every release passed (177.4). The binary build cost the click 60 s in 0.27.0 (177.5) |
| G4d PrintBridge download | `public/downloads/printbridge-setup.exe` + `printbridge-version.txt` present, and the version equals `../PrintBridge` `BuildVersion` (in its working tree or its last commit: an uncommitted agent bump is held work, 249.1; so is one beside a download this release leaves as HEAD has it, 453: 0.3.3 shipped uncommitted, and erp-21's unfinished 0.3.4 then stopped a release that changed no download); from 0.3.0 also `printbridge-update.json`, whose version, file name, size and SHA-256 match the served exe and which carries a signature | the ERP serves the installer and offers updates from that file (Stage 137.4) - a stale one would be offered to every PC; installed agents replace themselves from the update file (203.3), so one that does not match the exe stops every PC updating |
| G4f Footprint ledger | records entry `release-<version>` in `docs/qa/epic-ledger.json` (`cmd/epicledger record` with the G4c budget report), inside G7 after the binary is judged and before the register, which records the ledger's hash. Warn-only: a failure prints WARNING and the release goes on | 162.21: the ledger was only recorded by hand per epic, so releases left no point to compare |
| G4e Compliance reviews | no row of `docs/security/compliance-control-matrix.json` is past its `review_by` date (`go test` with `ERP_COMPLIANCE_REVIEW_GATE=1` runs `TestComplianceMatrixReviewsAreNotOverdue`; an ordinary `go test` only logs OVERDUE). Fix: review the row with its owner, move `last_reviewed` and `review_by` | Stage 47.16.1a: an overdue review printed OVERDUE in every build and stopped nothing |
| G5 Catalog spec | regenerates `report_catalog_spec_generated.go` if stale; with tests on GitHub, only when the release changes its inputs (`docs/specs/reports/`, `cmd/gencatalog/`) - the GitHub run checks it every time (`gencatalog -check`) | 75.3; the regenerate compiled all of engines on every click (177.5) |
| G6 Attack surface | `surfacescan` from the release set | manifest listed held files (0.2.0) |
| G6b Security impact | `securityimpact`: last release's manifest vs the new one into the report - routes and their sign-in level, jobs, flags, outbound calls, dependencies; high-risk lines first. **Stops** while a high-risk line has no reason in `release/security-ack.txt` (git-ignored; one line each: the change as printed after `!`, then `\|` and the reason); the reasons go into the report. A **dry run does not stop here**: it writes the lines still waiting for a reason to `reports\security-ack-needed-<time>.txt`, sends them to the phone and goes on to the end, so the owner answers before the cut-off with every later gate already checked; it ends "passed every gate but G6" | Stage 49.17.1: nobody saw what a release added to the surface; a high-risk change needed the owner's written reason (49.17.1, ask 187); 428.3 (0.35.0): the 11:31 dry run stopped here, so G7's retired pages were found only at the 18:24 release |
| Dry-run record | a dry run that ends or stops writes `reports\last-dryrun.json` (when, how it ended, each shipped file's hash at G1); a release's G1 notes whether the last dry run passed on this same set, or how many files differ | 428.3 (0.35.0): the rehearsal never reached the end on the set that shipped |
| Dry run goes past document stops | a dry run notes G0's handover budget and G7's doclint findings and runs on through the build and tests; at the end it stops (exit 1) and lists them all. A release still stops at once | 440.1 (0.36.0): two dry runs stopped at G0 then G7 on documents and never reached G8/G10 |
| Commit names held asks as held | G11: a new ledger section whose ask G0 held at the cut-off is listed last in the commit message, marked "held at the cut-off: ships in the next release" | 450.3 (0.38.0): the message named asks 446-448 as shipped; their files were held because another session was still writing `app.js` |
| G6c Idempotency audit | regenerates `docs/security/idempotency-audit.md` from the release set (`ERP_WRITE_IDEMPOTENCY_AUDIT=1`, `TestStage4947IdempotencyAuditIsCurrent`; reads source only). **Stops** only if it cannot | Ask 327: a route added without regenerating the audit stopped the first GitHub run of 0.30.0 (ask 289) and of 0.32.0 in the guard tests |
| G7 Docs | KB, checklist module map (counts refreshed; same skeleton in tracker and archive, no open item archived), brain (every file filed in a region - new files beside a sibling - and the map drawn from the last release's code graph; the graph is rebuilt after the push, G13b), register, and doclint clean as ci.yml runs it (`-strict`): every finding stops the click except the unregistered / missing ones the register write settles - a page past its review date, the handover over 150 lines, a broken link | unclaimed file broke the brain (0.4.0); tracker rearranged by module (2026-11-10); rebuilding the code graph took 3-8 min of every click (177.5); 0.28.0 stopped only on broken links and shipped 12 KB reviews past due and an over-budget handover, so main's ci.yml stayed red (264.3) |
| G8 Static | with tests on GitHub: `go vet` on every package with a changed `.go` file (365.1), the whole build and vet in the GitHub run; otherwise build, vet and the two test programs compiled side by side; `node --check` on **every** script in `public/`, not only the changed ones (285.2), and a script with `import`/`export` again as a `.mjs` copy (378.3); `node --test` on `public/*.test.mjs` (251.1) | `view-pos.js` counts in the cold core (0.4.0); 0.24.0 shipped a string broken across lines in `view-attribute-library.js` and no later release touched the file, so the Attribute Library stayed broken through 0.29.0 (285.1, 285.2); Node 26 passes `node --check` on a broken `.js` that holds `import`/`export`, so 368.1's `'...category's length'` broke every Records screen yet passed both this gate and the ready check (378.3) |
| G8 SVG image CSS | in `public/*.js`, a file that builds an `image/svg+xml` must not put CSS into a `<style>` raw: it goes through `svgStyle()` in `print-pdf.js`, which escapes `<` and `&` for XML (this check also confirms that escape is still there) | 0.25.0 put "<style>" in a `trade-docs.css` comment: the bill image would not decode and every silent PrintBridge print of a till bill or trade document failed until the 221.1 fix |
| G9 Data scan | data statements in new migrations, `-migrate` backfills, new background jobs, and **sweep deletes** - a background sweep that starts deleting a table it never touched, or deletes differently (also listed at Deploy D1, which then waits for YES) | cost centers, attributes, reason codes, stock defaults; 0.18.0: the retention sweep gained three tables with no migration to show for it |
| G9b Deploy scripts | a changed `deploy/*.sh` / `*.service` is named in the report, with whether `deploy/deploy.ps1` ships it (it ships a fixed list) | 0.15.0 changed `restore_drill.sh`; the server kept the August copy |
| G9c Cleanup settings ship Off | a setting the release adds whose key names a retention, cleanup, purge or expiry must default to `0` / empty, so a deploy never starts deleting client data; a reviewed exception marks its Key line `// G9c-ok: <why>` | 0.20.0 added `platform.import_file_retention_days` at 30: the hourly sweep deleted old import files and failed rows on app and minn until 0.21.0 set it to 0 |
| G10 Fresh DB | with tests on GitHub: only the split's times are refreshed from the last GitHub run (its `shard-*` artifacts) into `test-times.json`; the GitHub run does the rest. With `-LocalTests`: migrate from empty; then the **whole** suite every release, side by side: each job on its own copy of that database (engines in 3 groups balanced by last run's times, server, small packages); tests, examples and fuzz seeds as `go test` runs them; every test must report a result (none dropped by the split); failures rerun twice (pass = flaky), more than 3 flaky stops the release | from-zero failures; clock-skew flake (0.2.0); one package at a time took ~15 min (109.9); a split that skipped 2 examples (109.10) |
| G10 Guards first | the tests in `guard-tests.txt` (security-cost review, worker owners, report catalog spec, route capabilities, bypass, safe-override and egress lists, error catalog, personal-data register, server-clock days, idempotency audit, type scale, SQL splices, API access classes, data-reset table classes, doctype scopes, job handlers that watch their context, control bytes in `public/` files) run before the long tests, through `Invoke-GuardTests.ps1`: with tests on GitHub, first on this laptop before the push on an empty database migrated like GitHub's (about 5 min; a failure **stops** the release with nothing pushed), then again as GitHub's first job, which cancels the run when one fails; with `-LocalTests` at the start of G10 on their own database copy. A listed test that no longer runs is a failure, so a rename cannot drop a guard | ask 174 lost about 40 min to nine such failures found at the end of the suite (177.7); 0.28.0's first run found a server-clock day in shard 11 (ask 240); 0.30.0's first run found a stale idempotency audit and off-scale font sizes after 40 min (ask 289); 0.32.0 needed three GitHub rounds (about 90 min lost): an unreviewed SQL splice, then a silent default client, each found only after the push, because GitHub stops at the first failure (ask 333, 335.1); 0.33.0's first run failed in seven shards on four registers the list did not hold yet (an API access class, nine data-reset tables, a doctype scope, a job handler that ignored its context), so those four tests joined it (ask 335); 0.35.0 to 0.38.0 shipped `public/app.js` with three backspace bytes where a regex meant `\b`, which `node --check` and the browser accept, so every list repeated its Design, Combination or Barcode column under the item name (ask 453, `TestNoShippedFileHoldsAControlByte`) |
| G10 Changed tests | with tests on GitHub, in the same pass as the guards: every `Test` in a changed `_test.go` file and every test in `release/board/github-failures.txt` (the tests GitHub failed last, written by D0f) runs on the empty database migrated like GitHub's; a failure is run again alone, as GitHub's shards do, and **stops** the release only if it fails again; a failed test's own lines are printed, not the package's last 60 lines | ask 365 (2026-11-30, "make sure nothing fails in github becasue taking 40 min"): a GitHub round takes about 17 min and a failure costs a second one; 0.34.0 carried 244 changed tests (136 took 43 s on GitHub); that day the guard log showed only a worker list, not the failing field |
| G10 Other packages and fast tests | with tests on GitHub, before the guards: `go test -p 1` on every package with tests outside `engines` and `internal/server` (GitHub's "Build, vet, other packages" job, about 20 s of tests); then, in the guards' pass, every `engines` and `internal/server` test GitHub last timed at 0.5 s or less (`test-times.json`, about 1,700 tests, about 100 s on GitHub), in parts so each `-run` stays under the Windows command line, each part allowed 60 minutes; a failure **stops** the release with nothing pushed | 365.6 (2026-11-30): 0.34.0's first GitHub round failed six tests after a 25-minute click: `cmd/gendocs` (only GitHub ran that package) and five fast engines/server tests that read the registers, guides or seeded rules, broken by edits elsewhere (4937, 373, 139 at 0.5 s or less; loyalty and the setup workbook, about 1 s, still only on GitHub). 489.3 (2026-12-08): ask 480's module rename touched nearly every test file, so 2,693 tests counted as changed and one engines part ran past its 20-minute limit; the run panicked and the rest of that part never ran. 489.5 (2026-12-08): a test file whose only changed lines are imports no longer counts as changed (G8 compiles it); that rename had made G10 run almost the whole suite here, over an hour |
| G10a Browser smoke | not run with tests on GitHub (it needs this laptop's Guide, Edge and dev data); with `-LocalTests`: Guide (`config.json` "guide", outside the repo) runs its `smoke` suite on the snapshot: admin and cashier1 signed in, the POS screen, one sale end to end (PO, GRN, sale, same-day return, numbers read back), the Sales Register showing that bill, then a second till sale whose Print Receipt must send a job to the stub printer and whose Reprint must find the bill (221.1); migrations also run over a copy of the dev data (`wholeops_erp_smoke`, cloned once). Stops on an uncaught browser error, a failed request or 5xx, a step that could not be done, a PANIC row, a migrate or server-start failure, or a file the run wrote into the snapshot; number mismatches and other server error rows are warnings; skipped with a note without Guide, Node, Playwright or Edge (158.4) | a release can pass every test and still not open or sell in the browser |
| G10b Release-candidate | `cmd/releasegate`: one evidence record per candidate in `reports\` (base commit + tree, migrations with checksums, SBOM, config contract, surface diff, the G8/G10 results, `govulncheck`, exceptions, run evidence), JSON + Markdown. Evidence is written by `journeylab journey -record-gate .`, `node docs/qa/perf-budget.cjs --record-gate .`, `deploy/restore_drill.sh` (ingested at D5) or `releasegate record`. **Blocks** on: a malformed commit/tree, a migration without a checksum, no SBOM or licence, a build/vet/test not passed, an open P0, a P1 without a release-key signature, any expired exception, a missing `release/exceptions.json`. **Warns and records** (switch to block in `release/gate-policy.json`): missing, stale, failed or other-commit run evidence (backup/restore, outbox, rollback, browser budgets, journeys, race, dynamic), `govulncheck` findings or not run, high-risk surface changes. With tests on GitHub, browser budgets and journeys are recorded as deferred (`-github-kinds`): `release.yml`'s evidence job makes them on the candidate and promote needs it. [Rules, signing a P1, recording evidence](../docs/operations/release-candidate-gate.md) | Stage 47.17.3 / 49.17.2: SBOM and exceptions existed nowhere in the release; first `govulncheck` run found 13 Go standard-library findings nobody had seen. 47.9.4/47.17.2 (ask 241): 0.27.0's record showed browser budgets and journeys as no evidence |
| G11 Commit | only if HEAD and the index are unchanged; tree must equal the tested tree. A file edited after the snapshot ships as tested and its newer edit stays in the tree for the next release (G12 never overwrites it; Deploy builds from the commit) | other sessions committing mid-release; 351.9 (2026-11-30): three edits after the snapshot stopped a 30-minute click here |
| G12 Sync | committed versions of regenerated files back into the shared tree where untouched | reverse diffs left behind after 0.4.0 |
| G12b Cache lines | a cache-version bump (G4) in a file the tree keeps its own copy of - held, or edited since the snapshot - is carried into that copy, that line only | 0.17.0 bumped `VIEW_MODULE_VERSION` to 66 in a held `app.js`; the working copy stayed at 65 (erp-d1 found it) |
| G13 Push | with tests on GitHub: `git push` of the release commit to `candidate/<version>` (a refused push is tried three times, 30 s apart: GitHub once answered "Internal Server Error", 265.8), the run's link in the report, and with `-Wait` `gh run watch` until it passes and main moves; with `-LocalTests`: `git push origin main` | Deploy refuses anything not on origin; 0.24.0 took 52 min on the laptop, 35 of them the tests (177) |
| G13b Code map redraw (after the click) | `Invoke-BrainRedraw.ps1` starts in the background at below-normal priority with 2 workers: rebuilds the code graph in the release worktree (`graphify_update.py`, which caches graphify's path lookups: 466 s to 130 s, same graph), redraws `docs/brain`, puts the three outputs and `status.json` in `%TEMP%\erp_release_brain`, keeps the graph for the next G7 and removes the worktree. A failure is a note at D6, never a stop | 177.5: the graph rebuild was the slowest part of the click |
| D0a Records after the release (Deploy) | when `origin/main` is ahead of the last passed Release run only by commits to `docs/micro_checklist.md`, `docs/project_ledger.md`, `docs/ai_handover.md` the code map D6 brings in (`docs/brain/brain-map.md`, `docs/brain/brain.html`, `docs/generated/brain-manifest.json`; the server never reads them) and the generated docs the records commit carries (every output in the Content manifests `docs/generated/{governance,guides,kb,manuals}-manifest.json`, 232.1; the release commit ships its own copy), Deploy ships the release commit itself; a commit touching any other file still stops the deploy | 0.23.0: the records were committed while the deploy waited for the owner, and Deploy refused the released build |
| D0f GitHub run (Deploy) | when the last release's tests run on GitHub and its commit is not on `origin/main` yet, Deploy finds that `release.yml` run and watches it job by job (365.3): a failed job's log names its failed tests at once (phone notice on the first), they go into `release/board/github-failures.txt` for the next click's G10, and once every guard, build and test job has finished a failure **stops** without waiting for the browser budgets; it stops if the run failed, ran past 90 min or main did not move, and fetches again; `-Check` only reports a run still going. Local commits of only the working records (D0a's list) no longer stop it | 177.3: with the tests on GitHub, main moves only after the run, so Deploy has to wait for it; 365.3 (2026-11-30): `gh run watch` stopped with no reason, and the failed tests were found by reading each shard's log by hand; 489.6 (2026-12-08): `gh run list --commit` and `--branch` listed nothing for 0.40.0's queued run, so Deploy said GitHub had no run of it; it now also matches the commit among the workflow's last 10 runs |
| D1 Keys (Deploy) | every secret key the build reads (JWT_SECRET, AUDIT_ARCHIVE_KEY and each `loadVersionedKeyring` name in engines/) is set in `/etc/erp/erp.env` (names only are read) or already has its key file on the server; otherwise the deploy stops; a key held only in a file is named with "add NAME_1, never plain NAME" | 0.13.0: no STORED_VALUE_KEY, so the server generated one and sealed the gift cards with a key outside every backup (135.14); 489.9 (2026-12-08): the key folder was asked for with a shell `$d` inside a PowerShell "..." string, PowerShell emptied it, and -Check called two keys missing that were on the server |
| D1b Alerts (Deploy) | `OPS_ALERT_WEBHOOK_URL` is set in `/etc/erp/erp.env` (name only). A warning, not a stop: unset, panics, failed or stale backups and error bursts reach only the server log (158.2) | production ran without alerts and nobody checked |
| D0b Security floor (Deploy) | `release/security-floor.txt` is the oldest release with no known, fixed vulnerability (raise it in the release that fixes one; `TestSecurityFloorIsWellFormed` keeps it parseable and never above `VERSION`). The report says when production starts below it, and when a rolled-back deploy leaves it below - with the containment to use (Activity Log → Security) until a fixed build is live | Stage 49.17.6: an automatic rollback after a failed security-fix deploy would put the vulnerable build back with nothing said |
| D0d Upgrade channel (Deploy) | reads `UPGRADE_CHANNEL` from the host env file (that one line only) and the build's `release/channel.txt` (`stable` by default, `candidate` for an early build); `cmd/upgradegate` decides: `hold` takes nothing, a `stable` host takes no candidate build, no value counts as stable, an unknown value stops. `-Yes` does not override it; change the host channel by hand | 162.8: the channel was recorded at install but nothing read it |
| D0e Release-candidate record (Deploy) | runs `releasegate verify` on the commit Deploy ships (base = its parent, tree = its tree) against the `release/reports
elease-candidate-<tree>.json` Release wrote. Stops, before the backup and before anything on the server changes, when the record is missing, is for another base or tree, or its verdict is fail (the blocking checks are printed). `-Check` only says it would stop. [Gate doc](../docs/operations/release-candidate-gate.md) | Stage 47.17.3 / 49.17.2: the record was written but nothing downstream read it |
| D4a Deep cleanup stamp (Deploy) | after D4, one line: when the 10-day deep cleanup last ran on the server (`/var/lib/erp-cleanup/deep.last`) and how many days ago; over 11 days is marked **overdue** (check the 04:15 cron and `/var/log/erp-cleanup.log`), and a server where it has never run says so. A note, never a stop | 109.12: every deploy reinstalled the cron, but nothing reported whether a deep pass ever ran |
| D4b Certificate expiry (Deploy) | after D4, one line per host: days until its TLS certificate expires and its issuer, read the way a browser reads it; under 21 days (Caddy renews at 30) or a name/chain problem is marked bold. A note, never a stop | 49.6.3: nothing watched certificate renewal until the ops alert webhook (20.2) is set |
| D5 restore-drill record (Deploy) | after the post-deploy checks, reads `$APP/backups/restore-drill-evidence.json` (written by every `restore_drill.sh` run, pass or fail) and records it as `release/evidence/backup_restore.json` for the deployed commit; the next Release ships it. Never blocks the deploy; says so when the server has no record. `releasegate` writes under a `%TEMP%` root seeded with the current record, and PowerShell copies the result in. `releasegate record` expands a short commit to the full hash with git and refuses one git cannot expand. | Stage 49.17.2: the drill ran on the server and left no record the gate could read. Ask 289 (0.30.0): Controlled Folder Access stopped `releasegate` creating `release\evidence` under Documents, so the record was never ingested. Ask 327 (0.32.0): the drill names the build by its short `ERP_COMMIT`, the record kept it, and G10b blocked the next release with "no commit recorded" |
| D6 Code map (Deploy) | when the G13b redraw is of the deployed commit, waits for it (up to 10 min) and copies its three files into the shared tree where they are unchanged since HEAD, to commit with the working records; a failed or missing redraw is a note | 177.5: the exact map is drawn after the click |
| D0c / D3 Release signature (Deploy) | `deploy.ps1` signs the linux binary with the release key - `%USERPROFILE%\.erp-release\signing.key` (or `ERP_RELEASE_SIGNING_KEY`), never in the repo; the first deploy without one creates it and writes `release/signing.pub` into the main tree for the next Release to ship - and checks the signature against the committed `release/signing.pub` before shipping. On the server `remote_deploy.sh` checks it with the server's openssl against `/etc/erp/release-signing.pub` before the new binary first runs (migrate): no signature, a changed binary or another key → `DEPLOY-REFUSED`, nothing run or swapped, the binary kept as `erp-server.failed-unsigned-*`. The first signed deploy pins the key it brings. D0c stops early on a missing key (with `release/signing.pub` committed) or a server openssl older than 3 | Stage 49.10.6b.3: any binary that reached the server would have been migrated with and run - nothing proved the release machine built it |

Deploy (`scripts\Invoke-Deploy.ps1`) refuses a commit that is not on origin or
that Release did not pass, and only ever deploys the number Release wrote.

## The records commit

After a release, the session commits the three working records (and D6s code map).
The release notes, the Knowledge Center and the backlog map are made from the ledger
and the tracker, so stage the records first, then run
`pwsh release\scripts\Update-RecordsDocs.ps1`: it regenerates the Content docs in a
worktree of HEAD plus the staged records and stages the outputs that changed. Without
them ci.ymls *Generated documentation* check fails on main until the next release
(232.1). Deploys D0a treats those outputs like the records.

## Server cleanup

`deploy/server_cleanup.sh` keeps the newest 3 rollback copies, deletes failed
builds older than 7 days, control-character file names and stale `*.new`, runs
`apt-get clean`, holds the journal at 100 MB, trims the failed-login log and keeps
snapd out. It alerts through `OPS_ALERT_WEBHOOK_URL` above 80% disk and logs one
line a run to `/var/log/erp-cleanup.log`. It never touches backups, the live or
previous build, `db/` or PostgreSQL. Over 70% disk it keeps 2 rollback copies.
SSH bots are blocked by sshguard (installed 2026-10-19; SSH is key-only).

**Every 10 days (Stage 109.12)** the 04:15 cron line runs `server_cleanup.sh
--deep --if-due`: it asks daily and runs once the last deep pass is 10 days old
(`/var/lib/erp-cleanup/deep.last`; `Cleanup.cmd -Deep` runs one now and restarts
the count). On top of the nightly steps it removes packages nothing needs any
more (old kernels; `apt-get autoremove --purge`), temp files untouched for 10
days (not systemd's private ones), crash dumps over 10 days old and rotated
system logs over 180 days old - never younger, CERT-In keeps 180 days. Then it
measures backups, the ERP folder, PostgreSQL, logs, caches, temp, `/root`,
`/home`, `/boot` and `/usr` against the last deep pass
(`/var/lib/erp-cleanup/sizes.tsv`), says which grew most and in how many days
the disk is full at that rate, and alerts under 30 days. Its log line ends
`deep grew=<area>:+<n>MB full_in=<n>d` (`deep=baseline` the first time).
