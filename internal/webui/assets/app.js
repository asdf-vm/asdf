'use strict';
const $ = id => document.getElementById(id);
const token = document.querySelector('meta[name="asdf-token"]').content;
let installVersions = [], versionRequest = 0;
let state = {tools: []}, pendingAction, busy = false, pollActive = false, previousRunning = false;
const kinds = {nodejs:['JS','JavaScript runtime','#408654','#edf7ef'],python:['Py','Python runtime','#487bac','#edf4fb'],golang:['Go','Go toolchain','#3594a9','#edf8fb'],ruby:['Rb','Ruby runtime','#b65d66','#fcf0f1'],java:['Jv','Java runtime','#b37c40','#fdf5ec'],rust:['Rs','Rust toolchain','#8e7161','#f7f2ee'],elixir:['Ex','Elixir runtime','#8963aa','#f5effb']};
function element(tag, className, text) { const el = document.createElement(tag); if (className) el.className = className; if (text !== undefined) el.textContent = text; return el; }
function toast(message) { $('toast').textContent = message; $('toast').hidden = false; clearTimeout(toast.timer); toast.timer = setTimeout(() => $('toast').hidden = true, 7000); }
async function api(path, options = {}) {
 const response = await fetch('/api/' + path, {...options, headers: {'X-ASDF-Token':token, 'Content-Type':'application/json'}});
 if (!response.ok) throw new Error(await response.text());
 return response.json();
}
function showView(name) {
 for (const view of ['tools','activity','environment']) $(view+'-view').hidden = view !== name;
 document.querySelectorAll('[data-view]').forEach(button => button.classList.toggle('active', button.dataset.view === name));
 $('breadcrumb').textContent = {tools:'工具与版本',activity:'操作日志',environment:'环境信息'}[name];
}
function button(text, action, className='text-button') {
 const b = element('button',className,text); b.type = 'button'; b.disabled = busy; b.dataset.operation = 'true'; b.addEventListener('click',action); return b;
}
function render() {
 const query = $('search').value.trim().toLowerCase();
 const tools = state.tools.filter(t => t.name.includes(query));
 $('tool-count').textContent = state.tools.length;
 $('version-count').textContent = state.tools.reduce((count,t) => count+t.installed.length,0);
 $('active-count').textContent = state.tools.filter(t=>t.current.length).length;
 $('nav-count').textContent = state.tools.length;
 $('result-count').textContent = tools.length;
 $('tools').replaceChildren();
 $('empty').hidden = state.tools.length !== 0;
 if (state.tools.length && !tools.length) $('tools').append(element('div','empty','没有匹配的工具，请尝试其他名称。'));
 for (const t of tools) {
  const [symbol,kind,color,tint] = kinds[t.name] || [t.name.slice(0,2).toUpperCase(),'Runtime plugin','#6976ac','#f0f2fa'];
  const card = element('article','tool-card');
  const top = element('div','card-top'), icon = element('div','tool-icon',symbol);
  icon.style.setProperty('--color',color); icon.style.setProperty('--tint',tint);
  const title = element('div'); title.append(element('div','tool-name',t.name),element('div','tool-kind',kind));
  top.append(icon,title,element('span','tool-state'+(t.missing.length?' missing':t.current.length?' configured':''),t.missing.length?'版本待安装':t.current.length?'已配置':'未配置'));
  const current = element('div','current-block'), value = element('div');
  value.append(element('small','','当前生效版本'),element('strong','',t.current.join(' / ') || '尚未设置'));
  current.append(value,element('span','current-label','CURRENT'));
  const source = element('div','source'+(!t.error && !t.source?' source-default':''),t.error || t.source || '选择已安装版本，为项目配置运行时'); source.title = source.textContent;
  const versionsHeading = element('div','versions-heading');
  versionsHeading.append(element('span','','已安装版本 · '+t.installed.length),button('查看可用版本',()=>openDialog('install',t.name)));
  card.append(top,current,source,versionsHeading);
  if (t.missing.length) card.append(element('p','missing-note','配置版本尚未安装：'+t.missing.join('、')));
  for (const v of t.installed) {
   const row = element('div','version-row'); row.append(element('code','',v));
   if (t.current.includes(v)) row.append(element('span','selected','生效中'));
   const actions = element('div','row-actions');
   actions.append(button('设为版本',()=>openDialog('set',t.name,v)),button('卸载',()=>openDialog('uninstall',t.name,v),'text-button remove'));
   row.append(actions); card.append(row);
  }
  if (!t.installed.length) card.append(element('div','no-version','尚未安装版本'));
  const footer = element('div','card-footer');
  footer.append(button('＋ 安装版本',()=>openDialog('install',t.name,t.missing[0] || ''),'install-button'),button('更新插件',()=>openDialog('update',t.name)));
  card.append(footer); $('tools').append(card);
 }
}
async function refresh() {
 $('refresh').disabled = true;
 try {
  state = await api('state');
  $('loading').hidden = true;
  $('project-path').textContent = state.directory;
  $('sidebar-version').textContent = 'asdf '+state.version;
  const details = $('environment-details'); details.replaceChildren();
  for (const [label,value] of [['asdf 版本',state.version],['项目目录',state.directory],['数据目录',state.dataDir],['服务地址',location.origin]]) details.append(element('dt','',label),element('dd','',value));
  render();
  renderCatalog();
 } catch (error) { $('loading').hidden = true; toast('读取环境失败：'+error.message); }
 finally { $('refresh').disabled = false; }
}
function openDialog(action,name='',version='') {
 pendingAction = {action,name,version};
 const titles = {add:'添加工具插件',install:'安装运行时版本',set:'设置生效版本',uninstall:'卸载运行时版本',update:'更新工具插件'};
 $('dialog-title').textContent = titles[action];
 $('dialog-description').textContent = action === 'add' ? '输入 asdf 插件名称，从插件索引中添加。首次使用需要网络连接。' : '工具：'+name+(action === 'update'?' · 从远程仓库更新插件定义。':'');
 $('plugin-name').value = name; $('plugin-name').disabled = action !== 'add';
 $('name-field').hidden = action !== 'add';
 $('tool-version').value = version; $('tool-version').required = ['install','set','uninstall'].includes(action);
 $('tool-version').disabled = !['install','set','uninstall'].includes(action);
 $('tool-version').readOnly = action === 'uninstall';
 $('version-field').hidden = !['install','set','uninstall'].includes(action);
 $('scope-field').hidden = action !== 'set'; $('scope').value = 'project';
 $('action-warning').hidden = !['set','uninstall'].includes(action);
 $('action-warning').textContent = action === 'uninstall' ? '此操作会删除该版本的本地安装文件。使用此版本的项目可能需要重新安装。' : '将写入对应目录的版本配置文件。已有的环境变量覆盖仍然优先，请查看卡片上的实际生效版本与来源。';
 $('dialog-submit').textContent = action === 'uninstall'?'确认卸载':'确认';
 $('version-help').hidden = action !== 'install';
 $('version-retry').hidden = action !== 'install';
 $('available-versions').replaceChildren(); installVersions = []; versionRequest++;
 if (action === 'install') {
  if (!version) $('tool-version').value = 'latest';
  loadVersions(name);
 }
 $('action-dialog').showModal();
 setTimeout(()=>(action === 'add'?$('plugin-name'):action === 'install'?$('tool-version'):$('dialog-submit')).focus(),0);
}
async function run(action) {
 try {
  await api('action',{method:'POST',body:JSON.stringify(action)});
  busy = true; previousRunning = true; render();
  if (action.action === 'available') showView('activity');
  poll();
 } catch (error) { toast('操作未启动：'+error.message); }
}
async function poll() {
 if (pollActive) return;
 pollActive = true;
 try {
  const job = await api('job'); const wasBusy = busy; busy = job.running;
  document.querySelectorAll('[data-operation], #add-plugin, #empty-add').forEach(b=>b.disabled=busy);
  if (wasBusy !== busy) renderCatalog();
  $('job-status').textContent = job.running?'正在执行…':job.error?'操作失败':job.command?'操作完成':'暂无操作';
  $('job-command').textContent = job.command;
  $('job-output').textContent = job.output || (job.running?'正在等待命令输出…':'暂无输出');
  if (job.error) $('job-output').textContent += '\n\n'+job.error;
  $('job-banner').hidden = !job.command;
  $('banner-text').textContent = job.running?'正在执行 · '+job.command:job.error?'操作失败，请查看日志':'操作完成 · '+job.command;
  if (previousRunning && !job.running) { await refresh(); if(job.error) toast('操作失败，请在操作日志中查看原因。'); }
  previousRunning = job.running;
 } catch(error) { toast('无法获取操作状态：'+error.message); }
 finally { pollActive=false; setTimeout(poll,busy?700:3000); }
}
$('action-form').addEventListener('submit',event=>{
 event.preventDefault();
 if (pendingAction.action === 'install') {
  const v = $('tool-version').value.trim();
  if (v === 'stable') $('tool-version').value = 'latest';
  else if (installVersions.length && !installVersions.includes(v) && v !== 'latest' && !v.startsWith('latest:') && !v.startsWith('ref:')) {
   toast('请选择列表中的具体版本，或输入 latest 安装最新稳定版。'); return;
  }
 }
 const action = {...pendingAction,name:$('plugin-name').value.trim(),version:$('tool-version').value.trim(),scope:$('scope').value};
 $('action-dialog').close(); run(action);
});
for(const id of ['dialog-close','dialog-cancel']) $(id).addEventListener('click',()=>$('action-dialog').close());
for(const id of ['add-plugin','empty-add']) $(id).addEventListener('click',()=>openCatalog());
$('refresh').addEventListener('click',refresh);
$('search').addEventListener('input',render);
$('show-log').addEventListener('click',()=>showView('activity'));
document.querySelectorAll('[data-view]').forEach(b=>b.addEventListener('click',()=>showView(b.dataset.view)));


