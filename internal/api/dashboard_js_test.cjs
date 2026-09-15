const assert = require('node:assert/strict');
const {test} = require('node:test');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');
const source = fs.readFileSync(path.join(__dirname,'static/dashboard.js'),'utf8');
const settle = () => new Promise(resolve => setImmediate(resolve));
function harness(names=['overview','checks']) {
 const requests=[], frames=[], timeouts=new Map(); let interval; let serial=0;
 const states=names.map(name=>{
  const content={child:{textContent:'Loading'},replaceChildren(child){this.child=child;}};
  const status={textContent:''};
  const retry={hidden:true,addEventListener(_,fn){this.click=fn;}};
  return {dataset:{dashboardSection:name},content,retry,status,attributes:{},setAttribute(key,value){this.attributes[key]=value;},querySelector(selector){return selector.includes('content')?content:selector.includes('status')?status:retry;}};
 });
 const doc={hidden:false,querySelectorAll(){return states;},createElement(){return {textContent:'',setAttribute(){}};},addEventListener(_,fn){this.visibility=fn;}};
 vm.runInNewContext(source,{document:doc,AbortController,DOMParser:class{parseFromString(html){return {querySelector(){return html==='missing'?null:{textContent:html};}}}},
  window:{requestAnimationFrame(fn){frames.push(fn);},setInterval(fn,ms){assert.equal(ms,60000);interval=fn;},setTimeout(fn){const id=++serial;timeouts.set(id,fn);return id;},clearTimeout(id){timeouts.delete(id);}},
  fetch(url,options){return new Promise((resolve,reject)=>{const request={url,options,resolve,reject};requests.push(request);options.signal.addEventListener('abort',()=>reject(new Error('aborted')));});}
 });
 function complete(index,html='Current data',overrides={}){const request=requests[index];const name=request.url.split('/').pop();request.resolve({ok:true,redirected:false,headers:{get:()=>name},text:async()=>html,...overrides});}
 return {states,doc,requests,complete,frames,timeouts,tick:()=>interval(),paint(){frames.shift()();frames.shift()();}};
}

test('shell paints before requests and sections resolve independently',async()=>{
 const h=harness();assert.equal(h.requests.length,0);h.frames.shift()();assert.equal(h.requests.length,0);h.frames.shift()();assert.equal(h.requests.length,2);
 h.complete(0,'Infrastructure ready');await settle();assert.equal(h.states[0].content.child.textContent,'Infrastructure ready');assert.match(h.states[1].content.child.textContent,/Loading/);
 h.requests[1].reject(new Error('offline'));await settle();assert.match(h.states[1].content.child.textContent,/unavailable/);assert.equal(h.states[1].retry.hidden,false);assert.equal(h.states[0].content.child.textContent,'Infrastructure ready');
});
test('timeouts invalidate successful content and retry recovers without overlap',async()=>{
 const h=harness(['checks']);h.paint();h.complete(0,'UP');await settle();h.tick();assert.equal(h.states[0].content.child.textContent,'UP');assert.match(h.states[0].status.textContent,/Refreshing/);
 h.states[0].retry.click();h.tick();assert.equal(h.requests.length,2);
 [...h.timeouts.values()][0]();await settle();assert.match(h.states[0].content.child.textContent,/unavailable/);assert.equal(h.states[0].attributes['aria-busy'],'false');
 h.states[0].retry.click();assert.equal(h.requests.length,3);h.complete(2,'DOWN');await settle();assert.equal(h.states[0].content.child.textContent,'DOWN');
});
test('concurrency is bounded and hidden pages abort work and pause polling',async()=>{
 const h=harness(['overview','incidents','sentinels','checks','alerts','gaps','availability']);h.paint();assert.equal(h.requests.length,4);
 h.complete(0);await settle();assert.equal(h.requests.length,5);
 h.doc.hidden=true;h.doc.visibility();await settle();assert.ok(h.requests.slice(1).every(request=>request.options.signal.aborted));h.tick();assert.equal(h.requests.length,5);
 assert.ok(h.states.every(state=>/paused/.test(state.content.child.textContent)));
 h.doc.hidden=false;h.doc.visibility();assert.equal(h.requests.length,9);
});
test('redirects, wrong sections and missing fragments never become healthy content',async()=>{
 for(const variant of ['redirect','wrong','missing']){
  const h=harness(['overview']);h.paint();const overrides=variant==='redirect'?{redirected:true}:variant==='wrong'?{headers:{get:()=> 'checks'}}:{};
  h.complete(0,variant==='missing'?'missing':'UP',overrides);await settle();assert.match(h.states[0].content.child.textContent,/unavailable/);
 }
});
