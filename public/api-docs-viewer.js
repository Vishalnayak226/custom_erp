// 205.18 / 205.19: the API docs viewer. Our own small plain-JS reader for the
// generated OpenAPI spec (no Swagger or Redoc, Article 1). Shared by the
// Settings screen (view-api-access.js) and the public shared-docs page
// (api-docs.html), so it holds no app globals: nothing here needs a login.

export function esc(s) {
  return String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch (_) {
    const t = document.createElement('textarea');
    t.value = text;
    document.body.appendChild(t);
    t.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch (_e) { ok = false; }
    t.remove();
    return ok;
  }
}

// text may also be a Blob.
export function downloadText(name, text, type = 'text/plain') {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

// 341.1: save a file response under the name the server gave it.
export async function saveResponse(res, fallback) {
  const m = /filename="?([^";]+)"?/i.exec(res.headers.get('Content-Disposition') || '');
  const blob = await res.blob();
  downloadText(m ? m[1] : fallback, blob, blob.type || 'application/octet-stream');
}

// snippets: the three copy-ready calls. opts: base, tenant, key, method, path, body.
export function snippets({ base, tenant = '', key = 'YOUR_API_KEY', method = 'GET', path = '/me', body = null }) {
  const url = /^https?:/.test(path) ? path : `${base}${path}`;
  const write = method !== 'GET' && method !== 'DELETE';
  const json = body == null ? '' : JSON.stringify(body, null, 2);
  const hdr = [['Authorization', `Bearer ${key}`]];
  if (tenant) hdr.push(['X-Tenant-ID', tenant]);
  if (write) hdr.push(['Content-Type', 'application/json'], ['Idempotency-Key', 'a-unique-id-per-write']);
  const curl = [`curl -X ${method} "${url}"`, ...hdr.map(([k, v]) => `  -H "${k}: ${v}"`)];
  if (write && json) curl.push(`  -d '${json.replace(/'/g, "'\\''")}'`);
  const js = `const res = await fetch("${url}", {\n  method: "${method}",\n  headers: {\n${hdr.map(([k, v]) => `    "${k}": "${v}"`).join(',\n')}\n  }${write && json ? `,\n  body: JSON.stringify(${json.replace(/\n/g, '\n  ')})` : ''}\n});\nconsole.log(await res.json());`;
  const py = `import requests\n\nres = requests.request(\n    "${method}",\n    "${url}",\n    headers={\n${hdr.map(([k, v]) => `        "${k}": "${v}"`).join(',\n')}\n    }${write && json ? `,\n    json=${json.replace(/\n/g, '\n    ')}` : ''},\n)\nprint(res.json())`;
  return { curl: curl.join(' \\\n'), javascript: js, python: py };
}

