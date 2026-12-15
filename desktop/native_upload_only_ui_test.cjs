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
const done='Combat log uploaded and confirmed.';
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
 for (const refusal of ['Only guild members can upload raid logs for the server to process.','No raid night in this log.']) {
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

test('server scoring live: a role outside the member set keeps today\'s default',async t=>{
 for (const role of ['raider','']) {
  const {$}=await setup(t,{guildUploadStatus:()=>officer(true,{IsOfficer:false,Role:role}),guildUploadNotice:()=>''});
  assert.equal(shown($('raid-upload-log')),false,role);
  assert.equal($('raid-upload-queue').textContent,'Queue saved raid night and log');
 }
});

// #172: Retry with an empty queue must not say a log is queued only after
// scoring when Upload log (which queues an unscored log) is offered.
const retryLine=async(t,s)=>{
 const {$}=await setup(t,{guildUploadStatus:()=>s,guildUploadNotice:()=>'',retryRaidUpload:()=>({...s,Seq:2})});
 $('raid-upload-retry').click();await settle();
 return result($);
};
const scoredOnly='Nothing is queued to retry. A combat log is queued only after it is scored on the Raids tab.';

test('Retry, empty queue, server scoring live: the officer line names Upload log too',async t=>{
 for (const role of ['officer','admin']) {
  const line=await retryLine(t,officer(true,{Role:role}));
  assert.equal(line,'Nothing is queued to retry. A combat log is queued after it is scored on the Raids tab or sent with Upload log.');
  assert.doesNotMatch(line,/only after it is scored/);
 }
});

test('Retry, empty queue: flag off, and roles outside the member set, keep today\'s line',async t=>{
 for (const s of [officer(false),officer(false,{IsOfficer:false,Role:'member'}),officer(true,{IsOfficer:false,Role:'raider'})]) {
  assert.equal(await retryLine(t,s),scoredOnly);
 }
});

test('the Upload log action follows the link and upload switch like the queue action',async t=>{
 for (const s of [officer(true,{Linked:false}),officer(true,{Enabled:false})]) {
  const {$}=await setup(t,{guildUploadStatus:()=>s,guildUploadNotice:()=>''});
  assert.equal($('raid-upload-log').disabled,true);
  assert.equal($('raid-upload-queue').disabled,true);
 }
});

// A build with the switch off that reopens a queue with an upload-only job drops it (Go writes
// that recovered status). Settings shows the notice whether or not the
// account has a Raids view; each place shows it once.
const removed='An upload-only job from a newer version was removed; process the log on this PC. The local combat log is kept.';
const removedStatus=()=>JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.upload-only-removed.json','utf8'));
const showing=(root,text)=>[...root.querySelectorAll('[role=status]')].filter(e=>!e.hidden&&e.textContent===text).length;

test('removed upload-only job: Settings shows the notice without a Raids view',async t=>{
 assert.equal(removedStatus().PackMessage,removed);
 const {$,timers}=await setup(t,{reportRefresh:()=>({HTML:'',HasRaids:false,Seq:1}),guildUploadStatus:removedStatus,guildUploadNotice:()=>''});
 timers.forEach(fn=>fn());await settle();
 assert.equal($('raids-view'),null);assert.equal($('raid-pack-status'),null);
 assert.equal(showing($('settings-view'),removed),1,'Settings shows the removal notice');
});

test('removed upload-only job: with a Raids view each place shows it once',async t=>{
 const shell=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-shell','utf8');
 const {$,timers}=await setup(t,{reportRefresh:()=>({HTML:'',HasRaids:true,RaidHTML:shell,Seq:1}),guildUploadStatus:removedStatus,guildUploadNotice:()=>''});
 timers.forEach(fn=>fn());await settle();
 assert.equal(showing($('raids-view'),removed),1,'Raids page shows it once');
 assert.equal(showing($('settings-view'),removed),1,'Settings shows it once');
});

// #163 (d): the always-visible Settings text agrees with the mode. Text inside
// a hidden element is not shown, so it is not read.
const visible=el=>{let t='';for(const n of el.childNodes){if(n.nodeType===3)t+=n.textContent;else if(n.nodeType===1&&!n.hidden&&n.tagName!=='SCRIPT')t+=visible(n);}return t.replace(/\s+/g,' ');};
const uploadCard=$=>visible($('raid-upload-enabled').closest('.card'));
const nightRequired=/Uploads wait until the file has been quiet for five minutes and a night file exists/;
const rawRule=/(?:^|\. )Raw logs upload only when a raid night file exists for that log\./;

test('Settings wording, server scoring off: a night file is required and nothing says only the log is sent',async t=>{
 for (const s of [officer(false),officer(false,{IsOfficer:false,Role:'member'})]) {
  const {$}=await setup(t,{guildUploadStatus:()=>s,guildUploadNotice:()=>''});
  const text=uploadCard($);
  assert.match(text,nightRequired);
  assert.match(text,rawRule);
  assert.doesNotMatch(text,/only the combat log|without one|Upload log/);
 }
});

test('Settings wording, server scoring live: the member and officer text agrees with the Upload log note',async t=>{
 for (const s of [officer(true),officer(true,{IsOfficer:false,Role:'member'})]) {
  const {$}=await setup(t,{guildUploadStatus:()=>s,guildUploadNotice:()=>''});
  const text=uploadCard($);
  assert.match(text,/sends only the combat log/,'the Upload log note is shown');
  assert.doesNotMatch(text,nightRequired,'no unconditional night-file requirement above the note');
  assert.doesNotMatch(text,rawRule,'no unconditional raw-log rule above the note');
  assert.match(text,/Process on this PC also waits for the night file/);
  assert.doesNotMatch(text,/the site finds and scores/,'the note promises no score');
 }
});

test('Settings wording, server scoring live: a role outside the member set keeps today\'s text',async t=>{
 const {$}=await setup(t,{guildUploadStatus:()=>officer(true,{IsOfficer:false,Role:'raider'}),guildUploadNotice:()=>''});
 const text=uploadCard($);
 assert.match(text,nightRequired);
 assert.match(text,rawRule);
 assert.doesNotMatch(text,/only the combat log/);
});

// Go writes the answer of a partial upload-only success (one night left out).
const partialStatus=()=>JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.upload-only-partial.json','utf8'));

test('partial success: the omitted night stays on the result line across polls',async t=>{
 const answer=partialStatus();
 assert.match(answer.Result||'',/logged by a different character/,'Go answer carries the omission');
 let state=officer(true);
 const {$,timers}=await setup(t,{guildUploadStatus:()=>state,guildUploadNotice:()=>'',uploadRaidLog:()=>{state={...answer,Seq:5};return state}});
 $('raw-upload-path').value=log;
 $('raid-upload-log').click();await settle();
 timers.forEach(fn=>fn());await settle();
 assert.equal(result($),answer.Result);
 assert.equal($('raid-upload-log').disabled,false,'action is released');
});

// 1.9.8: the app's switch is on but the site's server_scoring_publish is off
// (or not known yet). Go writes that status: Upload log is hidden, a guild
// member sees the short reason, the default build sees nothing new.
const siteOffStatus=()=>JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.upload-only-site-off.json','utf8'));
const siteOffNote='Upload log is off until the site scores uploaded logs. Process the log on this PC.';

test('site switch off: no Upload log, the officer sees why, today\'s queue button',async t=>{
 const s=siteOffStatus();
 assert.equal(s.ServerScoring,false);assert.equal(s.UploadOnlyNote,siteOffNote);
 const {$,calls}=await setup(t,{guildUploadStatus:()=>({...s,Seq:1}),guildUploadNotice:()=>'',uploadRaidLog:()=>assert.fail('upload-only offered with the site off')});
 assert.equal(shown($('raid-upload-log')),false,'Upload log is hidden');
 assert.equal(shown($('raid-upload-log-note')),false);
 assert.equal(shown($('raid-upload-log-off')),true,'the reason is shown');
 assert.equal($('raid-upload-log-off').textContent,siteOffNote);
 assert.equal($('raid-upload-queue').textContent,'Queue saved raid night and log');
 assert.equal(calls.filter(c=>c.method==='uploadRaidLog').length,0);
});

test('site switch off: a role outside the member set and the default build show no reason',async t=>{
 for (const s of [{...siteOffStatus(),IsOfficer:false,Role:'raider',Seq:1},officer(false),officer(true,{UploadOnlyNote:''})]) {
  const {$}=await setup(t,{guildUploadStatus:()=>s,guildUploadNotice:()=>''});
  assert.equal(shown($('raid-upload-log-off')),false,JSON.stringify(s));
 }
});

test('site switch flips on during the session: the reason goes, Upload log comes',async t=>{
 let state={...siteOffStatus(),Seq:1};
 const {$,timers}=await setup(t,{guildUploadStatus:()=>state,guildUploadNotice:()=>''});
 assert.equal(shown($('raid-upload-log-off')),true);
 state=officer(true,{UploadOnlyNote:'',Seq:2});
 timers.forEach(fn=>fn());await settle();
 assert.equal(shown($('raid-upload-log-off')),false);
 assert.equal(shown($('raid-upload-log')),true);
});

// The site answered off (or a build with the switch off loaded the queue) and
// the upload-only job was removed. Go keeps the removed job's log path in the
// status (RemovedLog); "Score on this PC" beside the notice, in Settings and on
// the Raids page, runs the normal score-then-queue path for that log in one
// click (scoreRemovedLog, which opens it as Raids → Open path does).
const siteOffRemovedStatus=()=>JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.upload-only-site-off-removed.json','utf8'));
const siteOffRemoved='The site is not scoring uploaded logs, so the upload-only job was removed; process the log on this PC. The local combat log is kept.';
const raidShell=()=>readFileSync(process.env.NATIVE_HTML_OUT+'.raid-shell','utf8');
const scoredPage='<section id="raids-view" hidden><p id="raid-pack-status" class="note status" role="status" hidden></p><p>synthetic scored night</p></section>';

test('removed upload-only job: Score on this PC sits beside the notice in Settings and on the Raids page',async t=>{
 for (const fixture of [siteOffRemovedStatus,removedStatus]) {
  const s=fixture();
  assert.match(s.RemovedLog||'',/WoWCombatLog-synthetic\.txt$/,'Go status carries the removed log');
  const {$,timers}=await setup(t,{reportRefresh:()=>({HTML:'',HasRaids:true,RaidHTML:raidShell(),Seq:1}),guildUploadStatus:()=>({...s,Seq:1}),guildUploadNotice:()=>''});
  timers.forEach(fn=>fn());await settle();
  for (const [notice,button] of [['raid-upload-pack-status','raid-upload-score-removed'],['raid-pack-status','raid-score-removed']]) {
   assert.equal(shown($(button)),true,button+' shown');
   assert.equal($(button).textContent,'Score on this PC');
   assert.equal($(notice).nextElementSibling,$(button),button+' is next to the notice');
  }
 }
 assert.equal(siteOffRemovedStatus().PackMessage,siteOffRemoved);
});

test('removed upload-only job: one click runs the normal score path for that log, then the button goes',async t=>{
 for (const button of ['raid-upload-score-removed','raid-score-removed']) {
  let state={...siteOffRemovedStatus(),Seq:1};const scored=[];
  const {$,calls,timers}=await setup(t,{reportRefresh:()=>({HTML:'',HasRaids:true,RaidHTML:raidShell(),Seq:1}),guildUploadStatus:()=>state,guildUploadNotice:()=>'',
   scoreRemovedLog:()=>{scored.push(1);state={...state,RemovedLog:'',Pending:1,Seq:state.Seq+1};return scoredPage},
   raidOpen:()=>assert.fail('the removed log is scored by Go from its own status, not from a path box'),
   queueRaidUpload:()=>assert.fail('no night file is queued by hand'),uploadRaidLog:()=>assert.fail('not an upload-only action')});
  timers.forEach(fn=>fn());await settle();
  $(button).click();await settle();await settle();
  assert.equal(scored.length,1,button+' calls the bridge once');
  assert.equal(calls.filter(c=>c.method==='scoreRemovedLog').length,1);
  assert.deepEqual(calls.find(c=>c.method==='scoreRemovedLog').params,[]);
  assert.match(result($),/scored on the Raids tab/,'the normal score path\'s outcome line');
  assert.equal(shown($('raid-upload-score-removed')),false,'Settings button gone after use');
  assert.equal(shown($('raid-score-removed')),false,'Raids button gone after use');
  timers.forEach(fn=>fn());await settle();
  assert.equal(shown($('raid-upload-score-removed')),false,'stays gone across polls');
 }
});

test('Score on this PC is hidden without a removed log or without a Raids view',async t=>{
 const s=siteOffRemovedStatus();
 const cases=[
  [{...s,RemovedLog:'',Seq:1},true],                 // no path (after use, after restart, other notice)
  [{...s,RemovedLog:undefined,Seq:1},true],          // an older status shape
  [{...s,PackMessage:'',Seq:1},true],                // no notice shown
  [{...s,Seq:1},false],                              // no Raids view: the normal score path cannot run
  [officer(false),true],
 ];
 for (const [state,hasRaids] of cases) {
  const {$,timers}=await setup(t,{reportRefresh:()=>({HTML:'',HasRaids:hasRaids,RaidHTML:hasRaids?raidShell():undefined,Seq:1}),guildUploadStatus:()=>state,guildUploadNotice:()=>'',scoreRemovedLog:()=>assert.fail('hidden button clicked')});
  timers.forEach(fn=>fn());await settle();
  assert.equal(shown($('raid-upload-score-removed')),false,JSON.stringify(state));
  assert.equal(shown($('raid-score-removed')),false,JSON.stringify(state));
 }
});

// #172 with the 1.9.8 site switch: Retry with an empty queue names Upload log
// only when Upload log is offered, i.e. the app's switch is on and the site
// said it scores uploaded logs. Site off (Go's status) or not known yet keeps
// the scored-only line, so the Retry line and the button agree.
const siteRetryLine=async(t,s)=>{
 const {$}=await setup(t,{guildUploadStatus:()=>({...s,Seq:1}),guildUploadNotice:()=>'',retryRaidUpload:()=>({...s,Seq:2})});
 $('raid-upload-retry').click();await settle();
 return {line:result($),offered:shown($('raid-upload-log'))};
};

test('Retry, empty queue, site switch off or unknown: the officer line does not name Upload log',async t=>{
 const off=siteOffStatus();
 assert.equal(off.ServerScoring,false);assert.equal(off.IsOfficer,true);assert.equal(off.UploadOnlyNote,siteOffNote);
 // Unknown (no /me answer yet, null or another value): Go sends the same
 // fields as off; a status without the field must not offer it either.
 const unknown={...off};delete unknown.ServerScoring;
 for (const s of [off,{...off,Role:'admin'},unknown]) {
  const {line,offered}=await siteRetryLine(t,s);
  assert.equal(offered,false,JSON.stringify(s));
  assert.equal(line,'Nothing is queued to retry. A combat log is queued only after it is scored on the Raids tab.',JSON.stringify(s));
  assert.doesNotMatch(line,/Upload log/);
 }
});

test('Retry, empty queue, site switch on: the officer line names Upload log',async t=>{
 const {line,offered}=await siteRetryLine(t,{...siteOffStatus(),ServerScoring:true,UploadOnlyNote:''});
 assert.equal(offered,true);
 assert.equal(line,'Nothing is queued to retry. A combat log is queued after it is scored on the Raids tab or sent with Upload log.');
});

// Upload log is every linked guild member's while the site scores uploaded
// logs; while it does not (off, unknown, or the default build), a member keeps
// today's default, as an officer does.
const member=(live,extra)=>officer(live,{IsOfficer:false,Role:'member',...extra});

test('server scoring live: a member gets Upload log, as an officer does',async t=>{
 const {$}=await setup(t,{guildUploadStatus:()=>member(true),guildUploadNotice:()=>''});
 assert.equal(shown($('raid-upload-log')),true,'Upload log is offered to a member');
 assert.equal(shown($('raid-upload-log-note')),true);
 assert.doesNotMatch($('raid-upload-log-note').textContent,/officer/i,'the note a member sees does not address officers');
 assert.equal($('raid-upload-queue').textContent,'Process on this PC');
 assert.equal(shown($('raid-upload-log-off')),false);
});

test('site switch off or unknown: a member sees the short reason and today\'s queue button',async t=>{
 const off={...siteOffStatus(),IsOfficer:false,Role:'member',Seq:1};
 const unknown={...off};delete unknown.ServerScoring;
 for (const s of [off,unknown]) {
  const {$}=await setup(t,{guildUploadStatus:()=>s,guildUploadNotice:()=>'',uploadRaidLog:()=>assert.fail('upload-only offered with the site off')});
  assert.equal(shown($('raid-upload-log')),false,JSON.stringify(s));
  assert.equal(shown($('raid-upload-log-off')),true,JSON.stringify(s));
  assert.equal($('raid-upload-log-off').textContent,siteOffNote);
  assert.equal($('raid-upload-queue').textContent,'Queue saved raid night and log');
 }
});

test('Retry, empty queue, site switch on: the member line names Upload log',async t=>{
 const {line,offered}=await siteRetryLine(t,{...siteOffStatus(),IsOfficer:false,Role:'member',ServerScoring:true,UploadOnlyNote:''});
 assert.equal(offered,true);
 assert.equal(line,'Nothing is queued to retry. A combat log is queued after it is scored on the Raids tab or sent with Upload log.');
});

test('a member without the site switch (default build) keeps today\'s default',async t=>{
 for (const s of [member(false),member(false,{ServerScoring:undefined})]) {
  const {$}=await setup(t,{guildUploadStatus:()=>s,guildUploadNotice:()=>''});
  assert.equal(shown($('raid-upload-log')),false,JSON.stringify(s));
  assert.equal(shown($('raid-upload-log-off')),false,JSON.stringify(s));
  assert.equal($('raid-upload-queue').textContent,'Queue saved raid night and log');
 }
});
