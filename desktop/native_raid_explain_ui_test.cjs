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
// A night with a summary, a Why line and a fix (TestRaidExplainStringsDropInvisibleCharacters).
const explainBody=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-explain','utf8');
const withBody=content=>'<section id="raids-view" hidden><header class="pagehead"><h2>Raids</h2></header><div id="raids-body" class="pane">'+content+'</div></section>';
const settle=()=>new Promise(r=>setTimeout(r,30));
const report=()=>({HTML:'<p>Coach</p>',Game:'C:\\WoW',Account:'A#1',Accounts:[{ID:'A#1'}],HasRaids:true,RaidHTML:raid,InstalledVersion:'1.8.1'});
async function setup(t,page=body){
 let listener;
 const handlers={reportRefresh:report,raidPage:()=>withBody(page)};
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
async function playerDetail(t,page,filled){
 const {$,dom}=await setup(t,page);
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
 for(const l of why)assert.match(l,/^(Pull \d+: )?(Output|Activity|Mechanics|Preparation) \d+\.\d\/100 \(−\d+\.\d weighted points\) across the night\. Example: pull \d+, .+ \((kill|wipe)\), \d+\.\d\/100\.( Against (our own raid|public players of your spec (on this boss|over all bosses)(, with the pull's own level taken out)?)\.)?( You died at \d+:\d\d of \d+:\d\d\.)?$|^(Pull \d+: )?Utility: no bonus measured on the counted pulls\. It can only help\.$|^Wipes: \d+ of \d+ counted boss fights were wipes \(\d+ (\w+ )?(short )?at [0-9./]+ of a kill.*; before the coverage factor\)$/,l);
 const next=[...d.querySelectorAll('.raid-next li')].map(li=>li.textContent);
 assert.ok(next.length<=2);
 assert.equal(/Next raid: fix this/.test(d.textContent),next.length>0,'the fix heading only with a fix');
 for(const l of next)assert.match(l,/\d.* \((a cause of the )?−\d+\.\d points on (Output|Activity|Mechanics|Preparation)\)$/,l);
 assert.equal(/weighted points lost against 100/.test(d.textContent),next.length>0,'the bracket note with the fixes');
 assert.doesNotMatch(d.textContent,/before coverage and fight weights/,'the bracket points already count both');
 assert.doesNotMatch(why.join(' ')+next.join(' '),/not built|not measured|No concrete fix|\(unknown\)/);
 if(filled){assert.ok(why.length>0,'a Why line');assert.ok(next.length>0,'a fix')}
}
test('player detail shows only log facts with their points',t=>playerDetail(t,body,false));
test('player detail with a Why line and a fix (not vacuous)',t=>playerDetail(t,explainBody,true));
test('raid summary card with lines (not vacuous)',async t=>{
 const {$}=await setup(t,explainBody);
 $('nav-raids').click();await settle();
 const s=$('raid-summary');
 assert.ok(s,'a summary card');
 assert.ok(s.querySelectorAll('li').length>0,'a summary card has lines');
 assert.doesNotMatch(s.textContent,/not tracked|not measured|Consumables and defensives|\(unknown\)|no first death recorded|[\u200b-\u200f\u202a-\u202e\u2066-\u2069]/);
});
