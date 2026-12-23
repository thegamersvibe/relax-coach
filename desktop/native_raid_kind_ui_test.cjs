// Real generated Go pages and embedded JS; fake native transport, no network.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {JSDOM}=require('jsdom');
const html=readFileSync(process.env.NATIVE_HTML_OUT,'utf8');
const pages=Object.fromEntries(['unlisted','no-zone','dungeon','raid'].map(kind=>
 [kind,readFileSync(process.env.NATIVE_HTML_OUT+'.raid-kind-'+kind,'utf8')]));
const labels={'unlisted':'Unlisted instance run','no-zone':'Unlisted instance run',dungeon:'Dungeon run',raid:'Raids'};
const settle=()=>new Promise(r=>setTimeout(r,30));
async function setup(t,initial){
 let listener,current=initial;
 const report=()=>({HTML:'<p>Coach</p>',Game:'C:\\Training',Account:'A#1',Accounts:[{ID:'A#1'}],HasRaids:true,RaidHTML:pages[current],InstalledVersion:'1.9.20'});
 const dom=new JSDOM(html,{runScripts:'dangerously',pretendToBeVisual:true,beforeParse(w){
  w.setInterval=()=>1;w.requestAnimationFrame=()=>0;
  w.fetch=()=>assert.fail('unexpected network request');
  w.chrome={webview:{addEventListener(_,f){listener=f},postMessage(raw){
   const req=JSON.parse(raw);
   Promise.resolve().then(()=>{
    let result=null;
    if(req.method==='reportRefresh')result=report();
    else if(req.method==='raidPage')result=pages[current];
    else if(req.method==='raidNight'){current=req.params[0];result=pages[current];}
    listener({data:{kind:'native-response',id:req.id,result}});
   });
  }}};
 }});
 t.after(()=>dom.window.close());await settle();await settle();
 return {dom,$:id=>dom.window.document.getElementById(id)};
}
function check(x,kind){
 const doc=x.dom.window.document,view=x.$('raids-view');
 assert.equal(doc.title,'Relax Coach','document/window title remains generic');
 assert.equal(view.querySelector('.pagehead h2').textContent,labels[kind]);
 assert.equal(x.$('nav-raids').textContent,labels[kind],'navigation must match the selected run');
 if(kind==='raid'){
  assert.match(view.textContent,/first raid, no history/);
  assert.match(view.querySelector('.raid-head h3').textContent,/^Raids > /);
 }else{
  assert.equal(view.querySelector('.raid-head h3').textContent,labels[kind]);
  assert.doesNotMatch(view.textContent,/\braids?\b/i,'no raid label, even in closed details');
  assert.equal(view.querySelector('#raid-ranked h3').textContent,'Scored — no ranks');
  for(const cell of view.querySelectorAll('[data-raid-player] > td:first-child'))assert.equal(cell.textContent,'');
  assert.equal(view.querySelectorAll('[data-raid-player]').length,7,'rows retained');
 }
}
for(const kind of ['unlisted','no-zone','dungeon','raid'])test('loaded run kind labels navigation: '+kind,async t=>{
 const x=await setup(t,kind);check(x,kind);
 x.$('nav-raids').click();await settle();check(x,kind);
});
test('night selection changes kind labels and restores the raid control',async t=>{
 const x=await setup(t,'raid');
 for(const kind of ['unlisted','dungeon','no-zone','raid']){
  const select=x.$('raid-night-select');
  const option=x.dom.window.document.createElement('option');option.value=kind;select.append(option);select.value=kind;
  select.dispatchEvent(new x.dom.window.Event('change',{bubbles:true}));await settle();check(x,kind);
  x.$('refresh').click();await settle();check(x,kind);
 }
});
