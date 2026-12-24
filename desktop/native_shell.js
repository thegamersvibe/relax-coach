(() => {
'use strict';
const $ = id => document.getElementById(id);
const token = document.body.dataset.token;
const pending = new Map();
let sequence = 0;
// Each method is an explicit asynchronous Go binding, not an HTTP endpoint.
function call(method, ...params) {
  return new Promise((resolve,reject) => {
    const id = ++sequence;
    pending.set(id,{resolve,reject});
    window.chrome.webview.postMessage(JSON.stringify({id,method,params,token}));
  });
}
window.chrome.webview.addEventListener('message', event => {
  const msg = event.data;
  if (!msg || msg.kind !== 'native-response') return;
  const p = pending.get(msg.id);
  if (!p) return;
  pending.delete(msg.id);
  msg.error ? p.reject(new Error(msg.error)) : p.resolve(msg.result);
});
const rc = Object.freeze({
  guildUploadStatus: () => call('guildUploadStatus'),
  guildUploadNotice: () => call('guildUploadNotice'),
  linkCompanion: () => call('linkCompanion'),
  setRaidUpload: enabled => call('setRaidUpload',String(enabled)),
  retryRaidUpload: () => call('retryRaidUpload'),
  queueRaidUpload: paths => call('queueRaidUpload',JSON.stringify(paths)),
  uploadRaidLog: path => call('uploadRaidLog',path),
  refresh: () => call('reportRefresh'),
  raidPage: () => call('raidPage'),
  raidOpen: path => call('raidOpen', path),
  scoreRemovedLog: () => call('scoreRemovedLog'),
  raidNight: index => call('raidNight', index),
  raidOfficerFile: path => call('raidOfficerFile', path),
  raidChooseLog: () => call('raidChooseLog'),
  raidImportReport: report => call('raidImportReport',JSON.stringify(report)),
  raidChooseOfficer: () => call('raidChooseOfficer'),
  setGame: path => call('setGame',path),
  selectAccount: id => call('selectAccount',id),
  setWowheadNames: enabled => call('setWowheadNames',String(enabled)),
  chooseGame: () => call('chooseGame'),
  checkAddon: () => call('checkAddon'),
  applyAddon: version => call('applyAddon',version),
  checkApp: () => call('checkApp'),
  checkAppStartup: () => call('checkAppStartup'),
  applyApp: version => call('applyApp',version),
  appReady: () => call('appReady'),
  openExternal: url => call('openExternal',url),
  extraList: () => call('extraList'),
  checkExtra: id => call('checkExtra',id),
  applyExtra: (id,version) => call('applyExtra',id+'@'+version),
  appPlacement: () => call('appPlacement'),
  installAppCopy: () => call('installAppCopy'),
  repairAppLinks: list => call('repairAppLinks',list),
  openInstalledApp: () => call('openInstalledApp'),
  afterAppUpdate: () => call('afterAppUpdate'),
  gameState: () => call('gameState')
});
// Guild-upload replies carry their own sequence; a slow read cannot undo an opt-out.
let uploadSnapshot = null, uploadSaving = false, uploadActionBusy = false, uploadReading = false, uploadNoticeAsked = false;
const olderUpload = s => uploadSnapshot && typeof s.Seq === 'number' && s.Seq < uploadSnapshot.Seq;
// Upload log (server scoring) is offered to every linked guild member (member,
// officer or admin) only when Go's ServerScoring is true: the build's switch is
// on and this session's /me said the site scores uploaded logs (off or not
// known yet is false). The Upload log button and the empty-queue Retry line
// both follow it (#172).
const uploadMember = s => s.Role === 'member' || s.Role === 'officer' || s.Role === 'admin';
const uploadOnlyFor = s => s.ServerScoring === true && uploadMember(s);
function displayUpload(s) {
  if (!s || typeof s.Enabled !== 'boolean') return;
  if (olderUpload(s)) return;
  uploadSnapshot = s;
  if (!uploadSaving) $('raid-upload-enabled').checked = s.Enabled;
  $('raid-upload-enabled').disabled = uploadSaving;
  $('raid-upload-link').disabled = uploadActionBusy || !s.Enabled || s.Linking;
  $('raid-upload-retry').disabled = uploadActionBusy || !s.Linked || !s.Enabled || s.Busy;
  $('raid-upload-queue').disabled = uploadActionBusy || !s.Linked || !s.Enabled;
  // Upload log (server scoring) is the member default only in a build where
  // the site scores uploads; otherwise the queue action stays as it was.
  const uploadOnly = uploadOnlyFor(s);
  $('raid-upload-log').hidden = !uploadOnly;
  $('raid-upload-log-note').hidden = !uploadOnly;
  // A build with the switch on while the site does not say it scores uploaded
  // logs: a member sees the short reason Go sends; the default build sends none.
  const uploadOnlyOff = !uploadOnly && typeof s.UploadOnlyNote === 'string' && s.UploadOnlyNote !== '' && uploadMember(s);
  $('raid-upload-log-off').textContent = uploadOnlyOff ? s.UploadOnlyNote : '';
  $('raid-upload-log-off').hidden = !uploadOnlyOff;
  // The night-file rules describe Process on this PC; with Upload log shown the
  // note above says which action needs a night file (#163 d).
  $('raid-upload-night-rule').hidden = uploadOnly;
  $('raid-upload-raw-rule').hidden = uploadOnly;
  $('raid-upload-log').disabled = uploadActionBusy || !s.Linked || !s.Enabled;
  $('raid-upload-queue').textContent = uploadOnly ? 'Process on this PC' : 'Queue saved raid night and log';
  $('raid-upload-link-status').textContent = s.LinkMessage || '';
  if (!uploadSaving) $('raid-upload-status').textContent = s.Message || (s.Linked ? 'Linked.' : 'Not linked. No uploads.');
  // Settings shows the queue notice too: the Raids page is absent for an
  // account without a local Raids view.
  for (const id of ['raid-pack-status','raid-upload-pack-status']) {
    const packStatus = $(id);
    if (packStatus) { packStatus.textContent = s.PackMessage || ''; packStatus.hidden = !s.PackMessage; }
  }
  // A removed upload-only job's log (Go keeps its path while the notice is
  // shown): Score on this PC runs the normal score path, which needs the Raids view.
  const removedLog = !!s.PackMessage && typeof s.RemovedLog === 'string' && s.RemovedLog !== '' && !!$('nav-raids');
  for (const id of ['raid-score-removed','raid-upload-score-removed']) {
    const button = $(id);
    if (button) { button.hidden = !removedLog; button.disabled = uploadActionBusy; }
  }
  if (s.Linked && !uploadNoticeAsked) {
    uploadNoticeAsked = true;
    rc.guildUploadNotice().then(note=>{
      if (typeof note === 'string' && note) {
        $('raid-upload-notice').textContent = note;
        $('raid-upload-notice').hidden = false;
      }
    }).catch(err=>{ uploadNoticeAsked = false; $('raid-upload-status').textContent = err.message; });
  }
}
async function readUploadStatus() {
  if (uploadReading) return;
  uploadReading = true;
  try { displayUpload(await rc.guildUploadStatus()); }
  catch(err) { $('raid-upload-status').textContent = err.message; }
  finally { uploadReading = false; }
}
$('raid-upload-enabled').addEventListener('change',async()=>{
  if (uploadSaving) return;
  const enabled = $('raid-upload-enabled').checked;
  uploadSaving = true; $('raid-upload-enabled').disabled = true;
  try { const s = await rc.setRaidUpload(enabled); uploadSaving = false; displayUpload(s); }
  catch(err) { uploadSaving = false; if (uploadSnapshot) displayUpload(uploadSnapshot); $('raid-upload-status').textContent = err.message; }
  finally { uploadSaving = false; $('raid-upload-enabled').disabled = false; }
});
async function uploadAction(fn) {
  if (uploadActionBusy) return;
  uploadActionBusy = true;
  if (uploadSnapshot) displayUpload(uploadSnapshot);
  // A reply older than the shown status is not displayed; repaint the shown one
  // so the controls disabled for this action are released now, not at the next poll.
  try { const s = await fn(); uploadActionBusy = false; displayUpload(s); if (uploadSnapshot && uploadSnapshot !== s) displayUpload(uploadSnapshot); }
  catch(err) { uploadActionBusy = false; if (uploadSnapshot) displayUpload(uploadSnapshot); $('raid-upload-status').textContent = err.message; }
  finally { uploadActionBusy = false; }
}
$('raid-upload-link').addEventListener('click',()=>uploadAction(rc.linkCompanion));
// The Settings actions' own result line. The five-second status poll rewrites
// raid-upload-status, so an outcome the user must read cannot live there.
function uploadResult(text) { $('raid-upload-result').textContent=text; $('raid-upload-result').hidden=!text; }
const unscoredText="This combat log hasn't been scored yet. Score it first, then upload.";
const noRaidsText=unscoredText+' Scoring runs on the Raids tab of the selected account. Open the report of an account with a character in the guild\'s top two ranks, wait for it to load, then try again.';
$('raid-upload-retry').addEventListener('click',()=>{
 uploadResult('');
 uploadAction(async()=>{
  const s=await rc.retryRaidUpload();
  // Only a reply at least as new as the shown status may say the queue is empty.
  // Upload log queues a log that was never scored here, so with it offered
  // the line names both ways a log gets queued (#172).
  if (s && s.Pending===0 && !olderUpload(s)) uploadResult(uploadOnlyFor(s)
   ? 'Nothing is queued to retry. A combat log is queued after it is scored on the Raids tab or sent with Upload log.'
   : 'Nothing is queued to retry. A combat log is queued only after it is scored on the Raids tab.');
  return s;
 });
});
$('raid-upload-queue').addEventListener('click',()=>{
 const nightPath=$('night-upload-path').value, logPath=$('raw-upload-path').value;
 uploadResult('');
 // A log that was never scored has no night file. Score it through the same
 // route as Raids → Open path: scoring saves the night file and queues its raid
 // nights itself, so this action queues nothing of its own.
 if (!nightPath.trim() && logPath.trim()) {
  if (!$('nav-raids')) {
   uploadResult(noRaidsText);
   return;
  }
  scoreThenQueue(()=>rc.raidOpen(logPath));
  return;
 }
 if (/\.txt$/i.test(nightPath.trim()) && !logPath.trim()) {
  uploadResult('That is a combat log. Put it in the Combat log box and leave the night file empty to score it first.');
  return;
 }
 if (!/(?:^|[\\/])(?:night|raid)-[^\\/]+\.json$/.test(nightPath)) {
  $('raid-upload-status').textContent='Only raid night files (night-*.json or raid-*.json) can be uploaded. Dungeon night files are skipped.';
  return;
 }
 uploadAction(()=>rc.queueRaidUpload({nightPath,logPath:$('raw-upload-path').value}));
});
// Scores a log through the Raids view (open: Raids → Open path, or the removed
// upload-only job's log): scoring saves the night file and queues its raid
// nights itself, so nothing else is queued here.
function scoreThenQueue(open) {
  uploadResult('Scoring this combat log first…');
  uploadAction(async()=>{
   const shown=await requestRaid(open);
   // raidOpen renders a read or parse failure as a page without a night;
   // data-raid-failed="config" marks raid rules that did not load instead.
   const failed=shown && document.querySelector('#raids-view [data-raid-failed]');
   const next=failed && failed.dataset.raidFailed==='config'
    ? 'The raid rules could not be loaded, so no combat log can be scored. Restart Relax Coach to load them again; if this message stays, update the app.'
    : 'Fix the log or choose another one, then try again.';
   if (failed) uploadResult('Scoring failed: '+failed.textContent.trim().replace(/\.$/,'')+'. Nothing was queued. '+next);
   // Not shown: superseded by a newer Raids view, refused or cancelled, so the
   // outcome is unknown here and the log may well have been scored.
   else uploadResult(shown ? 'This combat log was scored on the Raids tab. The Raids page shows each night it found and whether it was saved and queued for upload.' : "The scoring result wasn't shown here; check the Raids tab and the upload status before trying again. A message at the top of the page gives the reason when there is one; after switching account or folder, wait for the report to load first.");
   return rc.guildUploadStatus();
  });
}
document.addEventListener('click',event=>{
 if (event.target.closest('#raid-score-removed, #raid-upload-score-removed')) { uploadResult(''); scoreThenQueue(rc.scoreRemovedLog); }
});
$('raid-upload-log').addEventListener('click',()=>{
 const logPath=$('raw-upload-path').value;
 uploadResult('');
 if (!logPath.trim()) {
  uploadResult('Put the combat log in the Combat log box.');
  return;
 }
 uploadAction(async()=>{
  // A partial success (a night left out) keeps its omission on the result
  // line, which the status poll does not rewrite (#163 d).
  try { const s = await rc.uploadRaidLog(logPath); if (s && s.Result) uploadResult(s.Result); return s; }
  catch(err) { uploadResult(err.message); throw err; }
 });
});
setInterval(readUploadStatus,5000); // Local status only; all networking stays in Go.

// One vocabulary for every addon (Relax Coach bundle and More addons):
// Install when the addon is not there yet, otherwise Update.
const verb = install => install ? 'Install' : 'Update';
// WoW can stay open (1.5.2); the result says whether /reload is enough.
const clickThen = install => ' Click '+verb(install)+'. WoW can stay open.';
const progressText = 'Downloading, verifying and installing… Do not force-close the application.';
const failText = (install,err) => verb(install)+' failed: '+err.message+' Check again before retrying.';
let offer = null, appOffer = null, busy = false, refreshing = false, restarting = false;
let wowheadSaving = false, wowheadRevision = 0, wowheadFolderError = null;
// Reads asked for while busy run once the UI is free again (see updateButtons).
let startupCheckPending = false, extrasPending = false;
let healthPending = false, healthSent = false;
// Two animation frames follow a successful Go report RPC and DOM rendering.
// This is startup health, not an idle heartbeat or a page-load acknowledgement.
function acknowledgeRenderedShell() {
  if (healthPending || healthSent) return;
  healthPending = true;
  requestAnimationFrame(()=>requestAnimationFrame(async()=>{
    try { const note = await rc.appReady(); healthSent = true; restoreNotice(note); }
    catch(err) { $('app-update-status').textContent = 'Startup verification failed: '+err.message; }
    finally { healthPending = false; }
  }));
}
let reportGeneration = 0, switchingFolder = false, switchingAccount = false;
let lastReport = null;
// Snapshot the Go-rendered report before interaction, using its escaped context.
let renderedReport = {
  HTML: $('report-body').innerHTML,
  Game: $('report-body').dataset.game,
  Account: $('report-body').dataset.account
};
// Short confirmations clear after a few seconds; errors stay until the next
// message. The app update notice has its own line, so nothing overwrites it.
let messageTimer = 0;
function message(text, short = false) {
  clearTimeout(messageTimer);
  $('global-status').textContent = text;
  if (short) messageTimer = setTimeout(()=>{ $('global-status').textContent = ''; }, 6000);
}
function restoreNotice(text) {
  if (typeof text !== 'string') return;
  // Startup runs once. An earlier report can arrive after its receipt; it must
  // not erase the startup result with its pre-restore empty snapshot.
  if (!text && healthSent) return;
  $('restore-notice').textContent = text; $('restore-notice').hidden = !text;
}
function updateNotice(text) { $('update-notice').textContent = text; $('update-notice').hidden = !text; }
// Release notes are Markdown on GitHub; show them as plain text (still inert).
function plainNotes(text) {
  return String(text || '').split('\n').map(line => line
    .replace(/^\s{0,3}#{1,6}\s+/,'')
    .replace(/^(\s*)[-*+]\s+/,'$1• ')
    .replace(/\*\*(.+?)\*\*/g,'$1').replace(/__(.+?)__/g,'$1')
    .replace(/`([^`]+)`/g,'$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g,'$1')).join('\n');
}
let userNavigated = false, initialViewChosen = false, placement = null, pendingReplace = [];
const autoChecked = new Set();
function show(view) {
  $('setup-view').hidden = view !== 'setup';
  $('report-view').hidden = view !== 'report';
  $('update-view').hidden = view !== 'update';
  $('farm-view').hidden = view !== 'farm';
  $('settings-view').hidden = view !== 'settings';
  if ($('raids-view')) $('raids-view').hidden = view !== 'raids';
  if ($('nav-raids')) {
    $('nav-raids').classList.toggle('active',view === 'raids');
    if (view === 'raids') $('nav-raids').setAttribute('aria-current','page');
    else $('nav-raids').removeAttribute('aria-current');
  }
  for (const name of ['setup','report','farm','update','settings']) {
    $('nav-'+name).classList.toggle('active',name === view);
    if (name === view) $('nav-'+name).setAttribute('aria-current','page');
    else $('nav-'+name).removeAttribute('aria-current');
  }
}
function runDeferred() {
  if (busy || restarting) return;
  if (extrasPending) { extrasPending = false; loadExtras(); }
  if (startupCheckPending && !busy) { startupCheckPending = false; startupAppCheck(); }
}
function updateButtons() {
  // Every busy=false path calls this; a microtask lets its finally finish first.
  if (!busy && (startupCheckPending || extrasPending)) queueMicrotask(runDeferred);
  const disabled = document.body.dataset.updatesDisabled === 'true';
  $('refresh').disabled = refreshing || switchingFolder || switchingAccount;
  $('wowhead-names').disabled = busy || wowheadSaving || !lastReport;
  $('account-select').disabled = busy || !lastReport || !(lastReport.Accounts || []).length;
  $('check-app-update').disabled = busy || disabled;
  $('apply-app-update').disabled = busy || disabled || !appOffer || !appOffer.Available;
  $('check-update').disabled = busy || disabled;
  $('apply-update').disabled = busy || disabled || !offer || !offer.Available;
  $('setup-install').disabled = busy || disabled || !offer || !offer.Available;
  for (const id of ['browse-folder','use-folder','game-path','setup-browse','setup-app-install','setup-app-open','setup-app-repair','settings-keep']) $(id).disabled = busy;
  $('settings-replace').disabled = busy || !replaceChoice().length;
  $('settings-repair').disabled = busy || !linksNeedRepair();
  $('update-all').disabled = busy || disabled;
  explainDisabled(disabled);
  renderBundleLabels();
  for (const b of document.querySelectorAll('#extra-list button')) {
    const o = extraOffers[b.dataset.id];
    b.disabled = busy || disabled || (b.dataset.role === 'apply' && !(o && o.Available));
  }
}
// U20: a disabled main button says why (title, read by screen readers too).
function why(id, reason) {
  const b = $(id);
  if (b.disabled && reason) b.title = reason; else b.removeAttribute('title');
}
function explainDisabled(disabled) {
  const wait = busy ? 'Wait for the current step to finish.' : '', off = disabled ? 'Updates are disabled by -no-update.' : '';
  const game = lastReport && lastReport.Game;
  why('apply-update', wait || off || (!offer ? 'Click Check first.' : offer.NeedsApp ? 'Update the app first.' : 'No newer version to install.'));
  why('setup-install', wait || off || (!game ? 'Choose your game folder first (step 2).' : !offer ? 'Checking the latest release…' : 'No newer version to install.'));
  why('apply-app-update', wait || off || (!appOffer ? 'Click Check App Update first.' : 'No newer app version.'));
  why('update-all', wait || off);
  why('settings-repair', wait || (canLink() ? 'Every shortcut is in place.' : 'Install Relax Coach first (Get started, step 1).'));
}
const extraOffers = {};
function extraRow(item) {
  let row = document.getElementById('extra-'+item.ID);
  if (!row) {
    row = document.createElement('div');
    row.id = 'extra-'+item.ID; row.className = 'extra';
    const h = document.createElement('h4'); h.className = 'extra-name';
    const title = document.createElement('span'); title.className = 'extra-title';
    const badge = document.createElement('span'); badge.className = 'extra-badge'; badge.textContent = 'Alpha';
    badge.title = 'Alpha: new and only lightly tested in game'; badge.hidden = true;
    h.append(title, badge);
    const p = document.createElement('p'); p.className = 'subtle extra-blurb';
    const blurb = document.createElement('span'); blurb.className = 'extra-blurb-text';
    const alpha = document.createElement('span'); alpha.className = 'extra-alpha';
    alpha.textContent = 'Alpha: new and only lightly tested in game'; alpha.hidden = true;
    p.append(blurb, alpha);
    const dl = document.createElement('dl'); dl.className = 'versions';
    for (const [k,label] of [['installed','Installed'],['offered','Latest']]) {
      const d = document.createElement('div'); const dt = document.createElement('dt'); dt.textContent = label;
      const dd = document.createElement('dd'); dd.className = 'extra-'+k; d.append(dt,dd); dl.append(d);
    }
    const actions = document.createElement('div'); actions.className = 'actions';
    const check = document.createElement('button'); check.className = 'secondary'; check.textContent = 'Check';
    check.dataset.id = item.ID; check.dataset.role = 'check';
    const apply = document.createElement('button'); apply.className = 'primary'; apply.textContent = 'Install';
    apply.dataset.id = item.ID; apply.dataset.role = 'apply';
    actions.append(check, apply);
    const status = document.createElement('p'); status.className = 'status extra-status'; status.setAttribute('role','status');
    row.append(h,p,dl,actions,status);
    $('extra-list').append(row);
    check.addEventListener('click',()=>checkExtra(item.ID));
    apply.addEventListener('click',()=>applyExtra(item.ID));
  }
  row.querySelector('.extra-title').textContent = item.Name;
  row.querySelector('.extra-blurb-text').textContent = item.Blurb || '';
  // Alpha: display only (a badge and one note line); install and update are unchanged
  row.querySelector('.extra-badge').hidden = !item.Alpha;
  row.querySelector('.extra-alpha').hidden = !item.Alpha;
  row.dataset.problem = item.Problem ? '1' : '';
  row.querySelector('.extra-installed').textContent = item.Problem ? 'Unrecognized' : (item.InstalledVersion === '0.0.0' ? 'Not installed' : item.InstalledVersion);
  if (item.Problem && !extraOffers[item.ID]) row.querySelector('.extra-status').textContent = 'A '+item.Name+' folder exists but is not '+item.Name+' ('+item.Problem+'). It will not be replaced.';
  const o = extraOffers[item.ID];
  row.querySelector('.extra-offered').textContent = o ? (o.Available ? o.Version : 'None') : 'Not checked';
  row.querySelector('[data-role=apply]').textContent = item.InstalledVersion === '0.0.0' ? 'Install' : 'Update';
  return row;
}
async function loadExtras() {
  try { for (const item of await rc.extraList()) extraRow(item); }
  catch(err) { $('extra-list').textContent = 'Could not read installed addons: '+err.message; }
  updateButtons();
}
async function checkExtra(id) {
  if (busy) return;
  busy = true; delete extraOffers[id]; updateButtons();
  const row = document.getElementById('extra-'+id);
  row.querySelector('.extra-status').textContent = 'Checking the latest stable GitHub release…';
  try {
    const o = await rc.checkExtra(id);
    extraOffers[id] = o;
    extraRow(o);
    row.querySelector('.extra-status').textContent = (o.Status || '') + (o.Available ? clickThen(o.Install) : ' No files changed.');
  } catch(err) { row.querySelector('.extra-status').textContent = 'Check failed: '+err.message; }
  finally { busy = false; updateButtons(); }
}
async function applyExtra(id) {
  const o = extraOffers[id];
  if (busy || !o || !o.Available) return;
  busy = true; updateButtons();
  const row = document.getElementById('extra-'+id);
  row.querySelector('.extra-status').textContent = progressText;
  try {
    const result = await rc.applyExtra(id, o.Version);
    row.querySelector('.extra-status').textContent = result.message + (result.backupPath ? '\nBackup: '+result.backupPath : '');
  } catch(err) { row.querySelector('.extra-status').textContent = failText(o.Install, err); }
  finally { delete extraOffers[id]; busy = false; await loadExtras(); }
}
function displayAccount(result) {
  const select = $('account-select');
  const accounts = result.Accounts || [];
  const selected = result.Account || '';
  const available = accounts.some(account => account.ID === selected);
  select.replaceChildren();
  function option(value,text,disabled = false) {
    const el = document.createElement('option');
    el.value = value; el.textContent = text; el.disabled = disabled;
    select.append(el);
  }
  option('',accounts.length ? 'Choose an account…' : 'No account outputs yet',true);
  for (const account of accounts) option(account.ID,account.ID);
  if (selected && !available) option(selected,selected+' — unavailable',true);
  select.value = selected;
  $('account-source').textContent = selected
    ? 'Account '+selected+' · '+(result.Stale ? 'Stale — last good save: ' : 'Save source: ')+(result.SVPath || 'Unavailable')
    : (accounts.length ? 'Choose an account to view its saved characters.' : 'Install the addon, log in, then /reload to create account data.');
  const time = $('account-save-time');
  time.dateTime = result.SaveTime || '';
  time.textContent = result.SaveTime ? new Date(result.SaveTime).toLocaleString() : 'Not loaded';
  $('account-status').textContent = result.ConfigWarning || (selected && !available
    ? 'Selected account output is unavailable. Refresh will not switch accounts.' : '');
}
function setReportFilter(filters,button) {
  filters.querySelectorAll('button').forEach(b=>{ b.classList.toggle('on',b===button); b.setAttribute('aria-pressed',String(b===button)); });
  filters.closest('.card').querySelectorAll('.more .fix').forEach(row=>{row.hidden=button.dataset.f!=='all'&&row.dataset.area!==button.dataset.f;});
}
// Farming page: shown only when the selected account has an AH Profit save.
// The HTML comes from html/template in Go, like the report body.
let renderedFarm = $('farm-body').innerHTML;
function filterFarmHouse() {
  const select = $('farm-house');
  const house = select ? select.value : null;
  const rows = $('farm-body').querySelectorAll('tr[data-house]');
  let shown = 0;
  for (const row of rows) { row.hidden = house !== null && row.dataset.house !== house; if (!row.hidden) shown++; }
  // The "no bank items" line counts only its own card's rows (hot items have rows per house too).
  const empty = $('farm-body').querySelector('.farm-empty-house');
  if (empty) {
    const own = [...empty.closest('.card').querySelectorAll('tr[data-house]')];
    empty.hidden = !own.length || own.some(row=>!row.hidden);
  }
}
// AH Profit price sync status (Go: ahpSyncStatus.Text), shown on Farming and Updates.
function displayPriceSync(result) {
  const text = typeof result.PriceSync === 'string' ? result.PriceSync : '';
  for (const id of ['farm-prices','extra-prices']) { $(id).textContent = text; $(id).hidden = !text; }
}
function displayFarm(result) {
  const has = result.HasFarm === true;
  $('nav-farm').hidden = !has;
  if (!has && !$('farm-view').hidden) show('report');
  const html = has ? result.FarmHTML : '';
  if (html !== renderedFarm) {
    const previous = $('farm-house') ? $('farm-house').value : null;
    $('farm-body').innerHTML = html;
    renderedFarm = html;
    const select = $('farm-house');
    if (select && previous !== null && [...select.options].some(o=>o.value===previous)) select.value = previous;
  }
  filterFarmHouse();
}
$('wowhead-names').addEventListener('change',async()=>{
  if (wowheadSaving || busy) return;
  const context = lastReport;
  let saveError = '', savedValue;
  wowheadSaving = true; updateButtons();
  const generation = reportGeneration;
  $('wowhead-names-status').textContent = 'Saving…';
  try {
    const result = await rc.setWowheadNames($('wowhead-names').checked);
    // The setting is app-wide even when this reply's report is obsolete.
    savedValue = result.WowheadNames;
    ++wowheadRevision;
    if (lastReport) lastReport = {...lastReport,WowheadNames:savedValue};
    if (generation !== reportGeneration) return;
    wowheadSaving = false;
    // displayReport drops a reply older than the shown report (perhaps one that
    // removed Raids); the app-wide preference above still applies.
    displayReport(result);
    $('wowhead-names-status').textContent = result.WowheadNames ? 'Online lookup enabled.' : 'Online lookup off. Cached names can still display.';
  } catch (err) {
    const text = 'Could not save preference: '+err.message;
    if (switchingFolder) wowheadFolderError = {context,text};
    if (generation === reportGeneration || (!switchingAccount && !switchingFolder && context && lastReport && context.Game === lastReport.Game && context.Account === lastReport.Account)) {
      saveError = text;
    }
  } finally {
    if (generation !== reportGeneration || saveError) $('wowhead-names-status').textContent = saveError;
    wowheadSaving = false;
    // Success owns its value; only failure falls back to the latest report.
    const value = typeof savedValue === 'boolean' ? savedValue : lastReport && lastReport.WowheadNames;
    if (typeof value === 'boolean') $('wowhead-names').checked = value;
    updateButtons();
  }
});
$('farm-body').addEventListener('change',event=>{ if (event.target && event.target.id === 'farm-house') filterFarmHouse(); });
// Raids are removed, not CSS-hidden, when admission changes. No retained
// template/fragment contains a locked account's raid data.
let raidGeneration = 0, raidVerdictGeneration = 0, raidPagesShown = 0;
const raidLocks = new Map();
const raidContext = result => JSON.stringify([result && result.Game,result && result.Account]);
const raidLocked = result => raidLocks.get(raidContext(result));
const isRaidRefusal = error => /^Raids locked(?::|$)/.test(error.message);
// Display-only counterpart of raidDisplayName; never sanitize a submitted path.
const raidDisplayText = text => text.replace(/[\u061c\ufeff\u2060-\u2064\u00ad\u180e\u200b-\u200f\u202a-\u202e\u2066-\u2069\u115f\u1160\u3164\uffa0\u034f\u17b4\u17b5\u{e0000}-\u{e007f}]/gu,'');
function lockRaids(error, key = raidContext(lastReport || renderedReport)) {
  ++raidVerdictGeneration;
  const text=raidDisplayText(error.message);
  raidLocks.set(key,text);
  if (key === raidContext(lastReport || renderedReport)) { clearRaids();message(text); }
}
function clearRaids() {
  ++raidGeneration;++raidPagesShown;
  if ($('raids-view') && !$('raids-view').hidden) show('report');
  if ($('raids-view')) $('raids-view').remove();
  if ($('nav-raids')) $('nav-raids').remove();
}
function syncRaidNavigation() {
  const label=document.querySelector('#nav-raids span');
  const heading=document.querySelector('#raids-view .pagehead h2');
  if (label && heading) label.textContent=heading.textContent;
}
function displayRaids(result) {
  if (raidLocked(result)) { clearRaids();message(raidLocked(result));return; }
  if (result.HasRaids !== true) { clearRaids(); return; }
  if (!$('raids-view')) {
    // Only escaped, Go-template-owned HTML may enter this sink.
    $('update-view').insertAdjacentHTML('beforebegin',result.RaidHTML);
  }
  if (!$('nav-raids')) {
    const button=document.createElement('button');button.id='nav-raids';button.className='navbtn';
    const text=document.createElement('span');text.textContent='Raids';button.append(text);
    $('nav-update').before(button);
    // The Raids tab is here now, so the note saying it is missing is stale.
    if ($('raid-upload-result').textContent===noRaidsText) uploadResult('');
  }
  syncRaidNavigation();
}
document.addEventListener('click',event=>{
  const page=$('raids-view');
  if (!page || !page.contains(event.target)) return;
  const row=event.target.closest('[data-raid-player]');
  if (row) {
    const detail=$('raid-player-'+row.dataset.raidPlayer);
    if (detail) {detail.hidden=false;detail.focus();}
  }
  const close=event.target.closest('[data-raid-close]');
  if (close) {
    const detail=close.closest('.raid-player-detail');detail.hidden=true;
    const key=detail.id.slice('raid-player-'.length);
    const button=page.querySelector('[data-raid-player="'+key+'"] button');if (button) button.focus();
  }
  const filter=event.target.closest('[data-death-filter]');
  if (filter) {
    for (const b of page.querySelectorAll('[data-death-filter]')) b.setAttribute('aria-pressed',String(b===filter));
    for (const death of page.querySelectorAll('[data-death-kind]')) death.hidden=filter.dataset.deathFilter!=='all'&&death.dataset.deathKind!==filter.dataset.deathFilter;
  }
});
let raidImports=0;
function replaceRaids(html) {
  $('raids-view').outerHTML=html;++raidPagesShown;
  syncRaidNavigation();
}
// Shows what Go has open now. It supersedes no request, so a file picker still
// open keeps its reply, and it leaves the user on the page they went to.
async function reloadRaids(context) {
  let html,shown;
  do {
    shown=raidPagesShown;html=await rc.raidPage();
    if (context!==reportGeneration || !$('nav-raids')) return;
  } while (shown!==raidPagesShown); // another page came meanwhile: ask again
  const visible=!$('raids-view').hidden;
  replaceRaids(html);
  if (visible) show('raids');
}
// run: the import's number, 0 for any other request. An import takes long
// enough for the user to load the page again meanwhile. It has then still
// changed the open log, so its outcome is never dropped within the account.
async function requestRaid(action,run = 0) {
  if (switchingAccount || switchingFolder || !$('nav-raids')) return;
  const generation=++raidGeneration, context=reportGeneration;
  const key=raidContext(lastReport || renderedReport);
  try {
    const html=await action();
    if (context!==reportGeneration || !$('nav-raids')) return;
    if (generation!==raidGeneration) {
      if (!run || typeof html!=='string') return;
      const failed=new DOMParser().parseFromString(html,'text/html').querySelector('[data-raid-failed]');
      if (failed) throw Error(failed.textContent.trim()); // not opened: the page on screen stays
      await reloadRaids(context); // only Go knows what is open after both requests
      return;
    }
    if (typeof html!=='string') return; // Native picker cancellation leaves the current night intact.
    if (run && $('raids-view').hidden) { // the user left Raids meanwhile: they stay on their tab
      const failed=new DOMParser().parseFromString(html,'text/html').querySelector('[data-raid-failed]');
      if (failed) throw Error(failed.textContent.trim());
      replaceRaids(html);
      return;
    }
    replaceRaids(html);
    userNavigated=true;show('raids');
    return true;
  } catch(err) {
    // A refusal owns its account's lock even when newer work superseded its HTML.
    if (isRaidRefusal(err)) lockRaids(err,key);
    else if ((generation===raidGeneration || run && run===raidImports && $('nav-raids')) && context===reportGeneration) message(raidDisplayText(err.message));
  }
}
document.addEventListener('click',event=>{
  if (event.target.closest('#nav-raids')) { requestRaid(rc.raidPage); return; }
  const page=$('raids-view');
  if (!page || !page.contains(event.target)) return;
  if (event.target.closest('#raid-open')) {
    const input=$('raid-log-path');
    // Reopening an unchanged display must retain the actual filename's bytes.
    const path=input.value===input.defaultValue ? input.dataset.raidOriginalPath : input.value;
    requestRaid(()=>rc.raidOpen(path));
  } else if (event.target.closest('[data-raid-newest]')) requestRaid(()=>rc.raidOpen(''));
  else if (event.target.closest('[data-raid-log]')) requestRaid(rc.raidChooseLog);
  else if (event.target.closest('#raid-import')) {
    const report=$('raid-report-link').value, clientId=$('raid-report-client')?.value || ''; // no field when the build has an ID
    const progress='Importing from Warcraft Logs. If your browser opens, approve Relax Coach there. A long night can take a minute.';
    // Importing again ends the earlier call while its own line must stay.
    const run=++raidImports;
    message(progress);
    requestRaid(()=>rc.raidImportReport({report,clientId}),run).then(()=>{ if (run===raidImports && $('global-status').textContent===progress) message(''); });
  }
  else if (event.target.closest('[data-raid-officer]')) requestRaid(rc.raidChooseOfficer);
  else if (event.target.closest('[data-raid-officer-open]')) {
    const path=$('raid-officer-path').value;requestRaid(()=>rc.raidOfficerFile(path));
  }
});
document.addEventListener('change',event=>{
  if (event.target.id==='raid-night-select') {
    const index=event.target.value;requestRaid(()=>rc.raidNight(index));
  }
});
// Go stamps each report reply under its bridge lock; a smaller Seq saw older
// app state than the report already displayed and must not replace it.
let shownSeq = -1;
const olderReport = result => typeof result.Seq === 'number' && result.Seq < shownSeq;
function displayReport(result,folderChanged = false,preferenceRevision = wowheadRevision) {
  if (olderReport(result)) return;
  if (typeof result.Seq === 'number') shownSeq = result.Seq;
  // A report already in flight can predate the successful app-wide write.
  if (preferenceRevision !== wowheadRevision && lastReport) result = {...result,WowheadNames:lastReport.WowheadNames};
  lastReport = result;
  restoreNotice(result.RestoreNotice);
  if (!wowheadSaving && typeof result.WowheadNames === 'boolean') $('wowhead-names').checked = result.WowheadNames;
  if (result.AppVersion) $('installed-app-version').textContent = result.AppVersion;
  if (typeof result.AppUpdateStatus === 'string') $('app-last-result').textContent = result.AppUpdateStatus;
  displayPriceSync(result);
  displayAccount(result);
  // Compare server snapshots, not the DOM mutated by filters and expanded slots.
  const sameContext = renderedReport && renderedReport.Game === result.Game && renderedReport.Account === result.Account;
  if (!sameContext || renderedReport.HTML !== result.HTML) {
    const filtersByCharacter = new Map();
    if (sameContext) for (const filters of $('report-body').querySelectorAll('.filters')) {
      const character = filters.closest('section[id]');
      const selected = filters.querySelector('button.on');
      if (character && selected) filtersByCharacter.set(character.id,selected.dataset.f);
    }
    // HTML is rendered by html/template in Go. No release notes or JS input use this sink.
    $('report-body').innerHTML = result.HTML;
    for (const filters of $('report-body').querySelectorAll('.filters')) {
      const character = filters.closest('section[id]');
      const area = character && filtersByCharacter.get(character.id);
      const selected = [...filters.querySelectorAll('button')].find(b=>b.dataset.f===area);
      if (selected) setReportFilter(filters,selected);
    }
    renderedReport = {HTML:result.HTML,Game:result.Game,Account:result.Account};
  }
  displayFarm(result);
  if (!sameContext) clearRaids();
  displayRaids(result);
  $('installed-version').textContent = result.InstalledVersion === '0.0.0' ? 'Not installed' : result.InstalledVersion;
  $('setup-installed').textContent = $('installed-version').textContent;
  $('setup-folder').textContent = result.Game || 'Not chosen yet.';
  // Once a folder is known its button is no longer the step's main action.
  $('setup-folder-found').hidden = !result.Game;
  $('setup-browse').className = result.Game ? 'secondary' : 'primary';
  $('setup-browse').textContent = result.Game ? 'Change folder…' : 'Choose folder…';
  $('folder-label').textContent = result.Game;
  if (folderChanged || document.activeElement !== $('game-path')) $('game-path').value = result.Game;
  if (folderChanged) {
    offer = null;
    $('offered-version').textContent = 'Not checked';
    $('release-link').hidden = true;
    $('release-notes').textContent = 'Check again for this game folder.';
    $('setup-offered').textContent = 'Not checked';
    autoChecked.clear(); // a folder chosen again gets a fresh lookup
    bundleStatus('Game folder changed. Check again before installing or updating.', 'initial');
    for (const k of Object.keys(extraOffers)) delete extraOffers[k];
    if ($('extra-list').children.length) loadExtras();
    updateButtons();
  }
  // Say it before any click, from the folder state alone; recomputed on every
  // refresh, so the line goes away once the folder is Relax Journey again.
  if (!busy && !offer && result.Bundle && statusKind !== 'result') {
    const note = result.Bundle.state === 'replaced' ? foreignBeforeCheck()
      : result.Bundle.journeyUnreadable ? unreadableJourney+' Nothing is offered for it.' : '';
    if (note) bundleStatus(note, 'note');
    else if (statusKind === 'note') bundleStatus('', 'initial');
  }
  updateButtons();
}
async function refresh(manual = false) {
  if (refreshing || switchingFolder || switchingAccount) return;
  refreshing = true;
  updateButtons();
  const generation = reportGeneration, verdict = raidVerdictGeneration, preferenceRevision = wowheadRevision;
  try {
    const result = await rc.refresh();
    if (generation !== reportGeneration) return;
    // A stale allowed refresh cannot overturn a newer guarded route refusal.
    // Only a later manual refresh, rechecked by that route, may clear the latch.
    if (manual && result.HasRaids === true && raidLocked(result) && verdict === raidVerdictGeneration) {
      try {
        const html = await rc.raidPage();
        if (generation !== reportGeneration || verdict !== raidVerdictGeneration) return;
        raidLocks.delete(raidContext(result));++raidVerdictGeneration;result.RaidHTML=html;
      } catch(err) {
        if (isRaidRefusal(err)) lockRaids(err,raidContext(result));
        else if (generation === reportGeneration && verdict === raidVerdictGeneration) {
          displayReport(result,false,preferenceRevision);message(raidDisplayText(err.message));return;
        }
        if (generation !== reportGeneration) return;
      }
    }
    displayReport(result,false,preferenceRevision);
    chooseInitialView(result);
    acknowledgeRenderedShell();
    if (manual && !raidLocked(result)) message('Report refreshed. The game must save before new data appears.', true);
  }
  catch (err) { if (generation === reportGeneration) message(raidLocked(lastReport || renderedReport) || 'Could not refresh the report: '+err.message); }
  finally { refreshing = false; updateButtons(); }
}
$('nav-setup').addEventListener('click',()=>{ userNavigated = true; show('setup'); maybeAutoCheck(); });
$('nav-report').addEventListener('click',()=>{ userNavigated = true; show('report'); });
$('nav-update').addEventListener('click',()=>{ userNavigated = true; show('update'); if (!busy) loadExtras(); else extrasPending = true; });
$('nav-farm').addEventListener('click',()=>{ userNavigated = true; show('farm'); });
$('nav-settings').addEventListener('click',()=>{ userNavigated = true; show('settings'); if (!busy) loadPlacement(); });
$('setup-report').addEventListener('click',()=>{ userNavigated = true; show('report'); });
$('setup-more').addEventListener('click',()=>{ userNavigated = true; show('update'); if (!busy) loadExtras(); else extrasPending = true; });
$('refresh').addEventListener('click',()=>refresh(true));
async function changeFolder(select) {
  if (busy) return;
  let folder = $('folder-label').textContent;
  const preferenceRevision = wowheadRevision;
  busy = switchingFolder = true;
  // Invalidate earlier replies before Go can change the selected/update target.
  ++reportGeneration;
  clearRaids();
  $('folder-label').textContent = 'Changing game folder…';
  $('account-source').textContent = 'Changing game folder…';
  $('report-body').hidden = true;
  $('farm-body').hidden = true;
  updateButtons();
  try {
    const result = await select();
    if (result) {
      folder = result.Game;
      clearUpdateAllLines();
      displayReport(result,true,preferenceRevision);
      message(raidLocked(result) || 'Game folder saved.', !raidLocked(result));
    }
  }
  catch(err) { message(err.message); }
  finally {
    // Cancellation/errors leave the backend selection and checked offer unchanged.
    $('folder-label').textContent = folder;
    $('report-body').hidden = false;
    $('farm-body').hidden = false;
    if (lastReport) displayAccount(lastReport);
    busy = switchingFolder = false;
    if (wowheadFolderError) {
      const {context,text} = wowheadFolderError;
      wowheadFolderError = null;
      if (context && lastReport && context.Game === lastReport.Game && context.Account === lastReport.Account) $('wowhead-names-status').textContent = text;
    }
    updateButtons();
    maybeAutoCheck();
  }
}
$('game-form').addEventListener('submit',event => {
  event.preventDefault();
  changeFolder(()=>rc.setGame($('game-path').value));
});
$('browse-folder').addEventListener('click',()=>changeFolder(rc.chooseGame));
$('setup-browse').addEventListener('click',()=>changeFolder(rc.chooseGame));
$('account-select').addEventListener('change',async()=>{
  if (busy) return;
  const id = $('account-select').value;
  if (!id || (lastReport && id === lastReport.Account)) return;
  busy = switchingAccount = true;
  const generation = ++reportGeneration, preferenceRevision = wowheadRevision;
  clearRaids();
  // An account switch is a data boundary, including failed reads or writes.
  $('report-body').replaceChildren();
  renderedReport = null;
  $('farm-body').replaceChildren();
  renderedFarm = null;
  $('account-source').textContent = 'Changing account…';
  $('account-save-time').textContent = 'Not loaded';
  $('account-save-time').dateTime = '';
  $('account-status').textContent = '';
  updateButtons();
  try {
    const result = await rc.selectAccount(id);
    if (generation !== reportGeneration) return;
    displayReport(result,false,preferenceRevision);
    message(raidLocked(result) || result.ConfigWarning || 'Account selection remembered for this game folder.');
  } catch(err) {
    if (generation !== reportGeneration) return;
    if (lastReport) displayAccount(lastReport);
    message(err.message);
  } finally {
    if (generation === reportGeneration) {
      busy = switchingAccount = false;
      updateButtons();
    }
  }
});
// The Relax Coach bundle (Coach, Journey, guide content, Relax Quest Planner).
// The Updates card and the Get started page share one offer and one flow.
function bundleInstall() {
  if (offer) return offer.Install === true;
  if (lastReport && lastReport.Bundle) return lastReport.Bundle.install === true;
  return !!lastReport && lastReport.InstalledVersion === '0.0.0';
}
// A Journey that is not Relax Journey: its own state, neutral text (the normal
// Journey next to Coach is a supported choice) and a Repair button. The text
// names the action the visible button really offers.
const foreignJourney = action => 'The Journey installed here is not Relax Journey (another updater such as CurseForge, Wago or Journey Guide Manager may have replaced it). '+action+'; if you use the normal Journey on purpose, you can ignore this.';
const foreignRepair = foreignJourney('Click Repair to install Relax Journey');
const foreignUpdate = foreignJourney('Click Update to install Relax Journey with it');
const foreignNoRelease = foreignJourney('Repair needs a published Relax Coach release, so check again later');
const unreadableJourney = "Relax Coach couldn't read Journey's TOC (Interface\\AddOns\\Journey\\Journey.toc), so it can't tell whether this is Relax Journey.";
// Before any Check the Repair button is disabled: point at Check instead.
const foreignBeforeCheck = () => document.body.dataset.updatesDisabled === 'true'
  ? foreignJourney('Updates are disabled by -no-update, so Repair is not available here')
  : foreignJourney('Click Check; when a release is found, Repair installs Relax Journey');
// What the shared bundle status line shows: the page's initial text, a
// folder-state note, or the result of an operation (check, install, error).
// A folder-state note may replace only the initial text or an earlier note,
// never an operation result or an error.
let statusKind = 'initial';
function bundleReplaced() {
  const b = offer ? offer.Bundle : (lastReport && lastReport.Bundle);
  return !!(b && b.state === 'replaced');
}
function bundleVerb() {
  return bundleReplaced() && (!offer || offer.Repair) ? 'Repair' : verb(bundleInstall());
}
function renderBundleLabels() {
  const v = bundleVerb();
  $('apply-update').textContent = v;
  $('setup-install').textContent = v;
  const b = lastReport && lastReport.Bundle;
  $('step-folder').classList.toggle('done', !!(lastReport && lastReport.Game));
  $('step-install').classList.toggle('done', !!(b && b.state === 'installed'));
}
// Partial installs: say what is missing and what Install/Update will do.
function bundleNote(b, available) {
  if (b && b.state === 'replaced') return ' '+(available ? foreignUpdate : foreignNoRelease);
  const unreadable = b && b.journeyUnreadable ? ' '+unreadableJourney+(available ? '' : ' Nothing is offered for it.') : '';
  if (!b || b.state !== 'partial') return unreadable;
  const missing = (b.missing || []).join(', '), present = (b.present || []).join(', ');
  let text = '';
  if (missing) text += ' Missing folders: '+missing+'.';
  if (b.install && present) text += ' Already there: '+present+'; '+verb(true)+' moves '+((b.present || []).length > 1 ? 'them' : 'it')+' into RelaxCoachBackups first.';
  if (missing) text += available ? ' '+verb(b.install)+' puts every folder in place.' : ' Check again after a moment; if no Install is offered, the bundle ZIP fallback in the README restores them.';
  return text+unreadable;
}
function bundleStatus(text, kind = 'result') { $('update-status').textContent = text; $('setup-status').textContent = text; statusKind = kind; }
async function checkBundle() {
  if (busy) return;
  busy = true; offer = null; updateButtons();
  $('release-link').hidden = true;
  $('offered-version').textContent = $('setup-offered').textContent = 'Checking…';
  bundleStatus('Checking the latest stable GitHub release…');
  try {
    offer = await rc.checkAddon();
    const install = offer.Install === true;
    $('installed-version').textContent = offer.InstalledVersion === '0.0.0' ? 'Not installed' : offer.InstalledVersion;
    $('setup-installed').textContent = $('installed-version').textContent;
    $('offered-version').textContent = $('setup-offered').textContent = offer.Available ? offer.Version : 'None';
    $('release-name').textContent = offer.Name || 'Release notes';
    $('release-notes').textContent = plainNotes(offer.Notes) || 'No release notes provided.';
    $('release-link').href = offer.HTMLURL;
    $('release-link').hidden = !offer.HTMLURL;
    bundleStatus(offer.NeedsApp
      ? 'Relax Coach '+offer.Version+' needs app '+offer.Version+' first: click Update App above, or Update everything. The addons follow.'
      : offer.Available && offer.Repair && bundleReplaced()
      ? foreignRepair+' WoW can stay open.'
      : offer.Available
      ? 'Relax Coach '+offer.Version+' is ready to '+(install ? 'install' : 'update')+'.'+clickThen(install)
        +(offer.Repair ? ' This completes an interrupted or incomplete install: every Relax Coach folder is installed again, and the folders there now are kept in RelaxCoachBackups.' : bundleNote(offer.Bundle,true))
      : (offer.Notes || 'No compatible new addon update is available.')+' No files changed.'+bundleNote(offer.Bundle,false));
  } catch(err) {
    $('offered-version').textContent = $('setup-offered').textContent = 'Unavailable';
    $('release-notes').textContent = 'Release notes unavailable. Check again when online.';
    bundleStatus('Check failed: '+err.message);
  } finally { busy = false; updateButtons(); }
}
async function applyBundle() {
  if (busy || !offer || !offer.Available) return;
  const install = offer.Install === true, label = bundleVerb();
  busy = true; updateButtons();
  bundleStatus(progressText);
  try {
    // Only confirm the displayed version. URLs/checksums stay in Go memory.
    const result = await rc.applyAddon(offer.Version);
    bundleStatus(result.message + (result.backupPath ? '\nBackup: '+result.backupPath : ''));
    await refresh();
  } catch(err) { bundleStatus(label === 'Repair' ? 'Repair failed: '+err.message+' Check again before retrying.' : failText(install, err)); }
  finally { offer = null; busy = false; updateButtons(); }
}
$('check-update').addEventListener('click',checkBundle);
$('apply-update').addEventListener('click',applyBundle);
$('setup-install').addEventListener('click',applyBundle);
// A new player (no game folder, or Coach not installed) starts on Get started.
function chooseInitialView(result) {
  if (initialViewChosen) return;
  initialViewChosen = true;
  if (!userNavigated && (!result.Game || (result.Bundle ? result.Bundle.install === true : result.InstalledVersion === '0.0.0'))) show('setup');
  maybeAutoCheck(); // also when the player opened Get started before this first report
}
// On Get started only, look up the latest release once per folder so Install
// shows the version it will install. This reads release information; nothing
// is downloaded or installed until the player clicks Install.
function maybeAutoCheck() {
  if ($('setup-view').hidden || busy || offer || document.body.dataset.updatesDisabled === 'true') return;
  const game = lastReport && lastReport.Game;
  if (!game || autoChecked.has(game)) return;
  autoChecked.add(game);
  checkBundle();
}
// Step 1 of Get started and the Settings page: where the app runs from and its
// shortcuts. State text is redrawn from Go; the two status lines below it hold
// only results and errors of a click, so no refresh can wipe them.
const linkLabel = {desktop:'Desktop', startmenu:'Start menu'};
const linkText = l => l.State === 'ok' ? 'Opens the installed copy.'
  : l.State === 'missing' ? 'Missing.'
  : l.State === 'unavailable' ? 'Folder not found; no shortcut can be added there.'
  : l.Target ? 'Points somewhere else: '+l.Target : 'Exists, but it is not a shortcut to the installed copy.';
// S2: said plainly before Open is offered when the two files differ.
const differentCopy = 'The installed file is different from this one (an older or a newer version). Opening it does not change it; use Update everything there to bring it up to date.';
const canLink = () => !!placement && ['installed','other-copy'].includes(placement.State);
function linksNeedRepair() {
  return canLink() && (placement.Links || []).some(l => l.State === 'missing' || l.State === 'other');
}
function renderPlacement(p) {
  placement = p || null;
  const state = placement ? placement.State : 'unavailable';
  let text = (placement && placement.Message) || '';
  if (state === 'installed') text = 'Relax Coach is installed on this PC'+(placement.Target ? ' ('+placement.Target+')' : '')+'.';
  else if (state === 'other-copy' && !placement.SameCopy) text += ' '+differentCopy;
  else if (state === 'unavailable') text = 'Relax Coach could not tell where it is installed. You can keep using it from here.';
  if (state === 'other-copy') text += ' Nothing is overwritten.';
  $('setup-app-text').textContent = text;
  $('setup-app-install').hidden = state !== 'offer';
  // A failed reopen leaves state "copied": the Open button comes back.
  $('setup-app-open').hidden = state !== 'other-copy' && state !== 'copied';
  // A shortcut that failed (or points elsewhere) stays visible after the reopen.
  const broken = state === 'installed' ? (placement.Links || []).filter(l => l.State === 'missing' || l.State === 'other') : [];
  $('setup-app-links').hidden = !broken.length;
  $('setup-app-links').textContent = broken.map(l => linkLabel[l.Where]+' shortcut '+(l.State === 'missing' ? 'missing' : 'points elsewhere'+(l.Target ? ': '+l.Target : ''))).join('; ')+(broken.length ? ' — Repair shortcuts.' : '');
  $('setup-app-repair').hidden = !broken.length;
  if (broken.length) $('nav-settings').dataset.new = 'true'; else delete $('nav-settings').dataset.new;
  $('step-app').classList.toggle('done', state === 'installed');
  if (state === 'offer' || state === 'other-copy') $('nav-setup').dataset.new = 'true';
  else delete $('nav-setup').dataset.new;
  $('settings-running').textContent = (placement && placement.Running) || 'Unknown';
  $('settings-target').textContent = (placement && placement.Target) || 'Unknown';
  $('settings-location').textContent = canLink() ? '' : state === 'offer' ? 'Not installed yet: use Get started, step 1.' : text;
  const list = $('settings-links');
  list.replaceChildren();
  for (const l of (placement && placement.Links) || []) {
    const li = document.createElement('li'); li.dataset.where = l.Where; li.dataset.state = l.State;
    const b = document.createElement('b'); b.textContent = linkLabel[l.Where] || l.Where;
    li.append(b, ' '+linkText(l)); list.append(li);
  }
  updateButtons();
}
async function loadPlacement() {
  try {
    const p = await rc.appPlacement();
    renderPlacement(p);
    // A copy that is not the installed one opens on step 1 (also with addons installed).
    if (!userNavigated && p && ['offer','other-copy'].includes(p.State)) { show('setup'); maybeAutoCheck(); }
  } catch(err) { renderPlacement(null); }
}
async function openInstalled(statusId, prefix) {
  try {
    const r = await rc.openInstalledApp(); // Go closes this window after a successful start
    if (!r || r.State !== 'opened') throw new Error('it did not start');
    $(statusId).textContent = prefix+'Opening the installed Relax Coach…';
    restarting = true;
  } catch(err) {
    $(statusId).textContent = prefix+'Relax Coach could not reopen from its folder ('+err.message+'). Start it from '
      +((placement && placement.Target) || 'its folder')+' next time; you can delete the downloaded file.';
  }
}
$('setup-app-install').addEventListener('click',async()=>{
  if (busy) return;
  busy = true; updateButtons();
  $('setup-app-status').textContent = 'Installing Relax Coach and adding shortcuts…';
  let copied = null;
  try { copied = await rc.installAppCopy(); renderPlacement(copied); }
  catch(err) { $('setup-app-status').textContent = 'Install failed: '+err.message; }
  finally { busy = false; updateButtons(); }
  if (!copied) return;
  busy = true; updateButtons();
  try { await openInstalled('setup-app-status', (copied.Message || '')+' '); }
  finally { if (!restarting) { busy = false; updateButtons(); } }
});
$('setup-app-open').addEventListener('click',async()=>{
  if (busy) return;
  busy = true; updateButtons();
  $('setup-app-status').textContent = 'Opening the installed Relax Coach…';
  try { await openInstalled('setup-app-status', ''); }
  finally { if (!restarting) { busy = false; updateButtons(); } }
});
async function repairLinks(replace) {
  if (busy) return;
  busy = true; $('settings-confirm').hidden = true; pendingReplace = []; updateButtons();
  $('settings-status').textContent = 'Repairing shortcuts…';
  try { const p = await rc.repairAppLinks(replace.join(',')); renderPlacement(p); $('settings-status').textContent = p.Message || 'Shortcuts checked.'; }
  catch(err) { $('settings-status').textContent = 'Repair failed: '+err.message; }
  finally { busy = false; updateButtons(); }
}
// The names to replace are fixed when the prompt is shown: a later reload
// never adds a shortcut the player did not see. Two "other" shortcuts get one
// choice each.
function replaceChoice() {
  if (pendingReplace.length < 2) return pendingReplace;
  return pendingReplace.filter(w => { const box = document.getElementById('replace-'+w); return box && box.checked; });
}
function startRepair() {
  if (busy || !linksNeedRepair()) return;
  const others = placement.Links.filter(l => l.State === 'other');
  if (!others.length) { repairLinks([]); return; }
  pendingReplace = others.map(l => l.Where);
  const where = l => 'The '+linkLabel[l.Where]+' shortcut '+(l.Target ? 'points at '+l.Target : 'is not a shortcut to the installed copy')+'.';
  const choices = $('settings-confirm-choices');
  choices.replaceChildren();
  if (others.length === 1) {
    $('settings-confirm-text').textContent = where(others[0])+' Replace it?';
    $('settings-replace').textContent = 'Replace it';
  } else {
    $('settings-confirm-text').textContent = 'These shortcuts point somewhere else. Choose which to replace:';
    for (const l of others) {
      const label = document.createElement('label'); const box = document.createElement('input');
      box.type = 'checkbox'; box.id = 'replace-'+l.Where; box.addEventListener('change',updateButtons);
      label.append(box, ' '+where(l)); const row = document.createElement('div'); row.append(label); choices.append(row);
    }
    $('settings-replace').textContent = 'Replace selected';
  }
  $('settings-confirm').hidden = false;
  updateButtons();
}
$('settings-repair').addEventListener('click',startRepair);
$('setup-app-repair').addEventListener('click',()=>{ userNavigated = true; show('settings'); startRepair(); });
$('settings-replace').addEventListener('click',()=>{ const names = replaceChoice(); if (names.length) repairLinks(names); });
$('settings-keep').addEventListener('click',()=>{
  $('settings-confirm').hidden = true; pendingReplace = [];
  if (placement.Links.some(l => l.State === 'missing')) repairLinks([]);
  else $('settings-status').textContent = 'Nothing was changed.';
});
// Read-only release check once per launch so players learn about a new app
// (and its new look) without visiting GitHub. Nothing downloads or installs
// until they click Update App; -no-update skips it entirely.
async function startupAppCheck() {
  if (appOffer || document.body.dataset.updatesDisabled === 'true') return;
  if (busy) { startupCheckPending = true; return; } // runs once the bundle check ends
  // Go holds appBusy for the whole check and rejects other operations meanwhile,
  // so the UI stays locked (busy) too; the finally gives a starved auto-check its retry.
  busy = true; updateButtons();
  try {
    const found = await rc.checkAppStartup();
    if (!found || !found.Available || appOffer) return;
    appOffer = found;
    showAppOffer(appOffer); updateButtons();
    $('nav-update').dataset.new = 'true';
    $('nav-update').title = 'Relax Coach '+appOffer.Version+' is available';
    updateNotice('Relax Coach '+appOffer.Version+' is available. Open Updates and click Update everything. No re-download needed.');
  } catch(_) { /* offline: the manual check still works */ }
  finally { busy = false; updateButtons(); maybeAutoCheck(); }
}
function showAppOffer(o) {
  $('installed-app-version').textContent = o.InstalledVersion;
  $('offered-app-version').textContent = o.Version || 'Unavailable';
  $('app-release-name').textContent = o.Name || 'App release notes';
  $('app-release-notes').textContent = plainNotes(o.Notes) || 'No release notes provided.';
  $('app-release-link').href = o.HTMLURL;
  $('app-release-link').hidden = !o.HTMLURL;
  $('app-update-status').textContent = o.Available
    ? 'Click Update App to download, verify, back up and restart Relax Coach. WoW can stay open.'
    : 'No compatible new app update is available. See release notes. No files changed.';
}
$('check-app-update').addEventListener('click',async()=>{
  if (busy || document.body.dataset.updatesDisabled === 'true') return;
  busy = true; appOffer = null; updateButtons();
  $('app-release-link').hidden = true;
  $('offered-app-version').textContent = 'Checking…';
  $('app-update-status').textContent = 'Checking the latest stable app release…';
  try {
    appOffer = await rc.checkApp();
    showAppOffer(appOffer);
    if (!appOffer.Available) delete $('nav-update').dataset.new;
  } catch(err) {
    $('offered-app-version').textContent = 'Unavailable';
    $('app-release-notes').textContent = 'Release notes unavailable. Check again when online.';
    $('app-update-status').textContent = 'App update check failed: '+err.message;
  } finally { busy = false; updateButtons(); }
});
$('apply-app-update').addEventListener('click',async()=>{
  if (busy || !appOffer || !appOffer.Available || document.body.dataset.updatesDisabled === 'true') return;
  busy = true; updateButtons();
  $('app-update-status').textContent = 'Downloading and verifying the app… Relax Coach will close and reopen by itself. Don\'t close it.';
  try {
    const result = await rc.applyApp(appOffer.Version);
    restarting = result.restartReady === true;
    $('app-update-status').textContent = result.message || 'The app update was not handed off. Check again.';
  } catch(err) { $('app-update-status').textContent = 'App update failed: '+err.message+' Check again before retrying.'; }
  finally { appOffer = null; busy = restarting; updateButtons(); }
});
// Update everything: one chain over the existing, reviewed bridge calls. It keeps
// no state of its own (a new click recomputes what is behind), holds the UI busy
// flag from start to end (so the 5-second refresh does not run), stops at the
// first failure, and never installs something the player has not installed.
// Results belong to one game folder: a folder change clears them.
// A new run or a game folder change starts from clean lines.
function clearUpdateAllLines() {
  for (const li of [...$('update-all-lines').querySelectorAll('li[id^="ua-extra-"]')]) li.remove();
  uaLine('ua-app','App','not checked yet');
  uaLine('ua-bundle','Relax Coach addons','not checked yet');
  uaStatus('');
  delete $('update-all').dataset.new;
}
function uaLine(id, label, text) {
  let li = $(id);
  if (!li) {
    li = document.createElement('li'); li.id = id;
    const b = document.createElement('b'); const span = document.createElement('span'); span.className = 'ua-text';
    li.append(b, ' ', span); $('update-all-lines').append(li);
  }
  li.querySelector('b').textContent = label;
  li.querySelector('.ua-text').textContent = text;
}
function uaStatus(text) { $('update-all-status').textContent = text; }
function markUpdateAll(why) {
  $('nav-update').dataset.new = 'true';
  $('update-all').dataset.new = 'true';
  if (why) uaStatus(why);
}
// What the chain may install for the bundle: a plain newer version only.
// Only a complete, installed bundle updates through Update everything or the
// automatic run; anything else goes to its own button with the reason.
function plainBundleUpdate(o) {
  const b = o && o.Bundle;
  return !!(o && o.Available && !o.NeedsApp && !o.Install && !o.Repair && b && b.state === 'installed' && !b.journeyUnreadable);
}
function bundleHold(o) {
  const b = (o && o.Bundle) || {};
  if (o.NeedsApp) return 'this release needs app '+o.Version+' first, and no app update could be installed here. Download RelaxCoach.exe from '+appManualDownload;
  if (b.state === 'replaced' || bundleReplaced()) return 'Journey is not Relax Journey; use Repair below';
  if (b.state === 'partial') return 'an addon folder is missing'+((b.missing || []).length ? ': '+b.missing.join(', ') : '')+'; use Repair below';
  if (o.Install && !o.Repair) return 'they are not installed yet; use Install below';
  return 'they need a repair; use Repair below';
}
const appManualDownload = 'https://github.com/thegamersvibe/relax-coach/releases/latest';
async function updateAll(opts = {}) {
  if (busy || document.body.dataset.updatesDisabled === 'true') return;
  busy = true; offer = null; appOffer = null; for (const k in extraOffers) delete extraOffers[k]; updateButtons();
  clearUpdateAllLines();
  if (opts.skipApp) uaLine('ua-app','App',(opts.appVersion || '')+': updated');
  const done = [], left = [], skipped = [];
  // The automatic run asks again whether WoW is closed right before each
  // install; anything but "closed" stops it (unknown never installs).
  const wowStillClosed = async (where, rest) => {
    if (!opts.auto) return true;
    let state = 'unknown';
    try { state = await rc.gameState(); } catch(_) { state = 'unknown'; }
    if (state === 'closed') return true;
    markUpdateAll();
    stop(where, new Error(state === 'open' ? 'WoW is open (it was started during the update), so nothing more was updated; close WoW before you try again.' : 'Relax Coach could not tell whether WoW is running, so nothing more was updated; close WoW before you try again.'), rest);
    return false;
  };
  const stop = (where, err, rest) => {
    uaStatus('Stopped at '+where+': '+err.message+(done.length ? ' Done: '+done.join('; ')+'.' : '')+(rest.length ? ' Not done: '+rest.join(', ')+'.' : '')+' Click Update everything to try again.');
  };
  try {
    // 1. The app. If it updates, Relax Coach restarts and the new app carries on.
    if (!opts.skipApp) {
      uaStatus('Checking the app…');
      let app;
      try { app = await rc.checkApp(); } catch(err) { stop('the app', err, ['Relax Coach addons','More addons']); return; }
      if (app.Available) {
        uaLine('ua-app','App',app.InstalledVersion+' → '+app.Version+': updating…');
        uaStatus('Downloading and verifying the app… Relax Coach will close and reopen by itself, then update your addons. Don\'t close it.');
        let result;
        try { result = await rc.applyApp(app.Version); } catch(err) { uaLine('ua-app','App',app.InstalledVersion+': update failed'); stop('the app', err, ['Relax Coach addons','More addons']); return; }
        restarting = result.restartReady === true;
        uaLine('ua-app','App',app.InstalledVersion+' → '+app.Version+(restarting ? ': restarting…' : ': not handed off'));
        if (!restarting) uaStatus((result.message || 'The app update was not handed off.')+' Click Update everything to try again.');
        return;
      }
      uaLine('ua-app','App',app.InstalledVersion+': up to date');
      done.push('the app is up to date');
    }
    // 2. The Relax Coach addons (bundle).
    let o = opts.offer;
    if (!o) {
      uaStatus('Checking the Relax Coach addons…');
      try { o = await rc.checkAddon(); } catch(err) { stop('the Relax Coach addons', err, ['More addons']); return; }
    }
    const installedText = o.InstalledVersion === '0.0.0' ? 'Not installed' : o.InstalledVersion;
    if (plainBundleUpdate(o)) {
      if (!await wowStillClosed('the Relax Coach addons', ['Relax Coach addons','More addons'])) return;
      uaLine('ua-bundle','Relax Coach addons',installedText+' → '+o.Version+': updating…');
      uaStatus(progressText);
      let result;
      try { result = await rc.applyAddon(o.Version); }
      catch(err) { uaLine('ua-bundle','Relax Coach addons',installedText+': update failed'); stop('the Relax Coach addons', err, ['More addons']); return; }
      uaLine('ua-bundle','Relax Coach addons',o.Version+': updated'+(result.backupPath ? ' · backup '+result.backupPath : ''));
      done.push('Relax Coach addons '+o.Version);
      bundleStatus(result.message + (result.backupPath ? '\nBackup: '+result.backupPath : ''));
      await refresh();
    } else if (o.NeedsApp) {
      // The app step found nothing to install (or could not update itself):
      // no loop on "app first"; point to the manual download.
      uaLine('ua-bundle','Relax Coach addons',installedText+': needs app '+o.Version+' first');
      stop('the Relax Coach addons', new Error(bundleHold(o)+'.'), ['More addons']); return;
    } else if (o.Available) {
      uaLine('ua-bundle','Relax Coach addons',installedText+': left to its own button below ('+bundleHold(o)+')');
      if (opts.auto) markUpdateAll();
    } else if (o.Bundle && o.Bundle.state === 'installed') {
      uaLine('ua-bundle','Relax Coach addons',installedText+': up to date');
    } else {
      // No update offered, but not a complete install either: never "up to date".
      uaLine('ua-bundle','Relax Coach addons',installedText+': left to its own button below ('+bundleHold(o)+')');
      if (opts.auto) markUpdateAll();
    }
    // 3. More addons the player installed, in list order.
    let list = [];
    try { list = await rc.extraList(); } catch(err) { stop('More addons', err, ['More addons']); return; }
    // An installed folder that is not this addon is named, never silently dropped.
    for (const item of list.filter(item => item.InstalledVersion !== '0.0.0' && item.Problem)) {
      uaLine('ua-extra-'+item.ID,item.Name,item.InstalledVersion+': skipped ('+item.Problem+')'); skipped.push(item.Name);
    }
    const todo = list.filter(item => item.InstalledVersion !== '0.0.0' && !item.Problem);
    for (let i = 0; i < todo.length; i++) {
      const item = todo[i], line = 'ua-extra-'+item.ID, rest = todo.slice(i+1).map(x => x.Name);
      uaStatus('Checking '+item.Name+'…');
      let c;
      try { c = await rc.checkExtra(item.ID); } catch(err) { uaLine(line,item.Name,item.InstalledVersion+': check failed'); stop(item.Name, err, rest); return; }
      if (!c.Available && !c.Install && !c.Problem && c.Version && c.Version === c.InstalledVersion) { uaLine(line,item.Name,item.InstalledVersion+': up to date'); continue; }
      if (!c.Available || c.Install || c.Problem) { uaLine(line,item.Name,item.InstalledVersion+': skipped ('+(c.Problem || (c.Install ? 'needs Install from its own button' : c.Status || 'no update could be checked'))+')'); skipped.push(item.Name); continue; }
      if (!await wowStillClosed(item.Name, todo.slice(i).map(x => x.Name))) return;
      uaLine(line,item.Name,item.InstalledVersion+' → '+c.Version+': updating…');
      let result;
      try { result = await rc.applyExtra(item.ID, c.Version); }
      catch(err) { uaLine(line,item.Name,item.InstalledVersion+': update failed'); stop(item.Name, err, rest); return; }
      uaLine(line,item.Name,c.Version+': updated'+(result.message ? ' — '+result.message : '')+(result.backupPath ? ' · backup '+result.backupPath : ''));
      done.push(item.Name+' '+c.Version);
    }
    const skippedText = skipped.length ? ' Skipped: '+skipped.join(', ')+' (see above).' : '';
    uaStatus(done.length ? 'Done: '+done.join('; ')+'.'+skippedText+(done.some(d => !d.startsWith('the app')) ? ' Type /reload in game, or restart WoW if the results above say so.' : '')
      : skipped.length ? 'Nothing was updated.'+skippedText : 'Everything is up to date.');
  } finally {
    if (!restarting) { busy = false; updateButtons(); loadExtras(); }
  }
}
$('update-all').addEventListener('click',()=>updateAll());
// After an app update: the new app updates the addons by itself, once, only when
// it is safe; otherwise it marks Update everything and says why.
let autoRan = false;
async function launchChecks() {
  let after = null;
  if (document.body.dataset.updatesDisabled !== 'true') {
    try { after = await rc.afterAppUpdate(); } catch(_) { after = null; }
  }
  if (after && after.Updated) { await autoUpdate(); return; }
  await startupAppCheck();
}
async function autoUpdate() {
  if (autoRan) return;
  autoRan = true; // at most once per launch, never retried
  const version = (lastReport && lastReport.AppVersion) || $('installed-app-version').textContent;
  const why = text => { markUpdateAll('Relax Coach was updated to '+version+'. '+text); message('Relax Coach was updated to '+version+'. '+text); };
  if (busy) { why('Open Updates and click Update everything to update your addons.'); return; }
  // afterAppUpdate admits this only once startup restoration has finished.
  // Do not reuse the initial render (or coalesce with an older refresh): the
  // retired folders may have been absent when that snapshot was taken.
  busy = true; updateButtons();
  const generation = reportGeneration, preferenceRevision = wowheadRevision;
  try {
    const restoredReport = await rc.refresh();
    if (generation !== reportGeneration) { why('The game folder or account changed. Click Update everything to update your addons.'); return; }
    displayReport(restoredReport,false,preferenceRevision);
  } catch(err) {
    why('Could not refresh the restored installation ('+err.message+'). Click Update everything to try again.'); return;
  } finally { busy = false; updateButtons(); }
  if (!lastReport || !lastReport.Game) { why('Choose your game folder, then click Update everything.'); return; }
  if (lastReport.InstalledVersion === '0.0.0') { why('Relax Coach addons are not installed: use Get started to install them.'); return; }
  busy = true; updateButtons();
  let state = 'unknown', o = null, err = null;
  try { state = await rc.gameState(); } catch(_) { state = 'unknown'; }
  if (state === 'closed') { try { o = await rc.checkAddon(); } catch(e) { err = e; } }
  busy = false; updateButtons();
  if (state === 'open') { why('WoW is open, so your addons were not updated. Close WoW, then click Update everything.'); return; }
  if (state !== 'closed') { why('Relax Coach could not tell whether WoW is running, so your addons were not updated. Close WoW, then click Update everything.'); return; }
  if (err) { why('The addon check failed ('+err.message+'). Click Update everything to try again.'); return; }
  // Bundle already current: the installed More addons still update by themselves.
  // "Current" means a complete install with nothing offered. NeedsApp stops
  // everything (app first); a bundle that needs its own button (partial,
  // replaced, repair) is marked and named, and the More addons still update.
  const current = !o.Available && !o.NeedsApp && !!o.Bundle && o.Bundle.state === 'installed';
  if (o.NeedsApp) { why('Your Relax Coach addons were not updated: '+bundleHold(o)+'. Open Updates and use the buttons there.'); return; }
  const held = !current && !plainBundleUpdate(o);
  message('Relax Coach was updated to '+version+'. '+(current ? 'Your Relax Coach addons are up to date; checking your More addons…'
    : held ? 'Your Relax Coach addons were not updated: '+bundleHold(o)+'. Checking your More addons…' : 'Updating your addons…'));
  if (!userNavigated) show('update');
  await updateAll({skipApp:true, offer:o, auto:true, appVersion:version});
}
// Keep every link inside the document or route it through native allowlist validation.
function interceptLink(event) {
  const link = event.target.closest('a');
  if (!link) return;
  event.preventDefault(); event.stopPropagation();
  const url = link.getAttribute('href') || '';
  if (url.startsWith('#')) {
    const section = document.getElementById(url.slice(1));
    if (section) section.scrollIntoView({block:'start'});
  } else if (event.type === 'click' && event.button === 0) {
    rc.openExternal(url).catch(err=>message(err.message));
  }
}
document.addEventListener('click',interceptLink,true);
document.addEventListener('auxclick',interceptLink,true);
document.addEventListener('dragover',event=>event.preventDefault());
document.addEventListener('drop',event=>event.preventDefault());
document.addEventListener('click',event=>{
  const button = event.target.closest('.filters button');
  if (button) setReportFilter(button.closest('.filters'),button);
  const slot = event.target.closest('.slot');
  if (slot) toggleSlot(slot);
});
function toggleSlot(slot) { slot.setAttribute('aria-expanded', String(slot.classList.toggle('open'))); }
// Gear slots open with Enter or Space too, like a button.
document.addEventListener('keydown',event=>{
  const slot = event.target.closest && event.target.closest('.slot');
  if (slot && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); toggleSlot(slot); }
});
// A convenience refresh, not a heartbeat. No timer can close the native window.
setInterval(()=>{if (!document.hidden && !busy) refresh();},5000);
refresh().then(loadPlacement).then(launchChecks);
readUploadStatus();
})();