let catalog = [], catalogLoaded = false, catalogLoading = false, catalogError = '';
function renderCatalog() {
 if ($('catalog-dialog').open === false) return;
 const query = $('catalog-search').value.trim().toLowerCase();
 const installed = new Set(state.tools.map(t=>t.name));
 const matches = catalog.filter(p=>(p.name+' '+p.url).toLowerCase().includes(query));
 $('catalog-list').replaceChildren();
 $('catalog-reload').disabled = catalogLoading || busy;
 $('catalog-status').textContent = catalogLoading ? '正在加载插件索引，首次加载可能需要联网，请稍候…' : catalogError || (catalogLoaded ? `共 ${catalog.length} 个插件，匹配 ${matches.length} 个` : '');
 if (catalogLoading || catalogError) return;
 if (!matches.length) $('catalog-list').append(element('p','empty','没有匹配的插件，请换个关键词。'));
 for (const p of matches) {
  const row = element('article','catalog-row'), info = element('div','catalog-info');
  info.append(element('strong','',p.name),element('small','',p.url));
  const added = installed.has(p.name);
  const add = button(added?'已添加':'添加插件',async()=>{
   $('catalog-dialog').close();
   await run({action:'add',name:p.name});
  },added?'secondary':'primary');
  add.disabled = added || busy;
  add.setAttribute('aria-label', added ? p.name+' 已添加' : '添加 '+p.name);
  row.append(info,add); $('catalog-list').append(row);
 }
}
async function loadCatalog() {
 if (catalogLoading) return;
 catalogLoading = true; catalogError = ''; renderCatalog();
 try { catalog = await api('plugins'); catalogLoaded = true; }
 catch(error) { catalogError = error.message; }
 finally { catalogLoading = false; renderCatalog(); }
}
function openCatalog() {
 $('catalog-dialog').showModal();
 $('catalog-search').focus(); renderCatalog();
 if (!catalogLoaded) loadCatalog();
}
$('catalog-search').addEventListener('input',renderCatalog);
$('catalog-reload').addEventListener('click',loadCatalog);
$('catalog-close').addEventListener('click',()=>$('catalog-dialog').close());
$('catalog-manual').addEventListener('click',()=>{ $('catalog-dialog').close(); openDialog('add'); });

refresh(); poll();

async function loadVersions(name) {
 const requestId = ++versionRequest;
 $('version-help').textContent = '正在加载可安装版本…可直接使用 latest 安装最新稳定版。';
 $('version-retry').disabled = true;
 try {
  const versions = await api('versions?name='+encodeURIComponent(name));
  if (requestId !== versionRequest) return;
  installVersions = versions;
  $('available-versions').replaceChildren(element('option',''));
  $('available-versions').firstChild.value = 'latest';
  for (const version of [...versions].reverse()) {
   const option = element('option'); option.value = version; $('available-versions').append(option);
  }
  $('version-help').textContent = versions.length ? `已加载 ${versions.length} 个版本。点击输入框浏览，输入关键词筛选；latest 表示最新稳定版。` : '插件未返回版本列表，可使用 latest 或重试。';
 } catch(error) {
  if (requestId !== versionRequest) return;
  $('version-help').textContent = error.message;
 } finally { if (requestId === versionRequest) $('version-retry').disabled = false; }
}
$('version-retry').addEventListener('click',()=>loadVersions(pendingAction.name));
