module.exports = imports => (once,section)=>{
    section('const checkingCanvasVideo = new Set();','function resolvedVideoNotes(nodes) {',`function recoverableVideo(node) {
    const m=node.metadata;
    return node.type===R.Video && !m?.content && m?.generationStage!=="failed" &&
        !!(m?.videoTaskId || m?.studioJobId || pendingVideoRequest(node.id));
}
function currentVideoTask(node,nodes,active) {
    if(node.type===R.Video && (node.metadata?.status==="loading" || node.metadata?.generationStage==="paused")) return node;
    for (const task of active.values()) {
        if (task.runningNodeId===node.id) {
            const video=nodes.find(n=>n.id===task.targetNodeId && n.type===R.Video);
            if (video) return video;
        }
    }
    return null;
}
function videoQueueControl(video, stop, theme) {
    if (video?.metadata?.generationStage!=="queued") return null;
    const en=studioPromptI18n.language?.startsWith("en");
    return n.jsx("button",{type:"button",className:"inline-flex h-8 shrink-0 items-center rounded-full border px-3 text-xs",
        style:{borderColor:theme.toolbar.border,color:theme.node.text},
        title:en?"Pause waiting here. The task will continue.":"只停止当前等待，后台任务仍会继续",
        onMouseDown:event=>event.stopPropagation(),onClick:()=>stop(video.id),children:flowText("pause",en)});
}
function videoStateView({node,theme,scale}) {
    const m=node.metadata||{}, en=studioPromptI18n.language?.startsWith("en");
    const {label,percent}=displayProgress(m.generationStage,m.generationProgress,en);
    const factor=Math.max(1,Math.min(1.8,1/(scale||1)));
    const compact=node.width*(scale||1)<102;
    const small=node.width*(scale||1)<145;
    return n.jsx("div",{className:"flex h-full w-full items-center justify-center",children:
      n.jsxs("div",{className:"canvas-video-meter","data-indefinite":percent===null?"":undefined,
        style:{color:theme.node.text,transform:"scale("+factor+")",width:Math.min(240,node.width*.85/factor),
            ...(small?{gap:5}:{}),...(compact?{display:"flex",flexDirection:"column"}:{})},children:[
          percent===null && n.jsx("span",{className:"canvas-node-loading-ring animate-spin","aria-hidden":true,
            style:{borderColor:theme.node.stroke,borderTopColor:theme.node.activeStroke}}),
          (!compact || percent===null) && n.jsx("span",{className:"canvas-node-loading-label",role:"status",children:label}),
          percent!==null && n.jsxs("span",{className:"canvas-node-progress-percent","aria-hidden":true,children:[percent,"%"]}),
          percent!==null && n.jsx("div",{className:"canvas-node-progress-track",role:"progressbar","aria-label":label,
            "aria-valuemin":0,"aria-valuemax":100,"aria-valuenow":percent,style:{background:theme.node.stroke},
            children:n.jsx("span",{style:{width:percent+"%",background:theme.node.activeStroke}})})
        ]})});
}
function restoreActiveVideos(nodes) {
    const ids=new Set(nodes.filter(recoverableVideo).map(n=>n.id));
    return nodes.filter(node=>!ids.has(node.metadata?.generationFailure?.sourceNodeId)).map(node=>{
        if (!ids.has(node.id)) return node;
        const item=studioResumeNode(node);
        return {...item,metadata:{...item.metadata,status:"loading",errorDetails:undefined,
            generationStage:item.metadata.generationStage==="interrupted"?"uncertain":item.metadata.generationStage}};
    });
}
function closeVideoAlerts(nodes,id) {
    return nodes.filter(n=>n.type!==R.Text || n.metadata?.generationFailure?.sourceNodeId!==id);
}
`);
    once('function _v({node:e,isRunning:t,','function _v({node:e,isRunning:t,flowVideo,');
    once('function sy({node:e,nodes:t,isRunning:a,','function sy({node:e,nodes:t,isRunning:a,flowVideo,');
    once('n.jsx(sy,{node:o,nodes:ae,isRunning:It===o.id,','n.jsx(sy,{node:o,nodes:ae,flowVideo:currentVideoTask(o,ae,Nn.current),isRunning:It===o.id,');
    once('n.jsx(_v,{node:o,isRunning:It===o.id,','n.jsx(_v,{node:o,flowVideo:currentVideoTask(o,ae,Nn.current),isRunning:It===o.id,');
    once('[Vs,Ds,os,Pa,quoteHasVideo,It]),kn=', '[Vs,Ds,os,Pa,quoteHasVideo,It,ae]),kn=');
    once('!C&&!j||a||promptOver||l(e.id,b,C)','!C&&!j||a||flowVideo||promptOver||l(e.id,b,C)');
    once('n.jsx("button",{type:"button",disabled:!a&&(promptOver||!F.trim()&&!j)',
        `flowVideo||a&&b==="video"?videoQueueControl(flowVideo,c,N):n.jsx("button",{type:"button",disabled:!a&&(promptOver||!F.trim()&&!j)`);
    once('n.jsx(we,{type:"primary",className:"!h-9 min-w-0 flex-1 !cursor-pointer !rounded-lg",danger:t,',
        'flowVideo||t&&v==="video"?videoQueueControl(flowVideo,l,h):n.jsx(we,{type:"primary",className:"!h-9 min-w-0 flex-1 !cursor-pointer !rounded-lg",danger:t,');
    once('if(e.node.metadata?.status==="loading")return n.jsx(Lb,{theme:e.theme,node:e.node});',
        `if(e.node.type===R.Video && e.node.metadata?.generationStage==="paused")
            return n.jsx(_b,{node:e.node,theme:e.theme,onRetry:e.onRetry,scale:e.scale});
        if(e.node.metadata?.status==="loading"){
            if(e.node.type===R.Video && window.matchMedia("(min-width: 768px)").matches)
                return n.jsx(videoStateView,{theme:e.theme,node:e.node,scale:e.scale});
            return n.jsx(Lb,{theme:e.theme,node:e.node});
        }`);
    once('const percent = stage === "submitted" || stage === "running" ? node?.metadata?.generationProgress : undefined;',
        `const {percent}=displayProgress(stage,node?.metadata?.generationProgress);`);
    once('if (stage === "saving")','if (stage === "saving" || node?.metadata?.generationProgress===100)');
    once('function _b({node:e,theme:t,onRetry:a})','function _b({node:e,theme:t,onRetry:a,scale=1})');
    once('const{t:s}=ye(),r=e.metadata?.errorDetails||"",l=c=>',`const{t:s}=ye();
if(checking){
   const paused=e.metadata?.generationStage==="paused";
   const factor=Math.max(1,Math.min(1.8,1/scale));
   return n.jsxs("div",{role:"status",className:"flex flex-col gap-3 items-center text-center text-sm",style:{color:t.node.text,transform:"scale("+factor+")",width:""+(94/factor)+"%",margin:"auto"},children:[
     n.jsx("span",{children:!canCheck?flowText("missing",en):paused?flowText("paused",en):
        (en?"Could not load the original task.":"暂时无法读取原任务。")}),
     paused&&n.jsx("span",{className:"text-xs",style:{color:t.node.muted},children:en?"The task continues in the background.":"后台仍会继续处理"}),
     canCheck&&n.jsx("button",{type:"button",className:"inline-flex h-8 items-center rounded-full border px-3 text-xs",
       style:{background:t.toolbar.panel,borderColor:t.toolbar.border,color:t.node.text},onMouseDown:c=>c.stopPropagation(),
       onClick:c=>{c.stopPropagation();a?.(e)},children:paused?flowText("resume",en):(en?"Reload task":"重新读取")})
   ]});
}
const r=e.metadata?.errorDetails||"",l=c=>`);
    once('children:checking?(en?"Status unconfirmed":"状态待确认"):s("canvas.node.failed")','children:s("canvas.node.failed")');
    section('checking&&!canCheck?n.jsx("span",{className:"text-xs"', 'n.jsxs("button",{type:"button",className:"inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-xs font-medium transition hover:scale-[1.02]"','');
    once('checking?(en?"Check status":"查询状态"):s("canvas.node.regenerate")','s("canvas.node.regenerate")');
    once('meta.generationStage === "uncertain" || meta.generationStage === "interrupted" ||',
        'meta.generationStage === "paused" || meta.generationStage === "uncertain" || meta.generationStage === "interrupted" ||');
    once('onVideoRequest:id=>pendingVideoRequest(o,id),onJobUpdated:m=>{if(m.kind==="video"&&m.id)pendingVideoRequest(o,null);Ja.current===d&&K(',
        `onVideoRequest:id=>pendingVideoRequest(o,id),
        onRecovering:()=>{if(!p.aborted&&Ja.current===d)K(nodes=>nodes.map(node=>node.id===o?{...node,metadata:{...node.metadata,generationStage:"uncertain"}}:node))},
        onJobUpdated:m=>{
          if(p.aborted||Ja.current!==d)return;
          if(m.kind==="video"&&m.id){
            pendingVideoRequest(o,null);
            const active=Nn.current.get(o);
            if(active)active.lastStage=m.status;
          }
          K(`);
    once('Ds=i.useCallback(o=>{t.confirm({title:a("canvas.projectPage.stopTitle")',`Ds=i.useCallback(async o=>{
        const node=Pe.current.find(n=>n.id===o);
        const active=Nn.current.get(o);
        if(node?.type===R.Video){
            if(!active || active.checkingQueue || node.metadata?.generationStage!=="queued" ||
               (active.lastStage && active.lastStage!=="queued") || !node.metadata?.studioJobId)return;
            active.checkingQueue=true;
            const id=node.metadata.studioJobId, signal=active.controller.signal;
            try {
                const res=await studioFetch("/jobs/"+encodeURIComponent(id),{signal:AbortSignal.any([signal,AbortSignal.timeout(8000)])});
                if(!res.ok)return;
                const reply=await res.json(), job=reply?.data;
                if(!reply.success || job?.id!==id || job.kind!=="video" || signal.aborted ||
                    Nn.current.get(o)!==active || (active.lastStage && active.lastStage!=="queued")) return;
                if(job.status!=="queued"){
                    if(["running","submitted","uncertain"].includes(job.status))Tt(o,signal).onJobUpdated(job);
                    return;
                }
            } catch(error) {
                if(!signal.aborted && !isTransient(error))console.warn("Queue status could not be read");
                return;
            } finally { active.checkingQueue=false; }
            active.controller.abort();
            Nn.current.delete(o);
            se(cur=>cur===active.runningNodeId?null:cur);
            K(nodes=>nodes.map(n=>n.id===o&&n.metadata?.status===dt?{...n,metadata:{
                ...n.metadata,status:fc,generationStage:"paused",generationProgress:undefined,errorDetails:undefined
            }}:n));
            return;
        }
        t.confirm({title:a("canvas.projectPage.stopTitle")`);
    once('onOk:()=>Ti(o)})},[t,Ti,a]);','onOk:()=>Ti(o)})},[t,Ti,a,Tt]);');
    once('const m=o.metadata?.videoTaskId;if(!m||o.metadata?.content||Nn.current.has(o.id)||zs.current.has(o.id))return;',
        `let m=o.metadata?.videoTaskId;
        const receipt=!m&&pendingVideoRequest(o.id);
        if((!m&&!receipt)||o.metadata?.content||Nn.current.has(o.id)||zs.current.has(o.id))return;`);
    once('if(o.metadata?.videoTaskProvider!=="studio"&&!C(k,k.model))','if(!receipt&&o.metadata?.videoTaskProvider!=="studio"&&!C(k,k.model))');
    once('const $=await _r(await Lr(k,{id:m,provider:o.metadata?.videoTaskProvider||"openai",model:k.model},Tt(o.id,f.signal)));',
        `const opts=Tt(o.id,f.signal);
        if(receipt){
            opts.onRecovering();
            const job=await recoverStudioVideo(receipt,opts);
            f.signal.throwIfAborted();
            if(Ja.current!==d || pendingVideoRequest(o.id)!==receipt)return;
            m=job.id;
            opts.onJobUpdated(job);
        }
        const $=await _r(await Lr(k,{id:m,provider:receipt?"studio":o.metadata?.videoTaskProvider||"openai",model:k.model},opts));`);
    once('K(resolvedVideoNotes(m)),ne(o.connections)','K(restoreActiveVideos(resolvedVideoNotes(m))),ne(o.connections)');
    once('Pe.current.filter(xl).forEach(o=>{Ho(o,!0)})','Pe.current.filter(o=>xl(o)||recoverableVideo(o)).forEach(o=>{Ho(studioResumeNode(o),!0)})');
    for(const node of ['o','f']){
        once(`const prior=studioResumeNode(${node});
    if(prior.type===R.Video && !prior.metadata?.videoTaskId && pendingVideoRequest(prior.id)){
        await lookupCanvasVideo(prior,Ho,e);
        return;
    }
    if(prior.type===R.Video&&prior.metadata?.videoTaskId) await Ho(prior);`,
        `const prior=studioResumeNode(${node});
    if(recoverableVideo(prior)) await Ho(prior);`);
    }
    once('K(G=>G.map(A=>A.id===o.id?{...A,metadata:{...A.metadata,status:dt,errorDetails:void 0}}:A)),f=Lt(o.id,o.id,o.id);',
        'K(G=>closeVideoAlerts(G,o.id).map(A=>A.id===o.id?{...A,metadata:{...A.metadata,status:dt,errorDetails:void 0,generationStage:"uncertain"}}:A)),f=Lt(o.id,o.id,o.id);');
    once('K(_t=>We?_t.map(yt=>yt.id===o?{...yt,...ct}:yt):[..._t.map(yt=>yt.id===o&&!preserveVideoSource','K(_t=>We?closeVideoAlerts(_t,o).map(yt=>yt.id===o?{...yt,...ct}:yt):[..._t.map(yt=>yt.id===o&&!preserveVideoSource');
    return imports('flowText, displayProgress, isTransient')+`import { recoverStudioVideo } from "./studio-jobs-Ckt0xKbN.js";\n`;
};
