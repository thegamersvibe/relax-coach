// Go-produced refusal text through the real shell's guarded route handling.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {JSDOM}=require('jsdom');
const html=readFileSync(process.env.NATIVE_HTML_OUT,'utf8');
const raid=readFileSync(process.env.NATIVE_HTML_OUT+'.raid-shell','utf8');
const messages=JSON.parse(readFileSync(process.env.NATIVE_HTML_OUT+'.raid-lock-messages.json','utf8'));
const settle=()=>new Promise(r=>setTimeout(r,30));
for(const [index,message] of messages.entries()) test('raid lock explains both unlock routes '+index,async t=>{
 let listener;
 const dom=new JSDOM(html,{runScripts:'dangerously',pretendToBeVisual:true,beforeParse(w){
  w.setInterval=()=>1;w.requestAnimationFrame=()=>0;
  w.chrome={webview:{addEventListener(_,f){listener=f},postMessage(raw){
   const req=JSON.parse(raw);
   Promise.resolve().then(()=>listener({data:{kind:'native-response',id:req.id,
    ...(req.method==='raidPage'?{error:message}:{result:req.method==='reportRefresh'?{
     HTML:'<p>Coach</p>',Game:'C:\\WoW',Account:'A#1',HasRaids:true,RaidHTML:raid
    }:null})}}));
  }}};
  w.fetch=()=>assert.fail('page sent a network request');
 }});
 t.after(()=>dom.window.close());await settle();await settle();
 const $=id=>dom.window.document.getElementById(id);
 $('nav-raids').click();await settle();
 assert.equal($('nav-raids'),null);assert.equal($('raids-view'),null);
 const text=$('global-status').textContent;
 assert.match(text,/selected account.*save/i);
 assert.match(text,/link.*officer\/admin.*relaxbro\.app/i);
 assert.equal(text,message);
});
