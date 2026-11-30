// release/scripts/board-guard.js - the stop guard (items 352.3 and 352.5).
// A PreToolUse hook in .claude/settings.json runs it before every Edit, Write,
// Bash and PowerShell call of every Claude session in this repo, but only while
// release/freeze.txt exists: the hook's own bash line checks for the file first, so
// with no stop on, node never starts (it takes about a second to start here).
// While the file holds a live stop, the call is refused for every session but the
// one that raised it. Reads, the board scripts and the session's own card stay open,
// so a stopped session can still look around and write its next step. A stop whose
// raiser's process has ended is void. Any error here lets the call through: a broken
// guard must never lock every session.
'use strict';
const fs = require('fs');
const path = require('path');

const repo = path.resolve(__dirname, '..', '..');
const boardDir = path.join(repo, 'release', 'board');  // a stopped session may still write its card here
const freezePath = path.join(repo, 'release', 'freeze.txt');

function alive(pid) {
  if (!pid) return false;
  try { process.kill(pid, 0); return true; } catch (e) { return e.code === 'EPERM'; }
}

function readFreeze() {
  let text;
  try { text = fs.readFileSync(freezePath, 'utf8'); } catch (e) { return null; }
  const f = {};
  for (const line of text.split(/\r?\n/)) {
    const m = /^\s*([a-z]+)\s*:\s*(.*)$/.exec(line.replace(/^﻿/, ''));
    if (m) f[m[1]] = m[2].trim();
  }
  if (f.pid && !alive(Number(f.pid))) return null;
  return f;
}

// Commands a stopped session may still run: they read, or they work the board.
const readVerbs = new Set(('cat head tail ls dir wc grep rg egrep fgrep sort uniq cut tr stat file which type pwd date echo printf du df tree ' +
  'get-process get-content get-childitem select-string test-path get-date get-item get-location measure-object select-object ' +
  'where-object sort-object format-table format-list out-string convertfrom-json get-filehash get-ciminstance get-nettcpconnection ' +
  'write-output write-host out-null select where ft fl group-object convertto-json get-command resolve-path split-path join-path ' +
  'gci gc sls gps cd set-location').split(' '));
const gitRead = new Set('status diff log show rev-parse ls-files blame grep describe shortlog cat-file merge-base'.split(' '));
const boardScript = /^(pwsh|pwsh\.exe|powershell|powershell\.exe)\s+(-\w+\s+)*-file\s+["']?(\.\/|\.\\)?release[\\/]scripts[\\/](show-board|set-card|set-freeze)\.ps1["']?(\s|$)/i;

function segmentReads(seg) {
  const s = seg.trim();
  if (!s) return true;
  if (boardScript.test(s)) return true;
  if (/^(\.\/|\.\\)?release[\\/]scripts[\\/](show-board|set-card)\.ps1(\s|$)/i.test(s)) return true;
  const words = s.split(/\s+/);
  let verb = words[0].replace(/^["']|["']$/g, '').toLowerCase();
  if (verb === 'git') {
    let i = 1;
    while (i < words.length && /^-/.test(words[i])) { i += words[i] === '-C' || words[i] === '-c' ? 2 : 1; }
    const sub = (words[i] || '').toLowerCase();
    if (sub === 'worktree' || sub === 'stash' || sub === 'remote') return (words[i + 1] || '').toLowerCase() === 'list' || words[i + 1] === '-v';
    if (sub === 'branch') return words.slice(i + 1).every(w => /^(-a|-r|-v|-vv|--list|--show-current)$/.test(w));
    return gitRead.has(sub);
  }
  if (verb === 'graphify') return /^(explain|query|path)$/i.test(words[1] || '');
  if (verb === 'sed') return words.includes('-n') && !words.some(w => /^-i/.test(w) || w === '--in-place');
  if (verb === 'find') return !words.some(w => /^-(exec|execdir|delete|ok|okdir|fprint)/.test(w));
  return readVerbs.has(verb);
}

function commandReads(cmd) {
  let c = String(cmd || '').replace(/\r?\n/g, ' ; ');
  // Redirections that throw output away are harmless; any other one writes a file.
  c = c.replace(/\s(\d|\*)?>&\d/g, ' ').replace(/\s(\d|\*)?>\s*(\/dev\/null|\$null|nul)(?=\s|$|;|\|)/gi, ' ');
  if (/>|`|\$\(|<\(/.test(c)) return false;
  return c.split(/\|\||&&|[;|&]/).every(segmentReads);
}

function underBoard(p) {
  if (!p) return false;
  const full = path.resolve(String(p));
  return full.toLowerCase().startsWith((boardDir + path.sep).toLowerCase());
}

function main() {
  let input = {};
  try { input = JSON.parse(fs.readFileSync(0, 'utf8') || '{}'); } catch (e) { return; }
  const sid = String(input.session_id || '');

  const f = readFreeze();
  if (!f || (f.session && f.session === sid)) return;

  const tool = String(input.tool_name || '');
  const ti = input.tool_input || {};
  let ok = false;
  if (tool === 'Bash' || tool === 'PowerShell') ok = commandReads(ti.command);
  else ok = underBoard(ti.file_path || ti.notebook_path);
  if (ok) return;

  const since = f.since ? new Date(f.since) : null;
  const at = since && !isNaN(since) ? since.toTimeString().slice(0, 5) : '?';
  const reason = f.kind === 'snapshot'
    ? `A release is copying its snapshot (since ${at}): ${f.reason}. Edits and commands wait about a minute. ` +
      'Read or plan meanwhile and try again in a minute. Do not lift it yourself.'
    : `STOP is on - raised by ${f.by} at ${at}: ${f.reason}. Every session but ${f.by} is refused edits and commands until it is lifted; ` +
      'Read, Grep, Glob and read-only git still work. Do this now: write your next step on your card - ' +
      'pwsh -NoProfile -File release/scripts/Set-Card.ps1 -State stopped -Next "<your next step>" - then end your turn. ' +
      'Do not retry and do not lift the stop yourself; a message will tell you to continue.';
  process.stdout.write(JSON.stringify({
    hookSpecificOutput: { hookEventName: 'PreToolUse', permissionDecision: 'deny', permissionDecisionReason: reason },
  }));
}

try { main(); } catch (e) { /* fail open */ }
process.exit(0);
