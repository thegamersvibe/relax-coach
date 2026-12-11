// Offline native-shell behavior only, not a Windows/WebView2 acceptance test.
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
const status=()=>({Linked:true,Enabled:true,IsOfficer:false,Role:'member',Busy:false,Pending:0,Message:'Linked.',Seq:1});
test('member controls default on; opt-out changes only upload state',async t=>{
 const state=status();const saved=[];
 const {$,dom,calls}=await setup(t,{guildUploadStatus:()=>state,guildUploadNotice:()=>'',setRaidUpload:value=>{saved.push(value);state.Enabled=value==='true';state.Seq++;return {...state}}});
 assert.equal($('raid-upload-enabled').checked,true);assert.equal($('raid-upload-enabled').disabled,false);
 assert.equal(calls.filter(c=>c.method==='linkCompanion').length,0,'no automatic link');
 $('raid-upload-enabled').checked=false;$('raid-upload-enabled').dispatchEvent(new dom.window.Event('change'));
 await settle();assert.deepEqual(saved,['false']);assert.equal($('raid-upload-enabled').checked,false);
 assert.equal($('raid-upload-queue').disabled,true);
 assert.equal($('raid-upload-link').disabled,true,'off makes no linking calls either');
});
test('notice and 403 are text; link action is explicit and single-flight',async t=>{
 let links=0;const state={...status(),Message:'The site does not allow this account to upload night files. Raw combat log uploaded.'};
 const notice='Relax Coach uploads your raid combat log to the guild site so officers can review the night. Only officers can see it. Turn off in Settings.';
 const {$}=await setup(t,{guildUploadStatus:()=>state,guildUploadNotice:()=>notice,linkCompanion:()=>{links++;return {...state,Seq:2,Linking:true,LinkMessage:'Approve code ABCD2345 on relaxbro.app.'}}});
 assert.equal($('raid-upload-notice').textContent,notice);assert.equal($('raid-upload-notice').hidden,false);
 assert.match($('raid-upload-status').textContent,/does not allow.*Raw combat log uploaded/);
 $('raid-upload-link').click();$('raid-upload-link').click();await settle();assert.equal(links,1);
 assert.equal($('raid-upload-link').disabled,true);
});
for (const initial of [true,false]) for (const order of ['read-first','save-first']) {
 test(`upload preference keeps backend order: ${initial} ${order}`,async t=>{
  let reads=0,readReply,saveReply;
  const old={...status(),Enabled:initial,Seq:2},saved={...status(),Enabled:!initial,Seq:3};
  const {$,dom,timers}=await setup(t,{guildUploadNotice:()=>'',guildUploadStatus:()=>++reads===1?{...old,Seq:1}:new Promise(r=>{readReply=r}),setRaidUpload:()=>new Promise(r=>{saveReply=r})});
  timers[0]();await settle();
  $('raid-upload-enabled').checked=!initial;$('raid-upload-enabled').dispatchEvent(new dom.window.Event('change'));await settle();
  const releaseRead=async()=>{readReply(old);await settle()},releaseSave=async()=>{saveReply(saved);await settle();assert.equal($('raid-upload-enabled').checked,!initial)};
  if(order==='read-first'){await releaseRead();await releaseSave()}else{await releaseSave();await releaseRead()}
  assert.equal($('raid-upload-enabled').checked,!initial);
  assert.equal($('raid-upload-enabled').disabled,false);
 });
}

test('saved upload offers raid filenames only before calling the bridge',async t=>{
 const queued=[];
 const {$}=await setup(t,{guildUploadStatus:status,guildUploadNotice:()=>'',queueRaidUpload:value=>{queued.push(JSON.parse(value));return {...status(),Seq:2}}});
 $('raw-upload-path').value='C:\\Logs\\WoWCombatLog.txt';
 $('night-upload-path').value='C:\\Logs\\dungeon-20260101-aaaaaaaa.json';
 $('raid-upload-queue').click();await settle();
 assert.equal(queued.length,0,'dungeon path reached queue bridge');
 assert.match($('raid-upload-status').textContent,/Only raid night files/);
 $('night-upload-path').value='C:\\Logs\\raid-20260101-aaaaaaaa.json';
 $('raid-upload-queue').click();await settle();
 assert.deepEqual(queued,[{nightPath:'C:\\Logs\\raid-20260101-aaaaaaaa.json',logPath:'C:\\Logs\\WoWCombatLog.txt'}]);
});

