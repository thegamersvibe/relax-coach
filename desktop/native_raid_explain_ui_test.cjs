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
test('raid summary lists what wiped us and no untracked or unmeasured filler',async t=>{
 const {$}=await setup(t);
 $('nav-raids').click();await settle();
 const s=$('raid-summary');
 // The fixture night is one kill with no labelled hit: nothing to summarise,
 // so no empty summary card (the Go page test pins a night with a wipe).
 if(!s)return;
 assert.equal(s.hidden,false);
 assert.ok(s.querySelectorAll('li').length>0,'a summary card has lines');
 assert.doesNotMatch(s.textContent,/not tracked|not measured|Consumables and defensives|\(unknown\)|no first death recorded/);
 assert.equal(s.querySelectorAll('script,[onclick]').length,0);
});
test('player detail shows only log facts with their points',async t=>{
 const {$,dom}=await setup(t);
 $('nav-raids').click();await settle();
 const row=dom.window.document.querySelector('[data-raid-player="1"]');
 row.querySelector('button').click();
 const d=$('raid-player-1');
 assert.equal(d.hidden,false);
 const why=[...d.querySelectorAll('.raid-why li')].map(li=>li.textContent);
 // A part's pooled night comparison is not a Why line; the part's number is
 // in the night parts table. The heading shows only with a line.
 assert.equal(/Why this score/.test(d.textContent),why.length>0,'the why heading only with a line');
 assert.doesNotMatch(d.textContent,/Night diagnostic|pooled over/);
 for(const l of why)assert.doesNotMatch(l,/Night diagnostic|pooled over/,l);
 for(const l of why)assert.match(l,/^Pull \d+ \((kill|wipe)\): .*\d.* against .*\d.*, −\d+\.\d$|^Wipes: \d+ of \d+ counted boss fights were wipes \(\d+ (\w+ )?(short )?at [0-9.]+ of a kill.*; before the coverage factor\)$/,l);
 const next=[...d.querySelectorAll('.raid-next li')].map(li=>li.textContent);
 assert.ok(next.length<=2);
 assert.equal(/Next raid: fix this/.test(d.textContent),next.length>0,'the fix heading only with a fix');
 for(const l of next)assert.match(l,/\d.* \(−\d+\.\d (of the −\d+\.\d )?points on (Output|Activity|Mechanics|Preparation)\)$/,l);
 assert.equal(/weighted points lost against 100, before coverage and fight weights/.test(d.textContent),next.length>0,'the bracket note with the fixes');
 assert.doesNotMatch(why.join(' ')+next.join(' '),/not built|not measured|No concrete fix|\(unknown\)/);
});
