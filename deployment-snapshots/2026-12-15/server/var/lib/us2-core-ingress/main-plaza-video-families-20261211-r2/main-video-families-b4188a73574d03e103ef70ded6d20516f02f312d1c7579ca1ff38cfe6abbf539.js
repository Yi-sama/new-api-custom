import { videoFamilies } from "/site/pricing/video-families-9b18cd0b399db6911be1d9299c5146604181aca7ec15955a9d6f7f66786e1098.js";

export function mergePlazaVideos(rows) {
  const videos = rows.filter(row => row.kind === 'video');
  const models = videos.map(row => ({ ...row.m, id: row.name, row }));
  const profile = model => ({
    resolutions: model.video_pricing?.prices.map(price => price.resolution) || [],
    durations: [...model.video_pricing?.duration_seconds || []].sort((a, b) => a - b),
    groups: [...model.enable_groups].sort(),
    endpoints: [...model.supported_endpoint_types || []].sort(),
    pending: !!model.pricing_pending,
    description: (model.description || '').replace(/\b(480p?|720p?|768p?|1080p?|2k|4k)\b/gi, '{resolution}'),
  });
  const families = videoFamilies(models, { data: videos.map(row => row.m) }, 'video', profile);
  const merged = new Map();
  const removed = new Set();
  for (const family of families) {
    if (family.models.length < 2) continue;
    const name = rows.some(row => row.name === family.name)
      ? `${family.name} (${family.models[0].video_pricing.unit === 'second' ? '\u6309\u79d2' : '\u6309\u6761'})`
      : family.name;
    const variants = family.models.map(model => model.row).sort((a, b) =>
      (a.ours?.per ?? Infinity) - (b.ours?.per ?? Infinity) || a.name.localeCompare(b.name));
    const samples = variants.map(row => row.sample).filter(Boolean);
    const sample = samples.length ? samples.reduce((sum, item) => ({
      requests: sum.requests + item.requests, successes: sum.successes + item.successes,
    }), { requests: 0, successes: 0 }) : null;
    const listed = variants.map(row => row.listed).filter(Boolean).sort().at(-1);
    merged.set(family.models[0].id, { ...variants[0], name, variants,
      listed, chg: null, history: [], sample,
      rate: sample ? sample.successes / sample.requests * 100 : null });
    for (const model of family.models.slice(1)) removed.add(model.id);
  }
  return rows.filter(row => !removed.has(row.name)).map(row => merged.get(row.name) || row);
}
