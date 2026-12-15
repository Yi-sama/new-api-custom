export const studioMjVersions = ["8.2", "8.1", "8", "7", "6.1", "6", "5.2", "5.1", "5", "niji-7", "niji-6", "niji-5"];
export const studioMjModel = "Midjourney-\u5168\u7cfb\u5217";
export const studioMjResultCount = 4;
export function isStudioMidjourney2(model = "") {
    return /^Midjourney2-(?:\u5feb\u901f|\u4f4e\u4ef7)$/.test(model.split("::").at(-1) || "");
}
export function isStudioMidjourney(model = "") {
    return isStudioMidjourney2(model) || /^(?:midjourney|mj)(?:$|[-_.\s])/i.test(model.split("::").at(-1) || "");
}
export function isStudioMjFullSeries(model = "") {
    return model.split("::").at(-1) === studioMjModel;
}
export function isStudioMjVersioned(model = "") {
    return isStudioMjFullSeries(model) || isStudioMidjourney2(model);
}
export function studioMjVersionsForModel(model = "") {
    if (!isStudioMidjourney2(model)) return studioMjVersions;
    const versions = ["8.2", "8.1", "7", "6.1", "6", "5.2", "5.1", "niji-8", "niji-7", "niji-6", "niji-6v", "niji-5v"];
    return model.endsWith("\u5feb\u901f") ? versions.filter(value => value !== "niji-6") : versions;
}
export function studioMjVersion(value, model = "") {
    const versions = studioMjVersionsForModel(model);
    return value && versions.includes(value) ? value : versions[0];
}
export function prepareStudioMjRequest(model, prompt, parameters) {
    const variant = parameters.niji_version;
    if (!isStudioMidjourney2(model) || !["8", "6v", "5v"].includes(variant))
        return { prompt, parameters };
    const wire = { ...parameters, version: "8.2" };
    delete wire.niji_version;
    return { prompt: `${prompt.trimEnd()} --niji ${variant}`, parameters: wire };
}
export function studioMjResolutionOptions(config, profile) {
    if (!profile || !isStudioMjVersioned(config.model))
        return undefined;
    const allowed = ["8.2", "8.1"].includes(studioMjVersion(config.mjVersion, config.model)) ? ["1K", "2K"] : ["1K"];
    const declared = profile.sizes?.filter(size => size !== "auto");
    return declared?.length ? allowed.filter(size => declared.some(value => value.toUpperCase() === size)) : allowed;
}
export function resolveStudioSelection(groups, encodedSelection, capability) {
    const separator = encodedSelection.indexOf("::");
    if (!encodedSelection.startsWith("site:") || separator < 0)
        return undefined;
    const encodedGroup = encodedSelection.slice("site:".length, separator);
    const modelId = encodedSelection.slice(separator + 2);
    let groupId;
    try {
        groupId = decodeURIComponent(encodedGroup);
    }
    catch {
        return undefined;
    }
    if (!groupId || !modelId || encodeURIComponent(groupId) !== encodedGroup)
        return undefined;
    const group = groups.find((entry) => entry.id === groupId);
    const model = group?.models.find((entry) => entry.id === modelId && (!capability || entry.capabilities.includes(capability)));
    return group && model ? { group, model } : undefined;
}
export function resolveStudioParameterProfile(groups, selection, capability) {
    const selected = resolveStudioSelection(groups, selection, capability);
    if (!selected)
        return undefined;
    const parameters = selected.model.parameters;
    return {
        ...parameters?.[capability],
        ...Object.fromEntries(Object.entries(parameters?.groups?.[selected.group.id]?.[capability] || {})
            .filter(([, value]) => Array.isArray(value) && value.length > 0)),
        ...(capability === "video" && selected.model.video_reference?.protocol === "gway"
            ? { reference_upload: selected.model.video_reference } : {}),
    };
}
export function isStudioFixedAutoResolution(profile) {
    return profile?.resolutions?.length === 1 && profile.resolutions[0] === "auto";
}
// These are the known still-image routes also supported by the Workbench.
const gptPixelModels = new Set([
    "gpt-image-2", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst",
    "gpt-image-2.6-flare", "gpt-image-2.6-sunburst",
]);
const gptImageCounts = Array.from({ length: 10 }, (_, index) => index + 1);
const ratioSizeImageTiers = new Map([
    ["seedream-5.0-pro", ["1K", "2K"]],
    ["gemini-3-pro-image-preview", ["1K", "2K", "4K"]],
    ["gemini-3.1-flash-image-preview", ["1K", "2K", "4K"]],
    ["gemini-nano-banana-3", ["1K", "2K", "4K"]],
    ["nano-banana-2.1", ["1K", "2K", "4K"]],
]);
const arkImageRoutes = new Set(["seedream-5.5", "seedream-5.5\uff08A\uff09", "seedream-5.0-pro\uff08A\uff09"]);
export function studioImageReferenceField(model) {
    if (isStudioMidjourney2(model))
        return "images";
    if (arkImageRoutes.has(model))
        return "image";
    if (ratioSizeImageTiers.has(model))
        return "images";
}
export function studioImageRequestCounts(model = "", profile) {
    // Midjourney returns a fixed set; the count describes results, not a request parameter.
    if (!profile || isStudioMidjourney(model))
        return [];
    const id = model.split("::").at(-1) || "";
    const declared = profile.counts;
    if (ratioSizeImageTiers.has(id))
        return !declared?.length || declared.includes(1) ? [1] : [];
    return declared?.length ? declared : gptPixelModels.has(id) ? gptImageCounts : [];
}
const grokGeometryModels = new Set(["grok-imagine-image", "grok-imagine-image-2.0"]);
const stillResolutions = ["1K", "2K", "4K"];
const stillRatios = ["1:1", "2:3", "3:2", "3:4", "4:3", "4:5", "5:4", "9:16", "16:9", "21:9"];
// Match the native Ark size presets verified for these routes in the workbench.
const arkRatios = ["1:1", "2:3", "3:2", "3:4", "4:3", "9:16", "16:9", "21:9"];
const arkSizes = {
    "1K": ["1024x1024", "832x1248", "1248x832", "864x1152", "1152x864", "800x1424", "1424x800", "1568x672"],
    "1.5K": ["1536x1536", "1248x1872", "1872x1248", "1344x1792", "1792x1344", "1152x2048", "2048x1152", "2352x1008"],
    "2K": ["2048x2048", "1664x2496", "2496x1664", "1776x2368", "2368x1776", "1584x2816", "2816x1584", "3136x1344"],
};
function gptPixelSize(tier, ratio) {
    if (tier === "1K") {
        if (ratio === "2:3")
            return "1024x1536";
        if (ratio === "3:2")
            return "1536x1024";
    }
    const [w, h] = (ratio === "21:9" ? "7:3" : ratio).split(":").map(Number);
    const edge = { "1K": 1024, "2K": 2048, "4K": 3840 }[tier];
    const steps = edge / (16 * Math.max(w, h));
    const unit = (tier === "1K" ? Math.max(Math.round(steps), Math.ceil(Math.sqrt(655360 / (w * h)) / 16)) : Math.floor(steps)) * 16;
    const [width, height] = [w * unit, h * unit];
    return width * height >= 655360 && width * height <= 8294400 ? `${width}x${height}` : undefined;
}
function declaredAutoImageGeometry(config, profile) {
    const sizes = profile.sizes;
    if (!isStudioFixedAutoResolution(profile) || !sizes?.length || profile.aspect_ratios?.length)
        return undefined;
    const pairs = [];
    for (const size of sizes) {
        if (size === "auto") {
            pairs.push({ ratio: "auto", wire: {}, size });
            continue;
        }
        const dimensions = /^([1-9]\d*)x([1-9]\d*)$/.exec(size);
        if (!dimensions)
            return undefined;
        const width = Number(dimensions[1]), height = Number(dimensions[2]);
        if (!Number.isSafeInteger(width) || !Number.isSafeInteger(height))
            return undefined;
        let x = width, y = height;
        while (y)
            [x, y] = [y, x % y];
        const ratio = `${width / x}:${height / x}`;
        pairs.push({ ratio, wire: { size }, size });
    }
    if (!pairs.some(pair => pair.wire.size))
        return undefined;
    const selected = pairs.find(pair => pair.ratio === config.studioAspectRatio)
        ?? pairs.find(pair => pair.size === config.size)
        ?? pairs[0];
    return { tier: "auto", tiers: ["auto"], ratio: selected.ratio, ratios: [...new Set(pairs.map(pair => pair.ratio))], wire: selected.wire };
}
function selectImageGeometry(config, pairs, preferredTier, preferredRatio) {
    if (!pairs.length)
        return undefined;
    const saved = pairs.find(pair => pair.wire.size && pair.wire.size === config.size);
    const tier = saved?.tier || config.size?.toUpperCase();
    const ratio = config.studioAspectRatio || saved?.ratio
        || (pairs.some(pair => pair.ratio === config.size) ? config.size : preferredRatio);
    const selected = pairs.find(pair => pair.tier === tier && pair.ratio === ratio)
        ?? pairs.find(pair => pair.tier === tier)
        ?? pairs.find(pair => pair.tier === preferredTier && pair.ratio === ratio)
        ?? pairs.find(pair => pair.ratio === ratio)
        ?? pairs.find(pair => pair.tier === preferredTier && pair.ratio === preferredRatio)
        ?? pairs[0];
    return {
        tier: selected.tier, ratio: selected.ratio, wire: selected.wire,
        tiers: [...new Set(pairs.filter(pair => pair.ratio === selected.ratio).map(pair => pair.tier))],
        ratios: pairs.filter(pair => pair.tier === selected.tier).map(pair => pair.ratio),
    };
}
export function resolveStudioImageGeometry(config, profile) {
    if (!profile)
        return undefined;
    const model = config.model?.split("::").at(-1) || "";
    if (arkImageRoutes.has(model) && !isStudioFixedAutoResolution(profile)) {
        const pairs = Object.entries(arkSizes).flatMap(([tier, sizes]) => [...arkRatios, "auto"]
            .map((ratio, index) => ({ tier, ratio, wire: { size: sizes[index] ?? tier } })))
            .filter(({ tier, ratio, wire }) => (!profile.resolutions?.length || profile.resolutions.some(option => option.toUpperCase() === tier))
            && (!profile.aspect_ratios?.length || profile.aspect_ratios.includes(ratio))
            && (!profile.sizes?.length || profile.sizes.includes(wire.size)));
        return selectImageGeometry(config, pairs, "2K", "auto");
    }
    const gpt = gptPixelModels.has(model);
    const grok = grokGeometryModels.has(model);
    const ratioSizeTiers = !isStudioFixedAutoResolution(profile) ? ratioSizeImageTiers.get(model) : undefined;
    if (!gpt && !grok && !ratioSizeTiers)
        return declaredAutoImageGeometry(config, profile);
    const allowsTier = (tier) => !profile.resolutions?.length
        // GPT sends pixel size, not the catalog's legacy "auto" resolution placeholder.
        || (gpt && isStudioFixedAutoResolution(profile))
        || (gpt ? profile.resolutions.some(value => value.toUpperCase() === tier) : profile.resolutions.includes(tier.toLowerCase()));
    const ratios = gpt ? stillRatios
        : grok ? [...stillRatios.filter(ratio => ratio !== "4:5" && ratio !== "5:4"), "auto"] : ["auto", ...stillRatios];
    const pairs = [];
    for (const tier of stillResolutions) {
        if ((grok && tier === "4K") || (ratioSizeTiers && !ratioSizeTiers.includes(tier)) || !allowsTier(tier))
            continue;
        for (const ratio of ratios) {
            if (profile.aspect_ratios?.length && !profile.aspect_ratios.includes(ratio))
                continue;
            if (gpt) {
                const size = gptPixelSize(tier, ratio);
                if (size && (!profile.sizes?.length || profile.sizes.includes(size)))
                    pairs.push({ tier, ratio, wire: { size } });
            }
            else if (grok) {
                pairs.push({ tier, ratio, wire: { resolution: tier.toLowerCase(), aspect_ratio: ratio } });
            }
            else if (!profile.sizes?.length || profile.sizes.includes(ratio)) {
                pairs.push({ tier, ratio, wire: { resolution: tier.toLowerCase(), size: ratio } });
            }
        }
    }
    return selectImageGeometry(config, pairs, ratioSizeTiers ? "1K" : undefined, ratioSizeTiers ? "1:1" : undefined);
}
export function gwayFrameMode(config, profile) {
    return config.videoMode === "frames" && profile?.reference_upload?.protocol === "gway" && !!profile.modes?.includes("frames");
}
export function seedanceFrameMode(config, profile) {
    return gwayFrameMode(config, profile) && profile?.reference_upload?.frame_ratio === "adaptive";
}
const imageFields = [
    ["size", "sizes", "size"],
    ["studioAspectRatio", "aspect_ratios", "aspect_ratio"],
    ["quality", "qualities", "quality"],
    ["count", "counts", "n"],
];
const videoFields = [
    ...imageFields,
    ["videoSeconds", "durations", "seconds"],
    ["vquality", "resolutions", "resolution"],
    ["videoMode", "modes", "mode"],
    ["videoGenerateAudio", "generate_audio", "generate_audio"],
    ["videoWatermark", "watermarks", "watermark"],
    ["studioFps", "fps", "fps"],
];
export function normalizeStudioParameters(config, profile, capability) {
    const normalized = {};
    if (!profile || (capability !== "image" && capability !== "video"))
        return normalized;
    for (const [key, parameter] of capability === "image" ? imageFields : videoFields) {
        const allowed = capability === "image" && key === "count" ? studioImageRequestCounts(config.model, profile) : profile[parameter];
        if (!allowed?.length)
            continue;
        let value = key === "studioAspectRatio" ? config.studioAspectRatio || config.size : config[key];
        if (key === "vquality") {
            value = profile.resolutions?.find((option) => option.replace(/p$/i, "") === String(value).replace(/p$/i, "")) ?? value;
        }
        const fallback = key === "count" ? allowed.find((option) => String(option) === "1") ?? allowed[0]
            : key === "videoMode" && capability === "video" ? allowed.find(option => option === "reference") ?? allowed[0] : allowed[0];
        normalized[key] = String(allowed.find((option) => String(option) === String(value)) ?? fallback);
    }
    if (capability === "video" && seedanceFrameMode({ ...config, ...normalized }, profile)) {
        normalized.studioAspectRatio = "adaptive";
    }
    if (capability === "image") {
        normalized.count ??= "1";
        const geometry = resolveStudioImageGeometry(config, profile);
        if (geometry) {
            normalized.size = geometry.tier;
            normalized.studioAspectRatio = geometry.ratio;
        }
        else if (!profile.sizes?.length && profile.resolutions?.length && !isStudioFixedAutoResolution(profile)) {
            normalized.size = profile.resolutions.find(value => value === config.size) ?? profile.resolutions[0];
        }
    }
    if (capability === "image" && isStudioMidjourney(config.model)) {
        normalized.count = String(studioMjResultCount);
        if (isStudioMjVersioned(config.model)) {
            normalized.mjVersion = studioMjVersion(config.mjVersion, config.model);
            const sizes = studioMjResolutionOptions(config, profile);
            if (sizes?.length)
                normalized.size = sizes.find(size => size === config.size?.toUpperCase()) ?? sizes[0];
        }
    }
    return normalized;
}
export function buildStudioParameters(config, profile, capability) {
    const parameters = {};
    if (capability !== "image" && capability !== "video")
        return parameters;
    const normalized = { ...config, ...normalizeStudioParameters(config, profile, capability) };
    for (const [key, parameter, field] of capability === "image" ? imageFields : videoFields) {
        const allowed = capability === "image" && key === "count" ? studioImageRequestCounts(config.model, profile) : profile?.[parameter];
        const value = allowed?.find((option) => String(option) === String(normalized[key]));
        if (value !== undefined)
            parameters[field] = value;
    }
    if (capability === "image") {
        const geometry = resolveStudioImageGeometry(normalized, profile);
        if (geometry) {
            delete parameters.size;
            delete parameters.aspect_ratio;
            Object.assign(parameters, geometry.wire);
        }
        else if (!profile?.sizes?.length && !isStudioFixedAutoResolution(profile) && profile?.resolutions?.includes(normalized.size ?? "")) {
            parameters.resolution = normalized.size;
        }
    }
    if (capability === "image" && isStudioMidjourney(config.model)) {
        if (isStudioMjVersioned(config.model)) {
            const version = studioMjVersion(config.mjVersion, config.model);
            const sizes = studioMjResolutionOptions(config, profile);
            if (sizes?.length) {
                delete parameters.size;
                if (normalized.size === "2K" && sizes.includes("2K"))
                    parameters.hd = true;
                else {
                    const standard = profile?.sizes?.find(size => size.toUpperCase() === "1K");
                    if (standard)
                        parameters.size = standard;
                }
            }
            else if (profile?.sizes?.some(size => size.toUpperCase() === "2K")) {
                // The current version cannot submit a group-restricted HD-only size.
                delete parameters.size;
            }
            if (version.startsWith("niji-"))
                parameters.niji_version = version.slice(5);
            else
                parameters.version = version;
            parameters.quality ??= "auto";
        }
    }
    if (capability === "video" && seedanceFrameMode(normalized, profile)) {
        delete parameters.size;
        // The relay applies the frame-only ratio; it is not an ordinary aspect-ratio option.
        delete parameters.aspect_ratio;
    }
    return parameters;
}

