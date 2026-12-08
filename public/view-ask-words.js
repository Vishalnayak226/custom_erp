// Reports › Ask words (474.7): the client's own words for Ask, taught by an
// admin, and the questions Ask could not read in the last 30 days. List first;
// New is its own page (reports:ask-word-new). Loaded by view-reports.js.

const askwEsc = v => escapeHTMLText(v == null ? '' : String(v));
const ASKW_FROM = 'erp_ask_word_from';

async function renderAskWordsTab(panel) {
  await loadViewStyles('view-ask.css');
  panel.innerHTML = '<p class="ask-wait">Loading&hellip;</p>';
  const res = await apiFetch('/api/v1/reports/ask/words');
  if (!panel.isConnected) return;
  if (!res) { panel.innerHTML = ''; return; }
  if (!res.ok) { panel.innerHTML = '<p class="ask-wait">The words could not load.</p>'; await showApiError(res, 'Could not load Ask words.'); return; }
  const data = await res.json();
  const words = data.words || [];
  const unread = data.unread || [];
  panel.innerHTML = `
    <div class="ask-words-bar"><button type="button" class="btn btn-primary" id="askw-new">New</button></div>
    ${words.length ? `<div class="table-wrapper"><table><thead><tr><th>Word</th><th>Means</th><th>Ask reads it as</th><th>Added by</th><th>Added</th><th></th></tr></thead><tbody>${
      words.map(w => `<tr><td>${askwEsc(w.word)}</td><td>${askwEsc(w.meaning)}</td><td>${askwEsc(w.reads_as)}</td><td>${askwEsc(w.created_by)}</td><td>${askwEsc(formatDateTime(w.created_at))}</td>
        <td><button type="button" class="btn btn-secondary" data-askw-remove="${askwEsc(w.word)}">Remove</button></td></tr>`).join('')
    }</tbody></table></div>` : '<p class="ask-wait">No words yet.</p>'}
    <h2 class="ask-words-h">Not understood · last 30 days</h2>
    ${unread.length ? `<div class="table-wrapper"><table><thead><tr><th>Question</th><th class="num">Times</th><th>Last asked</th><th></th></tr></thead><tbody>${
      unread.map(u => `<tr><td>${askwEsc(u.question)}</td><td class="num">${askwEsc(u.times)}</td><td>${askwEsc(formatDateTime(u.last_asked))}</td>
        <td><button type="button" class="btn btn-secondary" data-askw-teach="${askwEsc(u.question)}">Teach</button></td></tr>`).join('')
    }</tbody></table></div>` : '<p class="ask-wait">Every question was understood.</p>'}`;
  panel.querySelector('#askw-new').addEventListener('click', () => { sessionStorage.removeItem(ASKW_FROM); renderView('reports:ask-word-new'); });
  panel.onclick = async e => { // one handler, however often the list redraws
    const teach = e.target.closest('[data-askw-teach]');
    if (teach) { sessionStorage.setItem(ASKW_FROM, teach.dataset.askwTeach); renderView('reports:ask-word-new'); return; }
    const remove = e.target.closest('[data-askw-remove]');
    if (!remove) return;
    const word = remove.dataset.askwRemove;
    if (!await showCustomConfirm(`Ask will no longer read "${word}".`, 'Remove word')) return;
    remove.disabled = true;
    const del = await apiFetch(`/api/v1/reports/ask/words/${encodeURIComponent(word)}`, { method: 'DELETE' });
    if (del && del.ok) { showToast('Removed'); renderAskWordsTab(panel); return; }
    remove.disabled = false;
    if (del) await showApiError(del, 'Could not remove the word.');
  };
}

async function renderAskWordNewTab(panel) {
  await loadViewStyles('view-ask.css');
  const from = sessionStorage.getItem(ASKW_FROM) || '';
  panel.innerHTML = `
    <form class="ask-words-form" id="askw-form">
      ${from ? `<p class="ask-wait">Question: ${askwEsc(from)}</p>` : ''}
      <div class="form-group"><label class="form-label" for="askw-word">Word</label>
        <input type="text" id="askw-word" class="form-input" maxlength="60" autocomplete="off" required value="${askwEsc(from.slice(0, 60))}"></div>
      <div class="form-group"><label class="form-label" for="askw-meaning">Means</label>
        <input type="text" id="askw-meaning" class="form-input" maxlength="200" autocomplete="off" required placeholder="top selling product"></div>
      <div class="ask-words-bar"><button type="submit" class="btn btn-primary" id="askw-save">Save</button>
        <button type="button" class="btn btn-secondary" id="askw-cancel">Cancel</button></div>
    </form>`;
  const back = () => { sessionStorage.removeItem(ASKW_FROM); renderView('reports:ask-words'); };
  panel.querySelector('#askw-cancel').addEventListener('click', back);
  panel.querySelector('#askw-form').addEventListener('submit', async e => {
    e.preventDefault();
    const save = panel.querySelector('#askw-save');
    save.disabled = true;
    const res = await apiFetch('/api/v1/reports/ask/words', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ word: panel.querySelector('#askw-word').value, meaning: panel.querySelector('#askw-meaning').value }),
    });
    if (res && res.ok) { showToast('Saved'); back(); return; }
    save.disabled = false;
    if (res) await showApiError(res, 'Could not save the word.');
  });
  panel.querySelector(from ? '#askw-meaning' : '#askw-word').focus();
}

export { renderAskWordsTab, renderAskWordNewTab };
