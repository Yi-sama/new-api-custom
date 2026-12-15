const noTextWords = "text fonts letters watermark words typography slogans signature".split(" ");
function midjourneyNoTextParts(prompt) {
    const exclusions = [];
    const remaining = prompt.trim().replace(/(?:^|\s+)--no(?=\s|$)([\s\S]*?)(?=\s+--[a-z][\w-]*(?:\s|$)|$)/gi, (_, value) => {
        if (value.trim())
            exclusions.push(value.trim());
        return "";
    });
    const existing = new Set(exclusions.join(" ").toLowerCase().split(/[\s,]+/));
    return { remaining, exclusions, additions: noTextWords.filter(word => !existing.has(word)) };
}
export function midjourneyNoTextSuffix(prompt) {
    const { additions } = midjourneyNoTextParts(prompt);
    return additions.length ? `--no ${additions.join(" ")}` : "";
}
export function appendMidjourneyNoText(prompt) {
    const { remaining, exclusions, additions } = midjourneyNoTextParts(prompt);
    return [remaining, "--no", ...exclusions, ...additions].filter(Boolean).join(" ");
}
export function splitMediaPrompt(prompt) {
    const source = prompt.trim();
    const flag = source.search(/(?:^|\s+)(?=--[a-z][\w-]*(?:\s|$))/i);
    return flag < 0 ? { text: source, suffix: "" } : { text: source.slice(0, flag), suffix: source.slice(flag) };
}
