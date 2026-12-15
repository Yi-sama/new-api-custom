import { isStudioMidjourney, isStudioMidjourney2, isStudioMjVersioned, studioMjVersionsForModel, studioMjVersion } from "./studio-image-contract-shared-08f3d5b03e68b2a74d19fba8f5037f966363796a40f32811dd1baf744e80865d.js";

export const videoParameters = [
  { key: 'durations', field: 'seconds', label: '时长', numeric: true, suffix: 's' },
  { key: 'resolutions', field: 'resolution', label: '分辨率' },
  { key: 'aspect_ratios', field: 'aspect_ratio', label: '画幅' },
  { key: 'sizes', field: 'size', label: '尺寸' },
  { key: 'qualities', field: 'quality', label: '质量' },
  { key: 'modes', field: 'mode', label: '模式' },
  { key: 'fps', field: 'fps', label: '帧率', numeric: true },
  { key: 'generate_audio', field: 'generate_audio', label: '音频', boolean: true },
  { key: 'watermarks', field: 'watermark', label: '水印', boolean: true },
];

function parameterOrderValue(value, field) {
  if (typeof value === 'boolean' || typeof value === 'number') return Number(value);

  const text = String(value).trim();
  if (field === 'aspect_ratio') {
    const ratio = text.match(/^(\d+(?:\.\d+)?):(\d+(?:\.\d+)?)$/);
    return ratio ? Number(ratio[1]) / Number(ratio[2]) : null;
  }
  if (field === 'resolution' || field === 'size') {
    const dimensions = text.match(/^(\d+(?:\.\d+)?)\s*[x×]\s*(\d+(?:\.\d+)?)$/i);
    if (dimensions) return Number(dimensions[1]) * Number(dimensions[2]);
    const resolution = text.match(/^(\d+(?:\.\d+)?)\s*(k|p)?$/i);
    if (resolution) return Number(resolution[1]) * (resolution[2]?.toLowerCase() === 'k' ? 1000 : 1);
  }
  if (field === 'quality' || field === 'size') {
    const ranks = field === 'quality'
      ? ['draft', 'low', 'basic', 'standard', 'medium', 'high', 'premium', 'ultra']
      : ['small', 'compact', 'medium', 'large'];
    const rank = ranks.indexOf(text.toLowerCase());
    if (rank >= 0) return rank;
  }

  const numeric = Number(text);
  return Number.isFinite(numeric) ? numeric : null;
}

export function sortParameterValues(values, field) {
  if (field === 'mode') return [...values];
  const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
  return [...values].sort((a, b) => {
    const left = parameterOrderValue(a, field);
    const right = parameterOrderValue(b, field);
    if (left != null && right != null && left !== right) return left - right;
    if (left != null && right == null) return -1;
    if (left == null && right != null) return 1;
    return collator.compare(String(a), String(b));
  });
}

export function videoGroups(catalog) {
  return catalog.groups.map(group => ({
    ...group, models: group.models.filter(model => model.capabilities?.includes('video')),
  })).filter(group => group.models.length);
}

export function parameterProfile(model, group) {
  const parameters = model?.parameters;
  const profile = { ...parameters?.video };
  for (const [key, values] of Object.entries(parameters?.groups?.[group]?.video || {})) {
    if (Array.isArray(values) && values.length) profile[key] = values;
  }
  if (model?.video_reference?.protocol === 'gway') profile.reference_upload = model.video_reference;
  return profile;
}

const vendorBrands = [
  { id: 'bytedance', name: '字节跳动', icon: 'bytedance', match: /seedance|doubao|bytedance|字节|豆包/i },
  { id: 'alibaba', name: '阿里云', icon: 'alibaba', match: /^(?:wan|qwen)|alibaba|tongyi|阿里|通义|万相/i },
  { id: 'minimax', name: 'MiniMax', icon: 'minimax', match: /minimax|hailuo|海螺/i },
  { id: 'kling', name: '可灵', icon: 'kling', match: /kling|kuaishou|可灵|快手/i },
];

export function modelVendor(model, pricing) {
  const rate = pricing?.data?.find(item => item.model_name === model.id);
  const vendor = pricing?.vendors?.find(item => item.id === rate?.vendor_id);
  const brand = vendorBrands.find(item => item.match.test(vendor ? `${vendor.name} ${vendor.icon || ''}` : model.id));
  if (brand) return brand;
  return vendor ? { id: `vendor-${vendor.id}`, name: vendor.name, icon: 'cpu' }
    : { id: 'other', name: '其他厂商', icon: 'cpu' };
}

