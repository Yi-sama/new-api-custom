export function gwayFrameMode(config, profile) {
    return config.videoMode === "frames" && profile?.reference_upload?.protocol === "gway" && !!profile.modes?.includes("frames");
}
export function seedanceFrameMode(config, profile) {
    return gwayFrameMode(config, profile) && profile?.reference_upload?.frame_ratio === "adaptive";
}
const videoPromptFraming = {
    "16:9": "横向构图",
    "9:16": "竖向构图",
    "1:1": "方形构图",
};
export function studioVideoRatioControl(config, profile) {
    if (seedanceFrameMode(config, profile))
        return { mode: "frame", options: ["adaptive"], value: "adaptive" };
    if (profile?.aspect_ratios?.length) {
        const options = profile.aspect_ratios;
        const selected = config.studioAspectRatio || config.size;
        return { mode: "native", options, value: options.find(option => option === selected) ?? options[0] };
    }
    if (!profile)
        return { mode: "unknown", options: ["auto"], value: "auto" };
    if (profile.sizes?.length)
        return { mode: "size", options: ["size"], value: "size" };
    const options = ["auto", ...Object.keys(videoPromptFraming)];
    return { mode: "prompt", options, value: options.find(option => option === config.studioAspectRatio) ?? "auto" };
}
export function appendStudioVideoAspectRatio(prompt, config, profile) {
    const { mode, value } = studioVideoRatioControl(config, profile);
    if (mode !== "prompt" || value === "auto")
        return prompt;
    return `${prompt.trimEnd()}\n\n输出画幅：${value}（宽:高），${videoPromptFraming[value]}。`;
}
