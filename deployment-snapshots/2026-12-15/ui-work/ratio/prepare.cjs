const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const assert = require('node:assert/strict');
const prior = path.join(__dirname,'../media-state/release');
const out = path.join(__dirname,'release');
const hash = s => crypto.createHash('sha256').update(s).digest('hex');
const old = require('../media-state/release/manifest.json').asset;
const oldNotice = fs.readdirSync(path.join(__dirname,'baseline')).find(x => x.startsWith('studio-processing-notice-'));
const html = fs.readFileSync(path.join(prior,'index.html'),'utf8');
const source = fs.readFileSync(path.join(prior,old),'utf8');
const notice = fs.readFileSync(path.join(__dirname,'notice.mjs'),'utf8');
assert.equal(hash(html),'e52269a5692d743b51da53151be1076cec19106ab00fc4838bb9fab8ef015654');
assert.ok(old.endsWith(hash(source)+'.js'));
assert.ok(oldNotice.endsWith(hash(fs.readFileSync(path.join(__dirname,'baseline',oldNotice)))+'.js'));
let code = require('../ratio-geometry/geometry.cjs')(source);
function once(from,to) {
    assert.equal(code.split(from).length,2,from);
    code = code.replace(from,()=>to);
}
once('const detail = (error instanceof Error ? error.message.trim()',`const detail = (error instanceof StudioJobUncertainError && error.originalError?.trim() || (error instanceof Error ? error.message.trim()` );
once('typeof error === "string" ? error.trim() : "") || options.fallback', 'typeof error === "string" ? error.trim() : "")) || options.fallback');
once(`const stage = terminal ? "failed" : failure.details.every(({ detail }) =>
        classifyStudioIssue(detail).level === "warning") ? "uncertain" : undefined;`,
`const stage = terminal ? "failed" : errors.some(error => error instanceof StudioJobUncertainError)
        ? "uncertain" : undefined;`);
once('n.jsx(ServerCanvasPlayer,{url:e.metadata.content,nodeId:e.id}', 'n.jsx(ServerCanvasPlayer,{url:e.metadata.content,nodeId:e.id,metadata:e.metadata}');
once('function ServerCanvasPlayer({url,nodeId}){',`function ServerCanvasPlayer({url,nodeId,metadata}){
 const desired=parseAspectRatio(metadata.studioAspectRatio);
 const {naturalWidth:w,naturalHeight:h}=metadata;
 const mismatch=desired && w>0 && h>0 && Math.abs((w/h)/(desired.width/desired.height)-1)>.025;`);
once('n.jsx("button",{type:"button",title:"下载视频","aria-label":"下载视频"',`mismatch?n.jsx("span",{"data-video-size":true,style:{position:"absolute",left:7,top:7,zIndex:2,background:"rgba(0,0,0,.7)",color:"white",fontSize:12,borderRadius:5,padding:"3px 6px",pointerEvents:"none"},children:(studioPromptI18n.language?.startsWith("en")?"Output ":"成片 ")+w+"×"+h}):null,
 n.jsx("button",{type:"button",title:"下载视频","aria-label":"下载视频"`);
const asset=`canvas-video-frame-${hash(code)}.js`, noticeAsset=`studio-notice-cause-${hash(notice)}.js`;
assert.equal(html.split(old).length,5);
assert.equal(html.split(oldNotice).length,2);
const next=html.replaceAll(old,asset).replace(oldNotice,noticeAsset);
const manifest={old,asset,oldNotice,noticeAsset,before:hash(html),after:hash(next),hash:hash(code),noticeHash:hash(notice)};
fs.mkdirSync(out,{recursive:true});
for(const [name,body] of Object.entries({[asset]:code,[noticeAsset]:notice,'index.html':next,'manifest.json':JSON.stringify(manifest)})) {
    assert(!body.includes('\ufffd') && body[0] !== '\ufeff');
    fs.writeFileSync(path.join(out,name),body,'utf8');
}
console.log(manifest);