function formatMoney(amount, currency) {
  return new Intl.NumberFormat('zh-CN', {
    style: 'currency', currency, maximumFractionDigits: 6,
  }).format(amount);
}

export function videoPrice(model, pricing, group, resolution, hasReferenceVideo = false) {
  const rate = pricing?.data?.find(item => item.model_name === model?.id);
  const unavailable = { label: '报价未提供', detail: '' };
  if (!rate || !rate.enable_groups?.some(id => id === group?.id || id === 'all')) return unavailable;
  if (rate.billing_mode === 'tiered_expr') return { label: '动态计费', detail: '' };
  const quote = rate.video_pricing;
  if (!quote || !['second', 'request'].includes(quote.unit) ||
      !Number.isFinite(group?.ratio) || group.ratio < 0) return unavailable;
  const profile = parameterProfile(model, group.id);
  const available = profile.resolutions;
  const target = available?.includes(resolution) ? resolution
    : (profile.reference_upload ? available?.[0] : sortParameterValues(available || [], 'resolution')[0]) ?? quote.default_resolution;
  const entry = quote.prices?.find(item => item.resolution === target);
  const field = quote.unit === 'second' ? 'price_per_second' : 'price_per_request';
  const mediaField = `${field}_with_reference_video`;
  const useMediaPrice = hasReferenceVideo && quote.prices?.some(item => item[mediaField] != null);
  const amount = entry?.[useMediaPrice ? mediaField : field];
  if (typeof amount !== 'number' || !Number.isFinite(amount) || amount < 0 ||
      !Number.isFinite(amount * group.ratio)) return unavailable;
  try {
    const money = formatMoney(amount * group.ratio, quote.currency);
    return {
      label: `${money}/${quote.unit === 'second' ? '秒' : '次'}`,
      detail: [target, quote.currency, useMediaPrice ? '含参考视频' : ''].filter(Boolean).join(' · '),
      resolution: target,
      amount: amount * group.ratio,
      unit: quote.unit,
      currency: quote.currency,
    };
  } catch {
    return unavailable;
  }
}

export function videoCost(quote, seconds) {
  if (quote.amount == null) return { label: quote.label, detail: quote.detail };
  const count = quote.unit === 'second' ? seconds : 1;
  const amount = quote.amount * count;
  if (!Number.isFinite(count) || count <= 0 || !Number.isFinite(amount)) {
    return { label: '费用待确认', detail: '当前模型未提供有效的计费时长' };
  }
  return {
    label: formatMoney(amount, quote.currency),
    detail: `${quote.label} × ${count}${quote.unit === 'second' ? '秒' : '次'} · ${quote.detail} · 以实际结算为准`,
    amount,
  };
}

export function sortVideoModels(models, pricing, group, resolution) {
  const order = { request: 0, second: 1 };
  return models.map(model => ({ model, quote: videoPrice(model, pricing, group, resolution) }))
    .sort((a, b) => {
      const rank = (order[a.quote.unit] ?? 2) - (order[b.quote.unit] ?? 2);
      if (rank) return rank;
      if (a.quote.amount == null || b.quote.amount == null) return 0;
      return a.quote.currency.localeCompare(b.quote.currency) || a.quote.amount - b.quote.amount;
    }).map(item => item.model);
}

export function collectParameters(profile, values) {
  const result = {};
  for (const spec of videoParameters) {
    const allowed = profile[spec.key];
    if (!Array.isArray(allowed) || !allowed.length) continue;
    const value = values[spec.field];
    if (!allowed.includes(value)) throw new Error(`${spec.label}不在当前模型允许的范围内`);
    result[spec.field] = value;
  }
  return result;
}

