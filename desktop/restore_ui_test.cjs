const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {JSDOM} = require('jsdom');
const html = readFileSync(process.env.NATIVE_HTML_OUT, 'utf8');

test('startup restore notice is immediate, inert, and survives refresh', async t => {
  const note='Restore: 4 restored, 1 deferred, 2 conflict, 3 mismatch. Close WoW <img src=x onerror=alert(1)>';
  let ready=0;
  const dom=new JSDOM(html,{runScripts:'dangerously',pretendToBeVisual:true,beforeParse(w){
    let receive;
    w.chrome={webview:{addEventListener(_,fn){receive=fn},postMessage(raw){
      const req=JSON.parse(raw);
      let result={HTML:'<p>Report</p>',Game:'C:\\_forever_',InstalledVersion:'1.9.1',RestoreNotice:ready?note:''};
      if(req.method==='appReady'){ready++;result=note;}
      queueMicrotask(()=>receive({data:{kind:'native-response',id:req.id,result}}));
    }}};
    w.fetch=()=>assert.fail('restore UI must not fetch');
  }});
  t.after(()=>dom.window.close());
  await new Promise(r=>setTimeout(r,120));
  const el=dom.window.document.getElementById('restore-notice');
  assert.ok(el,'restore notice element');assert.equal(el.textContent,note);assert.equal(el.hidden,false);assert.equal(el.querySelector('img'),null);assert.equal(ready,1);
  dom.window.document.getElementById('refresh').click();await new Promise(r=>setTimeout(r,40));
  assert.equal(el.textContent,note);assert.equal(ready,1);
});