test('writer night filenames reach the bridge; random JSON does not',async t=>{
 const queued=[];
 const {$}=await setup(t,{guildUploadStatus:status,guildUploadNotice:()=>'',queueRaidUpload:value=>{queued.push(JSON.parse(value));return {...status(),Seq:2}}});
 $('raw-upload-path').value='synthetic.log';
 $('night-upload-path').value='random.json';$('raid-upload-queue').click();await settle();assert.equal(queued.length,0);
 $('night-upload-path').value='night-example.json';$('raid-upload-queue').click();await settle();assert.equal(queued.length,1);
 assert.equal(queued[0].nightPath,'night-example.json');
});

test('Settings Retry uploads invokes the existing retry bridge',async t=>{
 let retries=0;
 const {$}=await setup(t,{guildUploadStatus:status,guildUploadNotice:()=>'',retryRaidUpload:()=>{retries++;return {...status(),Seq:2}}});
 assert.equal($('raid-upload-retry').textContent.trim(),'Retry uploads');
 assert.equal($('raid-upload-retry').disabled,false);
 $('raid-upload-retry').click();await settle();assert.equal(retries,1);
});

test('browse pack failures stay visible in the raid page while raw succeeds',async t=>{
 const note='Browse pack not uploaded: revision mismatch. <b>Night and raw uploads are kept.</b>';
 const {$,timers}=await setup(t,{reportRefresh:()=>({HTML:'',HasRaids:true,RaidHTML:readFileSync(process.env.NATIVE_HTML_OUT+'.raid-shell','utf8'),Seq:1}),guildUploadStatus:()=>({...status(),PackMessage:note,Message:'Raw combat log uploaded.'}),guildUploadNotice:()=>''});
 timers.forEach(fn=>fn());await settle();
 const element=$('raid-pack-status');assert.ok(element,'raid notice exists');
 assert.equal(element.closest('#raids-view').id,'raids-view');
 assert.equal(element.textContent,note);assert.equal(element.hidden,false);
 assert.equal(element.querySelector('b'),null,'notice must be plain text');
});

test('off save failure restores the last backend preference',async t=>{
 const {$,dom}=await setup(t,{guildUploadStatus:()=>status(),guildUploadNotice:()=>'',setRaidUpload:()=>{throw new Error('Could not save upload settings.')}});
 $('raid-upload-enabled').checked=false;$('raid-upload-enabled').dispatchEvent(new dom.window.Event('change'));
 await settle();assert.equal($('raid-upload-enabled').checked,true);assert.match($('raid-upload-status').textContent,/Could not save/);
});