const imageQualities = ['low', 'medium', 'high'];
const imageResolutions = ['1K', '2K', '4K'];
const imageRatios = ['auto', '1:1', '2:3', '3:2', '3:4', '4:3', '4:5', '5:4', '9:16', '16:9', '21:9'];
// https://developers.openai.com/api/docs/guides/image-generation (checked 2026-11-24).
// Do not infer capability from a GPT-looking alias.
const customSizeGptImages = new Set([
  'gpt-image-2', 'gpt-image-2.5-flare', 'gpt-image-2.5-sunburst',
  'gpt-image-2.6-flare', 'gpt-image-2.6-sunburst',
]);
const gptImageCounts = Array.from({ length: 10 }, (_, index) => index + 1);
const presetSizeGptImages = new Set(['gpt-image-1', 'gpt-image-1-mini', 'gpt-image-1.5', 'gpt-image-1.5-2025-12-16']);
const extendedGptQualities = ['xhigh', 'max'];
// OSODM /docs/model pages describe its gateway, not the vendors' native APIs.
const grokBase = 'grok-imagine-image', grok2 = 'grok-imagine-image-2.0', grokText = `${grok2}-文生`;
const grokImages = new Set([grokBase, grok2, grokText]);
const grokRatios = imageRatios.filter(ratio => ratio !== '4:5' && ratio !== '5:4');
const ratioSizeImages = new Set(['seedream-5.0-pro', 'gemini-3-pro-image-preview', 'gemini-3.1-flash-image-preview', 'gemini-nano-banana-3', 'nano-banana-2.1']);
// Official Ark fallback for the three routes without a channel-specific geometry table.
// The separately documented seedream-5.0-pro route above still uses OSODM's fields.
// https://docs.volcengine.com/docs/ark/image-generation-api?lang=zh
const nativeSeedreamImages = new Set(['seedream-5.5', 'seedream-5.5（A）', 'seedream-5.0-pro（A）']);
const seedreamRatios = ['1:1', '2:3', '3:2', '3:4', '4:3', '9:16', '16:9', '21:9'];
const seedreamSizes = {
  '1K':   ['1024x1024', '832x1248', '1248x832', '864x1152', '1152x864', '800x1424', '1424x800', '1568x672'],
  '1.5K': ['1536x1536', '1248x1872', '1872x1248', '1344x1792', '1792x1344', '1152x2048', '2048x1152', '2352x1008'],
  '2K':   ['2048x2048', '1664x2496', '2496x1664', '1776x2368', '2368x1776', '1584x2816', '2816x1584', '3136x1344'],
};
const mjVersions = ['8.2', '8.1', '8', '7', '6.1', '6', '5.2', '5.1', '5', 'niji-7', 'niji-6', 'niji-5'];
const imageModelId = model => (model?.id || '').split('::').at(-1);
export const isMidjourney = model => isStudioMidjourney(imageModelId(model));

function midjourneyNoTextParts(prompt) {
  const words = 'text fonts letters watermark words typography slogans signature'.split(' ');
  const exclusions = [];
  const remaining = prompt.trim().replace(/(?:^|\s+)--no(?=\s|$)([\s\S]*?)(?=\s+--[a-z][\w-]*(?:\s|$)|$)/gi, (_, value) => {
    if (value.trim()) exclusions.push(value.trim());
    return '';
  });
  const existing = new Set(exclusions.join(' ').toLowerCase().split(/[\s,]+/));
  return { remaining, exclusions, additions: words.filter(word => !existing.has(word)) };
}

export function midjourneyNoTextSuffix(prompt) {
  const { additions } = midjourneyNoTextParts(prompt);
  return additions.length ? `--no ${additions.join(' ')}` : '';
}

export function appendMidjourneyNoText(prompt) {
  const { remaining, exclusions, additions } = midjourneyNoTextParts(prompt);
  return [remaining, '--no', ...exclusions, ...additions].filter(Boolean).join(' ');
}
const isMjFullSeries = model => imageModelId(model) === 'Midjourney-全系列';

