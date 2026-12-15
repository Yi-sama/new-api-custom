const fs = require('node:fs');
const path = require('node:path');
const cp = require('node:child_process');
const crypto = require('node:crypto');
const assert = require('node:assert/strict');
const sha = data => crypto.createHash('sha256').update(data).digest('hex');
const read = file => fs.readFileSync(path.resolve(__dirname,file),'utf8');
const out = path.join(__dirname,'release');
const old = require('../contract/release/manifest.json');
const previous = '../contract/release/';
const wb = '../ratio/baseline/';
const dist = '/video-canvas/history-source-dist-20261124-r1/';
const files = [];
const entries = [];
const canvas = read(previous+'index.html');
const workbench = read('workbench.html');
assert.equal(sha(canvas),old.after);
assert.equal(sha(workbench),'0f8bba9972e82aa882c8c4cf233d008839c7919acb57c0fcb2fcbb6708bcc1ac');
fs.mkdirSync(out,{recursive:true});
function asset(name, text, ext='js'){
  assert(!text.includes('\ufffd') && text[0]!=='\ufeff');
  if(ext==='js')cp.execFileSync(process.execPath,['--input-type=module','--check'],{input:text,stdio:['pipe','pipe','pipe']});
  const hash=sha(text);
  const asset=`studio-${name}-${hash}.${ext}`;
  fs.writeFileSync(path.join(out,asset),text,'utf8');
  files.push({asset,hash});
  return asset;
}
function patch(name, dir, src, transform) {
   let code=read(dir+src);
   assert(src.endsWith(sha(code)+'.js'),src);
   const once=(from,to)=>{
       assert.equal(code.split(from).length,2,from);
       code=code.replace(from,()=>to);
   };
   const section=(start,end,to)=>{
       const i=code.indexOf(start),j=code.indexOf(end,i+start.length);
       assert(i>=0 && j>i && i===code.lastIndexOf(start),start);
       once(code.slice(i,j),to);
   };
   const prefix=transform(once,section);
   return asset(name,(prefix||'')+code);
}
const shared=asset('video-flow',read('flow.mjs'));
const style=asset('video-feedback',read('desktop.css'),'css');
const imports=(names)=>`import { ${names} } from "./${shared}";\n`;
const notice=patch('causes',previous,old.noticeAsset,(once)=>{
    once('const cached = recentReview(JSON.stringify([status, original]))?.result;',`const validation = knownVideoInput(original);
    if (validation && status !== "uncertain" && status !== "interrupted")
        return issue("reference-input", "edit", validation, "Check the reference media and generation mode.", original, "local");
    const cached = recentReview(JSON.stringify([status, original]))?.result;`);
    once("if (!reviewer || fallback.source === 'local') return fallback;",`if (!reviewer || fallback.source === 'local' ||
        ['reference-tags','reference-format','input-ratio','input-resolution','selection-changed'].includes(fallback.id)) return fallback;`);
    return imports('knownVideoInput');
});
const oldJobs=old.files.find(f=>f.asset.startsWith('studio-jobs-')).asset;
const jobs=patch('task-reader',previous,oldJobs,(once,section)=>{
    once('function studioPollDelay(signal) {','function studioPollDelay(signal, delay=2500) {');
    once('resolve(); }, 2500);','resolve(); }, delay);');
    section('async function studioRead(path, options, read) {','async function y(path, body, group, options, contentType) {',`async function studioRead(path, options, read) {
    for (let attempt=0;;attempt++) {
        const signal = options?.signal;
        signal?.throwIfAborted();
        try {
            const timeout = AbortSignal.timeout(path.endsWith("/result") || path.includes("/assets/") ? 120000 : 18000);
            const response = await i(path, {signal:signal ? AbortSignal.any([signal,timeout]) : timeout});
            const data = await read(response);
            signal?.throwIfAborted();
            return data;
        } catch (error) {
            signal?.throwIfAborted();
            if (!isTransient(error)) throw error;
            await studioPollDelay(signal,recoveryDelay(attempt));
        }
    }
}
// Resolve only the original user-scoped request. Never POST here, even after an empty lookup.
export async function recoverStudioVideo(requestId, options) {
    const query = new URLSearchParams({request_id:requestId,kind:"video",source:"canvas"});
    for (let attempt=0;;attempt++) {
        const listing = await studioRead("/jobs?"+query,options,u);
        const job = listing?.items?.find(item=>item.request_id===requestId && item.kind==="video" && item.id &&
            item.parameters?._studio_source==="canvas");
        if (job) return job;
        await studioPollDelay(options?.signal,recoveryDelay(attempt));
    }
}
`);
    once('// Required by the existing server contract, not used for request lookup or replay.', '// Reuse this ID for receipt lookup only, never for another submission.');
    once('throw new StudioJobUncertainError({error:"提交回执未确认，请查询原任务状态，请勿重复提交。"});',`options?.signal?.throwIfAborted();
            options.onRecovering?.();
            job = await recoverStudioVideo(requestId,options);`);
    once('async function h(id, options) {\n    for (;;) {','async function h(id, options) {\n    let attempts = 0;\n    for (;;) {');
    once(`if (job.status === "uncertain")
            throw new StudioJobUncertainError(job);
        await studioPollDelay(options?.signal);`,`if (job.status === "uncertain") {
            await studioPollDelay(options?.signal,recoveryDelay(attempts++));
        } else {
            attempts=0;
            await studioPollDelay(options?.signal);
        }`);
    return imports('isTransient, recoveryDelay');
});
const project=patch('canvas-flow',previous,old.asset,require('./canvas.cjs')(imports));
const oldWorkbench=path.basename(workbench.match(/<script type="module" src="([^"]+video-family-workbench-[a-f0-9]+.js)"/)[1]);
const oldNotice=path.basename(workbench.match(/studio-processing-notice-[a-f0-9]+.js/)[0]);
const bench=patch('workbench-flow',wb,oldWorkbench,require('./bench.cjs')(imports));
function page(name,body,replacements) {
    const before=sha(body);
    const changes=[];
    for(const [from,to] of replacements) {
        const count=body.split(from).length-1;
        assert(count>=1 && count<=6,from);
        changes.push({from,to,count});
        body=body.replaceAll(from,to);
    }
    const link=`<link rel="stylesheet" href="${dist}${style}">`;
    assert.equal(body.split('</head>').length,2);
    const html=body.replace('</head>',link+'\n</head>');
    fs.writeFileSync(path.join(out,name+'.html'),html,'utf8');
    entries.push({name,before,after:sha(html),link,changes});
}
page('canvas',canvas,[[old.asset,project],[oldJobs,jobs],[old.noticeAsset,notice]]);
page('workbench',workbench,[[oldWorkbench,bench],[oldNotice,notice],
    ['<span>任务提交异常，请联系站长处理。 / Task submission error. Please contact the site administrator.</span>', '<span role="status">正在同步原任务</span>'],
    ['<button id="pendingCheck" class="btn btn-ghost">继续查询原请求</button>', '<button hidden id="pendingCheck" type="button" class="btn btn-ghost">继续查询原请求</button>']]);
const manifest={entries,files,asset:project,hash:files.find(f=>f.asset===project).hash,noticeAsset:notice,noticeHash:files.find(f=>f.asset===notice).hash,after:entries[0].after};
const raw=JSON.stringify(manifest);
fs.writeFileSync(path.join(out,'manifest.json'),raw,'utf8');
console.log(sha(raw),entries.map(e=>e.after));
