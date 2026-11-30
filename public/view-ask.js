// Ask (items 348.1 / 348.2): a question about the business, answered from the
// user's own reports by GET /api/v1/reports/ask. No AI model and no tokens:
// the server reads the question by rules and runs the closest report with this
// user's role and stores. Loaded by view-reports.js for the "reports:ask" page.

// The last answer, so Back to this page shows it again; the server's example
// questions, read once (an empty question returns them).
let askLast = null;
let askExamples = null;

const askEsc = v => escapeHTMLText(v == null ? '' : String(v));

function askCell(v, col) {
  if (v == null || v === '') return '';
  if (typeof v === 'boolean') return v ? 'Yes' : 'No';
  if (typeof v === 'number') return v.toLocaleString('en-IN', { maximumFractionDigits: 2 });
  if (col.type === 'image') return '';
  return askEsc(v);
}

function askChips(questions) {
  return questions.map(q => `<button type="button" class="ask-chip" data-ask="${askEsc(q)}">${askEsc(q)}</button>`).join('');
}

function askLinkButton(link, cls = 'btn btn-secondary') {
  return `<button type="button" class="${cls}" data-ask-report="${askEsc(link.report_id)}" data-ask-params="${askEsc(JSON.stringify(link.params || {}))}">${askEsc(link.label || link.report_id)}</button>`;
}

function renderAskAnswer(box, a) {
  const parts = [];
  if (a.understood && a.understood.length) {
    parts.push(`<div class="ask-understood">${a.understood.map(c => `<span class="ask-tag"><span class="ask-tag-key">${askEsc(c.label)}</span> ${askEsc(c.value)}</span>`).join('')}</div>`);
  }
  parts.push(`<p class="ask-text">${askEsc(a.answer)}</p>`);
  if (a.facts && a.facts.length) {
    parts.push(`<div class="ask-facts">${a.facts.map(f => `<div class="ask-fact"><span class="ask-fact-label">${askEsc(f.label)}</span><span class="ask-fact-value">${askEsc(f.value)}</span></div>`).join('')}</div>`);
  }
  if (a.points && a.points.length) {
    parts.push(`<ul class="ask-points">${a.points.map(p => `<li>${askEsc(p)}</li>`).join('')}</ul>`);
  }
  if (a.columns && a.columns.length && a.rows && a.rows.length) {
    const numeric = a.columns.map(c => a.rows.some(r => typeof r[c.key] === 'number'));
    parts.push(`<div class="table-wrapper ask-table"><table><thead><tr>${a.columns.map((c, i) => `<th${numeric[i] ? ' class="num"' : ''}>${askEsc(c.label)}</th>`).join('')}</tr></thead><tbody>${
      a.rows.map(r => `<tr>${a.columns.map((c, i) => `<td${numeric[i] ? ' class="num"' : ''}>${askCell(r[c.key], c)}</td>`).join('')}</tr>`).join('')
    }</tbody></table></div>`);
  }
  if (a.notes && a.notes.length) {
    parts.push(`<div class="ask-notes">${a.notes.map(n => `<section class="ask-note"><h3>${askEsc(n.title)}</h3><ul>${(n.points || []).map(p => `<li>${askEsc(p)}</li>`).join('')}</ul></section>`).join('')}</div>`);
    if (a.as_of) parts.push(`<p class="ask-asof">As of ${askEsc(a.as_of)}${a.basis ? ' · ' + askEsc(a.basis) : ''}</p>`);
  }
  const actions = [];
  if (a.source) actions.push(askLinkButton({ ...a.source, label: 'Open ' + (a.source.label || 'report') }, 'btn btn-primary'));
  (a.see_also || []).forEach(l => actions.push(askLinkButton(l)));
  if (actions.length) parts.push(`<div class="ask-actions">${actions.join('')}</div>`);
  if (a.choices && a.choices.length) parts.push(`<div class="ask-chips">${askChips(a.choices)}</div>`);
  box.innerHTML = parts.join('');
}

async function askQuestion(root, question) {
  const input = root.querySelector('#ask-q');
  const box = root.querySelector('#ask-answer');
  const q = (question || '').trim();
  if (!q) { input.focus(); return; }
  input.value = q;
  root.querySelector('#ask-examples').hidden = true;
  box.innerHTML = '<p class="ask-wait">Looking it up&hellip;</p>';
  const button = root.querySelector('#ask-go');
  button.disabled = true;
  try {
    const res = await apiFetch(`/api/v1/reports/ask?q=${encodeURIComponent(q)}`);
    if (!res) { box.innerHTML = ''; return; }
    if (!res.ok) { box.innerHTML = ''; await showApiError(res, 'Could not answer that.'); return; }
    const answer = await res.json();
    if (!box.isConnected) return;
    askLast = { q, answer };
    renderAskAnswer(box, answer);
  } catch (e) {
    if (box.isConnected) box.innerHTML = '<p class="ask-wait">Could not answer that. Try again.</p>';
  } finally {
    button.disabled = false;
  }
}

// openReport(reportId, params) opens a report with its filters filled in and run.
async function renderAskTab(panel, openReport) {
  await loadViewStyles('view-ask.css');
  panel.classList.add('ask-panel');
  panel.innerHTML = `
    <form class="ask-form" id="ask-form" role="search">
      <input type="search" id="ask-q" class="form-input" maxlength="300" autocomplete="off" placeholder="Ask a question" aria-label="Question">
      <button type="submit" class="btn btn-primary" id="ask-go">Ask</button>
    </form>
    <div class="ask-chips" id="ask-examples">${askExamples ? askChips(askExamples) : ''}</div>
    <div id="ask-answer" aria-live="polite"></div>`;
  panel.querySelector('#ask-form').addEventListener('submit', e => {
    e.preventDefault();
    askQuestion(panel, panel.querySelector('#ask-q').value);
  });
  panel.addEventListener('click', e => {
    const chip = e.target.closest('[data-ask]');
    if (chip) { askQuestion(panel, chip.dataset.ask); return; }
    const link = e.target.closest('[data-ask-report]');
    if (link) {
      let params = {};
      try { params = JSON.parse(link.dataset.askParams || '{}'); } catch (err) { /* opens unfiltered */ }
      openReport(link.dataset.askReport, params);
    }
  });
  if (askLast) {
    panel.querySelector('#ask-q').value = askLast.q;
    panel.querySelector('#ask-examples').hidden = true;
    renderAskAnswer(panel.querySelector('#ask-answer'), askLast.answer);
  }
  panel.querySelector('#ask-q').focus();
  if (!askExamples) {
    try {
      const res = await apiFetch('/api/v1/reports/ask?q=');
      if (res && res.ok) askExamples = (await res.json()).choices || [];
    } catch (e) { /* the page works without its examples */ }
    const box = panel.querySelector('#ask-examples');
    if (box && askExamples) box.innerHTML = askChips(askExamples);
  }
}

export { renderAskTab };
