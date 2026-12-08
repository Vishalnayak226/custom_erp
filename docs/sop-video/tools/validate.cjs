'use strict';
const fs = require('node:fs');
const path = require('node:path');
const root = path.resolve(__dirname, '..');

// The narration for each step, from scripts.md: "## Heading" then the quoted
// paragraph. The videos have no voice (owner, 2026-12-05, ask 472.4), so this
// text is what the player and the chapter cards show for each step.
function narration(text = fs.readFileSync(path.join(root, 'scripts.md'), 'utf8')) {
  const map = new Map();
  for (const part of text.split(/^## /m).slice(1)) {
    const [heading, ...rest] = part.split('\n');
    const body = rest.join(' ').replace(/\s+/g, ' ').trim().replace(/^[“"]|[”"]$/g, '');
    map.set(heading.trim(), body);
  }
  return map;
}

function validate(project, exists = file => fs.existsSync(path.join(root, file)), scripts = narration()) {
  const errors = [];
  if (project.schema_version !== 1) errors.push('Unsupported schema_version');
  if (!Array.isArray(project.segments) || !Array.isArray(project.chapters)) errors.push('segments and chapters must be arrays');
  const segments = new Map();
  for (const segment of project.segments || []) {
    if (!/^[a-z][a-z0-9_]*$/.test(segment.id || '')) errors.push(`Invalid segment id: ${segment.id}`);
    if (!scripts.get(segment.script || '')) errors.push(`Segment ${segment.id} needs a script: a "## ${segment.script || '...'}" narration in scripts.md`);
    if (segments.has(segment.id)) errors.push(`Duplicate segment id: ${segment.id}`);
    if (!['pending', 'ready'].includes(segment.status)) errors.push(`Invalid status for ${segment.id}`);
    if (segment.file !== `media/${segment.id.replaceAll('_', '-')}.webm`) errors.push(`Unexpected media path for ${segment.id}`);
    if (segment.status === 'ready' && !exists(segment.file)) errors.push(`Ready clip missing: ${segment.file}`);
    segments.set(segment.id, segment);
  }
  // Watching order (ask 473): area 1, chapter 1.1, step 1.1.1. Chapters are
  // listed in number order, so the player and the output folder read the same.
  const areas = new Set();
  for (const area of project.areas || []) {
    if (!/^[1-9][0-9]*$/.test(area.number || '') || !area.title) errors.push(`Area needs a number and a title: ${JSON.stringify(area)}`);
    if (areas.has(area.number)) errors.push(`Duplicate area number: ${area.number}`);
    areas.add(area.number);
  }
  const chapterIds = new Set();
  const numbers = new Set();
  let previous = null;
  for (const chapter of project.chapters || []) {
    const m = /^([1-9][0-9]*)[.]([1-9][0-9]*)$/.exec(chapter.number || '');
    if (!m) errors.push(`Chapter ${chapter.id} needs a number like 2.3`);
    else {
      if (!areas.has(m[1])) errors.push(`Chapter ${chapter.id} is numbered in unknown area ${m[1]}`);
      if (numbers.has(chapter.number)) errors.push(`Duplicate chapter number: ${chapter.number}`);
      const at = [Number(m[1]), Number(m[2])];
      if (previous && (at[0] < previous[0] || (at[0] === previous[0] && at[1] <= previous[1]))) errors.push(`Chapter ${chapter.number} is out of order`);
      previous = at; numbers.add(chapter.number);
    }
    if (!/^[a-z][a-z0-9_]*$/.test(chapter.id || '')) errors.push(`Invalid chapter id: ${chapter.id}`);
    if (chapterIds.has(chapter.id)) errors.push(`Duplicate chapter id: ${chapter.id}`);
    chapterIds.add(chapter.id);
    if (!chapter.start || !chapter.end || !chapter.actor) errors.push(`Chapter ${chapter.id} needs start, end and actor`);
    if (!Array.isArray(chapter.segments) || chapter.segments.length === 0) errors.push(`Chapter ${chapter.id} has no segments`);
    for (const id of chapter.segments || []) if (!segments.has(id)) errors.push(`Chapter ${chapter.id} refers to unknown segment ${id}`);
  }
  return errors;
}

if (require.main === module) {
  const project = JSON.parse(fs.readFileSync(path.join(root, 'project.json'), 'utf8'));
  const errors = validate(project);
  for (const error of errors) console.error(error);
  if (errors.length) process.exitCode = 1;
  else console.log(`${project.chapters.length} chapters, ${project.segments.length} replaceable segments; ${project.segments.filter(s => s.status === 'ready').length} ready.`);
}
// A chapter's whole-video file: its number and short title, so a folder sorts
// in watching order ("2.3 Purchase order.webm").
function chapterFile(chapter) {
  return `output/${chapter.number} ${chapter.title.split(/ [—-] /)[0]}.webm`;
}

module.exports = { validate, chapterFile, narration };
