// Offline native-shell behavior of the upload-only action, both flag values.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {JSDOM}=require('jsdom');
const html=readFileSync(process.env.NATIVE_HTML_OUT,'utf8');
const settle=()=>new Promise(r=>setTimeout(r,30));
async function setup(t,handlers){
 let listener;const calls=[],timers=[];
 const dom=new JSDOM(html,{runScripts:'dangerously',pretendToBeVisual:true,beforeParse(w){
  w.setInterval=fn=>{timers.push(fn);return timers.length};w.requestAnimationFrame=()=>0;w.fetch=()=>assert.fail('native page must not send network requests');
  w.chrome={webview:{addEventListener(_,fn){listener=fn},postMessage(raw){const q=JSON.parse(raw);calls.push(q);Promise.resolve().then(async()=>{
   try{const value=handlers[q.method]?await handlers[q.method](...q.params):null;listener({data:{kind:'native-response',id:q.id,result:value}})}catch(e){listener({data:{kind:'native-response',id:q.id,error:e.message}})}
  })}}};
 }});t.after(()=>dom.window.close());await settle();await settle();return {dom,calls,timers,$:id=>dom.window.document.getElementById(id)};
}
const done='Uploaded. The site scores this night within about 10 minutes.';
const officer=(live,extra)=>({Linked:true,Enabled:true,IsOfficer:true,Role:'officer',Busy:false,Pending:0,Message:'Linked.',Seq:1,ServerScoring:live,...extra});
const log='C:\\Logs\\WoWCombatLog-synthetic.txt';
const result=$=>{const e=$('raid-upload-result');return e&&!e.hidden?e.textContent:''};
const shown=e=>!!e&&!e.hidden;

test('server scoring off: no Upload log action, today\'s queue button and wording',async t=>{
 const {$,calls}=await setup(t,{guildUploadStatus:()=>officer(false),guildUploadNotice:()=>'',uploadRaidLog:()=>assert.fail('upload-only offered with server scoring off')});
 assert.equal(shown($('raid-upload-log')),false,'Upload log is hidden');
 assert.equal($('raid-upload-queue').textContent,'Queue saved raid night and log');
 assert.equal(calls.filter(c=>c.method==='uploadRaidLog').length,0);
 assert.doesNotMatch(readFileSync(process.env.NATIVE_HTML_OUT,'utf8').replace(/<script[\s\S]*?<\/script>/g,''),/scores this night/,'the upload-only line is not static page text');
});

test('server scoring live: Upload log is the officer default, Process on this PC the fallback',async t=>{
 let state=officer(true);const uploads=[];
 const {$,timers}=await setup(t,{guildUploadStatus:()=>state,guildUploadNotice:()=>'',
  uploadRaidLog:path=>{uploads.push(path);state=officer(true,{Pending:1,Message:'Waiting for the combat log to be quiet for five minutes.',Seq:2});return state}});
 assert.equal(shown($('raid-upload-log')),true,'Upload log is offered');
 assert.equal($('raid-upload-log').textContent,'Upload log');
 assert.equal($('raid-upload-log').classList.contains('secondary'),false,'Upload log is the primary action');
 assert.equal($('raid-upload-queue').textContent,'Process on this PC');
 assert.equal($('raid-upload-queue').classList.contains('secondary'),true);
 assert.equal($('raid-upload-log').compareDocumentPosition($('raid-upload-queue'))&4,4,'Upload log comes first');
 $('raw-upload-path').value=log;$('night-upload-path').value='';
 $('raid-upload-log').click();await settle();
 assert.deepEqual(uploads,[log]);
 assert.match($('raid-upload-status').textContent,/quiet for five minutes/);
 state=officer(true,{Message:done,Seq:3});
 timers.forEach(fn=>fn());await settle();
 assert.equal($('raid-upload-status').textContent,done);
});

test('server scoring live: a refusal stays on the result line across polls',async t=>{
 for (const refusal of ['Only officers can upload raid logs for the server to process.','No raid night in this log.']) {
  const {$,timers}=await setup(t,{guildUploadStatus:()=>officer(true),guildUploadNotice:()=>'',uploadRaidLog:()=>{throw new Error(refusal)}});
  $('raw-upload-path').value=log;
  $('raid-upload-log').click();await settle();
  timers.forEach(fn=>fn());await settle();
  assert.equal(result($),refusal);
  assert.equal($('raid-upload-log').disabled,false,'action is released');
 }
});

test('server scoring live: an empty log box asks for the log and calls nothing',async t=>{
 const {$,calls}=await setup(t,{guildUploadStatus:()=>officer(true),guildUploadNotice:()=>'',uploadRaidLog:()=>assert.fail('called without a log')});
 $('raw-upload-path').value='  ';
 $('raid-upload-log').click();await settle();
 assert.match(result($),/Combat log box/);
 assert.equal(calls.filter(c=>c.method==='uploadRaidLog').length,0);
});

test('server scoring live: a known member keeps today\'s default',async t=>{
 const {$}=await setup(t,{guildUploadStatus:()=>officer(true,{IsOfficer:false,Role:'member'}),guildUploadNotice:()=>''});
 assert.equal(shown($('raid-upload-log')),false);
 assert.equal($('raid-upload-queue').textContent,'Queue saved raid night and log');
});

test('the Upload log action follows the link and upload switch like the queue action',async t=>{
 for (const s of [officer(true,{Linked:false}),officer(true,{Enabled:false})]) {
  const {$}=await setup(t,{guildUploadStatus:()=>s,guildUploadNotice:()=>''});
  assert.equal($('raid-upload-log').disabled,true);
  assert.equal($('raid-upload-queue').disabled,true);
 }
});
