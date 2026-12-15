const {chromium} = require('playwright');
const path = require('node:path');
const fs = require('node:fs');
const {createHash} = require('node:crypto');
const assert = require('node:assert/strict');
const {zipSync,strToU8} = require('D:/Open source project/wuxianzhushou/web/node_modules/fflate');
const base='https://api.yisama.asia';
const root='/video-canvas/history-source-dist-20261124-r1/';
const mode=process.argv[2] || 'candidate';
const rel=require('./release/manifest.json');
const video='Y2-dola2.5-720-69d17e23-v1';
const error='upstream submission could not be confirmed; do not automatically resubmit';
const declined='参考文件提交方式不受支持，视频任务未被接受。请重新生成。';
const missing=process.env.NO_ID==='1';
const sha = x => createHash('sha256').update(x).digest('hex');
const groups=[{id:'preview',description:'测试',ratio:1,models:[
  {id:video,capabilities:['video'],parameters:{fixed_resolution:true,video:{modes:['reference','text'],durations:[5,15],resolutions:['720p'],aspect_ratios:['9:16','16:9'],billing_unit:'request'}}},
  {id:'fixture-image',capabilities:['image'],parameters:{image:{sizes:['1024x1024'],qualities:['standard'],counts:[1]}}}
]}];
const shell=`<!doctype html><html><head><style>html,body,iframe{border:none;margin:0;width:100%;height:100%;display:block}</style></head><body>
<script>window.onmessage=e=>{if(e.data.type==='new-api-video-request-session'||e.data.type==='new-api-video-renew-session')
e.source.postMessage({type:'new-api-video-session',session:{user_id:991122,username:'fixture',token:'fixture-only',expires_at:Date.now()/1000+3600}},location.origin)};</script><iframe src="/video-canvas/canvas"></iframe></body></html>`;
const img=fs.readFileSync('D:/Open source project/wuxianzhushou/web/src/pages/canvas/library-media/launch.webp');
function archive(width) {
  const node=(id,type,x,y,w,h,metadata)=>({id,type,title:id,position:{x,y},width:w,height:h,metadata});
  const failed={status:'error',errorDetails:error,generationStage:'uncertain'};
  const nodes=[
    node('details','text',15,10,455,206,{generationFailure:{sourceNodeId:'retry-video',details:[{detail:error,reason:false}]},generationStage:'uncertain'}),
    node('retry-video','video',15,265,242,242,{...failed,...(missing?{}:{studioJobId:'original-video',...(width<700?{}:{videoTaskId:'original-video',videoTaskProvider:'studio'})}),prompt:'固定15秒，9:16竖屏',model:'site:preview::'+video,seconds:15,videoResolution:'720p',resolution:'720p',videoMode:'reference',studioAspectRatio:'9:16',references:['image:fixture']}),
    node('retry-image','image',291,265,242,242,{...failed,generationStage:'interrupted',...(missing?{}:{studioJobId:'original-image'}),prompt:'测试图片',model:'site:preview::fixture-image',size:'1024x1024',quality:'standard'}),
    node('reference','image',-287,260,240,160,{status:'success',content:'blob:archived-canvas',storageKey:'image:fixture',naturalWidth:640,naturalHeight:427,bytes:img.length,mimeType:'image/webp'}),
  ];
  const project={title:'回归测试',nodes,connections:[{id:'ref:video',fromNodeId:'reference',toNodeId:'retry-video'}],viewport:{k:width>700?1:0.60,x:width>700?515:22,y:width>700?155:200}};
  const data={app:'infinite-canvas',version:3,projects:[{project,files:[{path:'reference.webp',storageKey:'image:fixture',mimeType:'image/webp',bytes:img.length}]}]};
  return Buffer.from(zipSync({'projects.json':strToU8(JSON.stringify(data)),'reference.webp':img}));
}
async function run(browser,width) {
 const ctx=await browser.newContext({viewport:{width,height:880},reducedMotion:'reduce',serviceWorkers:'block',locale:'zh-CN',colorScheme:'dark'});
 const page=await ctx.newPage();
 const submits=[],errors=[],loaded=[],seen=new Set();
 const reads={image:0,video:0};
 let terminal=false;
 const canvas=page.frameLocator('iframe');
 page.setDefaultTimeout(16000);
 page.on('pageerror',e=>{errors.push(e.message);console.log('pageerror',e.message.slice(0,150))});
 page.on('requestfailed',r=>{if(!r.failure().errorText.includes('ABORTED'))console.log('failed',new URL(r.url()).pathname.slice(0,70),r.failure().errorText)});
 page.on('response',async r=>{
    const p=new URL(r.url()).pathname;
    if(p==='/video-canvas/canvas'||p===root+rel.asset||p===root+rel.old){
      try {loaded.push([p,sha(await r.body())]);} catch(e){errors.push(e.message);}
    }
 });
 await ctx.route('**/*',async route=>{
    const req=route.request(),u=new URL(req.url()),p=u.pathname;
    if(u.origin!==base)return route.abort();
    if(p==='/__retry')return route.fulfill({contentType:'text/html; charset=utf-8',body:shell});
    const json=data=>route.fulfill({json:{success:true,data}});
    if(p.startsWith('/api/')||p.startsWith('/site/')){
       seen.add(p);
       if(p.includes('/jobs/original-')){
         assert.equal(req.method(),'GET');
         const kind=p.endsWith('-image')?'image':'video';
         reads[kind]++;
         return json({id:'original-'+kind,kind,status:terminal?'failed':'uncertain',error:terminal?declined:error,created_at:1,updated_at:2});
       }
       if(req.method()==='POST' && /^\/api\/video-studio\/jobs\/(videos|images.*)$/.test(p)){
         const body=req.postDataBuffer(),ct=req.headers()['content-type'];
         const fields={}; const media=[];
         if(ct.includes('multipart')){
           const form=await new Response(body,{headers:{'Content-Type':ct}}).formData();
           for(const [k,v] of form)if(typeof v==='string')fields[k]=v;else media.push(sha(Buffer.from(await v.arrayBuffer())));
         }else Object.assign(fields,JSON.parse(body));
         submits.push({p,fields,media});
         console.log('intercepted',p,fields.model,fields.seconds,fields.resolution,fields.prompt,media.length);
         return json({id:'test-job-'+submits.length,kind:p.endsWith('videos')?'video':'image',status:'queued',created_at:1,updated_at:1});
       }
       if(p.includes('/jobs/test-job-'))return json({id:p.split('/').pop(),kind:submits.length===1?'video':'image',status:'failed',error:declined,created_at:1,updated_at:2});
       if(p.endsWith('/catalog'))return json({groups});
       if(p.endsWith('/pricing'))return json([{model_name:video,enable_groups:['preview'],model_price:1.5,quota_type:1,video_pricing:{currency:'USD',unit:'request',default_resolution:'720p',duration_seconds:[5,15],prices:[{resolution:'720p',price_per_request:1.5}]}},{model_name:'fixture-image',enable_groups:['preview'],model_price:0.1,quota_type:1}]);
       if(p.endsWith('/status'))return json({quota_display_type:'USD'});
       if(p.endsWith('/storage/workspace'))return json({revision:0,manifest:null});
       if(p.endsWith('/context'))return json({user_id:991122,username:'fixture',group:'preview'});
       return json({items:[],total:0});
    }
    if (req.method()!=='GET'|| !p.startsWith('/video-canvas/'))return route.fulfill({status:404,body:''});
    if(mode==='candidate'&&(p==='/video-canvas/canvas'||p===root+rel.asset)){
      const html=p==='/video-canvas/canvas';
      return route.fulfill({path:path.join(__dirname,'release',html?'index.html':rel.asset),contentType:html?'text/html; charset=utf-8':'text/javascript; charset=utf-8'});
    }
    return route.continue();
 });
 try{
   await page.goto(base+'/__retry',{waitUntil:'domcontentloaded'});
   const input=canvas.locator('input[type=file][accept="application/zip,.zip"]');
   await input.setInputFiles({name:'retry.zip',mimeType:'application/zip',buffer:archive(width)});
   await canvas.getByRole('button',{name:'打开画布：回归测试',exact:true}).click();
   if(width<700)await canvas.getByRole('button',{name:'收起面板',exact:true}).click();
   const node=id=>canvas.locator(`[data-node-id="${id}"]`);
   const note=canvas.locator('[data-generation-failure="retry-video"]');
   const retry=id=>node(id).getByRole('button',{name:'重新生成',exact:true});
   await note.locator('summary').waitFor();
   await node('retry-video').waitFor();
   await page.waitForTimeout(400);
   await page.screenshot({path:path.join(__dirname,`${mode}-${width}${missing?'-missing':''}.png`)});
   assert(loaded.some(([p,h])=>p==='/video-canvas/canvas'&&h===(mode==='baseline'?rel.before:rel.after)),JSON.stringify(loaded));
   assert(loaded.some(([p,h])=>mode==='baseline'?p===root+rel.old&&rel.old.includes(h):p===root+rel.asset&&h===rel.hash),JSON.stringify(loaded));
   assert.equal(submits.length,0);
   if(mode==='baseline'){
     assert.equal(await node('retry-video').locator('.studio-issue-node').count(),1);
     assert.equal(await retry('retry-video').count(),0);
     console.log('Reproduced: duplicate video details, no retry button');
     return;
   }
   for (const id of ['retry-video','retry-image']){
      await node(id).getByText('状态待确认',{exact:true}).waitFor();
      assert.equal(await retry(id).count(),0);
      assert.equal(await node(id).locator('details,.studio-issue-node').count(),0);
      if(missing)await node(id).getByText('缺少任务编号，请核对生成记录',{exact:true}).waitFor();
   }
   if(missing){
      assert.deepEqual(reads,{image:0,video:0});
      assert.equal(submits.length,0);
      console.log('PASS missing IDs: no submissions or task queries');
      return;
   }
   for(const final of [false,true]){
     terminal=final;
     for(const kind of ['video','image']){
       const id='retry-'+kind;
       const btn=node(id).getByRole('button',{name:'查询状态',exact:true});
       const prev=reads[kind];
       await Promise.all([page.waitForResponse(r=>r.url().endsWith('/jobs/original-'+kind)),btn.click()]);
       await (final?retry(id):btn).waitFor();
       assert.equal(reads[kind],prev+1);
       assert.equal(submits.length,0,'query must not submit');
     }
   }
   await page.screenshot({path:path.join(__dirname,`${mode}-${width}-failed.png`)});
   for (const id of ['retry-video','retry-image']){
      await node(id).getByText('生成失败',{exact:true}).waitFor();
      await retry(id).waitFor();
      assert.equal(await node(id).locator('details,.studio-issue-node').count(),0);
      assert.equal(await retry(id).count(),1);
   }
   assert.equal(await note.count(),1);
   await note.locator('summary').click();
   assert.match(await note.innerText(),/参考文件/);
   await note.locator('summary').click();
   await Promise.all([page.waitForResponse(r=>r.url().includes('/jobs/test-job-1'),{timeout:8500}),retry('retry-video').click()]);
   await retry('retry-video').waitFor();
   assert.equal(submits.length,1);
   assert.equal(submits[0].fields.model,video);
   assert.equal(submits[0].fields.prompt,'固定15秒，9:16竖屏');
   assert.equal(String(submits[0].fields.seconds),'15');
   assert.equal(submits[0].fields.resolution,'720p');
   assert.deepEqual(submits[0].media,[sha(img)]);
   assert.equal(await note.count(),1);
   await Promise.all([page.waitForResponse(r=>r.url().includes('/jobs/test-job-2'),{timeout:8500}),retry('retry-image').click()]);
   await retry('retry-image').waitFor();
   assert.equal(submits.length,2);
   assert.equal(submits[1].fields.model,'fixture-image');
   assert.equal(submits[1].fields.prompt,'测试图片');
   assert.equal(await note.count(),1);
   const imageNote=canvas.locator('[data-generation-failure="retry-image"]');
   await node('retry-image').getByRole('button',{name:'定位失败说明'}).click();
   await imageNote.locator('summary').waitFor();
   assert.equal(await imageNote.count(),1);
   assert.deepEqual(errors,[]);
   console.log('PASS',mode,width,'verified entry, module, report, image/video controls, original params and reference, single retry');
 }catch(e){
   console.log('diagnostic',width,[...seen].slice(-12),loaded,(await canvas.locator('body').innerText({timeout:1500}).catch(()=>'' )).slice(0,495));
   await page.screenshot({path:path.join(__dirname,`error-${mode}-${width}.png`)});
   throw e;
 }finally{await ctx.close()}
}
(async()=>{
 const browser=await chromium.launch({headless:true,args:['--no-proxy-server'],executablePath:path.join(process.env.LOCALAPPDATA,'ms-playwright/chromium_headless_shell-1243/chrome-headless-shell-win64/chrome-headless-shell.exe')});
 try{for(const width of process.argv.slice(3).map(Number))await run(browser,width)}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
