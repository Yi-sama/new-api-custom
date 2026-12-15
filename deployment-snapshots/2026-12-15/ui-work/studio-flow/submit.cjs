const {chromium} = require('playwright');
const path = require('node:path');
const fs = require('node:fs');
const {createHash} = require('node:crypto');
const assert = require('node:assert/strict');
const {zipSync,strToU8} = require('D:/Open source project/wuxianzhushou/web/node_modules/fflate');
const base='https://api.yisama.asia';
const root='/video-canvas/history-source-dist-20261124-r1/';
const mode=process.argv[2] || 'candidate';
const rel=require(mode==='baseline'?'../ratio-layout/release/manifest.json':'./release/manifest.json');
const video='Y2-dola2.5-720-69d17e23-v1';
const error='upstream submission could not be confirmed; do not automatically resubmit';
const declined='模型要求用 @image1 等标记引用上传的参考图，本次提交已被拒绝。';
const missing=process.env.NO_ID==='1';
const playback=Number(process.env.PLAYBACK||0);
const clipId='studio_'+'1'.repeat(32);
const legacyId='studio_'+'2'.repeat(32);
const sha = x => createHash('sha256').update(x).digest('hex');
const groups=require('../contract/catalog.json').data.groups;
groups[0].models.push({id:'fixture-image',capabilities:['image'],parameters:{image:{sizes:['1024x1024'],qualities:['standard'],counts:[1]}}});
const drift=process.env.DRIFT;
const receipt=process.env.RECEIPT;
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
  if(playback && receipt!=='recover'){
    nodes.splice(0,1);
    const target=nodes.find(n=>n.id==='retry-video');
    Object.assign(target.metadata,{status:'idle',generationStage:undefined,errorDetails:undefined,studioJobId:undefined,videoTaskId:undefined,studioAspectRatio:'1:1',prompt:'test framing',vquality:'720p'});
    if(drift==='saved')Object.assign(target.metadata,{status:'error',generationStage:'failed',errorDetails:'previous attempt',studioAspectRatio:'9:16'});
    target.position={x:48,y:105};
    nodes.splice(nodes.findIndex(n=>n.id==='retry-image'),1);
    nodes.push(node('legacy','video',350,120,240,240,{status:'success',content:`/video-canvas/stream/${legacyId}.mp4`,mimeType:'video/mp4',studioAspectRatio:'9:16',generationStage:'completed',model:'site:preview::'+video}));
  }
  if(receipt==='recover'){
    const n=nodes.find(n=>n.id==='retry-video');
    Object.assign(n.metadata,{studioJobId:clipId,videoTaskId:clipId,videoTaskProvider:'studio'});
  }
  const project={title:'回归测试',nodes,connections:[{id:'ref:video',fromNodeId:'reference',toNodeId:'retry-video'}],viewport:{k:width>700?1:0.60,x:width>700?515:22,y:width>700?155:200}};
  for(const item of nodes)if(item.metadata.model)item.metadata.model=item.metadata.model.replace('site:preview::','site:default::');
  const data={app:'infinite-canvas',version:3,projects:[{project,files:[{path:'reference.webp',storageKey:'image:fixture',mimeType:'image/webp',bytes:img.length}]}]};
  return Buffer.from(zipSync({'projects.json':strToU8(JSON.stringify(data)),'reference.webp':img}));
}
async function run(browser,width) {
 const ctx=await browser.newContext({viewport:{width,height:880},reducedMotion:'reduce',serviceWorkers:'block',locale:'zh-CN',colorScheme:'dark'});
 if(playback)await ctx.addInitScript(()=>{
   const sw = new EventTarget();
   sw.controller={scriptURL:location.origin+'/video-canvas/canvas-stream-v1.js'};
   Object.defineProperty(navigator,'serviceWorker',{value:sw,configurable:true});
 });
 const page=await ctx.newPage();
 let finish,submitting=false,requestId='',lookup=0,found=false;
 const ready=new Promise(r=>finish=r);
 const submits=[],errors=[],loaded=[],seen=new Set(),reviews=[];
 const reads={image:0,video:0};
 let terminal=false;
 const canvas=page.frameLocator('iframe');
 page.setDefaultTimeout(16000);
 page.on('pageerror',e=>{errors.push(e.message);console.log('pageerror',e.message.slice(0,150))});
 page.on('requestfailed',r=>{if(!r.failure().errorText.includes('ABORTED'))console.log('failed',new URL(r.url()).pathname.slice(0,70),r.failure().errorText)});
 page.on('response',async r=>{
    const p=new URL(r.url()).pathname;
    if(p==='/video-canvas/canvas'||p===root+rel.asset||p===root+rel.old||p===root+rel.noticeAsset||rel.files?.some(f=>p===root+f.asset)){
      try {loaded.push([p,sha(await r.body())]);} catch(e){errors.push(e.message);}
    }
 });
 await ctx.route('**/*',async route=>{
    const req=route.request(),u=new URL(req.url()),p=u.pathname;
    if(u.origin!==base)return route.abort();
    if(p==='/__retry')return route.fulfill({contentType:'text/html; charset=utf-8',body:shell});
    if(playback&&p.startsWith('/video-canvas/stream/')){
       const bytes=fs.readFileSync(path.join(__dirname,'../contract',(p.includes(legacyId)?1280:playback)+'.webm'));
       return route.fulfill({contentType:'video/webm',body:bytes});
    }
    const json=data=>route.fulfill({json:{success:true,data}});
    if(p.startsWith('/api/')||p.startsWith('/site/')){
       seen.add(p);
       if(p.endsWith('/error-review')){
         reviews.push(req.postDataJSON());
         return json({category:'site',source:'fallback',message_zh:'生成服务异常，请联系站长处理。',message_en:'Contact the site administrator.'});
       }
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
         console.log('intercepted',p,fields.model,fields.seconds,fields.resolution,fields.aspect_ratio,media.length);
         if(receipt==='lost'||receipt==='bad'||receipt==='reject'){
            requestId=req.headers()['idempotency-key'];
            if(receipt==='reject')return route.fulfill({status:400,json:{success:false,message:'unsupported video duration'}});
            if(receipt==='bad')return route.fulfill({status:200,json:{success:true,data:{}}});
            return route.abort('connectionreset');
         }
         if(playback && !drift && !receipt && width===1440){
            fs.writeFileSync(path.join(__dirname,'submission.bin'),body);
            fs.writeFileSync(path.join(__dirname,'content-type.txt'),ct);
            fs.writeFileSync(path.join(__dirname,'request-id.txt'),req.headers()['idempotency-key']);
         }
         return json({id:playback?clipId:'test-job-'+submits.length,kind:p.endsWith('videos')?'video':'image',status:'queued',created_at:1,updated_at:1});
       }
       if(p.endsWith('/jobs')&&u.searchParams.has('request_id')){
         lookup++;
         assert.equal(req.method(),'GET');
         assert.equal(u.searchParams.get('request_id'),requestId);
         assert.equal(u.searchParams.get('source'),'canvas');
         const job={id:clipId,kind:'video',model:video,status:'succeeded',request_id:requestId,parameters:{_studio_source:'canvas'}};
         return json({items:found?[job]:[],total:found?1:0,source:'canvas'});
       }
       if(playback&&p.endsWith('/jobs/'+clipId)){await ready;return json({id:clipId,kind:'video',status:'succeeded',created_at:1,updated_at:2});}
       if(p.includes('/jobs/test-job-'))return json({id:p.split('/').pop(),kind:submits.length===1?'video':'image',status:'failed',error:declined,created_at:1,updated_at:2});
       if(p.endsWith('/catalog')){
         const g=structuredClone(groups),v=g[0].models[0].parameters.video;
         if(drift==='saved')v.aspect_ratios=['16:9','1:1'];
         if(submitting&&drift){
             if(drift==='ratio')v.aspect_ratios=['16:9','1:1'];
             if(drift==='missing')delete v.aspect_ratios;
             if(drift==='duration')v.durations=[5,10];
             if(drift==='resolution')v.resolutions=['480p'];
             if(drift==='mode')v.modes=['text'];
             if(drift==='model')g[0].models.shift();
             console.log('catalog changed at submission:',drift);
         }
         return json({groups:g});
       }
       if(p.endsWith('/pricing'))return json([{model_name:video,enable_groups:['default'],model_price:1.5,quota_type:1,video_pricing:{currency:'USD',unit:'request',default_resolution:'720p',duration_seconds:[5,15],prices:[{resolution:'720p',price_per_request:1.5}]}},{model_name:'fixture-image',enable_groups:['default'],model_price:0.1,quota_type:1}]);
       if(p.endsWith('/status'))return json({quota_display_type:'USD'});
       if(p.endsWith('/storage/workspace'))return json({revision:0,manifest:null});
       if(p.endsWith('/context'))return json({user_id:991122,username:'fixture',group:'default'});
       return json({items:[],total:0});
    }
    if (req.method()!=='GET'|| !p.startsWith('/video-canvas/'))return route.fulfill({status:404,body:''});
    if(mode==='candidate'&&(p==='/video-canvas/canvas'||rel.files.some(x=>p===root+x.asset))){
      const html=p==='/video-canvas/canvas';
      return route.fulfill({path:path.join(__dirname,'release',html?'canvas.html':path.basename(p)),contentType:html?'text/html; charset=utf-8':p.endsWith('.css')?'text/css':'text/javascript; charset=utf-8'});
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
   if(mode!=='baseline'){
      await node('retry-video').waitFor();
      for(const [p,h] of [['/video-canvas/canvas',rel.after],...rel.files.filter(f=>!f.asset.startsWith('studio-workbench')).map(f=>[root+f.asset,f.hash])]){
         assert(loaded.some(([file,hash])=>file===p && hash===h),'unexpected browser asset '+p);
      }
   }
   const check=()=>node('retry-video').getByRole('button',{name:'查询状态',exact:true});
   async function resolved(count){
       await node('retry-video').locator('video').waitFor({timeout:5000});
       await page.waitForTimeout(400);
       console.log('resolved video, remaining paired alerts',await note.count(),'billable POST count',submits.length);
       assert.equal(await note.count(),0);
       assert.equal(submits.length,count);
       assert.deepEqual(errors,[]);
   }
   if(receipt==='recover'){
      finish();
      await resolved(0);
      return;
   }
   if(playback){
      const target=node('retry-video'),legacy=node('legacy');
      const ratio=async locator=>{const b=await locator.boundingBox();return b.width/b.height};
      const frame=async (name,locator,expected)=>{
         let value;
         for(let i=0;i<30;i++){value=await ratio(locator);if(Math.abs(value-expected)<.015)break;await page.waitForTimeout(100)}
         console.log(name, value);
         assert.ok(Math.abs(value-expected)<.015,`${name}: ${value} expected ${expected}`);
      };
      await target.waitFor();
      await page.waitForTimeout(550);
      console.log('legacy',await legacy.locator('video').evaluateAll(ns=>ns.map(n=>[n.getAttribute('src'),n.videoWidth,n.videoHeight])));
      await frame('legacy',legacy,16/9);
      await legacy.getByText('成片 1280×720',{exact:true}).waitFor();
      if(drift==='saved'){
         await retry('retry-video').click();
         await Promise.race([note.waitFor({timeout:5000}),page.waitForRequest(r=>r.url().endsWith('/jobs/videos'),{timeout:5000})]);
         await page.waitForTimeout(400);
         finish();
         console.log('saved choice submission count',submits.length);
         assert.equal(submits.length,0);
         assert.match(await note.innerText(),/选项已变更，本次未提交/);
         return;
      }
      await target.click();
      await page.waitForTimeout(240);
      const panel=canvas.locator('button').filter({hasText:/720p.*1:1/}).last();
      await panel.click({timeout:4500});
      await canvas.getByText('9:16',{exact:true}).last().click({timeout:4000});
      await frame('selected',target,9/16);
      await page.screenshot({path:path.join(__dirname,`ratio-${mode}-${width}.png`)});
      await page.keyboard.press('Escape');
      const send=canvas.getByRole('button',{name:'生成',exact:true});
      submitting=true;
      if(receipt){
         await send.click();
         if(receipt==='reject')await note.waitFor({timeout:5500});
         else await target.getByText('正在同步结果',{exact:true}).waitFor({timeout:6000});
         await page.waitForTimeout(250);
         console.log('receipt',receipt,'node',await target.innerText(),'lookups',lookup,'posts',submits.length);
         assert.equal(submits.length,1);
         if(receipt==='reject'){
            await retry('retry-video').waitFor({timeout:2000});
            assert.equal(lookup,0);
            return;
         }
         assert.equal(await retry('retry-video').count(),0);
         assert.equal(await check().count(),0);
         await page.screenshot({path:path.join(__dirname,`${mode}-lost-${width}.png`)});
         await page.waitForTimeout(400);
         assert(lookup>0);
         assert.equal(submits.length,1);
         assert.equal(await note.count(),0);
         if(receipt==='lost'){
            await page.reload({waitUntil:'domcontentloaded'});
            const open=canvas.getByRole('button',{name:'打开画布：回归测试',exact:true});
            await open.or(target).first().waitFor({timeout:25000});
            if(await open.isVisible())await open.click();
            await target.getByText('正在同步结果',{exact:true}).waitFor({timeout:13000});
            console.log('reload retained background lookup');
         }
         found=true;finish();
         await resolved(1);
         return;
      }
      if(drift){
         await send.click();
         await Promise.race([note.waitFor({timeout:6000}),page.waitForRequest(r=>r.url().endsWith('/jobs/videos'),{timeout:6000})]);
         await page.waitForTimeout(450);
         console.log('submission count',submits.length);
         finish();
         assert.equal(submits.length,0,'stale settings must stop before any billable POST');
         const message=await note.innerText();
         console.log(message.slice(0,180));
         assert.match(message,/选项已变更，本次未提交/);
         return;
      }
      await Promise.all([page.waitForRequest(r=>r.url().endsWith('/jobs/'+clipId),{timeout:8000}), send.click({timeout:4500})]);
      assert.equal(submits.length,1);
      assert.equal(submits[0].fields.aspect_ratio,'9:16');
      assert.equal(submits[0].fields.prompt,'test framing');
      assert.equal(submits[0].media.length,1);
      await frame('generating',target,9/16);
      finish();
      await target.locator('video').waitFor({timeout:7000});
      await target.locator('video').evaluate(v=>v.readyState?true:new Promise(resolve=>v.addEventListener('loadedmetadata',()=>resolve(true),{once:true})));
      await frame('completed',target,playback===720?9/16:16/9);
      const clip=await target.boundingBox(),adjacent=await legacy.boundingBox();
      assert(clip.x+clip.width<=adjacent.x,'frame must not extend over existing video');
      assert.deepEqual(await target.locator('video').evaluate(v=>[v.videoWidth,v.videoHeight,getComputedStyle(v).objectFit]),[playback,playback===720?1280:720,'contain']);
      assert.equal(await target.locator('[data-video-size]').count(),playback===720?0:1);
      if(width<700) {
         await page.keyboard.press('Escape');
         await page.mouse.click(334,625);
         await canvas.getByRole('button',{name:'重置视图'}).click({timeout:3500});
         await page.waitForTimeout(500);
         if(playback===1280) {
            const zoom=canvas.locator('input[type=range][min="5"][max="500"]');
            await zoom.focus();
            await page.keyboard.press('PageDown');
            await page.waitForTimeout(250);
            const zoomValue=Number(await zoom.inputValue());
            assert(zoomValue>=45&&zoomValue<=55,`landscape zoom ${zoomValue}`);
            console.log('landscape zoom',zoomValue);
         }
         const box=await target.boundingBox();
         assert(box.x>=0 && box.y>=45 && box.x+box.width<=width && box.y+box.height<850,JSON.stringify(box));
      }
      await page.screenshot({path:path.join(__dirname,`output-${mode}-${width}-${playback}.png`)});
      assert.equal(submits.length,1);
      assert.deepEqual(errors,[]);
      console.log('PASS',mode,width,playback);
      return;
   }
   await note.locator('summary').waitFor();
   await node('retry-video').waitFor();
   await page.waitForTimeout(400);
   await page.screenshot({path:path.join(__dirname,`${mode}-${width}${missing?'-missing':''}.png`)});
   assert(loaded.some(([p,h])=>p==='/video-canvas/canvas'&&h===(mode==='baseline'?rel.before:rel.after)),JSON.stringify(loaded));
   assert(loaded.some(([p,h])=>mode==='baseline'?p===root+rel.old&&rel.old.includes(h):p===root+rel.asset&&h===rel.hash),JSON.stringify(loaded));
   assert.equal(submits.length,0);
   const card=await note.boundingBox(),videoBounds=await node('retry-video').boundingBox();
   assert(card.y+card.height<videoBounds.y,`paired card overlaps video: ${card.y+card.height} > ${videoBounds.y}`);
   if(mode!=='baseline'){
     assert(loaded.some(([p,h])=>p===root+rel.noticeAsset&&h===rel.noticeHash));
     assert.match(await note.innerText(),/请勿重复提交/);
     assert.doesNotMatch(await note.innerText(),/联系站长/);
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
   assert.match(await note.innerText(),/@image1/);
   if(mode!=='baseline'){
      assert.doesNotMatch(await note.innerText(),/联系站长/);
      assert(reviews.some(input=>input.status==='failed' && input.error===declined));
      assert(reviews.some(input=>input.status==='uncertain' && input.error===error));
      assert(!reviews.some(input=>input.error.includes('联系站长')));
   }
   await note.locator('summary').click();
   await Promise.all([page.waitForResponse(r=>r.url().includes('/jobs/test-job-1'),{timeout:8500}),retry('retry-video').click()]);
   await retry('retry-video').waitFor();
   assert.equal(submits.length,1);
   assert.equal(submits[0].fields.model,video);
   if(mode==='baseline'){
      assert.equal(submits[0].fields.aspect_ratio,undefined);
      assert.match(submits[0].fields.prompt,/输出画幅：9:16/);
      console.log('Reproduced: 9:16 was text only; no aspect_ratio.');
      return;
   }
   assert.equal(submits[0].fields.aspect_ratio,'9:16');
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
