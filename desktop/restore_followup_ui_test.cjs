const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {JSDOM}=require('jsdom');
const html=readFileSync(process.env.NATIVE_HTML_OUT,'utf8');
const delay=ms=>new Promise(r=>setTimeout(r,ms));
const installed={state:'installed',install:false,present:['ForeverCoach','Journey','Journey-Content','RelaxQuestPlanner','RelaxRaid'],missing:[]};

for(const initialInstalled of [true,false]) {
  test('SO2 automatic follow-up '+(initialInstalled?'already-installed control':'just-restored'),async t=>{
    let actualInstalled=initialInstalled,readyDone=false,tick;
    const calls=[];
    const report=()=>({HTML:'<p>synthetic report</p>',Game:'C:\\Synthetic\\_forever_',Account:'',Accounts:[],InstalledVersion:actualInstalled?'1.8.2':'0.0.0',AppVersion:'1.9.1',AppUpdateStatus:'',Bundle:actualInstalled?installed:{state:'absent',install:true,present:[],missing:installed.present},RestoreNotice:readyDone?'Restore: 4 restored, 0 deferred, 0 conflict, 0 mismatch.':''});
    const handlers={
      reportRefresh:()=>report(),
      appPlacement:()=>({State:'installed'}),
      appReady:()=>{actualInstalled=true;readyDone=true;return 'Restore: 4 restored, 0 deferred, 0 conflict, 0 mismatch.'},
      afterAppUpdate:async()=>{for(let i=0;i<100&&!readyDone;i++)await delay(5);assert.ok(readyDone);return {Updated:true,From:'1.9.0',Game:'C:\\Synthetic\\_forever_'}},
      gameState:()=> 'closed',
      checkAddon:()=>({Version:'1.9.1',InstalledVersion:'1.8.2',Available:true,Install:false,Repair:false,Bundle:installed}),
      applyAddon:()=>({version:'1.9.1',message:'updated'}),
      extraList:()=>[],
    };
    const dom=new JSDOM(html,{runScripts:'dangerously',pretendToBeVisual:true,beforeParse(w){
      w.setInterval=fn=>{tick=fn;return 1};
      let receive;
      w.chrome={webview:{addEventListener(_,fn){receive=fn},postMessage(raw){
        const req=JSON.parse(raw);calls.push(req.method);
        Promise.resolve().then(async()=>{try{const fn=handlers[req.method];const result=fn?await fn(...req.params):null;receive({data:{kind:'native-response',id:req.id,result}})}catch(e){receive({data:{kind:'native-response',id:req.id,error:e.message}})}});
      }}};
      w.fetch=()=>assert.fail('external request');
    }});
    t.after(()=>dom.window.close());
    await delay(240);
    const $=id=>dom.window.document.getElementById(id);
    const appliesBefore=calls.filter(x=>x==='applyAddon').length;
    const status=$('update-all-status').textContent;
    tick();await delay(90);
    const appliesAfter=calls.filter(x=>x==='applyAddon').length;
    console.log('SO2 '+JSON.stringify({initialInstalled,actualInstalled,readyDone,appliesBefore,appliesAfter,status,notice:$('restore-notice').textContent,calls}));
    assert.equal(appliesBefore,1,'newly restored bundle must use the automatic follow-up just like the installed control');
    assert.equal(appliesAfter,1,'a later timer refresh must not repeat the one-shot follow-up');
    assert.doesNotMatch(status,/addons are not installed/);
    const readyIndex=calls.indexOf('appReady'), applyIndex=calls.indexOf('applyAddon');
    assert.ok(readyIndex>calls.indexOf('reportRefresh'),'initial report stays nonblocking and precedes readiness');
    assert.ok(calls.slice(readyIndex+1,applyIndex).includes('reportRefresh'),'decide from a post-restore report');
  });
}
