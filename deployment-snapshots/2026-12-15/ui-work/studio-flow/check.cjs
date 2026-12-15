const {chromium}=require('playwright');
const path=require('node:path');
const fs=require('node:fs');
const crypto=require('node:crypto');
const {zipSync,strToU8}=require('D:/Open source project/wuxianzhushou/web/node_modules/fflate');
const origin='https://api.yisama.asia';
const rel=require('./release/manifest.json');
const assert=require('node:assert/strict');
const mode=process.env.VERIFY||'candidate';
const groups=require('../contract/catalog.json').data.groups;
const model=groups[0].models[0].id;
const id='studio_'+'7'.repeat(32);
const img=fs.readFileSync('D:/Open source project/wuxianzhushou/web/src/pages/canvas/library-media/launch.webp');
const text='镜头缓慢靠近，保留夜色和灯光';
const now=Math.floor(Date.now()/1000);
const px=n=>Math.round(n*10)/10;
const sha=b=>crypto.createHash('sha256').update(b).digest('hex');
const baseJob={id,model,kind:'video',operation:'videos',group:'default',prompt:text,parameters:{_studio_source:'workbench',seconds:'15',aspect_ratio:'9:16',resolution:'720p',mode:'text'},created_at:now-12,updated_at:now};
const state={
  queue:{status:'queued'},
  wait:{status:'submitted'},
  pct:{status:'submitted',progress:37,progress_source:'upstream'},
  stale:{status:'submitted',progress:37,progress_source:'upstream'},
  empty:{status:'running'},
  hundred:{status:'submitted',progress:100,progress_source:'upstream'},
  running:{status:'running',progress:65.75,progress_source:'upstream'},
  uncertain:{status:'uncertain',error:'upstream submission could not be confirmed; do not automatically resubmit'},
  fail:{status:'failed',error:'模型要求用 @image1 等标记引用上传的参考图，本次提交已被拒绝。'},
  ok:{status:'succeeded'}
};
function archive(w,k){
 const node=(id,type,x,y,width,height,metadata)=>({id,type,title:id,position:{x,y},width,height,metadata});
 const nodes=[
  node('测试视频','video',30,85,226,402,{model:'site:default::'+model,studioJobId:id,videoTaskId:id,videoTaskProvider:'studio',generationStage:'queued',status:'loading',prompt:text,vquality:'720p',videoMode:'reference',seconds:15,studioAspectRatio:'9:16',references:['image:asset']}),
  node('参考图','image',-255,185,217,145,{status:'success',content:'blob:archived-canvas',storageKey:'image:asset',naturalWidth:640,naturalHeight:427,bytes:img.length,mimeType:'image/webp'})
 ];
 const project={title:'进度体验测试',nodes,connections:[{id:'ref',fromNodeId:'参考图',toNodeId:'测试视频'}],viewport:{k,x:w<700?100:Math.round(w*.50),y:w<700?126:122}};
 const payload={app:'infinite-canvas',version:3,projects:[{project,files:[{path:'reference.webp',storageKey:'image:asset',mimeType:'image/webp',bytes:img.length}]}]};
 return Buffer.from(zipSync({'projects.json':strToU8(JSON.stringify(payload)),'reference.webp':img}));
}
function getMetrics(selectors){
 const result={viewport:[innerWidth,innerHeight],page:[document.body.scrollWidth,document.body.scrollHeight]};
 for(const sel of selectors){
  const node=document.querySelector(sel);
  if(!node)continue;
  const b=node.getBoundingClientRect(),style=getComputedStyle(node);
  const scale=node.offsetWidth?b.width/node.offsetWidth:1;
  const at=document.elementFromPoint(b.x+b.width/2,b.y+b.height/2);
  const r=n=>Math.round(n*10)/10;
  result[sel]={box:[b.left,b.top,b.width,b.height].map(r),font:r(parseFloat(style.fontSize)*scale),text:(node.innerText||'').trim().slice(0,95),visibility:style.visibility,display:style.display,uncovered:!!(at&&(node.contains(at)||at.contains(node))),color:style.color,bg:style.backgroundColor,aria:node.getAttribute('aria-valuenow'),role:node.getAttribute('role'),anim:style.animationName};
 }
 return result;
}
async function run(browser,type,width,scenario,zoom){
 const canvas=type==='canvas';
 const height=width<700?844:900;
 const ctx=await browser.newContext({viewport:{width,height},locale:'zh-CN',serviceWorkers:'block',colorScheme:'dark',reducedMotion:'no-preference',hasTouch:width<700});
 const page=await ctx.newPage();
 const file=name=>path.join(__dirname,`${mode}-${type}-${width}-${scenario}-${zoom}-${name}`);
 const seen=new Set(),assets=new Set(),err=[],requests=[],records=[];
 let stage='queue',count=0,posts=0,receipt='',lookups=0,reviews=0,results=0,racing=false;
 const version=rel.entries.find(entry=>entry.name===type);
 const url=canvas?'/video-canvas/canvas':'/video-canvas/workbench/';
 const shell=`<!doctype html><html><head><style>html,body,iframe{border:none;margin:0;width:100%;height:100%;display:block}</style></head><body><script>window.onmessage=e=>{if(['new-api-video-request-session','new-api-video-renew-session'].includes(e.data.type))e.source.postMessage({type:'new-api-video-session',session:{user_id:991122,username:'fixture',token:'fixture-only',expires_at:Date.now()/1000+3600}},location.origin)};</script><iframe src="${url}"></iframe></body></html>`;
 page.setDefaultTimeout(17000);
 page.on('pageerror',e=>err.push(e.message.slice(0,145)));
 page.on('response',async r=>{
  const p=new URL(r.url()).pathname;
  if(p===url||rel.files.some(f=>p.endsWith(f.asset))){
   try{const h=sha(await r.body());assets.add(h);if(!(p===url?h===version.after:p.includes(h)))err.push('wrong SHA: '+p)}catch(e){err.push(e.message)}
  }
 });
 const listing=()=>({...baseJob,...state[stage],parameters:{...baseJob.parameters,_studio_source:canvas?'canvas':'workbench'}});
 let manifest={version:1,conversations:[],hidden_job_ids:[]};
 const action=scenario.includes('action');
 await ctx.route('**/*',async route=>{
  const req=route.request(),u=new URL(req.url()),p=u.pathname;
  if(u.origin!==origin)return route.abort();
  if(mode==='candidate'&&(p===url||rel.files.some(f=>p.endsWith('/'+f.asset)))){
    return route.fulfill({path:path.join(__dirname,'release',p===url?type+'.html':path.basename(p)),contentType:p===url?'text/html; charset=utf-8':p.endsWith('.css')?'text/css':'text/javascript; charset=utf-8'});
  }
  if(p==='/__audit')return route.fulfill({contentType:'text/html; charset=utf-8',body:shell});
  const json=data=>route.fulfill({json:{success:true,data}});
  if(p.startsWith('/api/')||p.startsWith('/site/')){
    seen.add(req.method()+' '+p);
    if(p.endsWith('/catalog'))return json({groups});
    if(p.endsWith('/pricing'))return route.fulfill({json:{success:true,vendors:[],group_ratio:{default:1},data:[{model_name:model,enable_groups:['default'],model_price:1.5,quota_type:1,video_pricing:{currency:'USD',unit:'request',default_resolution:'720p',duration_seconds:groups[0].models[0].parameters.video.durations,prices:[{resolution:'720p',price_per_request:1.5}]}}]}});
    if(p.endsWith('/status'))return json({quota_display_type:'USD'});
    if(p.endsWith('/context'))return json({user_id:991122,username:'fixture',group:'default',quota:10000000});
    if(p.endsWith('/environment'))return json({generation_enabled:true,label:'LIVE'});
    if(p.endsWith('/storage/workspace'))return json({revision:0,manifest:null});
    if(p.endsWith('/error-review')){
      reviews++;
      console.log('fixture-only review cause',String(req.postDataJSON()?.error).slice(0,148));
      return json({source:'fallback',category:'site'});
    }
    if(p.endsWith('/history')){
      if(req.method()!=='GET')manifest=req.postDataJSON()?.manifest||manifest;
      return json({manifest,revision:2,jobs:[]});
    }
    if(p.endsWith('/jobs/videos')&&req.method()==='POST'){
      posts++;
      receipt=req.headers()['idempotency-key'];
      if(scenario==='actionLost')return route.abort('connectionreset');
      return json({...listing(),request_id:req.headers()['idempotency-key']});
    }
    if(p.endsWith('/jobs')&&u.searchParams.has('request_id')){
      lookups++;
      assert.equal(req.method(),'GET');
      assert.equal(u.searchParams.get('request_id'),receipt);
      assert.equal(u.searchParams.get('source'),'workbench');
      if(lookups===1)return route.fulfill({status:503,json:{success:false}});
      return json({items:lookups===2?[]:[{...listing(),request_id:receipt}],total:lookups===2?0:1,source:'workbench'});
    }
    if(p.endsWith('/jobs'))return json({items:action&&!posts?[]:[listing()],total:action&&!posts?0:1,source:canvas?'canvas':'workbench'});
    if(p.endsWith('/jobs/'+id)){
      count++;requests.push({t:Date.now(),stage});
      if(racing){
        racing=false;
        await page.waitForTimeout(300);
        stage='pct';
      }
      if(stage==='stale')return route.fulfill({status:503,json:{success:false,message:'temporary disruption'}});
      return json(listing());
    }
    if(p.endsWith('/result')){
      results++;
      if(scenario==='saving'&&results===1){
        stage='uncertain';
        return route.fulfill({status:409,json:{success:false,message:'result is not ready'}});
      }
      return route.fulfill({contentType:'video/webm',body:fs.readFileSync(path.join(__dirname,'../contract/720.webm'))});
    }
    return json({items:[],total:0});
  }
  if(p.startsWith('/video-canvas/stream/'))return route.fulfill({contentType:'video/webm',body:fs.readFileSync(path.join(__dirname,'../contract/720.webm'))});
  if(req.method()==='GET'&&p.startsWith('/video-canvas/'))return route.continue();
  return route.abort();
 });
 const f=page.frameLocator('iframe');
 const frame=()=>page.frames().find(x=>x.url().includes(url));
 async function snap(tag){
   await page.waitForTimeout(380);
   const target=frame();
   if(!target)throw Error('missing frame');
   const selectors=canvas?['[data-node-id="测试视频"]','.canvas-node-loading-label','.canvas-node-loading-ring','.canvas-node-progress-track','.canvas-node-progress-track span','.canvas-node-progress-percent','[data-node-panel]','[data-generation-failure]','[data-node-panel] button[aria-label="生成"]','[data-canvas-bottom-toolbar]']:['.msg-ai-card','.msg-generating','.msg-gen-label','.msg-gen-label span','.gen-spinner','.gen-track','.gen-fill','.gen-pct','.card-action','#promptInput','#submitBtn','#modelBtn','.composer','.studio-issue-details'];
   const row=await target.evaluate(getMetrics,selectors);
   const buttons=await target.locator('button:visible').evaluateAll(els=>els.map(el=>[el.getAttribute('aria-label')||el.title||el.textContent.trim().slice(0,28),el.disabled]).filter(x=>x[0]));
   const hit=await target.locator('[data-node-panel] button:visible, .msg-ai-card button:visible,#submitBtn').evaluateAll(els=>els.map(el=>{
     const b=el.getBoundingClientRect(),top=document.elementFromPoint(b.x+b.width/2,b.y+b.height/2);
     const name=x=>x?.getAttribute('aria-label')||x?.title||x?.tagName;
     return [name(el),el.disabled,el.contains(top)?'ok':name(top?.closest('button')||top),[b.x,b.y,b.width,b.height].map(Math.round)];
   }));
   records.push({stage:tag,count,posts,row,buttons,hit});
   console.log(tag,'queries',count,'POST',posts,JSON.stringify([row['.canvas-node-loading-label']?.text||row['.msg-gen-label span']?.text,row['.canvas-node-progress-percent']?.text||row['.gen-pct']?.text,row['.canvas-node-progress-track']?.box||row['.gen-track']?.box]));
   await page.screenshot({path:file(tag+'.png')});
 }
 async function transition(next){
    const prev=count;
    stage=next;
    const until=Date.now()+7500;
    while(count===prev&&Date.now()<until)await page.waitForTimeout(80);
    assert(count>prev,'no poll: '+stage);
    await snap(next);
 }
 try {
  await page.goto(origin+'/__audit',{waitUntil:'domcontentloaded'});
  if(canvas){
    await f.locator('input[type=file][accept="application/zip,.zip"]').setInputFiles({name:'audit.zip',mimeType:'application/zip',buffer:archive(width,zoom)});
    await f.getByRole('button',{name:'打开画布：进度体验测试',exact:true}).click();
    if(width<700)await f.getByRole('button',{name:'收起面板',exact:true}).click();
    await f.locator('[data-node-id="测试视频"]').waitFor();
  }else{
    await f.locator('#promptInput').waitFor();
    await f.locator('#historyRefresh:not([disabled])').waitFor({state:'attached'});
    await f.locator('#modelBtnText').filter({hasText:'Y2-'}).waitFor();
    await snap('initial');
    if(scenario==='probe'){
      console.log('text',(await f.locator('body').innerText()).slice(0,520));
      console.log('buttons',records.at(-1).buttons.slice(-24));return;
    }
    if(action){
       console.log('action buttons',JSON.stringify(records.at(-1).buttons.slice(-14)));
       await f.locator('#promptInput').fill(text);
       await f.locator('#submitBtn').click({timeout:3500});
       await page.waitForTimeout(350);
       if(!posts){
         await snap('validation');
         assert.match(await f.locator('body').innerText(),/添加至少一张参考图/);
         assert.equal(reviews,0);
         console.log('mode controls',await f.locator('button:visible').evaluateAll(bs=>bs.filter(b=>b.innerText.includes('参考')).map(b=>[b.id,b.innerText])));
         await f.locator('button:visible').filter({hasText:'全能参考'}).last().click({timeout:3000});
         await f.locator('button:visible').filter({hasText:'文生视频'}).last().click({timeout:3000});
         await f.locator('#submitBtn').click({timeout:3500});
       }
    }else if(!(await f.locator('.msg-ai-card').count())){
       if(await f.locator('#sidebarToggle').isVisible())await f.locator('#sidebarToggle').click();
       await f.locator('.hist-title').first().click({timeout:4500});
    }
    await f.locator('.msg-ai-card').first().waitFor({timeout:5800});
    if(scenario==='actionLost'){
      await f.getByText('排队中',{exact:true}).first().waitFor({timeout:15000});
      assert.equal(lookups,3);
    }
  }
  if(canvas)await f.locator('[data-node-id="测试视频"]').click();
  await snap('queue');
  assert(assets.has(version.after));
  for(const x of version.changes.filter(x=>x.to.endsWith('.js')))assert(assets.has(x.to.slice(-67,-3)),x.to);
  for(const x of rel.files.filter(x=>x.asset.startsWith('studio-video-')))assert(assets.has(x.hash),x.asset);
  if(canvas){
    const pause=f.getByRole('button',{name:'停止等待',exact:true});
    await pause.waitFor({timeout:4000});
    if(scenario==='race'){
      racing=true;
      await pause.click();
      await f.getByText('37%',{exact:true}).waitFor({timeout:1900});
      assert.equal(await pause.count(),0);
      assert.equal(await f.getByRole('button',{name:'继续等待',exact:true}).count(),0);
      assert.equal(posts,0);
      console.log('PASS queue -> generating while pausing');
      return;
    }
    if(scenario==='pause'){
      await pause.click();
      await f.getByRole('button',{name:'继续等待',exact:true}).waitFor({timeout:3200});
      const prev=count;
      await snap('paused');
      await page.waitForTimeout(2700);
      assert.equal(count,prev);
      await f.getByRole('button',{name:'继续等待',exact:true}).click();
    }
  }
  if(scenario==='saving'){
    await transition('hundred');
    await transition('ok');
    await f.getByText('正在同步结果',{exact:true}).first().waitFor({timeout:11500});
    stage='ok';
    await f.locator('video.result-video').first().waitFor({timeout:6500});
    await snap('ready');
    assert.equal(results,2);
    assert.equal(posts,0);
    assert.deepEqual(err,[]);
    console.log('PASS 100%, result 409, uncertain, ready');
    return;
  }
  const phases=scenario==='full'?['wait','pct','stale','empty','running','hundred','fail']:['pct','uncertain','running','fail'];
  for (const next of phases) {
    await transition(next);
    const last=records.at(-1).row;
    const label=last[canvas?'.canvas-node-loading-label':'.msg-gen-label span']?.text;
    const pct=last[canvas?'.canvas-node-progress-percent':'.gen-pct'];
    const track=last[canvas?'.canvas-node-progress-track':'.gen-track'];
    const screen=await f.locator('body').innerText();
    assert.doesNotMatch(screen,/状态待确认|联系站长|暂时查不到|网络异常|请查询原任务|重新查询原任务|停止生成|停止等待/);
    if(['pct','stale','running'].includes(next)){
      assert.equal(label,'生成中');
      assert.equal(pct.text,next==='running'?'66%':'37%');
      assert(pct.font>=12,`font ${pct.font}`);
      assert(track.box[3]>=6,`height ${track.box[3]}`);
      assert.equal(track.role,'progressbar');
    }else if(next==='uncertain'){
      assert.equal(label,'正在同步结果');
      assert.doesNotMatch(screen,/生成失败|重新生成|查询状态/);
    }else if(next==='hundred'){
      assert.equal(label,'正在保存结果');
      assert(!pct?.text);
    }else if(next==='fail'){
      assert.match(screen,/@image1/);
      if(canvas)await f.getByRole('button',{name:'重新生成',exact:true}).waitFor();
    }else assert(!pct?.text);
  }
  assert.equal(posts,action?1:0);
  assert.deepEqual(err,[]);
  console.log('PASS',mode,type,scenario,'posts',posts,'lookups',lookups);
 }catch(e){
   console.log('problem',e.message.slice(0,340));
   console.log('screen text',(await f.locator('body').innerText({timeout:1200}).catch(()=>'' )).slice(0,330));
   await page.screenshot({path:file('error.png')});process.exitCode=1;
 }finally{
  console.log('verified assets',assets.size,'errors',err,'calls',seen.size);
  fs.writeFileSync(file('results.json'),JSON.stringify({records,requests,assets:[...assets],errors:err,seen:[...seen]},null,2),'utf8');
  await ctx.close();
 }
}
(async()=>{
 const [type='canvas',width='1440',scenario='probe',zoom='1']=process.argv.slice(2);
 const browser=await chromium.launch({headless:true,args:['--no-proxy-server'],executablePath:path.join(process.env.LOCALAPPDATA,'ms-playwright/chromium_headless_shell-1243/chrome-headless-shell-win64/chrome-headless-shell.exe')});
 try{await run(browser,type,Number(width),scenario,Number(zoom))}finally{await browser.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