// A combat log that was never scored has no night file. The Settings upload
// action must not end on a filename rule or a status line the next poll erases.
const raidShell=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-shell','utf8');
const officerReport=()=>({HTML:'<p>Coach</p>',Game:'C:\\WoW',Account:'A#1',Accounts:[{ID:'A#1'}],HasRaids:true,RaidHTML:raidShell,Seq:1});
const unscoredLog='C:\\Logs\\WoWCombatLog-synthetic.txt';
// The action's own result line; a failure names what the user saw instead.
const result=$=>{const e=$('raid-upload-result');return e&&!e.hidden?e.textContent:''};
const saw=$=>'user saw: '+JSON.stringify($('raid-upload-status').textContent);
test('an unscored combat log is scored through the Raids open route, which queues it',async t=>{
 const scored=[];let state=status();
 const scoredPage=raidShell.replace('Open a combat log','Synthetic scored night. Open a combat log');
 const {$,calls}=await setup(t,{reportRefresh:officerReport,raidPage:()=>raidShell,guildUploadStatus:()=>state,guildUploadNotice:()=>'',
  queueRaidUpload:()=>assert.fail('no night file to queue'),
  raidOpen:path=>{scored.push(path);state={...status(),Pending:1,Message:'Waiting for the combat log to be quiet for five minutes.',Seq:5};return scoredPage}});
 assert.ok($('nav-raids'),'fixture account has the Raids tab');
 $('raw-upload-path').value=unscoredLog;$('night-upload-path').value='';
 $('raid-upload-queue').click();await settle();await settle();
 assert.deepEqual(scored,[unscoredLog],'the log is scored by the same route as Raids → Open path; '+saw($));
 assert.equal(calls.filter(c=>c.method==='queueRaidUpload').length,0);
 assert.equal($('raids-view').hidden,false,'the scored night is shown');
 assert.match($('raids-view').textContent,/Synthetic scored night/);
 assert.match($('raid-upload-status').textContent,/quiet for five minutes/,'queue status is read after scoring');
 assert.match(result($),/was scored on the Raids tab\. The Raids page shows each night it found and whether it was saved and queued/,saw($));
 assert.equal($('raid-upload-queue').disabled,false,'action is released');
});
// A result that was not shown is not known to be a failure: say only that.
const notShown=/^The scoring result wasn't shown here; check the Raids tab and the upload status before trying again\./;
test('scoring that throws points to the Raids tab and the upload status',async t=>{
 const {$,calls}=await setup(t,{reportRefresh:officerReport,raidPage:()=>raidShell,guildUploadStatus:status,guildUploadNotice:()=>'',
  queueRaidUpload:()=>assert.fail('no night file to queue'),raidOpen:()=>{throw new Error('combat log must be a regular file')}});
 $('raw-upload-path').value=unscoredLog;$('night-upload-path').value='';
 $('raid-upload-queue').click();await settle();await settle();
 assert.equal(calls.filter(c=>c.method==='raidOpen').length,1);
 assert.match(result($),notShown,saw($));
 assert.doesNotMatch(result($),/hasn't been scored|did not finish|queued/,'user saw: '+JSON.stringify(result($)));
 assert.match($('global-status').textContent,/regular file/);
 assert.equal($('raid-upload-queue').disabled,false,'action is released');
});
test('without the Raids tab an unscored log gets the score-first message, kept across status polls',async t=>{
 const {$,calls,timers}=await setup(t,{guildUploadStatus:status,guildUploadNotice:()=>'',queueRaidUpload:()=>assert.fail('queued without a night file'),raidOpen:()=>assert.fail('scored without the Raids tab')});
 assert.equal($('nav-raids'),null);
 $('raw-upload-path').value=unscoredLog;$('night-upload-path').value='';
 $('raid-upload-queue').click();await settle();
 timers.forEach(fn=>fn());await settle();
 assert.match(result($),/This combat log hasn't been scored yet\. Score it first, then upload\./,saw($));
 assert.match(result($),/Raids tab/);
 assert.equal(calls.filter(c=>c.method==='raidOpen'||c.method==='queueRaidUpload').length,0);
});
test('a combat log typed into the night box is pointed at the right box',async t=>{
 const {$,calls}=await setup(t,{guildUploadStatus:status,guildUploadNotice:()=>'',queueRaidUpload:()=>assert.fail('queued a log as a night')});
 $('night-upload-path').value=unscoredLog;$('raw-upload-path').value='';
 $('raid-upload-queue').click();await settle();
 assert.match(result($),/combat log.*Combat log box.*night file empty/,saw($));
 assert.equal(calls.filter(c=>c.method==='queueRaidUpload').length,0);
});
test('Retry with nothing queued says so and how a log gets queued',async t=>{
 let pending=0;
 const {$,timers}=await setup(t,{guildUploadStatus:status,guildUploadNotice:()=>'',retryRaidUpload:()=>({...status(),Pending:pending,Seq:2})});
 $('raid-upload-retry').click();await settle();timers.forEach(fn=>fn());await settle();
 assert.match(result($),/Nothing is queued to retry.*scored/,saw($));
 pending=1;$('raid-upload-retry').click();await settle();
 assert.equal(result($),'','queued work retries without the empty-queue note');
});

// raidOpen renders read and parse failures (and a log without nights) as an
// error page; Settings must not call that a scored log.
test('scoring that renders an error page says it failed and what to do',async t=>{
 const errorPage=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-open-error','utf8');
 const {$,calls}=await setup(t,{reportRefresh:officerReport,raidPage:()=>raidShell,guildUploadStatus:status,guildUploadNotice:()=>'',
  queueRaidUpload:()=>assert.fail('no night file to queue'),raidOpen:()=>errorPage});
 $('raw-upload-path').value=unscoredLog;$('night-upload-path').value='';
 $('raid-upload-queue').click();await settle();await settle();
 assert.equal(calls.filter(c=>c.method==='raidOpen').length,1);
 assert.match($('raids-view').textContent,/no nights found in this combat log/,'the error page is shown');
 assert.doesNotMatch(result($),/was scored/,'user saw: '+JSON.stringify(result($)));
 assert.equal(result($),'Scoring failed: no nights found in this combat log. Nothing was queued. Fix the log or choose another one, then try again.');
 assert.equal($('raid-upload-queue').disabled,false,'action is released');
});
test('a late empty Retry reply does not override a newer status with work pending',async t=>{
 let state={...status(),Seq:1},reply;
 const {$,timers}=await setup(t,{guildUploadStatus:()=>state,guildUploadNotice:()=>'',retryRaidUpload:()=>new Promise(r=>{reply=r})});
 $('raid-upload-retry').click();await settle();
 state={...status(),Pending:1,Message:'Waiting for the combat log to be quiet for five minutes.',Seq:3};
 timers[0]();await settle();
 assert.match($('raid-upload-status').textContent,/quiet for five minutes/);
 reply({...status(),Pending:0,Seq:2});await settle();
 assert.equal(result($),'','user saw: '+JSON.stringify(result($)));
 assert.match($('raid-upload-status').textContent,/quiet for five minutes/,'older reply is not shown');
});
test('the no-Raids-tab note goes away once a refreshed report shows the Raids tab',async t=>{
 let report={...officerReport(),HasRaids:false,RaidHTML:''};
 const {$,timers}=await setup(t,{reportRefresh:()=>report,raidPage:()=>raidShell,guildUploadStatus:status,guildUploadNotice:()=>'',raidOpen:()=>assert.fail('scored without the Raids tab')});
 assert.equal($('nav-raids'),null);
 $('raw-upload-path').value=unscoredLog;$('night-upload-path').value='';
 $('raid-upload-queue').click();await settle();
 assert.match(result($),/Score it first.*Raids tab of the selected account/);
 report={...officerReport(),Seq:2};
 timers.forEach(fn=>fn());await settle();await settle();
 assert.ok($('nav-raids'),'refreshed report shows the Raids tab');
 assert.equal(result($),'','user saw: '+JSON.stringify(result($)));
});
test('a Settings scoring request superseded by a newer Raids view does not say the log is unscored',async t=>{
 let reply;
 const scoredPage=raidShell.replace('Open a combat log','Synthetic scored night. Open a combat log');
 const {$}=await setup(t,{reportRefresh:officerReport,raidPage:()=>scoredPage,guildUploadStatus:status,guildUploadNotice:()=>'',
  queueRaidUpload:()=>assert.fail('no night file to queue'),raidOpen:()=>new Promise(r=>{reply=r})});
 $('raw-upload-path').value=unscoredLog;$('night-upload-path').value='';
 $('raid-upload-queue').click();await settle();
 $('nav-raids').click();await settle();await settle();
 assert.match($('raids-view').textContent,/Synthetic scored night/,'the newer Raids view is shown');
 reply(raidShell);await settle();await settle();
 assert.match(result($),notShown,saw($));
 assert.doesNotMatch(result($),/hasn't been scored|did not finish|queued/,'user saw: '+JSON.stringify(result($)));
 assert.equal($('raid-upload-queue').disabled,false,'action is released');
});
test('a raid rules failure says the rules did not load, not to fix the log',async t=>{
 const configPage=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-config-error','utf8');
 const {$}=await setup(t,{reportRefresh:officerReport,raidPage:()=>raidShell,guildUploadStatus:status,guildUploadNotice:()=>'',
  queueRaidUpload:()=>assert.fail('no night file to queue'),raidOpen:()=>configPage});
 $('raw-upload-path').value=unscoredLog;$('night-upload-path').value='';
 $('raid-upload-queue').click();await settle();await settle();
 assert.match($('raids-view').textContent,/Raid configuration: scoring\.json: synthetic invalid rules/,'the error page is shown');
 assert.equal(result($),'Scoring failed: Raid configuration: scoring.json: synthetic invalid rules. Nothing was queued. The raid rules could not be loaded, so no combat log can be scored. Restart Relax Coach to load them again; if this message stays, update the app.');
 assert.doesNotMatch(result($),/Fix the log|choose another/);
 assert.equal($('raid-upload-queue').disabled,false,'action is released');
});
test('a stale Retry reply releases Retry and Queue at once',async t=>{
 let state={...status(),Seq:1},reply;
 const {$,timers}=await setup(t,{guildUploadStatus:()=>state,guildUploadNotice:()=>'',retryRaidUpload:()=>new Promise(r=>{reply=r})});
 $('raid-upload-retry').click();await settle();
 assert.equal($('raid-upload-retry').disabled,true,'busy while the retry runs');
 state={...status(),Pending:1,Message:'Waiting for the combat log to be quiet for five minutes.',Seq:3};
 timers[0]();await settle();
 reply({...status(),Pending:0,Seq:2});await settle();
 assert.match($('raid-upload-status').textContent,/quiet for five minutes/,'older reply is not shown');
 assert.equal($('raid-upload-retry').disabled,false,'Retry released without waiting for the next poll');
 assert.equal($('raid-upload-queue').disabled,false,'Queue released without waiting for the next poll');
 assert.equal($('raid-upload-link').disabled,false,'Link released without waiting for the next poll');
});
