import{a as R,G as ns,I as rs,d as C,H as recentVisibilityStorage,r,j as s,P as Ie,F as ls,J as os}from"./use-theme-store-BrDbkktA.js";import{ad as cs,ag as ds,ah as Oe,ai as us,aj as hs,ae as ps,ak as ms,A as xs,b as F,al as me,F as js,am as gs,an as fs,ao as ys,ap as bs,aq as vs,ar as ks,as as ws,S as De,at as Ns,au as Cs,M as U,av as xe,X as Ss}from"./app-Bs7xdifU.js";import{u as Ms}from"./useInfiniteQuery-SXZyEofi.js";import{p as Ps,m as As,c as zs,d as $,k as je,e as Fe,s as $e,L as Es,l as z,i as Ls,b as W,f as Te,g as Is,u as Ds,r as Fs,h as $s,j as Ts}from"./studio-library-DT7GdiwD.js";import{i as T,g as fe,d as recentStorageName}from"./index-BYAO22kP.js";import{C as Rs}from"./copy-g9ekyqel.js";import{C as _s}from"./chevron-right-B1nlHhrH.js";import{U as Bs}from"./useBaseQuery-ChpFX_Op.js";import"./useQuery-DQd7GEXT.js";import"./studio-jobs-Ckt0xKbN.js";import"./image-utils-DxHEnFTu.js";const qe={name:"arrow-down-to-line",size:24,node:[["path",{d:"M12 17V3",key:"1cwfxf"}],["path",{d:"m6 11 6 6 6-6",key:"12ii2o"}],["path",{d:"M19 21H5",key:"150jfl"}]]};qe.node;const Re=R(qe);const Ke={name:"clock-3",size:24,node:[["circle",{cx:"12",cy:"12",r:"10",key:"1mglay"}],["path",{d:"M12 6v6h4",key:"135r8i"}]]};Ke.node;const Os=R(Ke);const He={name:"folder-input",size:24,node:[["path",{d:"M2 9V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H20a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-1",key:"fm4g5t"}],["path",{d:"M2 13h10",key:"pgb2dq"}],["path",{d:"m9 16 3-3-3-3",key:"6m91ic"}]]};He.node;const qs=R(He);const Qe={name:"grid-3x3",size:24,node:[["rect",{width:"18",height:"18",x:"3",y:"3",rx:"2",key:"afitv7"}],["path",{d:"M3 9h18",key:"1pudct"}],["path",{d:"M3 15h18",key:"5xshup"}],["path",{d:"M9 3v18",key:"fh3hqa"}],["path",{d:"M15 3v18",key:"14nvp0"}]],aliases:["grid","grid-3-x-3"]};Qe.node;const Ks=R(Qe);const Ue={name:"library",size:24,node:[["path",{d:"m16 6 4 14",key:"ji33uf"}],["path",{d:"M12 6v14",key:"1n7gus"}],["path",{d:"M8 8v12",key:"1gg7y9"}],["path",{d:"M4 4v16",key:"6qkkli"}]]};Ue.node;const ge=R(Ue);async function Hs(i,o){const l=[],u=[];await Promise.all(i.map(async f=>{if(f.kind!=="image"&&f.kind!=="video")return;const v=f.data.storageKey;if(!v)return;const h=f.kind==="image"?await cs(v):await ns(v);if(!h)return;const E=`files/${Us(v)}.${Ws(h.type,f.kind)}`;l.push({storageKey:v,path:E,mimeType:h.type||f.data.mimeType,bytes:h.size}),u.push({name:E,data:h})}));const d={app:"infinite-canvas",version:1,exportedAt:new Date().toISOString(),assets:i,files:l},b=await ds([{name:"assets.json",data:JSON.stringify(d,null,2)},...u]);Oe.saveAs(b,o)}async function Qs(i){const o=await us(i),l=o.get("assets.json");if(!l)throw new Error("missing assets.json");const u=JSON.parse(await l.text());return await Promise.all(u.files.map(async d=>{const b=o.get(d.path);if(!b)return;const f=b.type?b:b.slice(0,b.size,d.mimeType);await(d.storageKey.startsWith("image:")?hs(d.storageKey,f):rs(d.storageKey,f))})),u.assets}function Us(i){return i.replace(/[\\/:*?"<>|]/g,"_")}function Ws(i,o){return i.includes("png")?"png":i.includes("jpeg")?"jpg":i.includes("webp")?"webp":i.includes("gif")?"gif":i.includes("mp4")?"mp4":i.includes("webm")?"webm":o==="image"?"png":"bin"}const Gs=["all","image","video","text"],Js=i=>new Date(i).toLocaleDateString("zh-CN",{month:"short",day:"numeric"}),_e=()=>matchMedia("(max-width: 760px)").matches,Xs=i=>{const o=matchMedia("(max-width: 760px)");return o.addEventListener("change",i),()=>o.removeEventListener("change",i)},G=i=>window.parent.postMessage({...i,userId:fe().user_id},location.origin);function Be(i,o){return Ms({queryKey:["library-recent",fe().user_id,"canvas",i],enabled:o,initialPageParam:1,queryFn:({pageParam:l,signal:u})=>Ts(i,l,u),getNextPageParam:l=>l.next})}function Vs({a:i}){const{url:o,error:l}=Ds(i,!0);return i.kind==="text"?s.jsx("blockquote",{className:"sl-preview-text",children:i.data.content}):s.jsx("div",{className:"sl-preview-media",children:o?i.kind==="image"?s.jsx("img",{src:o,alt:i.title}):s.jsx("video",{"aria-label":i.title,src:o,controls:!0,playsInline:!0,preload:"auto"}):s.jsx("span",{role:"status",children:l?"原文件不可用":"正在读取原文件…"})})}function ct(){const i=ps(),o=ms(),{message:l,modal:assetModal}=xs.useApp(),u=F(e=>e.assets),d=C(e=>e.projects),b=F(e=>e.hydrated),f=C(e=>e.hydrated),v=b&&f,[h,E]=r.useState("recent"),[M,_]=r.useState(""),[p,B]=r.useState("all"),[J,k]=r.useState(""),[L,We]=r.useState(!1),[P,I]=r.useState(null),[X,ye]=r.useState(""),[w,V]=r.useState(null),[Y,be]=r.useState(""),[Z,ve]=r.useState(""),[Ge,ee]=r.useState(!1),[m,ke]=r.useState(!1),[Je,se]=r.useState(!1),te=r.useRef(null),N=r.useRef(!1),ae=r.useRef(null),we=r.useRef(null),Ne=r.useRef(null),ie=r.useSyncExternalStore(Xs,_e),[recentVisibility,setRecentVisibility]=r.useState(null),[visibilityError,setVisibilityError]=r.useState(false),[showHidden,setShowHidden]=r.useState(false),[assetMenu,setAssetMenu]=r.useState(null);
    r.useEffect(()=>{
        let active=true;
        const refreshVisibility=async()=>{
            try{const prefs=await readRecentAssetVisibility(recentVisibilityStorage);if(active&&!N.current){setRecentVisibility(prefs);setVisibilityError(false)}}
            catch{if(active)setVisibilityError(true)}
        };
        void refreshVisibility();
        const e=t=>{if(!(t.origin!==location.origin||t.source!==window.parent)){if(t.data?.type==="studio-library-park"){document.querySelectorAll("video").forEach(n=>n.pause()),_e()&&k("");return}t.data?.type!=="studio-library-refresh"||N.current||(i.invalidateQueries({queryKey:["library-recent"]}),Promise.all([C.persist.rehydrate(),F.persist.rehydrate()]),void refreshVisibility())}};return window.addEventListener("message",e),()=>{active=false;window.removeEventListener("message",e)}},[i]);const x=h==="recent",A=h==="shared",showVideoReminder=x&&(p==="all"||p==="video"),j=d.find(e=>e.id===h),O=x?"最近生成":A?"个人共享素材":j?.title||"画布素材",ne=Be("image",x&&(p==="all"||p==="image")),re=Be("video",x&&(p==="all"||p==="video")),D=[...p==="all"||p==="image"?[ne]:[],...p==="all"||p==="video"?[re]:[]],le=r.useMemo(()=>x?[...new Map([...ne.data?.pages||[],...re.data?.pages||[]].flatMap(e=>e.entries).map(e=>[e.id,e])).values()].sort((e,t)=>t.createdAt.localeCompare(e.createdAt)):A?u:Ps(j),[x,A,u,j,ne.data,re.data]),q=le.filter(e=>(!x||recentVisibility&&recentAssetIsVisible(e.id,showHidden,recentVisibility))&&(p==="all"||p===e.kind)&&As(e,M)),a=q.find(e=>e.id===J),menuEntry=assetMenu?.scope===h?q.find(e=>e.id===assetMenu.id):void 0,isStored=entry=>A||!!j?.assets?.some(asset=>asset.id===entry.id),Ce=a&&isStored(a),S=r.useMemo(()=>{if(!a)return[];const e=(j?[j]:d).flatMap(n=>{const c=zs(a,n);return c?[{project:n,node:c}]:[]}),t=e.find(({project:n,node:c})=>n.id===a.metadata?.projectId&&c.id===a.metadata?.nodeId);return t?[t]:e},[a,j,d]),oe=a&&u.some(e=>$(e)===$(a)),Se=!v||x&&(!recentVisibility&&!visibilityError||D.some(e=>e.isPending)),ce=x&&D.find(e=>e.isError),Xe=e=>{N.current||e===h||(E(e),_(""),B("all"),k(""),setShowHidden(false),setAssetMenu(null))},de=()=>{N.current||(k(""),requestAnimationFrame(()=>Ne.current?.focus({preventScroll:!0})))},y=async e=>{if(!N.current){N.current=!0,ke(!0),T()&&G({type:"studio-library-busy",busy:!0});try{await e()}catch(t){l.error(t instanceof Error?t.message:"操作未完成。")}finally{N.current=!1,ke(!1),T()&&G({type:"studio-library-busy",busy:!1})}}},ue=e=>e.result?i.fetchQuery(Fs(e)):$s(e),Me=async e=>{if(!e.result)return e;const t=u.find(c=>$(c)===$(e));if(t)return t;const n=await Te(await ue(e),e.title);return{...n,source:e.source,metadata:{...n.metadata,...e.metadata,libraryKey:$(e)}}},K=(e,t)=>{T()?G({type:"studio-library-open-project",projectId:e,nodeId:t}):o(`/canvas/${encodeURIComponent(e)}${t?`?focus=${encodeURIComponent(t)}`:""}`)},Pe=()=>{N.current||(S.length===1?K(S[0].project.id,S[0].node.id):S.length>1?se(!0):l.info(j?"这份素材还没有放在这张画布上。":"这份素材还没有对应的画布节点。"))},Ae=e=>{N.current||K(e,S.find(t=>t.project.id===e)?.node.id)},Ve=()=>a&&void y(async()=>{let e=P||"",t="";await z(async()=>{const n=await Me(a);e||(e=C.getState().createProject(X.trim())),t=await Ls(n,e)}),I(null),l.success("已加入画布"),T()&&G({type:"studio-library-busy",busy:!1}),K(e,t)}),saveShared=(entry)=>y(async()=>{const material=await Me(entry);await z(()=>W(material),"shared");l.success(studioAssetScopeLabels.savedShared)}),
    Ye=()=>a&&void saveShared(a),
    changeVisibility=(entry,action)=>y(async()=>{
        const prefs=await changeRecentAssetVisibility(recentVisibilityStorage,recentStorageName("recent-asset-visibility"),entry.id,action);
        setRecentVisibility(prefs);
        k(current=>current===entry.id?"":current);
        l.success(action==="hide"?"已隐藏":action==="restore"?"已恢复显示":"已从最近生成删除");
    }),
    recentActions=(entry)=>[
        {key:"save-shared",icon:s.jsx(AssetFolderPlus,{size:15,"aria-hidden":true}),label:u.some(asset=>$(asset)===$(entry))?"已在个人共享素材":studioAssetScopeLabels.shared,disabled:m||u.some(asset=>$(asset)===$(entry)),onClick:()=>{void saveShared(entry)}},
        {key:"visibility",icon:s.jsx(showHidden?AssetEye:AssetEyeOff,{size:15,"aria-hidden":true}),label:showHidden?"恢复显示":"隐藏",disabled:m,onClick:()=>{void changeVisibility(entry,showHidden?"restore":"hide")}},
        {type:"divider"},{key:"delete",icon:s.jsx(AssetTrash,{size:15,"aria-hidden":true}),label:"删除",danger:true,disabled:m,onClick:()=>assetModal.confirm({
            title:"从最近生成删除？",content:"只移除本浏览器中的这条记录，不删除画布节点、已保存的素材或服务器任务。删除后不能从隐藏列表恢复。",
            okText:"删除",cancelText:"取消",okButtonProps:{danger:true},onOk:()=>changeVisibility(entry,"delete"),
        })},
    ],copyOrDownload=entry=>y(async()=>{
        if(entry.kind==="text"){await navigator.clipboard.writeText(entry.data.content);l.success("文本已复制");return}
        const file=await ue(entry);
        Oe.saveAs(file,`${entry.title}.${file.type.split("/")[1]?.split(";")[0]||"bin"}`);
    }),
    openAddToCanvas=entry=>{k(entry.id);ye("");I(j?.id||d[0]?.id||"")},
    savedActions=entry=>{
        const alreadyShared=u.some(asset=>$(asset)===$(entry)),
            icons={preview:AssetEye,copy:Rs,download:Re,"add-to-canvas":Ie,"save-shared":AssetFolderPlus,edit:ys,remove:AssetTrash},
            actions={preview:()=>k(entry.id),copy:()=>copyOrDownload(entry),download:()=>copyOrDownload(entry),
                "add-to-canvas":()=>openAddToCanvas(entry),"save-shared":()=>saveShared(entry),
                edit:()=>{k(entry.id);ze(entry)},remove:()=>{k(entry.id);ee(!0)}};
        return savedAssetMenuActions(entry.kind,A,isStored(entry)).flatMap(({key,label})=>{
            const shared=key==="save-shared"&&alreadyShared;
            const item={key,label:shared?"已在个人共享素材":label,icon:s.jsx(icons[key],{size:15,"aria-hidden":true}),
                disabled:m||shared,danger:key==="remove",onClick:actions[key]};
            return key==="remove"?[{type:"divider"},item]:[item];
        });
    },Ze=()=>a&&void y(async()=>{const e=await ue(a);await new Promise((t,n)=>{const c=new MessageChannel;c.port1.onmessage=Q=>{c.port1.close(),Q.data?.ok?t():n(new Error(Q.data?.error||"参考图未加入。"))},window.parent.postMessage({type:"studio-library-reference",userId:fe().user_id,file:e,name:a.title},location.origin,[c.port2])})}),g=j?.id,H=g?"project":"shared",es=e=>{y(async()=>{await z(async()=>{for(const t of e)W(await Te(t,t.name),g)},H),g||he("shared"),l.success(`已添加 ${e.length} 个素材`)})},he=e=>{E(e),k(""),_(""),B("all")},ze=e=>{const t=e||{...Is(""),kind:"text",data:{content:""}};V(t),be(t.title),ve(t.kind==="text"?t.data.content:"")},ss=()=>w&&void y(async()=>{const e={...w,title:Y.trim(),updatedAt:new Date().toISOString(),...w.kind==="text"?{kind:"text",data:{content:Z.trim()}}:{}};await z(async()=>{if(Ce&&a?.id===e.id)if(g){const t=C.getState().openProject(g);t&&C.getState().updateProject(g,{assets:t.assets?.map(n=>n.id===e.id?e:n)})}else F.getState().updateAsset(e.id,e);else W(e,g)},H),V(null),x&&he("shared")}),ts=()=>a&&void y(async()=>{await z(async()=>{if(g){const e=C.getState().openProject(g);e&&C.getState().updateProject(g,{assets:e.assets?.filter(t=>t.id!==a.id)})}else F.getState().removeAsset(a.id)},H),ee(!1),k(""),l.success("已移除素材")}),as=[...j?[{key:"open",label:"打开画布",icon:s.jsx(me,{size:15}),onClick:()=>Ae(j.id)}]:[],{key:"text",label:"新建文本",icon:s.jsx(js,{size:15}),onClick:()=>ze()},{key:"import",label:"导入素材包",icon:s.jsx(qs,{size:15}),onClick:()=>we.current?.click()},...x?[]:[{key:"export",label:"导出当前素材库",disabled:!le.length,icon:s.jsx(Re,{size:15}),onClick:()=>{y(()=>Hs(le,`${O}.zip`))}}]],pe=(e,t,n,c)=>s.jsxs("button",{type:"button",className:"sl-location","aria-pressed":h===e,onClick:()=>Xe(e),onDoubleClick:e==="recent"||e==="shared"?void 0:()=>Ae(e),title:e==="recent"||e==="shared"?t:`${t} · 双击打开画布`,children:[s.jsx(n,{}),s.jsx("span",{children:t}),c!==void 0&&s.jsx("small",{children:c})]},e),Ee=s.jsxs("div",{className:"sl-inspector-head",children:[s.jsx("span",{children:"素材详情"}),s.jsx("button",{className:"sl-icon",title:"关闭详情","aria-label":"关闭详情",onClick:de,children:s.jsx(Ss,{})})]}),Le=a&&s.jsxs(s.Fragment,{children:[!ie&&Ee,s.jsx(Vs,{a},a.id),s.jsxs("div",{className:"sl-info",children:[s.jsx("small",{children:je[a.kind]}),s.jsx("h2",{children:a.title}),s.jsxs("button",{className:"sl-primary",disabled:m,onClick:()=>openAddToCanvas(a),children:[s.jsx(Ie,{}),"加入画布"]}),a.kind==="image"&&T()&&s.jsxs("button",{className:"sl-secondary",disabled:m,onClick:Ze,children:[s.jsx(gs,{}),"用作工作台参考"]}),!A&&s.jsxs("button",{className:"sl-secondary",disabled:m||oe,onClick:Ye,children:[oe?s.jsx(fs,{}):s.jsx(ge,{}),oe?"已在个人共享素材":"存入个人共享素材"]}),s.jsxs("dl",{children:[s.jsx("dt",{children:"来源"}),s.jsx("dd",{children:a.source||O}),s.jsx("dt",{children:"日期"}),s.jsx("dd",{children:new Date(a.createdAt).toLocaleDateString("zh-CN")}),a.kind==="video"&&a.result&&s.jsxs(s.Fragment,{children:[s.jsx("dt",{children:"备份提醒"}),s.jsx("dd",{children:studioVideoBackupReminder})]}),!!a.metadata?.model&&s.jsxs(s.Fragment,{children:[s.jsx("dt",{children:"模型"}),s.jsx("dd",{children:String(a.metadata.model)})]}),a.kind!=="text"&&!!a.data.width&&s.jsxs(s.Fragment,{children:[s.jsx("dt",{children:"尺寸"}),s.jsxs("dd",{children:[a.data.width," × ",a.data.height]})]}),!!Fe(a.metadata?.durationMs)&&s.jsxs(s.Fragment,{children:[s.jsx("dt",{children:"时长"}),s.jsx("dd",{children:Fe(a.metadata?.durationMs)})]})]}),!!a.metadata?.prompt&&s.jsxs("div",{className:"sl-prompt",children:[s.jsx("small",{children:"生成提示词"}),s.jsx("p",{children:String(a.metadata.prompt)})]}),(a.note||a.tags.length>0)&&s.jsx("p",{className:"sl-prompt",children:[a.note,...a.tags].filter(Boolean).join(" · ")}),S.length>0&&s.jsxs("button",{className:"sl-link",disabled:m,onClick:Pe,children:["在画布中定位",s.jsx(me,{})]}),$e(a)&&s.jsxs("button",{className:"sl-link",disabled:m,onClick:()=>{y(()=>os($e(a)))},children:["查看原会话",s.jsx(me,{})]}),s.jsxs("div",{className:"sl-item-tools",children:[a.kind==="text"?s.jsx("button",{className:"sl-icon",title:"复制文本","aria-label":"复制文本",onClick:()=>{void copyOrDownload(a)},children:s.jsx(Rs,{})}):s.jsx("button",{className:"sl-icon",title:"下载原文件","aria-label":"下载原文件",onClick:()=>{void copyOrDownload(a)},children:s.jsx(Re,{})}),Ce&&s.jsxs(s.Fragment,{children:[s.jsx("button",{className:"sl-icon",title:"编辑素材","aria-label":"编辑素材",onClick:()=>ze(a),children:s.jsx(ys,{})}),s.jsx("button",{className:"sl-icon",title:"移除素材","aria-label":"移除素材",onClick:()=>ee(!0),children:s.jsx(bs,{})})]})]})]})]});return s.jsxs("main",{className:`sl-shell${a&&!ie?" has-detail":""}`,"aria-label":"资产库",onClickCapture:e=>{const t=te.current;if(te.current=null,!t||e.detail!==2||t.scope!==h||t.id!==J)return;const{left:n,top:c,right:Q,bottom:is}=t.bounds;e.clientX<n||e.clientX>Q||e.clientY<c||e.clientY>is||(e.preventDefault(),e.stopPropagation(),Pe())},children:[s.jsxs("aside",{className:"sl-sidebar",children:[s.jsxs("div",{className:"sl-brand",children:[s.jsx(ge,{}),s.jsx("strong",{children:"资产库"})]}),s.jsxs("nav",{"aria-label":"素材位置",children:[s.jsxs("div",{className:"sl-main-locations",children:[pe("recent","最近生成",Os),pe("shared","个人共享素材",ge,u.length)]}),s.jsx("div",{className:"sl-project-label",children:"我的画布"}),s.jsxs("div",{className:"sl-project-list",children:[d.map(e=>pe(e.id,e.title,xe)),!d.length&&s.jsx("span",{className:"sl-no-projects",children:"暂无画布"})]})]}),s.jsxs("div",{className:"sl-storage",children:[s.jsx(vs,{}),"本机素材空间"]})]}),s.jsxs("section",{className:"sl-main",children:[s.jsxs("header",{className:showVideoReminder?"sl-heading has-retention-hint":"sl-heading",children:[s.jsxs("div",{children:[s.jsxs("div",{className:"sl-path",children:["资产库",s.jsx(_s,{}),j?"画布素材":"个人空间"]}),s.jsx("h1",{children:O}),showVideoReminder&&s.jsxs("p",{className:"sl-retention-hint",children:[s.jsx(Os,{"aria-hidden":true}),s.jsx("span",{children:"生成视频："+studioVideoBackupReminder})]}),A&&s.jsx("div",{className:"sl-path",children:studioAssetScopeLabels.sharedScope})]}),s.jsxs("div",{className:"sl-head-actions",children:[s.jsxs("button",{disabled:m||!v,className:"sl-primary",onClick:()=>ae.current?.click(),title:`上传到${g?O:"个人共享素材"}`,children:[s.jsx(Bs,{}),"上传素材"]}),s.jsx(ks,{trigger:["click"],menu:{items:as},children:s.jsx("button",{disabled:m||!v,className:"sl-icon","aria-label":"更多素材操作",title:"更多素材操作",children:s.jsx(ws,{})})})]})]}),s.jsxs("div",{className:"sl-tools",children:[s.jsx("div",{className:"sl-filters",role:"group","aria-label":"素材类型",children:Gs.map(e=>s.jsx("button",{"aria-pressed":p===e,onClick:()=>{B(e),k("")},children:e==="all"?"全部":je[e]},e))}),s.jsxs("label",{className:"sl-search",children:[s.jsx(De,{}),s.jsx("input",{"aria-label":"搜索素材",placeholder:"搜索素材",value:M,onChange:e=>{_(e.target.value),k("")}})]}),s.jsx("button",{className:"sl-icon sl-density",onClick:()=>We(!L),title:L?"放大缩略图":"缩小缩略图","aria-label":L?"放大缩略图":"缩小缩略图",children:L?s.jsx(Ns,{}):s.jsx(Ks,{})})]}),s.jsxs("div",{className:"sl-results",children:[s.jsxs("div",{className:"sl-section-head",children:[s.jsx("span",{children:M?"搜索结果":x?(showHidden?"已隐藏的作品":"画布生成作品"):"素材"}),s.jsx("span",{children:q.length}),x&&recentVisibility&&s.jsx("button",{type:"button",className:"sl-link",disabled:m,onClick:()=>{setShowHidden(current=>!current);setAssetMenu(null);k("")},children:showHidden?"返回最近生成":"查看已隐藏"})]}),x&&visibilityError&&s.jsx("div",{className:"sl-notice",role:"alert",children:"无法读取本机的隐藏与删除设置。"}),ce&&s.jsxs("div",{className:"sl-notice",role:"alert",children:[ce.error?.message||"生成记录加载失败。"," ",s.jsx("button",{onClick:()=>{ce.refetch()},children:"重试"})]}),q.length?s.jsx("div",{className:`sl-grid${L?" is-dense":""}`,children:q.map(e=>s.jsxs("button",{className:"sl-card",onContextMenu:event=>{
        event.preventDefault();
        if(!N.current){
            const rect=event.currentTarget.getBoundingClientRect(),fromKeyboard=!event.clientX&&!event.clientY;
            Ne.current=event.currentTarget;
            setAssetMenu({scope:h,id:e.id,x:fromKeyboard?rect.left+12:event.clientX,y:fromKeyboard?rect.top+12:event.clientY});
        }
    },"aria-label":`预览：${e.title}`,"aria-pressed":J===e.id,onClick:t=>{Ne.current=t.currentTarget,t.detail===1&&(te.current={id:e.id,scope:h,bounds:t.currentTarget.getBoundingClientRect()}),k(e.id)},children:[s.jsx(Es,{asset:e}),s.jsx("span",{className:"sl-card-title",children:e.title}),s.jsxs("span",{className:"sl-card-meta",children:[je[e.kind],s.jsx("i",{})," ",Js(e.createdAt)]})]},e.id))}):s.jsxs("div",{className:"sl-empty",children:[M?s.jsx(De,{}):s.jsx(ls,{}),s.jsx("strong",{children:Se?"正在读取素材…":M||p!=="all"?"没有匹配的素材":x?(showHidden?"没有已隐藏的作品":"还没有画布生成作品"):A?"个人共享素材为空":"这张画布还没有素材"}),!Se&&(M||p!=="all"?s.jsx("button",{onClick:()=>{_(""),B("all")},children:"清除筛选"}):!x&&s.jsx("button",{onClick:()=>ae.current?.click(),children:"上传素材"}))]}),x&&D.some(e=>e.hasNextPage)&&s.jsx("button",{className:"sl-more",disabled:D.some(e=>e.isFetching),onClick:()=>D.forEach(e=>{e.hasNextPage&&e.fetchNextPage()}),children:"加载更多"})]})]}),ie?s.jsx(Cs,{open:!!a&&P===null&&!w&&!Ge,title:Ee,className:"sl-drawer",placement:"bottom",size:"80dvh",closable:!1,onClose:de,styles:{body:{padding:0},header:{padding:"4px 12px"}},destroyOnHidden:!0,children:s.jsx("div",{className:"sl-detail sl-mobile-detail",children:Le})}):a&&s.jsx("aside",{className:"sl-detail","aria-label":"素材详情",onKeyDown:e=>{e.key==="Escape"&&de()},children:Le}),menuEntry&&s.jsx(ks,{
        trigger:["click"],open:true,autoFocus:true,placement:"bottomLeft",rootClassName:"sl-asset-menu",
        onOpenChange:open=>{if(!open)setAssetMenu(current=>current===assetMenu?null:current)},
        menu:{items:x?recentActions(menuEntry):savedActions(menuEntry),onClick:()=>setAssetMenu(null)},
        children:s.jsx("span",{"aria-hidden":true,style:{position:"fixed",left:assetMenu.x,top:assetMenu.y,width:1,height:1,pointerEvents:"none"}}),
    },`${h}-${menuEntry.id}-${assetMenu.x}-${assetMenu.y}`),
    s.jsx("input",{hidden:!0,type:"file",accept:"image/*,video/*",multiple:!0,ref:ae,onChange:e=>{const t=[...e.target.files||[]];e.target.value="",t.length&&es(t)}}),s.jsx("input",{hidden:!0,type:"file",accept:".zip",ref:we,onChange:e=>{const t=e.target.files?.[0];e.target.value="",t&&y(async()=>{const n=await Qs(t);await z(async()=>{n.forEach(c=>W(c,g))},H),he(g||"shared")})}}),s.jsx(U,{title:"选择要定位的画布",open:Je,footer:null,onCancel:()=>se(!1),width:390,children:s.jsx("div",{className:"sl-targets",children:S.map(({project:e,node:t})=>s.jsxs("button",{className:"sl-link",onClick:()=>{se(!1),K(e.id,t.id)},children:[s.jsx(xe,{size:15}),e.title]},e.id))})}),s.jsxs(U,{title:"加入画布",open:P!==null,okText:"加入并查看",cancelText:"取消",onCancel:()=>!m&&I(null),onOk:Ve,confirmLoading:m,okButtonProps:{disabled:!P&&!X.trim()},width:390,destroyOnHidden:!0,children:[s.jsxs("div",{className:"sl-targets",children:[d.map(e=>s.jsxs("label",{children:[s.jsx("input",{type:"radio",name:"asset-target",checked:P===e.id,onChange:()=>I(e.id)}),s.jsx(xe,{}),e.title]},e.id)),s.jsxs("label",{children:[s.jsx("input",{type:"radio",name:"asset-target",checked:P==="",onChange:()=>I("")}),s.jsx(Ie,{}),"新建画布"]})]}),P===""&&s.jsx("input",{className:"sl-input",autoFocus:!0,placeholder:"画布名称","aria-label":"画布名称",value:X,onChange:e=>ye(e.target.value)})]}),s.jsxs(U,{title:w&&w.id===a?.id?"编辑素材":"新建文本",open:!!w,okText:"保存",cancelText:"取消",onCancel:()=>!m&&V(null),onOk:ss,confirmLoading:m,okButtonProps:{disabled:!Y.trim()||w?.kind==="text"&&!Z.trim()},children:[s.jsx("input",{className:"sl-input","aria-label":"素材名称",placeholder:"素材名称",value:Y,onChange:e=>be(e.target.value)}),w?.kind==="text"&&s.jsx("textarea",{className:"sl-input",rows:5,"aria-label":"文本内容",placeholder:"文本内容",value:Z,onChange:e=>ve(e.target.value)})]}),s.jsx(U,{title:"从素材库移除？",open:Ge,okText:"移除",cancelText:"取消",okButtonProps:{danger:!0},onCancel:()=>!m&&ee(!1),onOk:ts,confirmLoading:m,children:a?.title})]})}export{ct as default};

const RECENT_VISIBILITY_KEY = "studio:recent-asset-visibility";
const studioAssetScopeLabels = {
    current: "存入本画布素材",
    shared: "存入个人共享素材",
    sharedTitle: "个人共享素材",
    sharedScope: "当前账号的所有画布 · 仅限本浏览器",
    savedCurrent: "已存入本画布素材",
    savedShared: "已存入个人共享素材",
};
async function readRecentAssetVisibility(storage) {
    return (await storage.getItem(RECENT_VISIBILITY_KEY)) ?? {};
}
function recentAssetIsVisible(id, showHidden, visibility) {
    return showHidden ? visibility[id] === "hidden" : visibility[id] === undefined;
}
async function changeRecentAssetVisibility(storage, lockName, id, action) {
    const update = async () => {
        const current = await readRecentAssetVisibility(storage);
        if (current[id] === "deleted")
            return current;
        const next = { ...current };
        if (action === "restore")
            delete next[id];
        else
            next[id] = action === "hide" ? "hidden" : "deleted";
        await storage.setItem(RECENT_VISIBILITY_KEY, next);
        return next;
    };
    return navigator.locks ? navigator.locks.request(lockName, update) : update();
}

const studioVideoBackupReminder = "建议 14 天内下载备份";
const AssetEye=R({name:"eye",size:24,node:[
  [
    "path",
    {
      d: "M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0",
      key: "1nclc0"
    }
  ],
  ["circle", { cx: "12", cy: "12", r: "3", key: "1v7zrd" }]
]});
const AssetEyeOff=R({name:"eye-off",size:24,node:[
  [
    "path",
    {
      d: "M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49",
      key: "ct8e1f"
    }
  ],
  ["path", { d: "M14.084 14.158a3 3 0 0 1-4.242-4.242", key: "151rxh" }],
  [
    "path",
    {
      d: "M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143",
      key: "13bj9a"
    }
  ],
  ["path", { d: "m2 2 20 20", key: "1ooewy" }]
]});
const AssetFolderPlus=R({name:"folder-plus",size:24,node:[
  ["path", { d: "M12 10v6", key: "1bos4e" }],
  ["path", { d: "M9 13h6", key: "1uhe8q" }],
  [
    "path",
    {
      d: "M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z",
      key: "1kt360"
    }
  ]
]});
const AssetTrash=R({name:"trash-2",size:24,node:[
  ["path", { d: "M10 11v6", key: "nco0om" }],
  ["path", { d: "M14 11v6", key: "outv1u" }],
  ["path", { d: "M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6", key: "miytrc" }],
  ["path", { d: "M3 6h18", key: "d0wm0j" }],
  ["path", { d: "M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2", key: "e791ji" }]
]});

function savedAssetMenuActions(kind, shared, stored) {
    return [
        { key: "preview", label: "预览素材" },
        kind === "text" ? { key: "copy", label: "复制文本" } : { key: "download", label: "下载原文件" },
        { key: "add-to-canvas", label: "加入画布" },
        ...(!shared ? [{ key: "save-shared", label: studioAssetScopeLabels.shared }] : []),
        ...(stored ? [{ key: "edit", label: "编辑素材" }, { key: "remove", label: "移除素材" }] : []),
    ];
}
