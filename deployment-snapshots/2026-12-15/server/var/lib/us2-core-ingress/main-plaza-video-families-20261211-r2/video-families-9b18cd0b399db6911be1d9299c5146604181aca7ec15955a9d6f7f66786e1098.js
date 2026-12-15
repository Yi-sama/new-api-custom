const resolutionSegment = /-(480p?|720p?|768p?|1080p?|2k|4k)(?=-|$)/ig;

export const videoFamilyName = id => String(id).replace(resolutionSegment, '');

function stable(value) {
  if (Array.isArray(value)) return value.map(stable);
  if (value && typeof value === 'object') {
    return Object.fromEntries(Object.keys(value).sort().map(key => [key, stable(value[key])]));
  }
  return value;
}

export function videoFamilies(models, pricing, groupId, profileOf) {
  const rates = new Map((pricing?.data || []).map(rate => [rate.model_name, rate]));
  const buckets = new Map();
  const output = [];
  for (const model of new Map(models.map(item => [item.id, item])).values()) {
    const rate = rates.get(model.id);
    const quote = rate?.video_pricing;
    const profile = profileOf(model, groupId) || {};
    const resolutions = [...new Set(profile.resolutions?.length ? profile.resolutions
      : quote?.prices?.map(item => item.resolution) || [])];
    const familyName = videoFamilyName(model.id);
    const compatible = { ...profile };
    delete compatible.resolutions;
    const canMerge = familyName !== model.id && resolutions.length > 0 &&
      ['second', 'request'].includes(quote?.unit) && rate.billing_mode !== 'tiered_expr' &&
      rate.enable_groups?.some(id => id === groupId || id === 'all');
    const key = JSON.stringify(stable([familyName, quote?.unit, quote?.currency,
      rate?.vendor_id, rate?.tags, compatible]));
    const candidates = canMerge ? buckets.get(key) || [] : [];
    const match = candidates.find(family => resolutions.every(value => !family.resolutions.includes(value)));
    if (match) {
      match.models.push(model);
      match.resolutions.push(...resolutions);
      match.name = familyName;
    } else {
      const family = { id: model.id, name: model.id, models: [model], resolutions };
      output.push(family);
      if (canMerge) {
        candidates.push(family);
        buckets.set(key, candidates);
      }
    }
  }
  return output;
}

export function findVideoFamily(families, rawId) {
  return families.find(family => family.models.some(model => model.id === rawId)) || null;
}

export function resolveVideoFamily(family, resolution, profileOf, groupId) {
  if (!family) return null;
  if (!resolution) return family.models[0] || null;
  return family.models.find(model => {
    const available = profileOf?.(model, groupId)?.resolutions;
    if (available?.length) return available.includes(resolution);
    const named = model.id.match(/-(480p?|720p?|768p?|1080p?|2k|4k)(?=-|$)/i)?.[1];
    return named && named.replace(/p$/i, '').toLowerCase() === String(resolution).replace(/p$/i, '').toLowerCase();
  }) || (family.models.length === 1 && family.resolutions.includes(resolution) ? family.models[0] : null);
}
