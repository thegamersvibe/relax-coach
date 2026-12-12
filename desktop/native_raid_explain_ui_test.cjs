// Real Go HTML, fake native transport. Not a Windows/WebView2 acceptance test.
// EXPLAIN (1.9.8): the raid summary and each player's "Why this score" and
// "Next raid: fix this" render as text in the real raid body.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {JSDOM}=require('jsdom');
const html=readFileSync(process.env.NATIVE_HTML_OUT,'utf8');
const raid=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-shell','utf8');
const body=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-body','utf8');
const withBody=content=>'<section id="raids-view" hidden><header class="pagehead"><h2>Raids</h2></header><div id="raids-body" class="pane">'+content+'</div></section>';
const settle=()=>new Promise(r=>setTimeout(r,30));
const report=()=>({HTML:'<p>Coach</p>',Game:'C:\\WoW',Account:'A#1',Accounts:[{ID:'A#1'}],HasRaids:true,RaidHTML:raid,InstalledVersion:'1.8.1'});
async function setup(t){
 let listener;
 const handlers={reportRefresh:report,raidPage:()=>withBody(body)};
 const dom=new JSDOM(html,{runScripts:'dangerously',pretendToBeVisual:true,beforeParse(w){
  w.setInterval=()=>1;w.requestAnimationFrame=()=>0;
  w.chrome={webview:{addEventListener(_,f){listener=f},postMessage(raw){
   const req=JSON.parse(raw);
   Promise.resolve().then(async()=>{try{const fn=handlers[req.method];const result=fn?await fn(...req.params):null;listener({data:{kind:'native-response',id:req.id,result}})}catch(e){listener({data:{kind:'native-response',id:req.id,error:e.message}})}});
  }}};w.fetch=()=>assert.fail('page sent network request');
 }});t.after(()=>dom.window.close());await settle();await settle();
 return {dom,$:id=>dom.window.document.getElementById(id)};
}
test('raid summary lists what wiped us, avoidable abilities and untracked usage',async t=>{
 const {$}=await setup(t);
 $('nav-raids').click();await settle();
 const s=$('raid-summary');
 assert.ok(s,'raid summary section');
 assert.equal(s.hidden,false);
 assert.match(s.textContent,/What wiped us/);
 assert.match(s.textContent,/Avoidable abilities/);
 assert.match(s.textContent,/Consumables used tonight in kills vs wipes: not tracked/);
 assert.equal(s.querySelectorAll('script,[onclick]').length,0);
});
test('player detail shows next raid fixes and one why line per part',async t=>{
 const {$,dom}=await setup(t);
 $('nav-raids').click();await settle();
 const row=dom.window.document.querySelector('[data-raid-player="1"]');
 row.querySelector('button').click();
 const d=$('raid-player-1');
 assert.equal(d.hidden,false);
 assert.match(d.textContent,/Why this score/);
 assert.match(d.textContent,/Next raid: fix this/);
 const why=[...d.querySelectorAll('.raid-why li')].map(li=>li.textContent);
 for(const part of ['Output','Activity','Mechanics','Utility','Preparation','Wipes'])assert.ok(why.some(l=>l.startsWith(part)),part+' line');
 assert.ok(d.querySelectorAll('.raid-next li').length>=1&&d.querySelectorAll('.raid-next li').length<=2);
});
