'use strict';
const $ = id => document.getElementById(id);
const tabs = document.querySelectorAll('[data-view]');
const format = value => JSON.stringify(value, null, 2);
const human = key => key.replace(/_/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2').replace(/^./, c => c.toUpperCase());
let template, inspection, values, active = 'fields', pdfEnabled = false;
let sourceURL, previewURL, timer, pending, version = 0, loadID = 0;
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
function clearPreview(reason, error = false) {
  $('preview').hidden = true;
  $('preview').removeAttribute('src');
  if (previewURL) URL.revokeObjectURL(previewURL);
  previewURL = null;
  $('message').hidden = false;
  $('message').textContent = reason;
  $('message').classList.toggle('bad', error);
  $('timing').textContent = '';
}
function controls(ready) {
  $('odt').disabled = $('validate').disabled = !ready;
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
        }, schema.required?.includes(key), path ? path+'.'+key : key);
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
  if (tab==='json') $('json').value = format(values);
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
  if (!pdfEnabled) {status('ODT only');return;}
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
    const blob = await res.blob();
    if (id !== version) return;
    if (navigator.pdfViewerEnabled === false) {
      clearPreview('This browser cannot show an inline PDF. Choose Save PDF to open the result.');
      status('PDF ready');
      return;
    }
    clearPreview('');
    previewURL = URL.createObjectURL(blob);
    $('preview').src = previewURL + '#toolbar=0&view=FitH';
    $('preview').hidden = false;
    $('message').hidden = true;
    $('timing').textContent = [...(res.headers.get('Server-Timing')||'').matchAll(/(odt|pdf);dur=([\d.]+)/g)]
      .map(m=>m[1].toUpperCase()+' '+m[2]+' ms').join('  ·  ');
    status('Preview ready');
  } catch (e) {
    if (id!==version) return;
    clearPreview(e.message,true);status('Render failed',true);
  }
}
async function download(ext) {
  const id = version;
  try {
    const blob = await (await request('render/'+ext,values)).blob();
    if (id!==version) return;
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = template.name.replace(/\.odt$/i,'')+'-rendered.'+ext;
    a.click();
    setTimeout(()=>URL.revokeObjectURL(a.href),30000);
  } catch(e) {if (id===version) status(e.message,true);}
}
async function openFile(file) {
  const id = ++loadID;
  invalidate(); controls(false);
  inspection = null;
  clearPreview('Reading template…');status('Inspecting…');
  $('fields').replaceChildren();
  $('json').value = $('metadata').textContent = '';
  $('warning').hidden = true;
  $('original').hidden = true;
  if (sourceURL) URL.revokeObjectURL(sourceURL);
  try {
    let data;
    if (!file) {
      const [doc, sample] = await Promise.all([fetch('example/invoice.odt'),fetch('example/invoice.json')]);
      if (!doc.ok || !sample.ok) throw new Error('Example unavailable.');
      file = new File([await doc.blob()],'invoice.odt');
      data = await sample.json();
    }
    if (id!==loadID) return;
    template = file;
    $('name').textContent = file.name;
    $('fileinfo').textContent = 'Drop another .odt here';
    if (!/\.odt$/i.test(file.name) || file.size>32*1024*1024) throw new Error('Choose an ODT file up to 32 MiB.');
    const result = await (await request('templates/inspect?ast=1')).json();
    if (id!==loadID) return;
    inspection = result;
    values = data || seed(result.schema);
    $('original').href = sourceURL = URL.createObjectURL(file);
    $('original').download = file.name;
    $('original').hidden = false;
    $('fileinfo').textContent = result.variables.length+' fields · Drop an ODT to replace';
    $('warning').textContent = (result.warnings || []).join(' · ');
    $('warning').hidden = !result.warnings?.length;
    showTab('fields');controls(true);
    if (pdfEnabled && $('live').checked) render();
    else {
      clearPreview(pdfEnabled ? 'Select Render to preview.' : 'PDF is disabled. You can still edit, validate and save an ODT.');
      status('Template ready');
    }
  } catch(e) {if(id===loadID){clearPreview(e.message,true);status('Could not open template',true);}}
}
$('validate').onclick = async () => {
  const id = version;
  try {
    await request('templates/validate',values);
    if(id!==version)return;
    $('validation').className='';$('validation').textContent='Valid data';
  } catch(e) {if(id===version){$('validation').className='bad';$('validation').textContent=e.message;}}
};
$('json').oninput = () => {
  try {
    const obj = JSON.parse($('json').value);
    if (!obj || typeof obj !== 'object'||Array.isArray(obj)) throw new Error('Expected a JSON object.');
    values = obj;changed();
  } catch(e) {invalidate();controls(false);clearPreview(e.message,true);status('Invalid JSON',true);}
};
tabs.forEach(b=>b.onclick=()=>{if (active==='json'&&$('validate').disabled) return;showTab(b.dataset.view);});
$('fields').onsubmit=e=>e.preventDefault();
$('example').onclick=()=>openFile();
$('pick').onchange=e=>{const f=e.target.files[0];if(f)openFile(f);e.target.value='';};
$('refresh').onclick=render;
$('live').onchange=()=>{if ($('live').checked)render();else clearTimeout(timer);};
for (const ext of ['odt','pdf']) $(ext).onclick=()=>download(ext);
window.ondragover=e=>{e.preventDefault();$('overlay').hidden=false;};
window.ondragleave=e=>{if (!e.relatedTarget)$('overlay').hidden=true;};
window.ondrop=e=>{e.preventDefault();$('overlay').hidden=true;if(e.dataTransfer.files[0])openFile(e.dataTransfer.files[0]);};
fetch('../docs/',{method:'HEAD'}).then(r=>{$('docs').hidden=!r.ok;}).catch(()=>{});
fetch('../health').then(r=>r.json()).then(info=>{pdfEnabled=info.pdf;if (!loadID)openFile();})
.catch(()=>{status('Service unavailable',true);clearPreview('Could not reach the local API.',true);});
