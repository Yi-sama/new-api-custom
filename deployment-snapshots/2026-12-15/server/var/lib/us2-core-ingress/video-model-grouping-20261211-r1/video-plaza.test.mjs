import assert from 'node:assert/strict';
import { buildRows, mergeResolutionRows, money } from './video-plaza.mjs';

const vendor = { id: 'other', name: 'Other' };
const row = (id, resolution, base, extra = {}) => ({
  id, vendor, unit: 'second', currency: 'USD', durations: [5, 10, 15],
  prices: new Map([[resolution, { base, reference: null, extra: null, modelId: id }]]),
  ...extra,
});
const originals = [row('BBseadanco2.0-480', '480p', .18), row('BBseadanco2.0-720', '720p', .28)];
const merged = mergeResolutionRows(originals);
assert.equal(merged.length, 1);
assert.equal(merged[0].id, 'BBseadanco2.0');
assert.deepEqual(merged[0].modelIds, originals.map(item => item.id));
assert.equal(merged[0].prices.get('480p').base, .18);
assert.equal(merged[0].prices.get('720p').base, .28);
assert.equal(originals[0].prices.size, 1);
assert.equal(originals[0].id, 'BBseadanco2.0-480');
for (const extra of [
  { unit: 'request' }, { currency: 'CNY' }, { durations: [5, 10] },
  { vendor: { id: 'other-route' } },
]) assert.equal(mergeResolutionRows([originals[0], { ...originals[1], ...extra }]).length, 2);
assert.equal(mergeResolutionRows([originals[0], row('BBseadanco2.0-720', '480p', .28)]).length, 2);
assert.equal(mergeResolutionRows([row('happywan-480', '480p', .28), row('happywan-720-nv', '720p', .38)]).length, 2);
assert.equal(mergeResolutionRows([row('sd2.5-full-720p-tn', '720p', 5.5), row('sd2.5-full-1080p-tn', '1080p', 8)])[0].id, 'sd2.5-full-tn');
assert.equal(mergeResolutionRows([row('H3-2K', '2k', .16)])[0].id, 'H3-2K');

const models = originals.map(item => ({ id: item.id, parameters: { resolutions: [...item.prices.keys()] } }));
const pricing = { data: originals.map(item => ({
  model_name: item.id, enable_groups: ['video'],
  video_pricing: { currency: 'USD', unit: 'second', duration_seconds: item.durations,
    prices: [...item.prices].map(([resolution, price]) => ({ resolution, price_per_second: price.base })) },
})) };
const helpers = { videoGroups: () => [{ id: 'video', ratio: 2, models }],
  parameterProfile: model => model.parameters, modelVendor: () => vendor };
const result = buildRows({}, pricing, 'video', helpers);
assert.equal(result.length, 1);
assert.equal(result[0].prices.get('720p').base, .56);
assert.equal(result[0].prices.get('720p').modelId, originals[1].id);
assert.equal(result[0].prices.get('720p').reference, null);
assert.deepEqual(buildRows({}, pricing, 'missing', helpers), []);
assert.equal(money(.18, 'USD', 'second'), '0.18$/秒');
console.log('PASS: resolution grouping, preserved prices/IDs, incompatible variants, scoped group pricing');
