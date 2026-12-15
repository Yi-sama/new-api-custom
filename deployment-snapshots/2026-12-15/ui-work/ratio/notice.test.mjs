import assert from 'node:assert/strict';
import {test} from 'node:test';
import {configureStudioIssueReviewer as configure,reviewStudioIssue as review,classifyStudioIssue as classify} from './notice.mjs';

test('review recovers after fallback and deduplicates concurrent requests',async t=>{
    let n=0;
    t.mock.timers.enable({apis:['Date'],now:1000});
    configure(async()=>{
        if(++n===1)throw Error('offline');
        return {source:'model',category:'content_policy',message_zh:'参考图未通过审核。',message_en:'Reference image rejected by moderation.'};
    },'test');
    const raw='HTTP 403: content_policy_violation';
    const [a,b]=await Promise.all([review(raw),review(raw)]);
    assert.equal(a,b);
    assert.equal(a.id,'content-policy');
    assert.equal(n,1);
    t.mock.timers.tick(31000);
    const result=await review(raw);
    assert.equal(result.source,'model');
    assert.match(result.message,/参考图/);
    assert.equal(n,2);
});
test('specific errors are not lost to generic review, status is not inferred from HTTP alone',async()=>{
    configure(async()=>({source:'model',category:'site',message_zh:'生成服务异常，请联系站长处理。',message_en:'Contact the site administrator.'}),'reviewer');
    assert.match((await review('模型要求用 @image1 等标记引用上传的参考图，本次提交已被拒绝。','failed')).message,/@image1/);
    assert.match((await review('upstream submission could not be confirmed','uncertain')).message,/请勿重复提交/);
    assert.match(classify('上游不支持本次选择的分辨率 720p，请切换分辨率或模型。').message,/720p/);
    assert.match(classify('提示词不能超过 5000 个字符，请缩短后重新提交。').message,/5000/);
    assert.equal(classify('503','uncertain').id,'submission');
});