export function imageVendorKey(model) {
  if (model?.capabilities && !model.capabilities.includes('image')) return 'other';
  const id = imageModelId(model);
  if (/^gpt-image(?:-|$)/i.test(id)) return 'gpt';
  if (/^(?:seedream(?:[-_.（(]|$)|doubao[-_.].*(?:image|seedream|生图|绘图))/i.test(id)) return 'seedance';
  return 'other';
}

export function imageReferenceLimit(model) {
  const id = imageModelId(model);
  if (id === grokText) return 0;
  if (grokImages.has(id)) return 3;
  if (nativeSeedreamImages.has(id)) return 10;
  if (ratioSizeImages.has(id)) return id === 'seedream-5.0-pro' ? 10 : 14;
  if (isMidjourney(model)) return isStudioMjVersioned(id) || /^mj-/i.test(id) ? 5 : 1;
  return undefined;
}

function imageProfile(model, groupId) {
  const profile = { ...model?.parameters?.image };
  for (const [key, values] of Object.entries(model?.parameters?.groups?.[groupId]?.image || {})) {
    if (Array.isArray(values) && values.length) profile[key] = values;
  }
  return profile;
}

function imageDimensions(value) {
  const match = String(value).match(/^(\d+)[x×](\d+)$/i);
  const dimensions = match?.slice(1).map(Number);
  return dimensions?.every(value => Number.isSafeInteger(value) && value > 0) ? dimensions : null;
}

function imageRatio(width, height) {
  let a = width, b = height;
  while (b) [a, b] = [b, a % b];
  return `${width / a}:${height / a}`;
}

function pixelResolution(size) {
  const [width, height] = imageDimensions(size);
  const edge = Math.max(width, height);
  return ({ 1024: '1K', 2048: '2K', 3840: '4K', 4096: '4K' })[edge] || null;
}

function validGptPixels(width, height) {
  const pixels = width * height;
  return width > 0 && height > 0 && width % 16 === 0 && height % 16 === 0 &&
    Math.max(width, height) <= 3840 && Math.max(width, height) / Math.min(width, height) <= 3 &&
    pixels >= 655360 && pixels <= 8294400;
}

function gptImageSize(id, resolution, ratio) {
  if (resolution === 'auto' || ratio === 'auto') {
    return resolution === 'auto' && ratio === 'auto' ? 'auto' : null;
  }
  const classic = resolution === '1K' && ({ '1:1': '1024x1024', '2:3': '1024x1536', '3:2': '1536x1024' })[ratio];
  if (classic || presetSizeGptImages.has(id)) return classic || null;
  const edge = { '1K': 1024, '2K': 2048, '4K': 3840 }[resolution];
  const parts = ratio.split(':').map(Number);
  if (!edge || parts.length !== 2 || parts.some(value => !Number.isSafeInteger(value) || value <= 0)) return null;
  const [rw, rh] = imageRatio(...parts).split(':').map(Number);
  // 1K is a tier: on a wide canvas its nearest valid grid size can exceed 1024px.
  // Higher tiers stay at the requested long edge; never shrink a 4K pair to fit the budget.
  const steps = edge / (16 * Math.max(rw, rh));
  const unit = (resolution === '1K'
    ? Math.max(Math.round(steps), Math.ceil(Math.sqrt(655360 / (rw * rh)) / 16))
    : Math.floor(steps)) * 16;
  const width = rw * unit, height = rh * unit;
  return validGptPixels(width, height) ? `${width}x${height}` : null;
}

function imageContract(model, groupId, values, editing) {
  const id = imageModelId(model);
  const profile = imageProfile(model, groupId);
  const gpt = customSizeGptImages.has(id) || presetSizeGptImages.has(id);
  const extendedQuality = customSizeGptImages.has(id) && id !== 'gpt-image-2';
  const grok = grokImages.has(id), ratioSize = ratioSizeImages.has(id), fullMJ = isStudioMjVersioned(id);
  const nativeSeedream = nativeSeedreamImages.has(id);
  const generic = !gpt && !nativeSeedream && !grok && !ratioSize && !fullMJ;
  const fixedAuto = generic && profile.resolutions?.length === 1 && profile.resolutions[0] === 'auto';
  const autoWithSizeHints = fixedAuto && !profile.aspect_ratios?.length &&
    profile.sizes?.some(size => imageDimensions(size)) &&
    profile.sizes.every(size => size === 'auto' || imageDimensions(size));
  const version = studioMjVersion(values.mjVersion, id);
  const group = model?.parameters?.groups?.[groupId]?.image;
  const pairs = [];
  const allows = (field, ...candidates) => {
    const options = profile[field];
    if (!Array.isArray(options) || !options.length) return true;
    // The site's auto-only resolution metadata is a placeholder, not an upstream limit.
    if (options.every(value => value === 'auto') &&
        (field === 'resolutions' || (gpt && !group?.[field]?.length))) return true;
    return candidates.some(candidate => candidate != null &&
      options.some(option => String(option).toLowerCase() === String(candidate).toLowerCase()));
  };
  const add = (resolution, aspect_ratio, wire, legacy = null) => {
    if (!allows('resolutions', resolution ?? 'auto') || !allows('aspect_ratios', aspect_ratio ?? 'auto') ||
        !allows('sizes', wire.size, resolution, legacy)) return;
    pairs.push({ resolution, aspect_ratio, wire, legacy });
  };
  let qualities = profile.qualities || [];
  let counts = profile.counts?.length ? profile.counts : customSizeGptImages.has(id) ? gptImageCounts : [];
  const editUnavailable = editing && id === grokText;
  if (gpt) {
    qualities = [...imageQualities, ...(extendedQuality ? extendedGptQualities : []), 'auto'];
    for (const resolution of [...imageResolutions, null]) for (const ratio of imageRatios) {
      const size = gptImageSize(id, resolution ?? 'auto', ratio);
      if (size) add(resolution, ratio, { size });
    }
    // Keep legal, explicitly advertised non-preset sizes accessible by their real dimensions.
    if (customSizeGptImages.has(id)) for (const size of profile.sizes || []) {
      const dims = imageDimensions(size);
      if (!dims || !validGptPixels(...dims) || pairs.some(p => p.wire.size === size)) continue;
      const ratio = imageRatio(...dims), displayRatio = ratio === '7:3' ? '21:9' : ratio;
      add(null, imageRatios.includes(displayRatio) ? displayRatio : null, { size }, size);
    }
  } else if (nativeSeedream) {
    qualities = [];
    for (const [resolution, sizes] of Object.entries(seedreamSizes)) {
      add(resolution, 'auto', { size: resolution });
      seedreamRatios.forEach((ratio, i) => add(resolution, ratio, { size: sizes[i] }));
    }
  } else if (grok || ratioSize) {
    const tiers = id === grokText ? ['1K'] : grok || id === 'seedream-5.0-pro' ? ['1K', '2K'] : imageResolutions;
    qualities = grok && id !== grokBase && !editing ? ['low', 'medium', 'auto'] : [];
    counts = ratioSize ? [1] : counts;
    counts = counts.filter(n => allows('counts', n) && Number.isSafeInteger(Number(n)) && n >= 1 && n <= 10);
    for (const resolution of tiers) for (const ratio of grok ? grokRatios : imageRatios) {
      if (!editUnavailable) add(resolution, ratio, { resolution: resolution.toLowerCase(), [grok ? 'aspect_ratio' : 'size']: ratio });
    }
  } else if (fullMJ) {
    qualities = ['auto'];
    const tiers = ['8.1', '8.2'].includes(version) ? ['1K', '2K'] : ['1K'];
    for (const resolution of tiers) for (const ratio of imageRatios.slice(1)) {
      const wire = { aspect_ratio: ratio };
      if (resolution === '2K') wire.hd = true;
      else if (profile.sizes?.includes('1K')) wire.size = '1K';
      else wire.hd = false;
      add(resolution, ratio, wire);
    }
  } else if (autoWithSizeHints) {
    for (const size of profile.sizes) {
      const dimensions = imageDimensions(size);
      pairs.push(dimensions
        ? { resolution: 'auto', aspect_ratio: imageRatio(...dimensions), wire: { size }, legacy: null }
        : { resolution: 'auto', aspect_ratio: 'auto', wire: {}, legacy: null });
    }
  } else {
    const declaredRatios = profile.aspect_ratios || [];
    const ratios = declaredRatios.length ? declaredRatios : [null];
    const sizes = (profile.sizes || []).filter(size => size !== 'auto');
    if (sizes.length) {
      for (const size of sizes) {
        const dimensions = imageDimensions(size);
        if (dimensions) {
          const reduced = imageRatio(...dimensions), ratio = reduced === '7:3' ? '21:9' : reduced, tier = pixelResolution(size);
          add(tier, imageRatios.includes(ratio) ? ratio : null, { size }, tier && imageRatios.includes(ratio) ? null : size);
        } else {
          const tier = imageResolutions.find(value => value === String(size).toUpperCase());
          for (const ratio of ratios) add(tier ?? null, ratio, { size, ...(ratio ? { aspect_ratio: ratio } : {}) }, tier ? null : size);
        }
      }
    } else {
      const tiers = profile.resolutions || [];
      for (const tier of tiers.length ? tiers : [null]) for (const ratio of ratios) {
        add(tier == null ? null : tier === 'auto' ? tier : String(tier).toUpperCase(), ratio,
          { ...(tier == null || fixedAuto ? {} : { resolution: tier }), ...(ratio ? { aspect_ratio: ratio } : {}) });
      }
    }
  }
  const preferredResolution = nativeSeedream ? '2K' : '1K';
  const preferredRatio = nativeSeedream ? 'auto' : '1:1';
  if (!autoWithSizeHints) pairs.sort((a, b) => Number(!!a.legacy) - Number(!!b.legacy) ||
    Number(b.resolution === preferredResolution) - Number(a.resolution === preferredResolution) ||
    Number(b.aspect_ratio === preferredRatio) - Number(a.aspect_ratio === preferredRatio) ||
    Number(b.aspect_ratio === '16:9') - Number(a.aspect_ratio === '16:9'));
  if (profile.sizes?.length && !pairs.some(p => p.wire.size === 'auto')) {
    const presets = pairs.filter(p => !p.legacy && imageDimensions(p.wire.size));
    const reachable = new Set(presets.slice(0, 1));
    for (const a of reachable) for (const b of presets) {
      if (a.resolution === b.resolution || a.aspect_ratio === b.aspect_ratio) reachable.add(b);
    }
    // When no single-axis path connects the explicit presets, select their actual pixel sizes.
    if (reachable.size < presets.length) for (const p of presets) p.legacy = p.wire.size;
  }
  qualities = qualities.filter(quality => allows('qualities', quality));
  return { id, gpt, extendedQuality, nativeSeedream, pairs, qualities, counts, version, editUnavailable, generic, fixedAuto, autoWithSizeHints };
}

const hasChoice = value => value != null && value !== '';
function imageSelection(contract, values) {
  const { pairs, qualities } = contract;
  const pair = pairs.find(p =>
    (!hasChoice(values.size) || p.wire.size === values.size) &&
    (!hasChoice(values.resolution) || values.resolution === p.resolution ||
      (contract.gpt && values.resolution === 'auto' && p.wire.size === 'auto')) &&
    (!hasChoice(values.aspect_ratio) || values.aspect_ratio === p.aspect_ratio));
  const quality = hasChoice(values.quality) ? qualities.find(value => value === values.quality)
    : qualities.find(value => value === 'medium') ?? qualities[0];
  return { pair, quality };
}

export function imageGroups(catalog) {
  return (catalog?.groups || []).map(group => ({
    ...group, models: group.models.filter(model => model.capabilities?.includes('image')),
  })).filter(group => group.models.length);
}

export function imageControls(model, groupId, values = {}, { editing = false } = {}) {
  const contract = imageContract(model, groupId, values, editing);
  const { pairs, qualities, counts } = contract;
  const selected = imageSelection(contract, values);
  // An explicit legacy-size selection replaces the previous geometry on the form, not on the wire.
  const pair = selected.pair ?? (hasChoice(values.size) ? pairs.find(p => p.legacy === values.size) : undefined);
  const quality = selected.quality;
  const labels = { low: '低', medium: '中', high: '高', xhigh: '超高', max: '最高', auto: '自动' };
  function choice(key, value) {
    const option = { value, label: key === 'resolution' && value === 'auto' && contract.fixedAuto ? '自动（模型固定）' : labels[value] || value };
    const disabled = reason => ({ ...option, disabled: true, reason });
    if (contract.editUnavailable) return disabled('此型号仅支持文生图');
    if (key === 'quality') return qualities.includes(value) ? option : disabled(
      contract.id === grok2 && editing ? '此渠道的图生图不支持质量设置' : '当前模型或参数组未提供此质量');
    const other = key === 'resolution' ? 'aspect_ratio' : 'resolution';
    const candidates = pairs.filter(p => p[key] === value && (p.legacy == null || p.legacy === pair?.legacy));
    let next = candidates.find(p => p[other] === pair?.[other]);
    if (!next && (!pair || (contract.gpt && (pair.wire.size === 'auto' || (key === 'aspect_ratio' && value === 'auto'))))) {
      next = candidates[0];
    }
    if (!next) return disabled('当前模型或参数组不支持此分辨率与比例组合');
    if (next[other] !== pair?.[other] || next.legacy !== pair?.legacy) {
      option.patch = { [other]: next[other], ...(next.legacy !== pair?.legacy ? { size: next.legacy } : {}) };
      option.reason = next.wire.size === 'auto' ? '自动尺寸：分辨率和比例均由模型选择'
        : `同时选择 ${next.resolution || ''} ${next.aspect_ratio || ''}`.trim();
    }
    if (contract.gpt || contract.nativeSeedream) {
      const size = next.wire.size;
      const dimensions = imageDimensions(size);
      const experimental = contract.id.startsWith('gpt-image-2.5-') &&
        dimensions && dimensions[0] * dimensions[1] > 2560 * 1440;
      option.reason = [option.reason, `提交尺寸：${size}${experimental ? '；此尺寸在 GPT-2.5 中为实验性支持' : ''}`].filter(Boolean).join('；');
    }
    return option;
  }
  const declared = (key, defaults) => contract.generic
    ? [...new Set([...defaults, ...pairs.map(pair => pair[key]).filter(Boolean)])] : defaults;
  const controls = [
    ['quality', '质量', contract.generic ? [...new Set([...imageQualities, ...qualities.filter(value => value !== 'auto')])] : contract.extendedQuality ? [...imageQualities, ...extendedGptQualities] : imageQualities, quality],
    ['resolution', '分辨率', declared('resolution', contract.nativeSeedream ? Object.keys(seedreamSizes) : imageResolutions), pair?.resolution],
    ['aspect_ratio', '比例', declared('aspect_ratio', imageRatios), pair?.aspect_ratio],
  ].map(([key, label, choices, selection]) => {
    const options = choices.map(value => choice(key, value));
    const enabled = options.filter(o => !o.disabled);
    const value = enabled.some(o => o.value === selection) ? selection : null;
    const reason = contract.editUnavailable ? '此型号仅支持文生图'
      : key === 'resolution' && pair?.legacy && value == null ? `由所选尺寸 ${pair.legacy} 决定`
      : key === 'aspect_ratio' && contract.autoWithSizeHints ? '比例按尺寸提示提交，实际分辨率由模型决定。'
      : !enabled.length ? '使用模型默认值；此模型或参数组未提供可选档位'
        : !value && key === 'resolution' && pair?.wire.size === 'auto' ? '自动尺寸，由模型选择分辨率'
          : !value && key === 'quality' && quality === 'auto' ? '使用模型默认质量（自动）'
          : enabled.length === 1 ? '当前模型或参数组仅支持此选项' : null;
    return { key, label, options, value, fixed: enabled.length <= 1, ...(reason ? { reason } : {}) };
  });
  if (isStudioMjVersioned(imageModelId(model))) {
    controls.push({
      key: 'mjVersion', label: 'MJ 版本',
      options: studioMjVersionsForModel(imageModelId(model)).map(value => ({
        value, label: value.startsWith('niji-') ? `Niji ${value.slice(5)}` : `v${value}`,
        ...(pair?.resolution === '2K' && !['8.1', '8.2'].includes(value)
          ? { disabled: true, reason: '此版本不支持 2K 高清；请先选择 1K' } : {}),
      })),
      value: contract.version,
    });
  }
  const legacy = [...new Set(pairs.map(p => p.legacy).filter(Boolean))];
  if (legacy.length) {
    const options = legacy.map(value => ({ value, label: String(value) }));
    if (pairs.some(p => !p.legacy)) options.unshift({ value: '', label: '使用所选分辨率' });
    controls.push({ key: 'size', label: '指定尺寸', options, value: pair?.legacy ?? '', fixed: options.length === 1 });
  }
  const displayCounts = isMidjourney(model) ? [4] : counts.length ? counts : [1];
  const countSuffix = displayCounts.length > 1 ? '' : isMidjourney(model) || counts.length ? '（固定）' : '（默认）';
  if (model && !contract.editUnavailable) controls.push({
    key: 'n', label: '生成张数', options: displayCounts.map(value => ({ value, label: `${value} 张${countSuffix}` })),
    value: displayCounts.find(n => String(n) === String(values.n ?? 1)) ?? displayCounts[0], fixed: displayCounts.length === 1,
  });
  return controls;
}

export function imageParameters(model, groupId, values = {}, { editing = false } = {}) {
  const contract = imageContract(model, groupId, values, editing);
  if (contract.editUnavailable) return {};
  const { pair, quality } = imageSelection(contract, values);
  if (!pair && [values.size, values.resolution, values.aspect_ratio].some(hasChoice)) {
    throw new Error('尺寸、分辨率与比例组合不在当前模型允许的范围内');
  }
  if (!quality && hasChoice(values.quality) && !(editing && contract.id === grok2)) {
    throw new Error('质量不在当前模型允许的范围内');
  }
  const result = { ...pair?.wire, ...(quality ? { quality } : {}) };
  if (isMidjourney(model)) {
    // One task returns a fixed set; the display count is not a request parameter.
    if (isStudioMjVersioned(imageModelId(model))) {
      const { version } = contract;
      if (version.startsWith('niji-')) result.niji_version = version.slice(5);
      else result.version = version;
    }
  } else if (contract.counts.length) {
    const n = contract.counts.find(n => String(n) === String(values.n ?? 1));
    if (n == null && hasChoice(values.n)) throw new Error('数量不在当前模型允许的范围内');
    result.n = n ?? contract.counts[0];
  } else if (hasChoice(values.n) && String(values.n) !== '1') {
    throw new Error('数量不在当前模型允许的范围内');
  }
  return result;
}

function imageMoney(amount, symbol) {
  const text = amount === 0 ? '0' : amount < 0.0001 ? '<0.0001'
    : amount.toFixed(4).replace(/0+$/, '').replace(/\.$/, '');
  return symbol + text;
}

export function imagePrice(model, pricing, group) {
  const unavailable = { label: '报价未提供', detail: '' };
  const rate = pricing?.data?.find(item => item?.model_name === model?.id);
  if (!model?.capabilities?.includes('image') || !rate ||
      !rate.enable_groups?.some(id => id === group?.id || id === 'all')) return unavailable;
  if (rate.billing_mode === 'tiered_expr') return { label: '动态计费', detail: '' };
  if (rate.quota_type === 0) return { label: '按用量计费', detail: '' };
  if (rate.quota_type !== 1) return unavailable;
  const display = pricing.imageCurrency;
  if (!Number.isFinite(group?.ratio) || group.ratio < 0 ||
      !Number.isFinite(rate.model_price) || rate.model_price < 0 ||
      !['USD', 'CNY', 'CUSTOM'].includes(display?.currency) ||
      !Number.isFinite(display.rate) || display.rate <= 0 ||
      typeof display.symbol !== 'string' || !display.symbol.trim()) return unavailable;
  const amount = rate.model_price * group.ratio * display.rate;
  if (!Number.isFinite(amount)) return unavailable;
  return {
    label: `${imageMoney(amount, display.symbol)}/张`,
    detail: display.currency,
    amount, unit: 'image', currency: display.currency, symbol: display.symbol,
  };
}

export function imageCost(quote, parameters = {}, model) {
  if (quote.amount == null) return { label: quote.label, detail: quote.detail };
  const count = isMidjourney(model) ? 4 : Number(parameters.n ?? 1);
  let multiplier = 1;
  // ImageRequest.GetTokenCountMeta applies these factors only to DALL-E.
  const id = imageModelId(model);
  if (id.startsWith('dall-e')) {
    if (parameters.size === '256x256') multiplier = 0.4;
    if (parameters.size === '512x512') multiplier = 0.45;
    if (['1024x1792', '1792x1024'].includes(parameters.size)) multiplier = 2;
    if (id === 'dall-e-3' && parameters.quality === 'hd') multiplier *= multiplier === 2 ? 1.5 : 2;
  }
  const amount = quote.amount * count * multiplier;
  if (!Number.isSafeInteger(count) || count <= 0 || !Number.isFinite(amount) || amount < 0) {
    return { label: '费用待确认', detail: '当前模型未提供有效的计费数量' };
  }
  return {
    label: imageMoney(amount, quote.symbol),
    detail: `${quote.label} × ${count}张${multiplier === 1 ? '' : ` × ${multiplier}尺寸/质量倍率`} · ${quote.detail} · 以实际结算为准`,
    amount,
  };
}

export function jobProgress(job) {
  if (job.status === 'succeeded') return 100;
  if (job.progress == null || job.progress === '') return null;
  const raw = job.progress;
  const percent = typeof raw === 'string' && raw.endsWith('%');
  const number = Number(percent ? raw.slice(0, -1) : raw);
  if (!Number.isFinite(number)) return null;
  return Math.max(0, Math.min(100, number));
}
