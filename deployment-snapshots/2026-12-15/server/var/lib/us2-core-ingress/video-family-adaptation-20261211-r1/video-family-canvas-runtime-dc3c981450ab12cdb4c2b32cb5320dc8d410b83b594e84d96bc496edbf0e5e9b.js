import { videoFamilies, findVideoFamily, resolveVideoFamily } from './video-families-9b18cd0b399db6911be1d9299c5146604181aca7ec15955a9d6f7f66786e1098.js';

export function canvasVideoProfileOf(model, groupId) {
  const parameters = model?.parameters;
  return {
    ...parameters?.video,
    ...Object.fromEntries(Object.entries(parameters?.groups?.[groupId]?.video || {})
      .filter(([, value]) => Array.isArray(value) && value.length)),
    ...(model?.video_reference?.protocol === 'gway' ? { reference_upload: model.video_reference } : {}),
  };
}

export const canvasVideoSelection = (groupId, rawId) => `site:${encodeURIComponent(groupId)}::${rawId}`;

function selectedVideo(groups, selection) {
  if (typeof selection !== 'string' || !selection.startsWith('site:')) return null;
  const separator = selection.indexOf('::');
  if (separator < 0) return null;
  const encoded = selection.slice(5, separator);
  let groupId;
  try { groupId = decodeURIComponent(encoded); } catch { return null; }
  if (encodeURIComponent(groupId) !== encoded) return null;
  const group = groups.find(item => item.id === groupId);
  const model = group?.models.find(item => item.id === selection.slice(separator + 2)
    && item.capabilities?.includes('video'));
  return model ? { group, model } : null;
}

function familiesFor(group, pricing) {
  return videoFamilies(group.models.filter(model => model.capabilities?.includes('video')),
    { data: pricing?.prices || pricing?.data || [] }, group.id, canvasVideoProfileOf);
}

function familyResolution(family, value) {
  return family?.resolutions.find(option =>
    String(option).replace(/p$/i, '') === String(value).replace(/p$/i, '')) || value;
}

export function canvasResolveVideoConfig(groups, config, pricing) {
  const selected = selectedVideo(groups, config.model);
  if (!selected) return config;
  const family = findVideoFamily(familiesFor(selected.group, pricing), selected.model.id);
  const model = resolveVideoFamily(family, familyResolution(family, config.vquality), canvasVideoProfileOf, selected.group.id);
  if (!model || model.id === selected.model.id) return config;
  return { ...config, model: canvasVideoSelection(selected.group.id, model.id) };
}

export function canvasVideoProfile(groups, config, pricing) {
  const selected = selectedVideo(groups, config.model);
  if (!selected) return undefined;
  const profile = canvasVideoProfileOf(selected.model, selected.group.id);
  const family = findVideoFamily(familiesFor(selected.group, pricing), selected.model.id);
  if (!family || family.models.length < 2) return profile;
  const rank = value => Number.parseFloat(value) * (/k$/i.test(value) ? 1000 : 1);
  return { ...profile, resolutions: [...family.resolutions].sort((a, b) =>
    rank(a) - rank(b) || String(a).localeCompare(String(b), undefined, { numeric: true })) };
}

export function canvasVideoOptions(groups, config, pricing, allowed) {
  const permitted = new Set(allowed);
  const options = groups.flatMap(group => familiesFor(group, pricing).map(family => {
    const model = resolveVideoFamily(family, familyResolution(family, config.vquality), canvasVideoProfileOf, group.id)
      || family.models[0];
    return { value: canvasVideoSelection(group.id, model.id), name: family.name, group, family };
  })).filter(option => permitted.has(option.value));
  const nameCounts = new Map();
  for (const option of options) nameCounts.set(option.name, (nameCounts.get(option.name) || 0) + 1);
  return options.map(option => ({
    ...option,
    name: nameCounts.get(option.name) > 1
      ? `${option.name} (${option.group.description || option.group.id})` : option.name,
  }));
}