function resolveRef(spec, node) {
  let n = node;
  for (let i = 0; n && n.$ref && i < 6; i++) {
    n = String(n.$ref).replace(/^#\//, '').split('/').reduce((o, k) => (o ? o[k] : undefined), spec);
  }
  return n || {};
}

// exampleOf builds a sample value from a JSON schema (or its own example).
// 341.3: required properties first, at most 12; write leaves out readOnly ones
// (id, status) so a copied body can be sent as it is. apiSpecExample in
// openapi_public_v31.go is the same rule for the PDF and Postman.
export function exampleOf(spec, schema, depth = 0, write = false) {
  const s = resolveRef(spec, schema);
  if (s.example !== undefined) return s.example;
  if (s.default !== undefined) return s.default;
  if (s.enum && s.enum.length) return s.enum[0];
  if (depth > 4) return null;
  if (s.type === 'array') return [exampleOf(spec, s.items || {}, depth + 1, write)];
  if (s.type === 'object' || s.properties) {
    const o = {};
    const req = new Set(s.required || []);
    Object.entries(s.properties || {})
      .sort(([a], [b]) => Number(req.has(b)) - Number(req.has(a)))
      .filter(([, v]) => !(write && resolveRef(spec, v).readOnly))
      .slice(0, 12)
      .forEach(([k, v]) => { o[k] = exampleOf(spec, v, depth + 1, write); });
    return o;
  }
  if (s.type === 'integer' || s.type === 'number') return 0;
  if (s.type === 'boolean') return false;
  if (s.format === 'date-time') return '2026-01-01T00:00:00Z';
  if (s.format === 'date') return '2026-01-01';
  return 'string';
}

function bodyExample(spec, content, write = false) {
  const c = content && (content['application/json'] || Object.values(content)[0]);
  if (!c) return null;
  if (c.example !== undefined) return c.example;
  const ex = c.examples && Object.values(c.examples)[0];
  if (ex && ex.value !== undefined) return ex.value;
  return c.schema ? exampleOf(spec, c.schema, 0, write) : null;
}

const VERBS = ['get', 'post', 'put', 'patch', 'delete'];

// 341.2: one module, one section. groups -> [{name, module, description, eps}]
// from the spec's x-groups (built in openapi_public_v31.go); a spec without
// them is grouped by tag.
export function groupEndpoints(spec) {
  const paths = spec.paths || {};
  const ep = (verb, path) => {
    const item = paths[path] || {};
    return item[verb] ? { method: verb.toUpperCase(), path, op: item[verb], shared: item.parameters || [] } : null;
  };
  if (Array.isArray(spec['x-groups'])) {
    return spec['x-groups'].map(g => ({
      name: g.name, module: g.module || '', description: g.description || '',
      eps: (g.operations || []).map(o => ep(o.method, o.path)).filter(Boolean),
    })).filter(g => g.eps.length);
  }
  const byTag = new Map();
  Object.keys(paths).forEach(path => VERBS.forEach(verb => {
    const e = ep(verb, path);
    if (!e) return;
    const tag = (e.op.tags && e.op.tags[0]) || 'General';
    if (!byTag.has(tag)) byTag.set(tag, []);
    byTag.get(tag).push(e);
  }));
  return [...byTag].map(([name, eps]) => {
    const t = (spec.tags || []).find(x => x.name === name);
    return { name, module: '', description: (t && t.description) || '', eps };
  });
}

// Code between backticks in the guide's text.
function guideText(s) {
  return String(s || '').split('`').map((part, i) => (i % 2 ? `<span class="api-mono">${esc(part)}</span>` : esc(part))).join('');
}

// startPage is the spec's own guide (x-docs-guide), the same text the PDF prints.
function startPage(spec, ctx) {
  const g = spec['x-docs-guide'] || {};
  const first = g.first_call || { method: 'get', path: '/api/public/v1/me' };
  const s = snippets({ base: ctx.origin, tenant: ctx.tenant, key: ctx.key, method: first.method.toUpperCase(), path: first.path });
  return `<h2>Getting started</h2>
    <ol>${(g.steps || []).map(t => `<li>${guideText(t)}</li>`).join('')}</ol>
    <h3>First call</h3>${codeBlock(s.curl)}
    <h3>Words used here</h3>
    <dl>${(g.glossary || []).map(w => `<dt>${esc(w.term)}</dt><dd>${esc(w.text)}</dd>`).join('')}</dl>`;
}

function codeBlock(text) {
  return `<div class="api-code"><pre>${esc(text)}</pre><button type="button" class="btn btn-outline btn-sm" data-copy>Copy</button></div>`;
}

function endpointHTML(spec, ep, ctx) {
  const { method, path, op, shared } = ep;
  const params = [...shared, ...(op.parameters || [])].map(p => resolveRef(spec, p));
  const reqBody = op.requestBody ? resolveRef(spec, op.requestBody) : null;
  const reqEx = reqBody ? bodyExample(spec, reqBody.content, true) : null;
  const responses = Object.entries(op.responses || {}).map(([code, r]) => [code, resolveRef(spec, r)]);
  const okResp = responses.find(([c]) => /^2/.test(c));
  const resEx = okResp ? bodyExample(spec, okResp[1].content) : null;
  const errors = (op['x-errors'] || []).slice();
  responses.filter(([c]) => !/^2/.test(c)).forEach(([c, r]) => {
    if (!errors.some(e => String(e.status) === c)) errors.push({ status: c, cause: r.description || '', fix: r['x-fix'] || '' });
  });
  const sn = snippets({ base: ctx.base, tenant: ctx.tenant, key: ctx.key, method, path: /^\/api\//.test(path) ? ctx.origin + path : path, body: reqEx });
  return `<details class="apidoc-ep"><summary><span class="apidoc-verb">${esc(method)}</span><span class="apidoc-path">${esc(path)}</span>
      <span class="api-muted">${esc(op.summary || '')}</span></summary>
    <div class="apidoc-ep-body">
      ${op.description ? `<p>${esc(op.description)}</p>` : ''}
      ${params.length ? `<h3>Parameters</h3><table class="apidoc-table"><thead><tr><th>Name</th><th>In</th><th>Type</th><th>Note</th></tr></thead><tbody>${params.map(p => `<tr><td class="api-mono">${esc(p.name)}${p.required ? ' *' : ''}</td><td>${esc(p.in)}</td><td>${esc((p.schema && p.schema.type) || '')}</td><td>${esc(p.description || '')}</td></tr>`).join('')}</tbody></table>` : ''}
      ${reqEx != null ? `<h3>Example request body</h3>${codeBlock(JSON.stringify(reqEx, null, 2))}` : ''}
      ${resEx != null ? `<h3>Example response${okResp ? ' ' + esc(okResp[0]) : ''}</h3>${codeBlock(JSON.stringify(resEx, null, 2))}` : ''}
      <h3>Copy a call</h3>
      <div class="api-tabs" data-snip-tabs>${['curl', 'javascript', 'python'].map((k, i) => `<button type="button" class="api-tab${i ? '' : ' active'}" data-snip="${k}">${k === 'javascript' ? 'JavaScript' : k === 'python' ? 'Python' : 'curl'}</button>`).join('')}</div>
      ${['curl', 'javascript', 'python'].map((k, i) => `<div data-snip-pane="${k}"${i ? ' hidden' : ''}>${codeBlock(sn[k])}</div>`).join('')}
      ${errors.length ? `<h3>Errors and fixes</h3><table class="apidoc-table"><thead><tr><th>Code</th><th>Cause</th><th>Fix</th></tr></thead><tbody>${errors.map(e => `<tr><td class="api-mono">${esc(e.code || e.status)}</td><td>${esc(e.cause || e.message || '')}</td><td>${esc(e.fix || '')}</td></tr>`).join('')}</tbody></table>` : ''}
    </div></details>`;
}

// renderApiDocs paints the viewer into host. opts: tenant, key (a real key
// fills the snippets; none leaves a placeholder), pdf(module) -> Promise<Response>
// (341.1: '' = all modules; no pdf, no PDF buttons) and pdfError(res).
export function renderApiDocs(host, spec, opts = {}) {
  const origin = location.origin;
  const srv = spec.servers && spec.servers[0] && spec.servers[0].url;
  const base = (srv ? (/^https?:/.test(srv) ? srv : origin + srv) : `${origin}/api/public/v1`).replace(/\/$/, '');
  const ctx = { base, origin, tenant: opts.tenant || '', key: opts.key || 'YOUR_API_KEY' };
  const groups = groupEndpoints(spec);
  const pdfBtn = (module, label) => (opts.pdf ? `<button type="button" class="btn btn-outline btn-sm" data-doc-pdf="${esc(module)}">${esc(label)}</button>` : '');
  host.innerHTML = `<div class="apidoc"><nav class="apidoc-nav" aria-label="Modules">${pdfBtn('', 'PDF · All')}${['Getting started', ...groups.map(g => g.name)].map((t, i) =>
    `<button type="button" data-doc-nav="${i}" class="${i ? '' : 'active'}">${esc(t)}</button>`).join('')}</nav><div class="apidoc-main"></div></div>`;
  const main = host.querySelector('.apidoc-main');
  const show = (i) => {
    host.querySelectorAll('[data-doc-nav]').forEach(b => b.classList.toggle('active', b.dataset.docNav === String(i)));
    if (i === 0) { main.innerHTML = startPage(spec, ctx); return; }
    const g = groups[i - 1];
    main.innerHTML = `<div class="apidoc-head"><h2>${esc(g.name)}</h2>${g.module ? pdfBtn(g.module, 'PDF') : ''}</div>${g.description ? `<p>${esc(g.description)}</p>` : ''}${g.eps.map(ep => endpointHTML(spec, ep, ctx)).join('')}`;
  };
  host.addEventListener('click', async (e) => {
    const nav = e.target.closest('[data-doc-nav]');
    if (nav) { show(Number(nav.dataset.docNav)); return; }
    const pdf = e.target.closest('[data-doc-pdf]');
    if (pdf && opts.pdf) {
      if (pdf.disabled) return;
      const label = pdf.textContent;
      pdf.disabled = true;
      pdf.textContent = 'Making…';
      try {
        const res = await opts.pdf(pdf.dataset.docPdf);
        if (res && res.ok) await saveResponse(res, 'api-docs.pdf');
        else if (res && opts.pdfError) await opts.pdfError(res);
      } catch (_) {
        if (opts.pdfError) await opts.pdfError(null);
      } finally {
        pdf.disabled = false;
        pdf.textContent = label;
      }
      return;
    }
    const cp = e.target.closest('[data-copy]');
    if (cp) {
      const ok = await copyText(cp.parentElement.querySelector('pre').textContent);
      cp.textContent = ok ? 'Copied' : 'Select and copy';
      setTimeout(() => { cp.textContent = 'Copy'; }, 1500);
      return;
    }
    const tab = e.target.closest('[data-snip]');
    if (tab) {
      const body = tab.closest('.apidoc-ep-body');
      body.querySelectorAll('[data-snip]').forEach(b => b.classList.toggle('active', b === tab));
      body.querySelectorAll('[data-snip-pane]').forEach(p => { p.hidden = p.dataset.snipPane !== tab.dataset.snip; });
    }
  });
  show(0);
}
