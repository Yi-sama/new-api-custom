const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const assert = require('node:assert/strict');
const prior = path.join(__dirname, '../canvas-retry/release');
const sha = x => crypto.createHash('sha256').update(x).digest('hex');
const old = 'canvas-media-retry-b7e8a2b9817ba4207a031884b986f820a79a8dc1ee3372048883c6f5d3f9c063.js';
const script = fs.readFileSync(path.join(prior,old), 'utf8');
const html = fs.readFileSync(path.join(prior,'index.html'), 'utf8');
assert.ok(old.endsWith(sha(script) + '.js'));
assert.equal(sha(html), 'd0c2b499c28978944b9f753b4d8617dfe8a39a26e0aeefec33320872364e1c81');
let code=script;
function once(from,to) {
   assert.equal(code.split(from).length,2,from);
   code=code.replace(from,()=>to);
}
once('function StudioIssueNode({ node, theme, onRetry }) {',`function studioNeedsCheck(node) {
    const meta = node.metadata || {};
    return (node.type === R.Video || node.type === R.Image) &&
      (meta.generationStage === "uncertain" || meta.generationStage === "interrupted" ||
       (meta.status === "error" && meta.generationStage !== "completed" &&
       (meta.studioJobId || (node.type === R.Video && meta.videoTaskId))));
}
function studioResumeNode(node) {
    const meta = node.metadata || {};
    if (node.type === R.Video && !meta.videoTaskId && meta.studioJobId)
        return {...node, metadata:{...meta,videoTaskId:meta.studioJobId,videoTaskProvider:"studio"}};
    return node;
}
function StudioIssueNode({ node, theme, onRetry }) {`);
once(`    const unresolved = ["uncertain", "interrupted"].includes(e.node.metadata.generationStage);
    return n.jsx(media && !unresolved ? _b : StudioIssueNode,`, `    return n.jsx(media ? _b : StudioIssueNode,`);
once('function _b({node:e,theme:t,onRetry:a}){const{t:s}=ye(),',`function _b({node:e,theme:t,onRetry:a}){
const checking = studioNeedsCheck(e), en = studioPromptI18n.language?.startsWith("en");
const canCheck = Boolean(e.metadata?.studioJobId || (e.type===R.Video && e.metadata?.videoTaskId));
const{t:s}=ye(),`);
once('children:s("canvas.node.failed")}),r?',`children:checking?(en?"Status unconfirmed":"状态待确认"):s("canvas.node.failed")}),r?`);
once('n.jsxs("button",{type:"button",className:"inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-xs font-medium transition hover:scale-[1.02]",style:{background:t.toolbar.panel,borderColor:t.toolbar.border,color:t.node.text},onClick:c=>{c.stopPropagation(),a?.(e)}',
`checking&&!canCheck?n.jsx("span",{className:"text-xs",style:{color:t.node.muted},children:en?"No task ID. Check history.":"缺少任务编号，请核对生成记录"}):n.jsxs("button",{type:"button",className:"inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-xs font-medium transition hover:scale-[1.02]",style:{background:t.toolbar.panel,borderColor:t.toolbar.border,color:t.node.text},onClick:c=>{c.stopPropagation(),a?.(e)}`);
once('s("canvas.node.regenerate")]})]})}function Ob(',`checking?(en?"Check status":"查询状态"):s("canvas.node.regenerate")]})]})}function Ob(`);
const resume=`if(studioNeedsCheck(o)){
    const prior=studioResumeNode(o);
    if(prior.type===R.Video&&prior.metadata?.videoTaskId) await Ho(prior);
    else if(prior.type===R.Image&&prior.metadata?.studioJobId) await Qa(prior);
    else e.warning(studioPromptI18n.language?.startsWith("en")?"No task ID. Check history.":"缺少任务编号，请核对生成记录");
    return;
}`;
once('if(o.metadata?.generationFailure||Nn.current.has(o.id))return;if(o.type===R.Video){if(o.metadata?.videoTaskId',
     'if(o.metadata?.generationFailure||Nn.current.has(o.id))return;'+resume+'if(o.type===R.Video){if(o.metadata?.videoTaskId');
once('if(!f||f.metadata?.generationFailure||Nn.current.has(o))return;if(p==="image"&&f.type===R.Image',
     'if(!f||f.metadata?.generationFailure||Nn.current.has(o))return;'+resume.replaceAll('(o)', '(f)')+'if(p==="image"&&f.type===R.Image');
once('...Gn(metadata, terminal),',`...Gn(metadata, terminal),
                    ...(!terminal && (metadata?.generationStage === "uncertain" || metadata?.generationStage === "interrupted" || stage === "uncertain") ? {generationStage: metadata?.generationStage === "interrupted" ? "interrupted" : "uncertain"} : {}),`);
const asset = `canvas-media-state-${sha(code)}.js`;
assert.equal(html.split(old).length-1, 4);
const next = html.replaceAll(old, asset);
const out = path.join(__dirname, 'release');
fs.mkdirSync(out, {recursive:true});
fs.writeFileSync(path.join(out,asset),code,'utf8');
fs.writeFileSync(path.join(out,'index.html'),next,'utf8');
const manifest = {old, asset, before:sha(html), after:sha(next), hash:sha(code)};
fs.writeFileSync(path.join(out,'manifest.json'),JSON.stringify(manifest),'utf8');
console.log(manifest);
