const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');
function crop(type,tag) {
    const id=`public-${type}-1440-full-1`;
    const report=JSON.parse(fs.readFileSync(path.join(__dirname,id+'-results.json'),'utf8'));
    const row=report.records.find(rec=>rec.stage===tag).row;
    const isCanvas=type==='canvas';
    const [x,y,w,h]=row[isCanvas?'[data-node-id="测试视频"]':'.msg-ai-card'].box;
    const image=fs.readFileSync(path.join(__dirname,id+'-'+tag+'.png')).toString('base64');
    return `<div style="width:${isCanvas?226:612}px"><img src="data:image/png;base64,${image}" style="top:${Math.round(61-y-h/2)}px;left:${Math.round((isCanvas?113:306)-x-w/2)}px"></div>`;
}
(async()=>{
    const browser=await chromium.launch({headless:true,args:['--no-proxy-server'],executablePath:path.join(process.env.LOCALAPPDATA,'ms-playwright/chromium_headless_shell-1243/chrome-headless-shell-win64/chrome-headless-shell.exe')});
    try{
        const page=await browser.newPage({viewport:{width:1000,height:690}});
        let html=`<meta charset="utf-8"><style>*{box-sizing:border-box}body{margin:0;font:14px 'Microsoft YaHei',sans-serif;color:#21212c}main{width:max-content;display:grid;grid-template-columns:612px 226px;gap:12px 20px;padding:22px 24px;background:#f4f4f7}strong{font-size:16px}div{position:relative;overflow:hidden;height:122px}img{position:absolute}footer{grid-column:1/-1;color:#565661;font-size:12px}</style><main><strong>工作台</strong><strong>无限画布</strong>`;
        for(const tag of ['queue','pct','hundred'])html+=crop('workbench',tag)+crop('canvas',tag);
        await page.setContent(html+'<footer>桌面版 · 公网界面截图，模拟任务数据 · 画布缩放 100%</footer></main>');
        await page.locator('main').screenshot({path:path.resolve(__dirname,'../../outputs/studio-progress-live.png')});
    }finally{await browser.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
