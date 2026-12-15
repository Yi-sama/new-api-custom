const fs=require('node:fs');
const path=require('node:path');
const crypto=require('node:crypto');
const assert=require('node:assert/strict');
const cp=require('node:child_process');
const hash=b=>crypto.createHash('sha256').update(b).digest('hex');
const root=path.join(__dirname,'../ratio-layout/release');
const base=path.join(__dirname,'../ratio/baseline');
const out=path.join(__dirname,'release');
const prev=require('../ratio-layout/release/manifest.json');
let html=fs.readFileSync(path.join(root,'index.html'),'utf8');
const before=hash(html);
assert.equal(before,'6b39fa7137e293f6d4539adaf39c4916d6f86326aa139d460e6f9b70e2c79248');
const map=JSON.parse(html.match(/<script type="importmap">(.*?)<\/script>/)[1]).imports;
const files=[];
fs.mkdirSync(out,{recursive:true});
function transform(prefix,fn,dir=base){
    const names=[...new Set(Object.values(map).map(x=>path.basename(x)).filter(n=>n.startsWith(prefix)))];
    assert.equal(names.length,1,prefix);
    const [old]=names;
    let code=fs.readFileSync(path.join(dir,old),'utf8');
    assert(old.endsWith(hash(code)+'.js'));
    function once(a,b){
        assert.equal(code.split(a).length,2,a);
        code=code.replace(a,()=>b);
    }
    fn(once);
    assert(!code.includes('\ufffd'));
    cp.execFileSync(process.execPath,['--input-type=module','--check'],{input:code});
    const asset=`${prefix}contract-${hash(code)}.js`;
    files.push({old,asset,hash:hash(code),count:html.split(old).length-1});
    html=html.replaceAll(old,asset);
    fs.writeFileSync(path.join(out,asset),code,'utf8');
}
transform('video-family-canvas-generation-',once=>{
    once('return studioSubmitCountedJob(await lr(), config, prompt, capability, references, options);',`const displayed = capability === "video" ? studioVideoChoice(Ze(), config) : null;
    const refreshed = await lr();
    if (capability === "video") {
        const fresh = studioVideoChoice(refreshed, config);
        if (!displayed || !fresh || displayed.model !== fresh.model)
            throw new Error("视频选项已变化：模型不可用或已切换，请重新选择后生成。本次未提交。");
        for (const [field,label] of Object.entries({aspect_ratio:"比例",seconds:"时长",resolution:"分辨率",mode:"模式",size:"尺寸",fps:"帧率",generate_audio:"音频",watermark:"水印"})) {
            if (displayed[field] !== fresh[field])
                throw new Error("视频选项已变化："+label+"已变更，请确认参数后再生成。本次未提交。");
        }
    }
    return studioSubmitCountedJob(refreshed, config, prompt, capability, references, options);`);
    once('async function studioSubmitCountedJob(groups,',`function studioVideoChoice(groups, config) {
    const resolved = canvasResolveVideoConfig(groups, config, canvasFamilyPricing.getState().data);
    const profile = Yt(groups, resolved.model, "video");
    if (!profile) return null;
    return {model:resolved.model, ...Vn(resolved, profile, "video")};
}
async function studioSubmitCountedJob(groups,`);
});
transform('studio-jobs-auto-query-',once=>{
    once(`const job = await u(await i(path, { method: "POST", body, headers, signal: options?.signal }));
        if (!job.id || (job.kind !== "image" && job.kind !== "video"))
            throw new Error("接口未返回有效的生成任务。");`,
`const video = path === "/jobs/videos" && options?.historySource === "canvas";
        const requestId = headers.get("Idempotency-Key");
        if (video) options.onVideoRequest?.(requestId);
        let job;
        try {
            job = await u(await i(path, {method:"POST", body, headers, signal:options?.signal}));
            if (!job.id || (job.kind !== "image" && job.kind !== "video") ||
                (video && (job.kind !== "video" || (job.request_id && job.request_id !== requestId))))
                throw new Error("接口未返回有效的生成任务。");
        } catch (error) {
            if (!video) throw error;
            if ([400,401,402,403,404,413,415,422,429].includes(error?.status)) {
                options.onVideoRequest?.(null);
                throw error;
            }
            throw new StudioJobUncertainError({error:"提交回执未确认，请查询原任务状态，请勿重复提交。"});
        }`);
});
transform('studio-notice-cause-',once=>{
    once('const reviews = new Map();',`const reviews = new Map();
const changedOption = /^视频选项已变化：(模型|比例|分辨率|时长|尺寸|模式|帧率|音频|水印)/;`);
    once('if (status === \'uncertain\' || status === \'interrupted\' || UNCONFIRMED.test(original)',`if (changedOption.test(original) && status !== 'uncertain' && status !== 'interrupted') {
        const field=original.match(changedOption)[1];
        return issue('selection-changed','edit','视频'+field+'选项已变更，本次未提交。请重新确认参数。',
            'Video options changed. Review the settings before submitting. No request was sent.',original,'local');
    }
    if (status === 'uncertain' || status === 'interrupted' || UNCONFIRMED.test(original)`);
    once(`if (!reviewer) return fallback;`,`if (!reviewer || fallback.source === 'local') return fallback;`);
},path.join(__dirname,'../ratio/release'));
transform('canvas-video-layout-',once=>{
    once('const k=rn(V,f,p);if(p==="video"){k.studioAspectRatio=',`const k=rn(V,f,p);if(p==="video" && En && f.type===R.Video && f.metadata?.model?.startsWith("site:")){
    const saved=f.metadata;
    const profile=studioVideoFrameProfile(studioVideoFrameGroups(),k.model,"video");
    const changed = saved.model!==k.model ? "模型" :
        saved.studioAspectRatio && profile?.aspect_ratios?.length && saved.studioAspectRatio!==k.studioAspectRatio &&
            !(k.videoMode==="frames" && k.studioAspectRatio==="adaptive") ? "比例" :
        saved.seconds && profile?.durations?.length && String(saved.seconds)!==String(k.videoSeconds) ? "时长" :
        saved.vquality && profile?.resolutions?.length &&
            String(saved.vquality).replace(/p$/i,"")!==String(k.vquality).replace(/p$/i,"") ? "分辨率" :
        saved.videoMode && profile?.modes?.length && saved.videoMode!==k.videoMode ? "模式" : "";
    if(changed){
        recordGenerationFailure(o,[new Error("视频选项已变化："+changed+"已变更，请确认参数后再生成。本次未提交。")]);
        return;
    }
}if(p==="video"){k.studioAspectRatio=`);
    once('p={...p,model:resolved.model};\n}',`p={...p,model:resolved.model};
 if(familyNode?.type===R.Video && familyNode.metadata?.model!==resolved.model){
    const selected = rn(V,hp(familyNode,p),"video");
    p={...p,seconds:selected.videoSeconds,vquality:selected.vquality,videoMode:selected.videoMode,
       studioAspectRatio:selected.studioAspectRatio};
 }
}`);
    once('function studioNeedsCheck(node) {',`const canvasPendingVideo = new Map();
function pendingVideoRequest(nodeId, value) {
    const key = "canvas:pending-video:"+String(Bf()?.user_id || "local")+":"+nodeId;
    if (value !== undefined) {
        if (value) canvasPendingVideo.set(key,value); else canvasPendingVideo.delete(key);
        try {
            if (value) sessionStorage.setItem(key,value); else sessionStorage.removeItem(key);
        } catch { /* A blocked session store still has in-tab lookup. */ }
    }
    if (canvasPendingVideo.has(key)) return canvasPendingVideo.get(key);
    try { return sessionStorage.getItem(key); } catch { return null; }
}
const checkingCanvasVideo = new Set();
async function lookupCanvasVideo(node, resume, notify) {
    const requestId = pendingVideoRequest(node.id);
    if (!requestId || checkingCanvasVideo.has(node.id)) return;
    checkingCanvasVideo.add(node.id);
    try {
        const query = new URLSearchParams({request_id:requestId,kind:"video",source:"canvas"});
        const res = await studioFetch("/jobs?"+query,{signal:AbortSignal.timeout(12000)});
        if (!res.ok) throw new Error("lookup failed");
        const payload = await res.json();
        const job = payload.success && payload.data?.items?.find(row=>row.kind==="video" &&
            row.request_id===requestId && row.id);
        if (!job || pendingVideoRequest(node.id)!==requestId) {
            notify.warning(studioPromptI18n.language?.startsWith("en")?"Receipt not found yet. Do not resubmit.":"暂未查到原任务，请稍后查询，勿重复提交。");
            return;
        }
        await resume({...node,metadata:{...node.metadata,studioJobId:job.id,videoTaskId:job.id,videoTaskProvider:"studio"}});
    } catch {
        notify.warning(studioPromptI18n.language?.startsWith("en")?"Status check unavailable. Do not resubmit.":"暂时无法查询原任务，请勿重复提交。");
    } finally { checkingCanvasVideo.delete(node.id); }
}
function resolvedVideoNotes(nodes) {
    const completed = new Set(nodes.filter(node=>node.type===R.Video && node.metadata?.content &&
       node.metadata?.status==="success" && node.metadata?.generationStage==="completed" && !node.metadata?.errorDetails).map(node=>node.id));
    return nodes.filter(node=>node.type!==R.Text || !completed.has(node.metadata?.generationFailure?.sourceNodeId));
}
function studioNeedsCheck(node) {`);
    once('(meta.studioJobId || (node.type === R.Video && meta.videoTaskId))','(meta.studioJobId || (node.type === R.Video && (meta.videoTaskId || pendingVideoRequest(node.id))))');
    once('const canCheck = Boolean(e.metadata?.studioJobId || (e.type===R.Video && e.metadata?.videoTaskId));',
         'const canCheck = Boolean(e.metadata?.studioJobId || (e.type===R.Video && (e.metadata?.videoTaskId || pendingVideoRequest(e.id))));');
    for(const name of ['o','f']){
        once('const prior=studioResumeNode('+name+');',`const prior=studioResumeNode(${name});
    if(prior.type===R.Video && !prior.metadata?.videoTaskId && pendingVideoRequest(prior.id)){
        await lookupCanvasVideo(prior,Ho,e);
        return;
    }`);
    }
    once('Tt=i.useCallback((o,p)=>({signal:p,historySource:"canvas",onJobUpdated:m=>{Ja.current===d&&K(',
         'Tt=i.useCallback((o,p)=>({signal:p,historySource:"canvas",onVideoRequest:id=>pendingVideoRequest(o,id),onJobUpdated:m=>{if(m.kind==="video"&&m.id)pendingVideoRequest(o,null);Ja.current===d&&K(');
    once('K(be=>be.map(ie=>ie.id===o?gc(ie,ee,','K(be=>resolvedVideoNotes(be.map(ie=>ie.id===o?gc(ie,ee,');
    once('generationStage:"completed",...$}):ie)),sessionStorage','generationStage:"completed",errorDetails:void 0,...$}):ie))),sessionStorage');
    once('K(G=>G.map(A=>A.id===o.id?gc(A,$,','K(G=>resolvedVideoNotes(G.map(A=>A.id===o.id?gc(A,$,');
    once('videoMode:k.videoMode,generationStage:"completed"}):A)),sessionStorage','videoMode:k.videoMode,generationStage:"completed",errorDetails:void 0}):A))),sessionStorage');
    once('K(m),ne(o.connections),it(f)','K(resolvedVideoNotes(m)),ne(o.connections),it(f)');
},root);
const manifest={before,after:hash(html),files,asset:files[3].asset,hash:files[3].hash,noticeAsset:files[2].asset,noticeHash:files[2].hash};
fs.writeFileSync(path.join(out,'manifest.json'),JSON.stringify(manifest),'utf8');
fs.writeFileSync(path.join(out,'index.html'),html,'utf8');
console.log('candidate',manifest.after,files.map(f=>f.count));
