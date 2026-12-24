// Real Go HTML, fake native transport. Not a Windows/WebView2 acceptance test.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {JSDOM}=require('jsdom');
const html=readFileSync(process.env.NATIVE_HTML_OUT,'utf8');
const raid=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-shell','utf8');
const body=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-body','utf8');
const deaths=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-deaths','utf8');
const withBody=content=>'<section id="raids-view" hidden><header class="pagehead"><h2>Raids</h2></header><div id="raids-body" class="pane">'+content+'</div></section>';
const settle=()=>new Promise(r=>setTimeout(r,30));
const report=(allowed,account='A#1')=>({HTML:'<p>Coach</p>',Game:'C:\\WoW',Account:account,Accounts:[{ID:'A#1'},{ID:'B#2'}],HasRaids:allowed,RaidHTML:allowed?raid:'',InstalledVersion:'1.8.1'});
async function setup(t,handlers){
 let listener;const calls=[];
 const dom=new JSDOM(html,{runScripts:'dangerously',pretendToBeVisual:true,beforeParse(w){
  w.setInterval=()=>1;w.requestAnimationFrame=()=>0;
  w.chrome={webview:{addEventListener(_,f){listener=f},postMessage(raw){
   const req=JSON.parse(raw);calls.push(req);
   Promise.resolve().then(async()=>{try{const fn=handlers[req.method];const result=fn?await fn(...req.params):null;listener({data:{kind:'native-response',id:req.id,result}})}catch(e){listener({data:{kind:'native-response',id:req.id,error:e.message}})}});
  }}};w.fetch=()=>assert.fail('page sent network request');
 }});t.after(()=>dom.window.close());await settle();await settle();
 return {dom,calls,$:id=>dom.window.document.getElementById(id)};
}
test('row detail opens exact part evidence and closes without losing lists',async t=>{
 const {$,dom}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>withBody(body)});
 $('nav-raids').click();await settle();
 const row=dom.window.document.querySelector('[data-raid-player="1"]');
 row.querySelector('button').click();
 assert.equal($('raid-player-1').hidden,false);
 assert.match($('raid-player-1').textContent,/boss_damage/);
 const detail=$('raid-player-1').querySelector('details');detail.querySelector('summary').click();
 assert.equal(detail.open,true);
 $('raid-player-1').querySelector('[data-raid-close]').click();assert.equal($('raid-player-1').hidden,true);
 assert.ok($('raid-ranked'));
});
test('all player and officer names stay text at the real HTML insertion sink',async t=>{
 const escaped=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-escape','utf8');
 const {$,dom}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>withBody(escaped)});
 $('nav-raids').click();await settle();
 assert.equal($('raids-view').querySelector('img,script,[onerror]'),null);
 const special=`<img src="x" onerror="alert(1)">&'`;
 for(const prefix of ['Logger','Ranked','Provisional','Unscored','Unmatched','Death','Owner','First','Following','Officer','Top','Bottom','ScoreTop','ScoreBottom']) {
  assert.ok($('raids-view').textContent.includes(prefix+special),prefix+' lost literal name text');
 }
});
test('every name is escaped, control-free and bidi-isolated at insertion',async t=>{
 const content=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-bidi','utf8');
 const expected=JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.raid-bidi-names.json','utf8'));
 const {$,dom}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>withBody(content)});
 $('nav-raids').click();await settle();
 const view=$('raids-view');
 assert.equal(view.querySelector('img,script,[onerror]'),null);
 assert.doesNotMatch(view.textContent,/[\u061c\ufeff\u2060-\u2064\u00ad\u180e\u200b-\u200f\u202a-\u202e\u2066-\u2069\u115f\u1160\u3164\uffa0\u034f\u17b4\u17b5\u{e0000}-\u{e007f}]/u);
 for(const name of expected) assert.ok([...view.querySelectorAll('bdi')].some(n=>n.textContent===name),'missing isolated name');
 // Check every occurrence, including names repeated in closed player details.
 const walker=dom.window.document.createTreeWalker(view,dom.window.NodeFilter.SHOW_TEXT);
 let checked=0;
 while(walker.nextNode()) {
  const node=walker.currentNode;
  if(!node.textContent.includes('<img src=')) continue;
  assert.equal(node.parentElement.tagName,'BDI','name escaped isolation');
  assert.ok(expected.includes(node.textContent),'name text was changed');
  checked++;
 }
 assert.ok(checked>=expected.length);
});
test('death filters keep unknown separate and restore all rows',async t=>{
 const {$,dom}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>withBody(deaths)});
 $('nav-raids').click();await settle();
 const doc=dom.window.document,rows=()=>[...doc.querySelectorAll('[data-death-kind]')];
 assert.equal(rows().length,3);
 for(const filter of ['unknown','avoidable','all']) {
  const button=doc.querySelector('[data-death-filter="'+filter+'"]');button.click();
  assert.equal(button.getAttribute('aria-pressed'),'true');
  for(const row of rows()) assert.equal(row.hidden,filter!=='all'&&row.dataset.deathKind!==filter);
 }
});
for(const state of [false,null,'true']) test('locked state '+state+' has no Raids DOM',async t=>{
 const {$}=await setup(t,{reportRefresh:()=>report(state)});
 assert.equal($('nav-raids'),null);assert.equal($('raids-view'),null);
});
test('officer renders navigation and enters the guarded route',async t=>{
 const {$,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>raid});
 assert.ok($('nav-raids'));$('nav-raids').click();await settle();
 assert.equal(calls.filter(r=>r.method==='raidPage').length,1);
 assert.equal($('raids-view').hidden,false);assert.equal($('report-view').hidden,true);
 $('nav-report').click();assert.equal($('raids-view').hidden,true);
});
test('account switch removes DOM immediately and drops late raid reply',async t=>{
 let releasePage,releaseAccount;
 const {$,dom}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>new Promise(r=>releasePage=r),selectAccount:()=>new Promise(r=>releaseAccount=r)});
 $('nav-raids').click();await settle();
 $('account-select').value='B#2';$('account-select').dispatchEvent(new dom.window.Event('change',{bubbles:true}));await settle();
 assert.equal($('nav-raids'),null);assert.equal($('raids-view'),null);
 releasePage(raid);await settle();assert.equal($('raids-view'),null);
 releaseAccount(report(false,'B#2'));await settle();assert.equal($('raids-view'),null);
});
test('refresh and a refused direct route both revoke existing page',async t=>{
 let allowed=true,refused=false;
 const {$}=await setup(t,{reportRefresh:()=>report(allowed),raidPage:()=>{if(refused)throw Error('Raids locked');return raid}});
 $('nav-raids').click();await settle();allowed=false;$('refresh').click();await settle();
 assert.equal($('nav-raids'),null);assert.equal($('raids-view'),null);assert.equal($('report-view').hidden,false);
 allowed=true;$('refresh').click();await settle();refused=true;$('nav-raids').click();await settle();
 assert.equal($('nav-raids'),null);assert.equal($('raids-view'),null);
 assert.match($('global-status').textContent,/locked/);
});
for (const refreshFirst of [false,true]) test('route lock wins over refresh reply order '+refreshFirst,async t=>{
 let releaseRefresh,rejectPage,hold=false;
 const {$,calls}=await setup(t,{reportRefresh:()=>hold?new Promise(r=>releaseRefresh=r):report(true),raidPage:()=>new Promise((_,reject)=>rejectPage=reject)});
 hold=true;$('refresh').click();await settle();$('nav-raids').click();await settle();
 if(refreshFirst){releaseRefresh(report(true));await settle();}
 rejectPage(Error('Raids locked: current reading invalid'));await settle();
 if(!refreshFirst){releaseRefresh(report(true));await settle();}
 assert.equal($('nav-raids'),null);assert.equal($('raids-view'),null);
 assert.match($('global-status').textContent,/Raids locked: current reading invalid/);
 assert.equal(calls.filter(r=>r.method==='raidPage').length,1);
});
test('first refresh failure preserves the initial-context route lock message',async t=>{
 let rejectRefresh;
 const {$,dom}=await setup(t,{reportRefresh:()=>new Promise((_,reject)=>rejectRefresh=reject),raidPage:()=>{throw Error('Raids locked: initial reading invalid')}});
 // An initially admitted native shell can be used while its first RPC waits.
 $('nav-update').insertAdjacentHTML('beforebegin','<button id="nav-raids">Raids</button>');
 $('update-view').insertAdjacentHTML('beforebegin',raid);
 $('nav-raids').click();await settle();
 rejectRefresh(Error('offline'));await settle();
 assert.equal($('nav-raids'),null);assert.equal($('raids-view'),null);
 assert.match($('global-status').textContent,/Raids locked: initial reading invalid/);
});
test('a later refresh cannot unlock without a new guarded route verdict',async t=>{
 let locked=true;
 const {$,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>{if(locked)throw Error('Raids locked: stale');return raid}});
 $('nav-raids').click();await settle();$('refresh').click();await settle();
 assert.equal($('nav-raids'),null);assert.match($('global-status').textContent,/locked/);
 locked=false;$('refresh').click();await settle();
 assert.ok($('nav-raids'));
 assert.ok(calls.filter(r=>r.method==='raidPage').length>=3,'refresh alone fabricated admission');
});
const opened=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-opened','utf8');
test('the import progress line ends even when newer work replaced its page',async t=>{
 let finish;
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>raid,raidImportReport:()=>new Promise(r=>{finish=()=>r(opened);})});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();
 $('nav-raids').click();await settle();finish();await settle();
 assert.equal($('global-status').textContent,'');
});
test('an import that ends after the Raids page was loaded again still shows its log',async t=>{
 let finish,page=raid;
 const {$,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>page,raidImportReport:()=>new Promise(r=>{finish=()=>{page=opened;r(opened);};})});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();
 $('nav-report').click();$('nav-raids').click();await settle();
 assert.equal($('raid-ranked'),null);assert.match($('global-status').textContent,/Importing from Warcraft Logs/);
 finish();await settle();
 assert.ok($('raid-ranked'),'the page stayed on the old log');assert.equal($('raids-view').hidden,false);
 assert.equal($('global-status').textContent,'');
 assert.equal(calls.filter(r=>r.method==='raidPage').length,3);
});
test('an import error shows after the Raids page was loaded again, a replaced import stays silent',async t=>{
 const fail=[];
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>raid,raidImportReport:()=>new Promise((_,r)=>fail.push(r))});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();$('raid-import').click();await settle();
 fail[0](Error('replaced'));await settle();
 assert.match($('global-status').textContent,/Importing from Warcraft Logs/);
 $('nav-raids').click();await settle();fail[1](Error('no such report'));await settle();
 assert.equal($('global-status').textContent,'no such report');
});
test('an imported log that cannot be scored says so after the Raids page was loaded again',async t=>{
 let finish;
 const failed=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-open-error','utf8');
 const {$,dom,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>opened,raidImportReport:()=>new Promise(r=>finish=r)});
 const why=new dom.window.DOMParser().parseFromString(failed,'text/html').querySelector('[data-raid-failed]').textContent.trim();
 $('nav-raids').click();await settle();$('raid-import').click();await settle();$('nav-raids').click();await settle();
 finish(failed);await settle();
 assert.ok(why);assert.equal($('global-status').textContent,why);
 assert.ok($('raid-ranked'),'the open log left the page');assert.equal(calls.filter(r=>r.method==='raidPage').length,2);
});
for(const picked of [true,false]) test('an import that ends while a file picker is open keeps the picker\'s reply, picked '+picked,async t=>{
 let finish,pick,page=raid;
 const chosen=opened.replace('id="raid-ranked"','id="raid-ranked" data-chosen');
 const {$,dom}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>page,raidImportReport:()=>new Promise(r=>{finish=()=>{page=opened;r(opened);};}),raidChooseLog:()=>new Promise(r=>pick=r)});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();
 dom.window.document.querySelector('[data-raid-log]').click();await settle();
 finish();await settle();assert.ok($('raid-ranked'),'the import is not shown behind the picker');
 pick(picked ? chosen : null);await settle();
 assert.equal($('raid-ranked').hasAttribute('data-chosen'),picked);
});
test('a page that arrives while an ended import reloads cannot leave the old log on screen',async t=>{
 let finish;const pages=[];
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>new Promise(r=>pages.push(r)),raidImportReport:()=>new Promise(r=>finish=r)});
 $('nav-raids').click();await settle();pages[0](raid);await settle();
 $('raid-import').click();await settle();$('nav-raids').click();await settle();
 finish(opened);await settle();assert.equal(pages.length,3);
 pages[1](raid);await settle();pages[2](opened);await settle();
 assert.equal(pages.length,4);pages[3](opened);await settle();
 assert.ok($('raid-ranked'));assert.equal($('global-status').textContent,'');
});
test('an import that ends after the user left the reloaded Raids page does not pull them back',async t=>{
 let finish,page=raid;
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>page,raidImportReport:()=>new Promise(r=>{finish=()=>{page=opened;r(opened);};})});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();
 $('nav-raids').click();await settle();$('nav-report').click();finish();await settle();
 assert.equal($('raids-view').hidden,true);assert.equal($('report-view').hidden,false);assert.ok($('raid-ranked'));
});
test('an import that ends after the user went to another tab leaves them there',async t=>{
 let finish,page=raid;
 const {$,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>page,raidImportReport:()=>new Promise(r=>{finish=()=>{page=opened;r(opened);};})});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();
 $('nav-report').click();finish();await settle();
 assert.equal($('report-view').hidden,false);assert.equal($('raids-view').hidden,true);
 assert.ok($('raid-ranked'));assert.equal($('global-status').textContent,'');
 assert.equal(calls.filter(r=>r.method==='raidPage').length,1);
});
test('an import that could not be scored says so on the tab the user went to',async t=>{
 let finish;
 const failed=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-open-error','utf8');
 const {$,dom}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>opened,raidImportReport:()=>new Promise(r=>finish=r)});
 const why=new dom.window.DOMParser().parseFromString(failed,'text/html').querySelector('[data-raid-failed]').textContent.trim();
 $('nav-raids').click();await settle();$('raid-import').click();await settle();$('nav-report').click();
 finish(failed);await settle();
 assert.equal($('report-view').hidden,false);assert.ok(why);assert.equal($('global-status').textContent,why);
 assert.ok($('raid-ranked'),'the open log left the page');
});
test('a reload held across a lock and a new admission asks again',async t=>{
 let finish,locked=false,held=null,page=raid;
 const chosen=opened.replace('id="raid-ranked"','id="raid-ranked" data-chosen');
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>{if(locked)throw Error('Raids locked: ended');return held ? new Promise(r=>held.push(r)) : page},raidImportReport:()=>new Promise(r=>finish=r)});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();$('nav-raids').click();await settle();
 const wait=held=[];finish(opened);await settle();assert.equal(wait.length,1);
 held=null;locked=true;$('nav-raids').click();await settle();assert.equal($('nav-raids'),null);
 locked=false;page=chosen;$('refresh').click();await settle();assert.ok($('raid-ranked').hasAttribute('data-chosen'));
 wait[0](opened);await settle();
 assert.ok($('raid-ranked').hasAttribute('data-chosen'),'the reply from before the lock replaced the page');
});
test('a late import error cannot replace a Raids lock message',async t=>{
 let fail,locked=false;
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>{if(locked)throw Error('Raids locked: officer access ended');return raid},raidImportReport:()=>new Promise((_,r)=>fail=r)});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();
 locked=true;$('nav-raids').click();await settle();
 fail(Error('no such report'));await settle();
 assert.equal($('nav-raids'),null);assert.match($('global-status').textContent,/Raids locked: officer access ended/);
});
test('an import that ends after an account switch shows nothing',async t=>{
 let finish;
 const {$,dom,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>raid,raidImportReport:()=>new Promise(r=>finish=r),selectAccount:()=>report(true,'B#2')});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();
 $('account-select').value='B#2';$('account-select').dispatchEvent(new dom.window.Event('change',{bubbles:true}));await settle();
 const before=calls.filter(r=>r.method==='raidPage').length;
 finish(opened);await settle();
 assert.equal($('raid-ranked'),null);assert.equal(calls.filter(r=>r.method==='raidPage').length,before);
});
test('importing again keeps the progress line until the newer import ends',async t=>{
 const finish=[];
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>raid,raidImportReport:()=>new Promise(r=>finish.push(r))});
 $('nav-raids').click();await settle();$('raid-import').click();await settle();$('raid-import').click();await settle();
 assert.equal(finish.length,2);finish[0](null);await settle();
 assert.match($('global-status').textContent,/Importing from Warcraft Logs/,'the replaced import cleared the line');
 finish[1](opened);await settle();
 assert.equal($('global-status').textContent,'');assert.ok($('raid-ranked'),'newer import rendered');
});
test('a Warcraft Logs report link and client ID go through the native import',async t=>{
 const {$,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>raid,raidImportReport:()=>opened});
 $('nav-raids').click();await settle();
 $('raid-report-link').value='https://www.warcraftlogs.com/reports/AbCdEfGh12345678';$('raid-report-client').value='my-id';
 $('raid-import').click();
 assert.match($('global-status').textContent,/approve Relax Coach/);await settle();
 assert.deepEqual(JSON.parse(calls.find(r=>r.method==='raidImportReport').params[0]),{report:'https://www.warcraftlogs.com/reports/AbCdEfGh12345678',clientId:'my-id'});
 assert.ok($('raid-ranked'),'imported log rendered');assert.equal($('global-status').textContent,'');
});
test('a build with its own client ID asks only for the report link',async t=>{
 const shared=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-shared-client','utf8');
 const {$,dom,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>shared,raidImportReport:()=>opened});
 $('nav-raids').click();await settle();
 assert.equal($('raid-report-client'),null);
 assert.deepEqual([...dom.window.document.querySelectorAll('#raid-report input, #raid-report button')].map(e=>e.id),['raid-report-link','raid-import']);
 $('raid-report-link').value='AbCdEfGh12345678';$('raid-import').click();await settle();
 assert.deepEqual(JSON.parse(calls.find(r=>r.method==='raidImportReport').params[0]),{report:'AbCdEfGh12345678',clientId:''});
 assert.ok($('raid-ranked'),'imported log rendered');
});
test('night and officer controls send paths through the native routes',async t=>{
 const {$,dom,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>raid,raidOpen:()=>opened,raidChooseLog:()=>opened,raidChooseOfficer:()=>opened,raidOfficerFile:()=>opened,raidNight:()=>opened});
 $('nav-raids').click();await settle();
 $('raid-log-path').value='C:\\Chosen\\combat.txt';$('raid-open').click();await settle();
 assert.ok($('raid-ranked'),'opened log rendered');
 assert.deepEqual(calls.find(r=>r.method==='raidOpen').params,['C:\\Chosen\\combat.txt']);
 dom.window.document.querySelector('[data-raid-log]').click();await settle();
 dom.window.document.querySelector('[data-raid-officer]').click();await settle();
 $('raid-officer-path').value='C:\\Chosen\\officer.json';dom.window.document.querySelector('[data-raid-officer-open]').click();await settle();
 assert.deepEqual(calls.find(r=>r.method==='raidOfficerFile').params,['C:\\Chosen\\officer.json']);
 $('raid-night-select').value='1';$('raid-night-select').dispatchEvent(new dom.window.Event('change',{bubbles:true}));await settle();
 assert.deepEqual(calls.find(r=>r.method==='raidNight').params,['1']);
 for(const method of ['raidChooseLog','raidChooseOfficer']) assert.deepEqual(calls.find(r=>r.method===method).params,[]);
 assert.doesNotMatch($('raids-view').textContent,/not available yet|awaits.*wiring/);
});
test('cancelled picker preserves the rendered night and comparison',async t=>{
 const {$,dom,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>opened,raidChooseOfficer:()=>null});
 $('nav-raids').click();await settle();
 const before=$('raids-body').innerHTML;
 dom.window.document.querySelector('[data-raid-officer]').click();await settle();
 assert.equal($('raids-body').innerHTML,before);
 assert.equal(calls.filter(r=>r.method==='raidChooseOfficer').length,1);
});
test('account switch drops a held officer picker reply',async t=>{
 let release;
 const {$,dom,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>opened,raidChooseOfficer:()=>new Promise(r=>release=r),selectAccount:()=>report(false,'B#2')});
 $('nav-raids').click();await settle();dom.window.document.querySelector('[data-raid-officer]').click();await settle();
 assert.equal(calls.filter(r=>r.method==='raidChooseOfficer').length,1);
 $('account-select').value='B#2';$('account-select').dispatchEvent(new dom.window.Event('change',{bubbles:true}));await settle();
 assert.equal($('raids-view'),null);
 release(opened);await settle();assert.equal($('raids-view'),null);
});
test('path and error display is stripped without changing submitted paths',async t=>{
 const content=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-screen-display','utf8');
 const values=JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.raid-display-values.json','utf8'));
 const {$,dom,calls}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>content,raidOpen:()=>content});
 $('nav-raids').click();await settle();
 assert.equal($('raid-log-path').value,values.visible);
 assert.equal($('raids-body').querySelector('[role="alert"] bdi').textContent,values.visible);
 assert.equal($('raids-view').querySelector('img,script,[onerror]'),null);
 $('raid-open').click();await settle();
 assert.deepEqual(calls.filter(r=>r.method==='raidOpen')[0].params,[values.raw],'display strip changed the file being opened');
 const edited='edited'+values.raw;
 $('raid-log-path').value=edited;$('raid-open').click();await settle();
 assert.deepEqual(calls.filter(r=>r.method==='raidOpen')[1].params,[edited],'typed path was normalized');
});
test('comparison error display is stripped and isolated at insertion',async t=>{
 const content=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-error-display','utf8');
 const values=JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.raid-display-values.json','utf8'));
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>withBody(content)});
 $('nav-raids').click();await settle();
 assert.equal($('raid-comparison').querySelector('[role="alert"] bdi').textContent,values.visible);
 assert.equal($('raids-view').querySelector('img,script,[onerror]'),null);
});
for(const prefix of ['', 'Raids locked: ']) test('native route error display strips all controls '+prefix,async t=>{
 const values=JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.raid-display-values.json','utf8'));
 const {$,dom}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>opened,raidChooseOfficer:()=>{throw Error(prefix+values.raw)}});
 $('nav-raids').click();await settle();dom.window.document.querySelector('[data-raid-officer]').click();await settle();
 assert.equal($('global-status').textContent,prefix+values.visible);
 assert.equal($('global-status').querySelector('img,script,[onerror]'),null);
 assert.equal(!!$('raids-view'),!prefix);
});
test('tiny measured values stay nonzero at the real insertion sink',async t=>{
 const content=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-tiny','utf8');
 const {$}=await setup(t,{reportRefresh:()=>report(true),raidPage:()=>withBody(content)});
 $('nav-raids').click();await settle();
 const detail=$('raid-comparison').querySelector('details');
 assert.match(detail.querySelector('summary').textContent,/<0\.1 weighted impact/);
 assert.match(detail.querySelector('p').textContent,/Part score: >-0\.1 · role median: 0\.0 · configured weight: not measured/);
});
