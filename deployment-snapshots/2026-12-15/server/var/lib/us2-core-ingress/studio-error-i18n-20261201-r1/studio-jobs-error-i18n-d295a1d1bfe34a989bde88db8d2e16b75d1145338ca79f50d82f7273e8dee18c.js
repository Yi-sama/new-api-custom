import{describeStudioError}from"/video-canvas/history-source-dist-20261124-r1/studio-error-i18n-logic-56b9785e04deeabf1a3a1b1039880f9b4954669340a19e02550fe17b426fc5d2.js";
import{r as w}from"./image-utils-DxHEnFTu.js";
import{s as i,n as c,a as l}from"./index-BYAO22kP.js";
async function f(r,t){const e=await u(await i(`/jobs/${encodeURIComponent(r)}`,{signal:t?.signal}));if(e.id!==r)throw new Error("接口返回的任务编号不匹配。");if(e.status==="uncertain"&&e.error)e.error=describeStudioError(e.error);return await t?.onJobUpdated?.(e),(e.status==="succeeded"||e.status==="failed")&&c("new-api-video-account-changed"),e}
class b extends Error {
    jobId;
    failureReason;
    constructor(jobId, message, failureReason) {
        super(failureReason || message);
        this.name = "StudioJobFailedError";
        this.jobId = jobId;
        this.failureReason = failureReason;
    }
}
function studioResponseMessage(body, fallback) {
    const error = typeof body?.error === "string" ? body.error : body?.error?.message;
    return (typeof error === "string" && error.trim()) || (typeof body?.message === "string" && body.message.trim()) || fallback;
}
async function u(response) {
    const body = await response.json().catch(() => null);
    if (!response.ok || body?.success !== true || body.data == null) {
        throw new Error(studioResponseMessage(body, `画布请求失败（HTTP ${response.status}）。`));
    }
    return body.data;
}
function studioJobFailure(job) {
    const detail = job.error?.trim(), reason = job.failure_reason?.trim();
    return new b(job.id, detail ? describeStudioError(detail) : "任务失败，接口未提供具体原因。", reason ? describeStudioError(reason) : undefined);
}
async function assertStudioResultResponse(response, context) {
    if (response.ok)
        return;
    const body = await response.json().catch(() => null);
    throw new Error(studioResponseMessage(body, `${context}（HTTP ${response.status}）。`));
}
async function y(path, body, group, options, contentType) {
    options?.signal?.throwIfAborted();
    const headers = new Headers(l(group));
    // Required by the existing server contract, not used for request lookup or replay.
    headers.set("Idempotency-Key", crypto.randomUUID());
    if (options?.historySource)
        headers.set("X-Studio-Source", options.historySource);
    if (contentType)
        headers.set("Content-Type", contentType);
    try {
        const job = await u(await i(path, { method: "POST", body, headers, signal: options?.signal }));
        if (!job.id || (job.kind !== "image" && job.kind !== "video"))
            throw new Error("接口未返回有效的生成任务。");
        await options?.onJobCreated?.(job);
        await options?.onJobUpdated?.(job);
        if (job.status === "failed")
            throw studioJobFailure(job);
        return job;
    }
    finally {
        c("new-api-video-account-changed");
    }
}
async function h(id, options) {
    for (;;) {
        options?.signal?.throwIfAborted();
        const job = await f(id, options);
        if (job.status === "succeeded")
            return job;
        if (job.status === "failed")
            throw studioJobFailure(job);
        if (job.status === "uncertain")
            throw new Error(job.error || "接口暂时无法确认任务状态。");
        await new Promise((resolve, reject) => {
            options?.signal?.throwIfAborted();
            const abort = () => { clearTimeout(timer); reject(new DOMException("Aborted", "AbortError")); };
            const timer = setTimeout(() => { options?.signal?.removeEventListener("abort", abort); resolve(); }, 2500);
            options?.signal?.addEventListener("abort", abort, { once: true });
        });
    }
}
async function E(id, options) {
    await h(id, options);
    const response = await i(`/jobs/${encodeURIComponent(id)}/result`, { signal: options?.signal });
    await assertStudioResultResponse(response, "无法读取图片生成结果");
    const result = await response.json();
    if (!result.data?.length)
        throw new Error("任务没有返回图片。");
    return Promise.all(result.data.map(async (item, index) => {
        const asset = await i(`/jobs/${encodeURIComponent(id)}/assets/${index}`, { signal: options?.signal });
        await assertStudioResultResponse(asset, "无法读取生成图片");
        const blob = await asset.blob();
        if (!blob.size || !blob.type.startsWith("image/"))
            throw new Error("生成结果不是有效图片。");
        return { id: `${id}:${index}`, dataUrl: await w(new File([blob], `${index}.png`, { type: blob.type })), revised_prompt: item.revised_prompt };
    }));
}
async function p(id, options) {
    const response = await i(`/jobs/${encodeURIComponent(id)}/result`, { signal: options?.signal });
    await assertStudioResultResponse(response, "无法读取视频生成结果");
    const blob = await response.blob();
    if (!blob.size || blob.type.includes("json") || blob.type.includes("text/html"))
        throw new Error("任务没有返回有效的视频。");
    return blob;
}
export{b as S,E as a,p as f,f as g,u as r,y as s,h as w,studioJobFailure};
