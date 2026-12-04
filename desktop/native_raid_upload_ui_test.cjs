// Offline native-shell behavior only, not a Windows/WebView2 acceptance test.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {JSDOM}=require('jsdom');
const html=readFileSync(process.env.NATIVE_HTML_OUT,'utf8');
const settle=()=>new Promise(r=>setTimeout(r,30));
async function setup(t,handlers){
 let listener;const calls=[];
 const dom=new JSDOM(html,{runScripts:'dangerously',pretendToBeVisual:true,beforeParse(w){
  w.setInterval=()=>1;w.requestAnimationFrame=()=>0;w.fetch=()=>assert.fail('native page must not send network requests');
  w.chrome={webview:{addEventListener(_,fn){listener=fn},postMessage(raw){const q=JSON.parse(raw);calls.push(q);Promise.resolve().then(async()=>{
   try{const value=handlers[q.method]?await handlers[q.method](...q.params):null;listener({data:{kind:'native-response',id:q.id,result:value}})}catch(e){listener({data:{kind:'native-response',id:q.id,error:e.message}})}
  })}}};
 }});t.after(()=>dom.window.close());await settle();await settle();return {dom,calls,$:id=>dom.window.document.getElementById(id)};
}
const status=()=>({Linked:true,Enabled:true,IsOfficer:false,Role:'member',Busy:false,Pending:0,Message:'Linked.',Seq:1});
test('member controls default on; opt-out changes only upload state',async t=>{
 const state=status();const saved=[];
 const {$,dom,calls}=await setup(t,{raidUploadStatus:()=>state,raidUploadNotice:()=>'',setRaidUpload:value=>{saved.push(value);state.Enabled=value==='true';state.Seq++;return {...state}}});
 assert.equal($('raid-upload-enabled').checked,true);assert.equal($('raid-upload-enabled').disabled,false);
 assert.equal(calls.filter(c=>c.method==='linkCompanion').length,0,'no automatic link');
 $('raid-upload-enabled').checked=false;$('raid-upload-enabled').dispatchEvent(new dom.window.Event('change'));
 await settle();assert.deepEqual(saved,['false']);assert.equal($('raid-upload-enabled').checked,false);
 assert.equal($('raid-upload-queue').disabled,true);
});
test('notice and 403 are text; link action is explicit and single-flight',async t=>{
 let links=0;const state={...status(),Message:'The site does not allow this account to upload night files. Raw combat log uploaded.'};
 const notice='Relax Coach uploads your raid combat log to the guild site so officers can review the night. Only officers can see it. Turn off in Settings.';
 const {$}=await setup(t,{raidUploadStatus:()=>state,raidUploadNotice:()=>notice,linkCompanion:()=>{links++;return {...state,Seq:2,Linking:true,LinkMessage:'Approve code ABCD2345 on relaxbro.app.'}}});
 assert.equal($('raid-upload-notice').textContent,notice);assert.equal($('raid-upload-notice').hidden,false);
 assert.match($('raid-upload-status').textContent,/does not allow.*Raw combat log uploaded/);
 $('raid-upload-link').click();$('raid-upload-link').click();await settle();assert.equal(links,1);
 assert.equal($('raid-upload-link').disabled,true);
});
test('off save failure restores the last backend preference',async t=>{
 const {$,dom}=await setup(t,{raidUploadStatus:()=>status(),raidUploadNotice:()=>'',setRaidUpload:()=>{throw new Error('Could not save upload settings.')}});
 $('raid-upload-enabled').checked=false;$('raid-upload-enabled').dispatchEvent(new dom.window.Event('change'));
 await settle();assert.equal($('raid-upload-enabled').checked,true);assert.match($('raid-upload-status').textContent,/Could not save/);
});
