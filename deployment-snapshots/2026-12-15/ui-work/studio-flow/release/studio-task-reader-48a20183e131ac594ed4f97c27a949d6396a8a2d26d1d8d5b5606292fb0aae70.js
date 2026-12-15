import { isTransient, recoveryDelay } from "./studio-video-flow-f2e6bb1be2c24f1a2d30048bc628055c46f5df38e23a48d7397449c388bc0b7a.js";
import{describeStudioError,StudioJobUncertainError}from"./studio-notice-agent-a2002e2bc3908e4dddb04b531c0553534e669bf6522186667176ef7c1b2ae101.js";
import{r as w}from"./image-utils-DxHEnFTu.js";
import{s as i,n as c,a as l}from"./index-BYAO22kP.js";
async function f(r,t){const e=await studioRead(`/jobs/${encodeURIComponent(r)}`,t,u);if(e.id!==r)throw new Error("接口返回的任务编号不匹配。");return await t?.onJobUpdated?.(e),(e.status==="succeeded"||e.status==="failed")&&c("new-api-video-account-changed"),e}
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
    const body = await response.json().catch(error => { if (error instanceof TypeError) throw error; return null; });
    if (!response.ok || body?.success !== true || body.data == null) {
        throw Object.assign(new Error(studioResponseMessage(body, `画布请求失败（HTTP ${response.status}）。`)), { status: response.status });
    }
    return body.data;
}
function studioJobFailure(job) {
    const detail = job.error?.trim(), reason = job.failure_reason?.trim();
    return new b(job.id, detail || "任务失败，接口未提供具体原因。", reason || undefined);
}
async function assertStudioResultResponse(response, context) {
    if (response.ok)
        return;
    const body = await response.json().catch(error => { if (error instanceof TypeError) throw error; return null; });
    throw Object.assign(new Error(studioResponseMessage(body, `${context}（HTTP ${response.status}）。`)), { status: response.status });
}
function studioPollDelay(signal, delay=2500) {
    return new Promise((resolve, reject) => {
        signal?.throwIfAborted();
        const abort = () => { clearTimeout(timer); reject(signal.reason ?? new DOMException("Aborted", "AbortError")); };
        const timer = setTimeout(() => { signal?.removeEventListener("abort", abort); resolve(); }, delay);
        signal?.addEventListener("abort", abort, { once: true });
    });
}
async function studioRead(path, options, read) {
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
            (item.parameters?._studio_source==null || item.parameters._studio_source==="canvas"));
        if (job) return job;
        await studioPollDelay(options?.signal,recoveryDelay(attempt));
    }
}
async function y(path, body, group, options, contentType) {
    options?.signal?.throwIfAborted();
    const headers = new Headers(l(group));
    // Reuse this ID for receipt lookup only, never for another submission.
    headers.set("Idempotency-Key", crypto.randomUUID());
    if (options?.historySource)
        headers.set("X-Studio-Source", options.historySource);
    if (contentType)
        headers.set("Content-Type", contentType);
    try {
        const video = path === "/jobs/videos" && options?.historySource === "canvas";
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
            options?.signal?.throwIfAborted();
            options.onRecovering?.();
            job = await recoverStudioVideo(requestId,options);
        }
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
    let attempts = 0;
    for (;;) {
        options?.signal?.throwIfAborted();
        const job = await f(id, options);
        if (job.status === "succeeded")
            return job;
        if (job.status === "failed")
            throw studioJobFailure(job);
        if (job.status === "uncertain") {
            await studioPollDelay(options?.signal,recoveryDelay(attempts++));
        } else {
            attempts=0;
            await studioPollDelay(options?.signal);
        }
    }
}
async function E(id, options) {
    await h(id, options);
    const result = await studioRead(`/jobs/${encodeURIComponent(id)}/result`, options, async response => {
        await assertStudioResultResponse(response, "无法读取图片生成结果");
        return response.json();
    });
    if (!result.data?.length)
        throw new Error("任务没有返回图片。");
    return Promise.all(result.data.map(async (item, index) => {
        const blob = await studioRead(`/jobs/${encodeURIComponent(id)}/assets/${index}`, options, async asset => {
            await assertStudioResultResponse(asset, "无法读取生成图片");
            return asset.blob();
        });
        if (!blob.size || !blob.type.startsWith("image/"))
            throw new Error("生成结果不是有效图片。");
        return { id: `${id}:${index}`, dataUrl: await w(new File([blob], `${index}.png`, { type: blob.type })), revised_prompt: item.revised_prompt };
    }));
}
async function p(id, options) {
    const blob = await studioRead(`/jobs/${encodeURIComponent(id)}/result`, options, async response => {
        await assertStudioResultResponse(response, "无法读取视频生成结果");
        return response.blob();
    });
    if (!blob.size || blob.type.includes("json") || blob.type.includes("text/html"))
        throw new Error("任务没有返回有效的视频。");
    return blob;
}
export{b as S,E as a,p as f,f as g,u as r,y as s,h as w,studioJobFailure};
