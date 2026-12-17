'use strict';
const $ = id => document.getElementById(id);
const tabs = document.querySelectorAll('[data-view]');
const format = value => JSON.stringify(value, null, 2);
const human = key => key.replace(/_/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2').replace(/^./, c => c.toUpperCase());
let template, templateExt = 'odt', inspection, values, active = 'fields', pdfEnabled = false;
let sourceURL, timer, pending, version = 0, loadID = 0;
let serverTemplates = [], matches = [], activeChoice = -1, currentTemplate = null;
function element(tag, parent, text, cls) {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  parent.append(e);
  return e;
}
function action(parent, title, fn) {
  const b = element('button', parent, title);
  b.type = 'button';
  b.onclick = fn;
}
function status(text, error = false) {
  $('status').textContent = text;
  $('status').classList.toggle('bad', error);
}
// PDF preview, drawn with the vendored PDF.js so it sits on the canvas like
// paper instead of inside the browser's own viewer chrome.
const ZOOMS = [0.5, 0.75, 1, 1.25, 1.5, 2, 3];
const CSS_PER_PT = 96 / 72, FIT_MAX = 900, PAD = 24, GAP = 24, MAX_PIXELS = 16e6;
let pdfjs, pdfWorker, doc = null, docTask = null, zoom = 'fit', shownScale = 0, drawID = 0, lazy = null, resizeTimer, wheelTimer, lastWidth = 0;
function engine() {
  pdfjs ??= import('./vendor/pdfjs/pdf.min.mjs').then(lib => {
    lib.GlobalWorkerOptions.workerSrc = new URL('vendor/pdfjs/pdf.worker.min.mjs', document.baseURI).href;
    pdfWorker = new lib.PDFWorker();
    return lib;
  }).catch(e => { pdfjs = null; throw e; });
  return pdfjs;
}
function scaleFor(page) {
  const width = page.getViewport({scale: 1}).width;
  if (zoom !== 'fit') return zoom * CSS_PER_PT;
  return Math.max(0.25, Math.min($('canvas').clientWidth - 2 * PAD, FIT_MAX) / width);
}
async function paint(entry) {
  if (entry.painted) return;
  entry.painted = true;
  const {page, view, box} = entry;
  const ratio = Math.min(devicePixelRatio || 1, Math.sqrt(MAX_PIXELS / (view.width * view.height)));
  const pixels = page.getViewport({scale: view.scale * ratio});
  const canvas = document.createElement('canvas');
  canvas.width = Math.floor(pixels.width);
  canvas.height = Math.floor(pixels.height);
  canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', box.dataset.label);
  try {
    await page.render({canvas, viewport: pixels}).promise;
    box.replaceChildren(canvas);
  } catch {} // cancelled or the document was replaced
}
// show lays out every page of doc at the current zoom, paints the ones in view
// and only then swaps them in, so live updates replace the old render in place.
async function show() {
  const id = ++drawID, current = doc;
  const pages = await Promise.all(Array.from({length: current.numPages}, (_, i) => current.getPage(i + 1)));
  if (id !== drawID) return;
  const box = $('canvas'), scale = scaleFor(pages[0]);
  const keepTop = scale === shownScale, ratio = box.scrollTop / Math.max(1, box.scrollHeight);
  let top = PAD;
  const entries = pages.map((page, i) => {
    const view = page.getViewport({scale});
    const el = document.createElement('div');
    el.className = 'page';
    el.style.width = Math.floor(view.width) + 'px';
    el.style.height = Math.floor(view.height) + 'px';
    el.dataset.label = 'Page ' + (i + 1) + ' of ' + pages.length;
    const entry = {page, view, box: el, top};
    top += Math.floor(view.height) + GAP;
    return entry;
  });
  const target = keepTop ? box.scrollTop : ratio * (top - GAP + PAD);
  const visible = entries.filter(e => e.top < target + box.clientHeight && e.top + e.view.height > target);
  await Promise.all(visible.map(paint));
  if (id !== drawID) return;
  lazy?.disconnect();
  lazy = new IntersectionObserver(seen => seen.forEach(s => {
    if (!s.isIntersecting) return;
    lazy.unobserve(s.target);
    paint(entries.find(e => e.box === s.target));
  }), {root: box, rootMargin: '800px 0px'});
  entries.forEach(e => { if (!e.painted) lazy.observe(e.box); });
  $('pages').replaceChildren(...entries.map(e => e.box));
  $('pages').hidden = false;
  $('message').hidden = true;
  $('zoom').hidden = false;
  box.scrollTop = target;
  shownScale = scale;
  $('zoom-fit').textContent = zoom === 'fit' ? 'Fit' : Math.round(zoom * 100) + '%';
  $('zoom-fit').setAttribute('aria-label', 'Zoom ' + Math.round(scale / CSS_PER_PT * 100) + '%, fit to width');
}
const reshow = () => { if (doc) show().catch(() => {}); }; // fails only if the document was replaced
function setZoom(next) {
  zoom = next;
  reshow();
}
function step(dir) {
  const now = shownScale / CSS_PER_PT;
  const next = dir > 0 ? ZOOMS.find(z => z > now + 0.01) : ZOOMS.findLast(z => z < now - 0.01);
  if (next) setZoom(next);
}
function clearPreview(reason, error = false) {
  drawID++;
  lazy?.disconnect();
  docTask?.destroy();
  doc = docTask = null;
  shownScale = 0;
  $('pages').hidden = $('zoom').hidden = true;
  $('pages').replaceChildren();
  $('message').hidden = false;
  $('message').textContent = reason;
  $('message').classList.toggle('bad', error);
  $('timing').textContent = '';
}
function controls(ready) {
  $('save-doc').disabled = $('validate').disabled = !ready;
  $('pdf').disabled = $('refresh').disabled = !ready || !pdfEnabled;
  $('live').disabled = !pdfEnabled;
}
async function request(route, data, signal) {
  const body = new FormData();
  body.append('template', template);
  if (data !== undefined) body.append('data', JSON.stringify(data));
  const res = await fetch('../' + route, {method:'POST', body, signal});
  if (!res.ok) {
    const failure = await res.json().catch(() => ({}));
    throw new Error(failure.error || 'Request failed (' + res.status + ')');
  }
  return res;
}
function seed(schema) {
  if (Object.hasOwn(schema, 'default')) return schema.default;
  if (schema.type === 'object') {
    return Object.fromEntries(Object.entries(schema.properties || {}).filter(([k,s]) =>
      schema.required?.includes(k) || Object.hasOwn(s,'default')).map(([k,s]) => [k, seed(s)]));
  }
  if (schema.type === 'array') return [];
  if (schema.type === 'boolean') return false;
  if (schema.type === 'number') return 0;
  return '';
}
function addField(parent, schema, title, value, save, required, path) {
  if (schema.type === 'object' || schema.type === 'array') {
    const group = element('div', parent, undefined, 'group');
    const head = element('div', group, title, 'rowhead');
    if (schema.type === 'array') {
      const list = Array.isArray(value) ? value : [];
      const refresh = () => { save(list); drawFields(); changed(); };
      action(head, '+ Add item', () => { list.push(seed(schema.items || {})); refresh(); });
      list.forEach((entry, i) => {
        const row = element('div', group, undefined, 'item');
        action(element('div', row, 'Item ' + (i+1), 'rowhead'), 'Remove', () => {list.splice(i,1); refresh();});
        addField(row, schema.items || {}, schema.items?.type === 'object' ? '' : 'Value', entry,
          v => {list[i] = v;save(list);}, true, path+'[]');
      });
    } else {
      const obj = Object.assign(Object.create(null), value || {});
      for (const [key, child] of Object.entries(schema.properties || {})) {
        addField(group, child, child.title || human(key), obj[key], v => {
          if (v === undefined) delete obj[key]; else obj[key] = v;
          save(obj);
        }, schema.required?.includes(key), path ? path + (/^[a-zA-Z_]\w*$/.test(key) ? '.'+key : '['+JSON.stringify(key)+']') : key);
      }
    }
    return;
  }
  const label = element('label',parent,title+(required ? ' *' : ''),'field');
  label.title = path;
  const image = inspection.variables.some(v => v.path === path && v.type === 'image');
  const type = image ? 'file' : schema.format === 'date' ? 'date' : schema.type === 'number' || typeof value === 'number' ? 'number' : schema.type === 'boolean' || typeof value === 'boolean' ? 'checkbox' : 'text';
  const input = element(typeof value==='string' && value.includes('\n') && !image ? 'textarea' : 'input',label);
  if (input.tagName === 'INPUT') input.type = type;
  if (type === 'file') {
    input.accept = 'image/png,image/jpeg';
    input.onchange = () => {
      const id = loadID, file = input.files[0];
      if (!file) return;
      const reader = new FileReader();
      reader.onload = () => {if (id === loadID && input.isConnected) { save(reader.result);changed();drawFields(); }};
      reader.readAsDataURL(file);
    };
    if (value) action(label, 'Remove image', () => {save(undefined);changed();drawFields();});
    return;
  }
  if (type === 'checkbox') input.checked = Boolean(value);
  else input.value = value ?? '';
  if (type === 'number') input.step = 'any';
  input.oninput = () => {
    const v = type==='checkbox' ? input.checked : input.value==='' && (!required || type==='number') ? undefined :
      type==='number' ? input.valueAsNumber : input.value;
    save(v);
    changed();
  };
}
function drawFields() {
  $('fields').replaceChildren();
  addField($('fields'),inspection.schema,'',values,v=>{values=v;},true,'');
  if (!inspection.variables.length) element('small',$('fields'),'This document has no input fields.');
}
function showTab(tab) {
  if (!inspection) return;
  active = tab;
  tabs.forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.view===tab)));
  $('fields').hidden = tab !== 'fields';
  $('json').hidden = tab !== 'json';
  $('metadata').hidden = tab==='fields'||tab==='json';
  if (tab==='fields') drawFields();
  if (tab==='json') { $('json').value = format(values); jsonError(''); }
  if (tab==='schema'||tab==='ast') $('metadata').textContent = format(inspection[tab]);
}
function invalidate() {
  version++;
  clearTimeout(timer);
  pending?.abort();
  $('validation').textContent = '';
}
function changed() {
  invalidate();
  controls(true);
  if (!pdfEnabled) {status(templateExt.toUpperCase()+' only');return;}
  if (!$('live').checked) {
    clearPreview('Select Render to refresh the PDF.');
    status('Changes pending');return;
  }
  status('Updating…');
  timer = setTimeout(render,450);
}
async function render() {
  if (!inspection || !pdfEnabled || $('refresh').disabled) return;
  clearTimeout(timer);
  pending?.abort();
  pending = new AbortController();
  const id = ++version;
  status('Rendering…');
  try {
    const res = await request('render/pdf',values,pending.signal);
    const data = new Uint8Array(await res.arrayBuffer());
    if (id !== version) return;
    let lib;
    try { lib = await engine(); } catch {
      clearPreview('This browser cannot show the preview. Choose Save PDF to open the result.');
      status('PDF ready');
      return;
    }
    const task = lib.getDocument({data, worker: pdfWorker}); // the shared worker outlives each document
    const next = await task.promise;
    if (id !== version) { task.destroy(); return; }
    docTask?.destroy();
    docTask = task;
    doc = next;
    await show();
    if (id !== version) return;
    $('timing').textContent = [...(res.headers.get('Server-Timing')||'').matchAll(/(odt|docx|pdf);dur=([\d.]+)/g)]
      .map(m=>m[1].toUpperCase()+' '+m[2]+' ms').join('  ·  ');
    status('Preview ready · ' + doc.numPages + (doc.numPages === 1 ? ' page' : ' pages'));
  } catch (e) {
    if (id!==version) return;
    clearPreview(e.message,true);status('Render failed',true);
  }
}
async function download(ext) {
  const id = version;
  try {
    const route = ext === 'pdf' ? 'render/pdf' : 'render';
    const blob = await (await request(route,values)).blob();
    if (id!==version) return;
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = template.name.replace(/\.(odt|docx)$/i,'')+'-rendered.'+ext;
    a.click();
    setTimeout(()=>URL.revokeObjectURL(a.href),30000);
  } catch(e) {if (id===version) status(e.message,true);}
}
const fileSize = n => n < 1024 ? n+' B' : n < 1048576 ? Math.round(n/1024)+' KB' : (n/1048576).toFixed(1)+' MB';
function highlight(parent, text, query) {
  const at = query ? text.toLowerCase().indexOf(query) : -1;
  if (at < 0) { parent.textContent = text; return; }
  parent.append(text.slice(0, at));
  element('mark', parent, text.slice(at, at + query.length));
  parent.append(text.slice(at + query.length));
}
async function loadTemplates() {
  try {
    const res = await fetch('templates', {cache: 'no-store'});
    if (!res.ok) return;
    serverTemplates = (await res.json()).templates;
    $('picker').hidden = false;
    if (!$('choices').hidden) drawChoices();
  } catch {}
}
function drawChoices() {
  const query = $('search').value.trim().toLowerCase();
  matches = serverTemplates.filter(t => t.name.toLowerCase().includes(query));
  activeChoice = Math.min(Math.max(activeChoice, 0), matches.length - 1);
  $('choices').replaceChildren();
  matches.forEach((t, i) => {
    const li = element('li', $('choices'));
    li.id = 'choice-' + i;
    li.setAttribute('role', 'option');
    li.setAttribute('aria-selected', String(i === activeChoice));
    li.classList.toggle('current', t.name === currentTemplate);
    highlight(element('span', li), t.name.replace(/\.(odt|docx)$/i, ''), query);
    const fmt = /\.docx$/i.test(t.name) ? 'docx · ' : '';
    element('small', li, fmt + (t.sample ? 'sample · ' : '') + fileSize(t.size));
    li.title = t.name + ' · modified ' + new Date(t.modified).toLocaleString() + (t.sample ? ' · opens with its sample data' : '');
    li.onmousedown = e => e.preventDefault();
    li.onclick = () => chooseTemplate(t.name);
    li.onmousemove = () => { if (activeChoice !== i) { activeChoice = i; markActive(); } };
  });
  if (!matches.length) {
    const li = element('li', $('choices'), serverTemplates.length ? 'No templates match' : 'No .odt or .docx files in the templates folder', 'empty');
    li.setAttribute('aria-disabled', 'true');
  }
  markActive();
}
function markActive() {
  $('choices').querySelectorAll('[role=option]').forEach((li, i) => li.setAttribute('aria-selected', String(i === activeChoice)));
  const li = $('choice-' + activeChoice);
  if (li) { $('search').setAttribute('aria-activedescendant', li.id); li.scrollIntoView({block: 'nearest'}); }
  else $('search').removeAttribute('aria-activedescendant');
}
function showChoices(open) {
  $('choices').hidden = !open;
  $('search').setAttribute('aria-expanded', String(open));
  if (open) { activeChoice = Math.max(0, serverTemplates.findIndex(t => t.name === currentTemplate)); drawChoices(); }
  else $('search').removeAttribute('aria-activedescendant');
}
async function chooseTemplate(name) {
  showChoices(false);
  $('search').value = '';
  $('search').blur();
  const hasSample = serverTemplates.find(t => t.name === name)?.sample;
  try {
    const [res, sample] = await Promise.all([
      fetch('templates/' + encodeURIComponent(name), {cache: 'no-store'}),
      hasSample ? fetch('samples/' + encodeURIComponent(name), {cache: 'no-store'}).then(async r =>
        r.ok ? {data: await r.json()} : {error: (await r.json().catch(() => ({}))).error || 'Sample unavailable'}
      ).catch(() => ({error: 'Sample unavailable'})) : null,
    ]);
    if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || 'Template unavailable');
    await openFile(new File([await res.blob()], name), name, sample);
    return true;
  } catch (e) { status(e.message, true); loadTemplates(); return false; }
}
// sample is {data} or {error} for a server template with a sample file.
async function openFile(file, serverName = null, sample = null) {
  currentTemplate = serverName;
  const id = ++loadID;
  invalidate(); controls(false);
  inspection = null;
  clearPreview('Reading template…');status('Inspecting…');
  $('fields').replaceChildren();
  $('json').value = $('metadata').textContent = '';
  jsonError('');
  $('warning').hidden = true;
  $('original').hidden = true;
  if (sourceURL) URL.revokeObjectURL(sourceURL);
  try {
    let data = sample?.data;
    if (!file) {
      const [doc, sample] = await Promise.all([fetch('example/invoice.odt'),fetch('example/invoice.json')]);
      if (!doc.ok || !sample.ok) throw new Error('Example unavailable.');
      file = new File([await doc.blob()],'invoice.odt');
      data = await sample.json();
    }
    if (id!==loadID) return;
    template = file;
    const extMatch = file.name.match(/\.(odt|docx)$/i);
    templateExt = extMatch ? extMatch[1].toLowerCase() : 'odt';
    $('file-icon').textContent = templateExt.toUpperCase();
    $('save-doc').textContent = 'Save ' + templateExt.toUpperCase();
    $('name').textContent = file.name;
    $('fileinfo').textContent = 'Drop another .odt or .docx here';
    if (!extMatch || file.size>32*1024*1024) throw new Error('Choose an ODT or DOCX file up to 32 MiB.');
    const result = await (await request('templates/inspect?ast=1&verbose=1&sample=1')).json();
    if (id!==loadID) return;
    inspection = result;
    values = data || result.sample;
    $('original').href = sourceURL = URL.createObjectURL(file);
    $('original').download = file.name;
    $('original').hidden = false;
    $('fileinfo').textContent = result.variables.length+' fields' + (sample?.data ? ' · sample data' : '') + ' · Drop a template to replace';
    const warnings = [...(result.warnings || []), ...(sample?.error ? [sample.error + ', using generated data'] : [])];
    $('warning').textContent = warnings.join(' · ');
    $('warning').hidden = !warnings.length;
    showTab('fields');controls(true);
    if (pdfEnabled && $('live').checked) render();
    else {
      clearPreview(pdfEnabled ? 'Select Render to preview.' : 'PDF is disabled. You can still edit, validate and save ' + templateExt.toUpperCase() + '.');
      status('Template ready');
    }
  } catch(e) {if(id===loadID){clearPreview(e.message,true);status('Could not open template',true);}}
}
$('validate').onclick = async () => {
  const id = version;
  try {
    await request('templates/validate?strict=1',values);
    if(id!==version)return;
    $('validation').className='';$('validation').textContent='Valid data';
  } catch(e) {if(id===version){$('validation').className='bad';$('validation').textContent=e.message;}}
};
function jsonError(message) {
  $('json-error').textContent = message;
  $('json-error').hidden = !message;
  $('json').toggleAttribute('aria-invalid', Boolean(message));
}
// Invalid JSON keeps the last good preview and waits for the next valid edit.
$('json').oninput = () => {
  let obj;
  try {
    obj = JSON.parse($('json').value);
    if (!obj || typeof obj !== 'object'||Array.isArray(obj)) throw new Error('Expected a JSON object.');
  } catch(e) {
    invalidate();controls(false);jsonError(e.message);status('Invalid JSON',true);
    return;
  }
  jsonError('');
  values = obj;changed();
};
tabs.forEach(b=>b.onclick=()=>{if (active==='json'&&$('validate').disabled) return;showTab(b.dataset.view);});
$('fields').onsubmit=e=>e.preventDefault();
$('example').onclick=()=>openFile();
$('pick').onchange=e=>{const f=e.target.files[0];if(f)openFile(f);e.target.value='';};
$('refresh').onclick=render;
$('zoom-in').onclick=()=>step(1);
$('zoom-out').onclick=()=>step(-1);
$('zoom-fit').onclick=()=>setZoom('fit');
$('canvas').addEventListener('wheel', e => {
  if (!(e.ctrlKey || e.metaKey) || !doc) return;
  e.preventDefault(); // pinch on a trackpad arrives as ctrl+wheel
  clearTimeout(wheelTimer);
  wheelTimer = setTimeout(() => step(-e.deltaY), 60);
}, {passive: false});
new ResizeObserver(() => {
  const width = $('canvas').clientWidth;
  if (width === lastWidth) return;
  lastWidth = width;
  clearTimeout(resizeTimer);
  if (zoom === 'fit') resizeTimer = setTimeout(reshow, 120);
}).observe($('canvas'));
$('live').onchange=()=>{if ($('live').checked)render();else clearTimeout(timer);};
$('save-doc').onclick=()=>download(templateExt);
$('pdf').onclick=()=>download('pdf');
window.ondragover=e=>{e.preventDefault();$('overlay').hidden=false;};
window.ondragleave=e=>{if (!e.relatedTarget)$('overlay').hidden=true;};
window.ondrop=e=>{e.preventDefault();$('overlay').hidden=true;if(e.dataTransfer.files[0])openFile(e.dataTransfer.files[0]);};
$('search').onfocus = () => { showChoices(true); loadTemplates(); };
$('search').onblur = () => showChoices(false);
$('search').oninput = () => { activeChoice = 0; showChoices(true); };
$('search').onkeydown = e => {
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    if ($('choices').hidden) return showChoices(true);
    if (matches.length) activeChoice = (activeChoice + (e.key === 'ArrowDown' ? 1 : -1) + matches.length) % matches.length;
    markActive();
  } else if (e.key === 'Enter') {
    e.preventDefault();
    if (matches[activeChoice]) chooseTemplate(matches[activeChoice].name);
  } else if (e.key === 'Escape') {
    if ($('search').value) { $('search').value = ''; drawChoices(); } else $('search').blur();
  }
};
window.addEventListener('keydown', e => {
  if (e.key === '/' && !$('picker').hidden && !e.target.closest('input,textarea,[contenteditable]')) { e.preventDefault(); $('search').focus(); }
});
const templatesLoaded = loadTemplates();
fetch('../docs/',{method:'HEAD'}).then(r=>{$('docs').hidden=!r.ok;}).catch(()=>{});
// Start on the first template in the folder (the list is sorted by name),
// or on the built-in example when there are none or it cannot be opened.
fetch('../health').then(r=>r.json()).then(async info=>{
  pdfEnabled=info.pdf;
  await templatesLoaded;
  if (loadID) return;
  if (serverTemplates.length && await chooseTemplate(serverTemplates[0].name)) return;
  if (!loadID) openFile();
})
.catch(()=>{status('Service unavailable',true);clearPreview('Could not reach the local API.',true);});