function nonnegative(value) {
    return typeof value === "number" && Number.isFinite(value) && value >= 0;
}
function readImageCurrency(status) {
    const currency = status.quota_display_type == null || status.quota_display_type === "" ? "USD" : status.quota_display_type;
    if (currency !== "USD" && currency !== "CNY" && currency !== "CUSTOM")
        return null;
    const rate = currency === "CNY" ? status.usd_exchange_rate : currency === "CUSTOM" ? status.custom_currency_exchange_rate : 1;
    const symbol = currency === "CNY" ? "\u00a5" : currency === "CUSTOM" ? status.custom_currency_symbol : "$";
    if (!nonnegative(rate) || rate === 0 || typeof symbol !== "string" || !symbol.trim())
        return null;
    return { currency, rate, symbol };
}
export async function loadStudioPricing(signal) {
    const response = await fetch("/api/pricing", { cache: "no-store", signal });
    if (!response.ok)
        throw new Error("Pricing unavailable");
    const result = await response.json();
    if (!result?.success || !Array.isArray(result.data))
        throw new Error("Invalid pricing");
    const prices = result.data.filter((row) => row !== null && typeof row === "object" && !Array.isArray(row));
    const pricing = { prices, imageCurrency: null };
    if (!prices.some((row) => row.quota_type === 1 && row.billing_mode !== "tiered_expr" && nonnegative(row.model_price)))
        return pricing;
    // Image display uses main-site settings; video rates carry their own currency.
    try {
        const statusResponse = await fetch("/api/status", { cache: "no-store", signal });
        if (!statusResponse.ok)
            return pricing;
        const status = await statusResponse.json();
        if (status?.success && status.data && typeof status.data === "object" && !Array.isArray(status.data)) {
            pricing.imageCurrency = readImageCurrency(status.data);
        }
    }
    catch (error) {
        if (signal?.aborted || (error instanceof Error && error.name === "AbortError"))
            throw error;
    }
    return pricing;
}
function formatAmount(amount) {
    return amount === 0 ? "0" : amount < 0.0001 ? "<0.0001" : amount.toFixed(4).replace(/0+$/, "").replace(/\.$/, "");
}
export function estimateStudioVideoCost(quote, seconds) {
    if (quote.unit === "image" || (quote.currency !== "USD" && quote.currency !== "CNY"))
        return null;
    const amount = quote.unit === "request" ? quote.amount
        : typeof seconds === "number" && Number.isInteger(seconds) && seconds > 0 ? quote.amount * seconds : null;
    if (!nonnegative(amount))
        return null;
    return quote.currency === "CNY" ? `${formatAmount(amount)}元` : `$${formatAmount(amount)}`;
}
export function estimateStudioImageCost(quote, count, currency) {
    if (quote.unit !== "image" || !currency || !Number.isSafeInteger(count) || count < 1)
        return null;
    const amount = quote.amount * count;
    return nonnegative(amount) ? `${currency.symbol}${formatAmount(amount)}` : null;
}
function studioPricingRow(pricing, group, model, capability) {
    if (!Array.isArray(pricing?.prices) || !group || !nonnegative(group.ratio)
        || !Array.isArray(model?.capabilities) || !model.capabilities.includes(capability))
        return undefined;
    const findGroup = (id) => pricing.prices.find(row => row?.model_name === model.id
        && Array.isArray(row.enable_groups) && row.enable_groups.includes(id));
    return findGroup(group.id) ?? (capability === "video" ? findGroup("all") : undefined);
}
export function studioUsagePriceLabel(pricing, group, model, capability) {
    const row = studioPricingRow(pricing, group, model, capability);
    if (row?.billing_mode === "tiered_expr" || (row?.quota_type === 0 && (capability === "image" || !row.video_pricing))) {
        return "按用量计费";
    }
}
export function quoteStudioModel(pricing, group, model, capability, config = {}) {
    const row = studioPricingRow(pricing, group, model, capability);
    if (!row || row.billing_mode === "tiered_expr")
        return null;
    if (capability === "video") {
        const video = row.video_pricing;
        if (!video || (video.unit !== "second" && video.unit !== "request") || !Array.isArray(video.prices))
            return null;
        if (video.currency !== "CNY" && video.currency !== "USD")
            return null;
        const override = model.parameters?.groups?.[group.id]?.video?.resolutions;
        const allowed = override?.length ? override : model.parameters?.video?.resolutions;
        const resolutions = Array.isArray(allowed) && allowed.length
            ? allowed
            : video.prices.map((entry) => entry?.resolution).filter((resolution) => typeof resolution === "string");
        const resolution = config.vquality && resolutions.includes(config.vquality) ? config.vquality
            : video.default_resolution && resolutions.includes(video.default_resolution) ? video.default_resolution : resolutions[0];
        if (!resolution)
            return null;
        const entry = video.prices.find((price) => price?.resolution === resolution);
        const field = video.unit === "second" ? "price_per_second" : "price_per_request";
        const referenceField = `${field}_with_reference_video`;
        const referenceRate = config.withReferenceVideo && video.prices.some(price => price?.[referenceField] != null);
        const base = entry?.[referenceRate ? referenceField : field];
        if (!nonnegative(base))
            return null;
        const amount = base * group.ratio;
        if (!Number.isFinite(amount))
            return null;
        const currency = video.currency === "CNY" ? "\u5143" : " USD";
        const unit = video.unit === "second" ? "\u79d2" : "\u6b21";
        return { amount, currency: video.currency, unit: video.unit, resolution, label: `${formatAmount(amount)}${currency}/${unit}` };
    }
    const display = pricing.imageCurrency;
    if (row.quota_type !== 1 || !nonnegative(row.model_price) || !display)
        return null;
    if (!["USD", "CNY", "CUSTOM"].includes(display.currency) || !nonnegative(display.rate) || display.rate === 0
        || typeof display.symbol !== "string" || !display.symbol.trim())
        return null;
    const amount = row.model_price * group.ratio * display.rate;
    if (!Number.isFinite(amount))
        return null;
    return { amount, currency: display.currency, unit: "image", label: `${display.symbol}${formatAmount(amount)}/\u5f20` };
}
