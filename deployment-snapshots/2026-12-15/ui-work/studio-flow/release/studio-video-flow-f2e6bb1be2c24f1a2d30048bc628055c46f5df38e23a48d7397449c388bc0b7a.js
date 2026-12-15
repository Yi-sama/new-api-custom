const strings = {
    submitting: ["正在提交", "Submitting"],
    queued: ["排队中", "Queued"],
    generating: ["生成中", "Generating"],
    saving: ["正在保存结果", "Saving result"],
    syncing: ["正在同步结果", "Syncing result"],
    processing: ["处理中", "Processing"],
    paused: ["已停止等待", "Waiting paused"],
    resume: ["继续等待", "Resume waiting"],
    pause: ["停止等待", "Stop waiting"],
    missing: ["原任务缺少编号，无法自动恢复。请勿重复提交。", "The original task has no ID. Do not resubmit."],
};

export function flowText(name, en = false) {
    return strings[name][en ? 1 : 0];
}

export function displayProgress(stage, raw, en = false) {
    const active = stage === "running" || stage === "submitted";
    const value = typeof raw === "string" && /^\d+(?:\.\d+)?\s*%?$/.test(raw.trim())
        ? parseFloat(raw) : raw;
    const valid = active && Number.isFinite(value) && value >= 0 && value <= 100;
    const key = stage === "queued" ? "queued"
        : stage === "submitting" || !stage ? "submitting"
        : stage === "saving" || stage === "succeeded" || (valid && value === 100) ? "saving"
        : stage === "uncertain" || stage === "interrupted" ? "syncing"
        : active ? "generating" : "processing";
    // A percentage describes upstream generation, not delivery of the file.
    const percent = valid && value < 100 ? Math.min(99, Math.round(value)) : null;
    return { label: flowText(key, en), percent };
}

export function isTransient(error) {
    return error instanceof TypeError || error?.name === "TimeoutError" ||
        error?.message === "请求超时，未重新提交" || [408, 429].includes(error?.status) ||
        (error?.status >= 500 && error?.status <= 599);
}

export function recoveryDelay(attempt) {
    return [2200, 4500, 9000, 15000, 30000][Math.min(attempt, 4)];
}

export function knownVideoInput(message) {
    const text = String(message || "").trim();
    if (text === "全能参考需要至少一张图片")
        return "请添加至少一张参考图，或切换到文生视频。";
    if (text === "文生视频模式不能携带参考图" || text === "文生视频不能携带参考素材" ||
        text === "文生视频模式不能携带参考素材。")
        return "请移除参考素材，或切换到全能参考。";
    if (/^(请上传首帧图片，尾帧可选|首尾帧模式需要两张图片，依次作为首帧和尾帧|所选模型没有开放参考视频或音频|参考素材超出当前模型支持的数量、类型或文件大小|参考素材总数超出当前模型上限)。?$/.test(text))
        return text.replace(/。?$/, "。");
    return "";
}
