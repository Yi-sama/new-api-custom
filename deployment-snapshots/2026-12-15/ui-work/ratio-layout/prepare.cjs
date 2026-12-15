const fs=require('node:fs');
const path=require('node:path');
const crypto=require('node:crypto');
const assert=require('node:assert/strict');
const sha=s=>crypto.createHash('sha256').update(s).digest('hex');
const base=path.join(__dirname,'../ratio/release');
const out=path.join(__dirname,'release');
const last=require('../ratio/release/manifest.json');
const old=last.asset;
let code=fs.readFileSync(path.join(base,old),'utf8');
const html=fs.readFileSync(path.join(base,'index.html'),'utf8');
assert.equal(sha(html),'02527b4eb2f5aff3b24a742108ac318443303a918ed5daa6284fd30975b8577d');
assert.equal(sha(code),last.hash);
function once(a,b) {
    assert.equal(code.split(a).length,2,a);
    code=code.replace(a,()=>b);
}
once('function bindCanvasVideoGeometry(root, setNodes) {',`function videoOverlaps(a,b) {
    return a.position.x < b.position.x+b.width && b.position.x < a.position.x+a.width &&
           a.position.y < b.position.y+b.height && b.position.y < a.position.y+a.height;
}
function separateVideoNotes(nodes, id) {
    const notes = nodes.filter(n => n.metadata?.generationFailure?.sourceNodeId &&
        (!id || n.metadata.generationFailure.sourceNodeId === id));
    if (!notes.length) return nodes;
    const sources = new Map(nodes.filter(n => n.type === R.Video).map(n => [n.id,n]));
    let result=nodes;
    for (const note of notes) {
        const video=sources.get(note.metadata.generationFailure.sourceNodeId);
        if (!video || !videoOverlaps(note,video)) continue;
        const above={...note,position:{x:note.position.x,y:video.position.y-note.height-48}};
        const others=result.filter(n=>n!==note);
        const position=others.some(n=>videoOverlaps(n,above))
            ? findFreeNodePosition(canvasNodeBounds(video),note.width,note.height,others.map(n=>canvasNodeBounds(n)))
            : above.position;
        result=result.map(n=>n===note?{...note,position}:n);
    }
    return result;
}
function bindCanvasVideoGeometry(root, setNodes) {`);
once('const updated = applyCanvasVideoMetadata(node, width, height);',`let updated = applyCanvasVideoMetadata(node, width, height);
                if (updated.width !== node.width && nodes.some(other=>other!==node &&
                    !videoOverlaps(node,other) && videoOverlaps(updated,other))) {
                    const scale = Math.min(node.width/updated.width,node.height/updated.height);
                    const compact = fitMediaNodeFrame(node,{width:updated.width*scale,height:updated.height*scale});
                    updated = {...compact,metadata:updated.metadata};
                }`);
once(`return changed ? next : nodes;
        });
    };
    root.addEventListener("loadedmetadata"`,`return changed ? separateVideoNotes(next,id) : nodes;
        });
    };
    root.addEventListener("loadedmetadata"`);
once('Bg(Lg(o.nodes).map(node=>fitMediaPlaceholder(node)))','Bg(separateVideoNotes(Lg(o.nodes).map(node=>fitMediaPlaceholder(node))))');
once('K(m=>m.map(f=>{if(f.id!==o)return f;const k=hp(f,p);return (f.type===R.Image','K(m=>separateVideoNotes(m.map(f=>{if(f.id!==o)return f;const k=hp(f,p);return (f.type===R.Image');
once('fitMediaPlaceholder(k,rn(V,k,f.type)):k}))},[V]),Em=', 'fitMediaPlaceholder(k,rn(V,k,f.type)):k}),o))},[V]),Em=');
once('if (note)\n            return next;\n        const width = 420','if (note)\n            return separateVideoNotes(next,nodeId);\n        const width = 420');
const asset=`canvas-video-layout-${sha(code)}.js`;
const next=html.replaceAll(old,asset);
const manifest={old,asset,before:sha(html),after:sha(next),hash:sha(code),noticeAsset:last.noticeAsset,noticeHash:last.noticeHash};
fs.mkdirSync(out,{recursive:true});
fs.writeFileSync(path.join(out,asset),code,'utf8');
fs.writeFileSync(path.join(out,'index.html'),next,'utf8');
fs.writeFileSync(path.join(out,'manifest.json'),JSON.stringify(manifest),'utf8');
console.log(manifest);
