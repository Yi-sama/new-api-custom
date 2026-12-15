import { prepareMediaPromptTranslation, studioTranslationGroup, studioTranslationModel } from '/video-canvas/history-source-dist-20261124-r1/studio-free-translation-logic-852af435c1da3bc4f3a0d9939aa6027f551f75a6b7b1d89af9c150cb38cbb10d.js';
// Same-origin, user-scoped Studio APIs. Tokens stay in memory, never in storage.
const BASE = '/api/video-studio';
let session = null;
let renewal = null;

export class ApiError extends Error {
  constructor(message, status = 0, payload = null) {
    super(message);
    this.status = status;
    this.payload = payload;
  }
}

export function notifyParent(type, extra = {}) {
  if (window.parent !== window) {
    window.parent.postMessage({ type, ...extra }, window.location.origin);
  }
}

export function trustedParentMessage(event) {
  return window.parent !== window &&
    event.origin === window.location.origin && event.source === window.parent;
}

export function readSession(value, current = null) {
  if (!value || !Number.isSafeInteger(value.user_id) || value.user_id <= 0 ||
      typeof value.username !== 'string' || typeof value.token !== 'string' || !value.token ||
      !Number.isFinite(value.expires_at) || value.expires_at <= Date.now() / 1000) {
    throw new ApiError('账号会话无效，请重新登录', 401);
  }
  if (current && (value.user_id !== current.user_id || value.username !== current.username)) {
    throw new ApiError('账号已切换，请重新打开工作台', 401);
  }
  return { user_id: value.user_id, username: value.username, token: value.token, expires_at: value.expires_at };
}

function requestSession(renew = false) {
  if (renewal) return renewal;
  renewal = new Promise((resolve, reject) => {
    const finish = (value, error) => {
      clearTimeout(timer);
      window.removeEventListener('message', receive);
      if (error) reject(error);
      else resolve(value);
    };
    const receive = event => {
      if (!trustedParentMessage(event)) return;
      if (event.data?.type === 'new-api-video-session-error') {
        finish(null, new ApiError(event.data.message || '请重新登录账号', 401));
      }
      if (event.data?.type !== 'new-api-video-session') return;
      try {
        session = readSession(event.data.session, session);
        finish(session);
      } catch (error) {
        session = null;
        window.dispatchEvent(new Event('studio-session-invalid'));
        finish(null, error);
      }
    };
    const timer = setTimeout(() => finish(null, new ApiError('账号连接超时，请重新打开工作台', 401)), 15000);
    window.addEventListener('message', receive);
    notifyParent(renew ? 'new-api-video-renew-session' : 'new-api-video-request-session');
  }).finally(() => { renewal = null; });
  return renewal;
}

export async function login() {
  if (window.parent === window) throw new ApiError('请先登录账号再打开工作台', 401);
  return requestSession();
}

async function validSession() {
  if (!session) throw new ApiError('请重新登录账号', 401);
  return session.expires_at > Date.now() / 1000 + 30 ? session : requestSession(true);
}

// The workbench hands its first-party canvas the same in-memory login as its own requests.
export function sessionForCanvas(renew) {
  return renew ? requestSession(true) : validSession();
}

async function call(path, { method = 'GET', headers = {}, body, raw = false, envelope = true, timeout = 20000, signal } = {}, renewed = false) {
  const current = await validSession();
  signal?.throwIfAborted();
  const ctrl = new AbortController();
  const abort = () => ctrl.abort();
  signal?.addEventListener('abort', abort, { once: true });
  const timer = setTimeout(() => ctrl.abort(), timeout);
  try {
    const resp = await fetch(BASE + path, {
      method, body, headers: { ...headers, authorization: `Bearer ${current.token}` },
      signal: ctrl.signal, cache: 'no-store', credentials: 'omit', redirect: 'error',
    });
    if (session?.user_id !== current.user_id || session?.username !== current.username) {
      throw new ApiError('账号已切换，请重新打开工作台', 401);
    }
    if (resp.status === 401) {
      // Never replay a billable POST after any response or transport failure.
      if (method === 'GET' && !renewed) {
        await requestSession(true);
        return call(path, { method, headers, body, raw, envelope, timeout, signal }, true);
      }
      throw new ApiError('登录已失效，请重新登录', 401);
    }
    const isJSON = (resp.headers.get('content-type') || '').includes('application/json');
    if (!resp.ok) {
      const payload = isJSON ? await resp.json() : null;
      throw new ApiError(payload?.message || payload?.error?.message || `请求失败 HTTP ${resp.status}`, resp.status, payload);
    }
    if (raw) return await resp.blob();
    if (!isJSON) throw new ApiError('服务器未返回有效数据', resp.status);
    const payload = await resp.json();
    if (!envelope) return payload;
    if (payload.success !== true || payload.data == null) {
      throw new ApiError(payload.message || '请求未成功', resp.status, payload);
    }
    return payload.data;
  } catch (error) {
    if (signal?.aborted) throw error;
    if (error.name === 'AbortError') throw new ApiError('请求超时，未重新提交');
    throw error;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener('abort', abort);
  }
}

export async function getEnvironment() {
  const response = await fetch('/video-canvas/workbench/config.json', {
    cache: 'no-store', credentials: 'omit', redirect: 'error',
  });
  if (!response.ok) throw new ApiError('无法读取工作台环境配置');
  const config = await response.json();
  if (typeof config.generation_enabled !== 'boolean' || typeof config.label !== 'string') {
    throw new ApiError('工作台环境配置无效');
  }
  return config;
}

export async function getContext() {
  const context = await call('/context');
  if (context.user_id !== session?.user_id || context.username !== session?.username) {
    throw new ApiError('账号身份校验失败', 401);
  }
  return context;
}

export async function getCatalog() {
  const data = await call('/catalog');
  if (!Array.isArray(data.groups)) throw new ApiError('模型目录格式无效');
  return data;
}

export async function getPricing() {
  // Public rate card only. Account-specific multipliers come from the scoped catalog.
  const response = await fetch('/api/pricing', {
    cache: 'no-store', credentials: 'omit', redirect: 'error',
  });
  if (!response.ok) throw new ApiError(`报价读取失败 HTTP ${response.status}`, response.status);
  const payload = await response.json();
  if (payload.success !== true || !Array.isArray(payload.data) || !Array.isArray(payload.vendors)) {
    throw new ApiError(payload.message || '报价数据无效');
  }
  const pricing = { ...payload, imageCurrency: null };
  if (!payload.data.some(row => row?.quota_type === 1 && row.billing_mode !== 'tiered_expr' &&
      Number.isFinite(row.model_price) && row.model_price >= 0)) return pricing;
  // Images use the public site's display currency; video quotes retain their own currency.
  try {
    const response = await fetch('/api/status', {
      cache: 'no-store', credentials: 'omit', redirect: 'error',
    });
    if (!response.ok) return pricing;
    const status = await response.json();
    if (status?.success !== true || !status.data || typeof status.data !== 'object' || Array.isArray(status.data)) return pricing;
    const data = status.data;
    const currency = data.quota_display_type == null || data.quota_display_type === '' ? 'USD' : data.quota_display_type;
    const rate = currency === 'CNY' ? data.usd_exchange_rate : currency === 'CUSTOM' ? data.custom_currency_exchange_rate : 1;
    const symbol = currency === 'CNY' ? '¥' : currency === 'CUSTOM' ? data.custom_currency_symbol : '$';
    if (['USD', 'CNY', 'CUSTOM'].includes(currency) && Number.isFinite(rate) && rate > 0 &&
        typeof symbol === 'string' && symbol.trim()) pricing.imageCurrency = { currency, rate, symbol };
  } catch {
    // A missing public currency must not discard otherwise valid video pricing.
  }
  return pricing;
}

export function validateVideoReferences(parameters, files, upload) {
  if (parameters.mode === 'text' && files.length) throw new ApiError('文生视频不能携带参考素材', 400);
  if (!upload) {
    if (files.some(file => !file.type.startsWith('image/'))) throw new ApiError('所选模型没有开放参考视频或音频', 400);
    return;
  }
  const kinds = { image: 'images', video: 'videos', audio: 'audios' };
  if (parameters.mode === 'frames' && (files.length !== 2 || files.some(file => !file.type.startsWith('image/')))) {
    throw new ApiError('首尾帧模式需要两张图片，依次作为首帧和尾帧', 400);
  }
  if (files.length > upload.max_files || files.some(file => !file.size || file.size > upload.max_file_bytes ||
      !upload[kinds[file.type.split('/')[0]]]) || Object.entries(kinds).some(([kind, key]) =>
        files.filter(file => file.type.startsWith(`${kind}/`)).length > upload[key])) {
    throw new ApiError('参考素材超出当前模型支持的数量、类型或文件大小', 400);
  }
}

export async function submitVideoJob({ prompt, model, group, parameters, referenceFiles = [], videoUpload, idempotencyKey }) {
  validateVideoReferences(parameters, referenceFiles, videoUpload);
  const form = new FormData();
  form.set('prompt', prompt);
  form.set('model', model);
  for (const [key, value] of Object.entries(parameters)) form.set(key, String(value));
  if (videoUpload?.protocol === 'gway') {
    form.set('studio_video_upload', videoUpload.protocol);
    if (parameters.mode === 'frames' && videoUpload.frame_ratio === 'adaptive') {
      form.delete('aspect_ratio');
      form.delete('size');
    }
    referenceFiles.forEach((file, index) => {
      const field = parameters.mode === 'frames' ? (index ? 'end_frame' : 'first_frame')
        : ({ video: 'reference_video', audio: 'reference_audio' })[file.type.split('/')[0]] || 'input_reference';
      form.append(field, file, file.name);
    });
  } else {
    for (const file of referenceFiles) form.append('input_reference', file, file.name);
  }
  const job = await call('/jobs/videos', {
    method: 'POST',
    headers: { 'X-New-Api-Group': encodeURIComponent(group), 'Idempotency-Key': idempotencyKey, 'X-Studio-Source': 'workbench' },
    body: form,
  });
  if (typeof job.id !== 'string' || !job.id || job.kind !== 'video' || typeof job.status !== 'string') {
    throw new ApiError('提交回执无效，请查询原请求');
  }
  return job;
}

export async function getJob(id) {
  const job = await call(`/jobs/${encodeURIComponent(id)}`);
  if (typeof job.id !== 'string' || job.kind !== 'video' || typeof job.status !== 'string') {
    throw new ApiError('视频任务数据无效');
  }
  return job;
}

export async function getJobResult(id) {
  const blob = await call(`/jobs/${encodeURIComponent(id)}/result`, { raw: true, timeout: 120000 });
  if (!blob.size || !blob.type.startsWith('video/')) throw new ApiError('服务器未返回有效视频');
  return blob;
}

const nativeSeedreamImages = new Set(['seedream-5.5', 'seedream-5.5（A）', 'seedream-5.0-pro（A）']);
const osodmJsonImageModels = new Set(['seedream-5.0-pro', 'gemini-3-pro-image-preview', 'gemini-3.1-flash-image-preview']);

export function validateImageRequest({ prompt, model, referenceFiles = [] }) {
  const id = (model || '').split('::').at(-1);
  if (referenceFiles.length && id === 'grok-imagine-image-2.0-文生') {
    throw new ApiError('这个模型只支持文生图，请移除参考图或切换模型', 400);
  }
  const referenceLimit = nativeSeedreamImages.has(id) ? 10 : { 'grok-imagine-image': 3, 'grok-imagine-image-2.0': 3,
    'seedream-5.0-pro': 10, 'gemini-3-pro-image-preview': 14, 'gemini-3.1-flash-image-preview': 14 }[id];
  if (referenceLimit && referenceFiles.length > referenceLimit) throw new ApiError(`当前模型最多接受 ${referenceLimit} 张参考图`, 400);
  if (!/^(?:midjourney|mj)(?:$|[-_.\s])/i.test(id)) return;
  const fullSeries = id === 'Midjourney-全系列';
  const maxPrompt = fullSeries ? 32768 : 750;
  const maxReferences = fullSeries || /^mj-/i.test(id) ? 5 : 1;
  if (Array.from(prompt || '').length > maxPrompt) {
    throw new ApiError(`Midjourney 提示词不能超过 ${maxPrompt} 个字符`, 400, { success: false });
  }
  if (referenceFiles.length > maxReferences) {
    throw new ApiError(`当前 Midjourney 模型最多接受 ${maxReferences} 张参考图`, 400, { success: false });
  }
}

export async function submitImageJob({ prompt, model, group, parameters, referenceFiles = [], idempotencyKey }) {
  validateImageRequest({ prompt, model, referenceFiles });
  if (typeof idempotencyKey !== 'string' || !idempotencyKey.trim()) {
    throw new ApiError('请提供图片生成请求编号');
  }
  let body;
  let path = '/jobs/images/generations';
  const headers = { 'X-New-Api-Group': encodeURIComponent(group), 'Idempotency-Key': idempotencyKey, 'X-Studio-Source': 'workbench' };
  const id = (model || '').split('::').at(-1);
  const nativeSeedream = nativeSeedreamImages.has(id);
  if (referenceFiles.length && (nativeSeedream || osodmJsonImageModels.has(id))) {
    const owner = session;
    const images = await Promise.all(referenceFiles.map(file => new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(reader.result);
      reader.onerror = reader.onabort = () => reject(new ApiError('参考图读取失败，尚未提交', 400));
      reader.readAsDataURL(file);
    })));
    if (!owner || session?.user_id !== owner.user_id || session?.username !== owner.username) throw new ApiError('账号已切换，尚未提交', 401);
    headers['content-type'] = 'application/json';
    // Ark uses image for both single and multiple references; known OSODM routes use images for the latter.
    const references = images.length === 1 ? { image: images[0] } : nativeSeedream ? { image: images } : { images };
    body = JSON.stringify({ ...parameters, prompt, model, ...references });
  } else if (referenceFiles.length) {
    path = '/jobs/images/edits';
    body = new FormData();
    body.set('prompt', prompt);
    body.set('model', model);
    for (const [key, value] of Object.entries(parameters)) body.set(key, String(value));
    const field = referenceFiles.length > 1 ? 'image[]' : 'image';
    for (const file of referenceFiles) body.append(field, file, file.name);
  } else {
    headers['content-type'] = 'application/json';
    body = JSON.stringify({ ...parameters, prompt, model });
  }
  const job = await call(path, {
    method: 'POST', headers, body,
  });
  if (typeof job.id !== 'string' || !job.id || job.kind !== 'image' || typeof job.status !== 'string') {
    throw new ApiError('图片提交回执无效，请查询原请求');
  }
  return job;
}

export async function getImageJob(id) {
  const job = await call(`/jobs/${encodeURIComponent(id)}`);
  if (typeof job.id !== 'string' || !job.id || job.kind !== 'image' || typeof job.status !== 'string') {
    throw new ApiError('图片任务数据无效');
  }
  return job;
}

export async function getImageJobResult(id, assetIndex = 0) {
  if (!Number.isInteger(assetIndex) || assetIndex < 0 || assetIndex >= 128) {
    throw new ApiError('图片结果序号无效');
  }
  const results = await readImageResultList(id);
  if (!results[assetIndex]) {
    throw new ApiError('图片任务暂无可读取的结果');
  }
  return readImageAsset(id, assetIndex);
}

async function readImageResultList(id) {
  const result = await call(`/jobs/${encodeURIComponent(id)}/result`, { envelope: false, timeout: 120000 });
  if (!Array.isArray(result?.data) || !result.data.length || result.data.length > 128 ||
      result.data.some(item => !item)) throw new ApiError('图片任务暂无可读取的结果');
  return result.data;
}

async function readImageAsset(id, assetIndex) {
  // Assets are authenticated local paths; never follow provider URLs from the result body.
  const blob = await call(`/jobs/${encodeURIComponent(id)}/assets/${assetIndex}`, { raw: true, timeout: 120000 });
  if (!blob.size || !['image/png', 'image/jpeg', 'image/webp', 'image/gif'].includes(blob.type)) {
    throw new ApiError('服务器未返回支持的图片');
  }
  return blob;
}

export async function getImageResults(id) {
  const results = await readImageResultList(id);
  const blobs = [];
  for (let index = 0; index < results.length; index++) blobs.push(await readImageAsset(id, index));
  return blobs;
}

export function jobSource(job) {
  if (job?.parameters == null || !Object.hasOwn(job.parameters, '_studio_source')) return 'legacy';
  const source = job?.parameters?._studio_source;
  return source === 'canvas' || source === 'workbench' ? source : null;
}

export async function listJobs({ page = 1, requestId, kind = 'video', source = 'workbench' } = {}) {
  if (!['video', 'image'].includes(kind)) throw new ApiError('不支持的任务类型');
  if (!['workbench', 'legacy'].includes(source)) throw new ApiError('不支持的历史来源');
  const query = new URLSearchParams({ kind, p: String(page), page_size: '20', source });
  if (requestId) query.set('request_id', requestId);
  const data = await call(`/jobs?${query}`);
  if (data.source !== source) throw new ApiError('服务器未确认请求的历史来源，请更新 API 后重试');
  if (!Array.isArray(data.items) || !Number.isFinite(data.total)) throw new ApiError('历史任务数据无效');
  if (data.items.some(job => job?.kind !== kind || jobSource(job) !== source ||
      (requestId && job.request_id !== requestId))) {
    throw new ApiError('历史任务来源、类型或请求编号与请求不符，请更新 API 后重试');
  }
  return data;
}

function readHistory(data) {
  if (!Number.isSafeInteger(data.revision) || data.revision < 0 ||
      data.manifest?.version !== 1 || !Array.isArray(data.manifest.conversations) ||
      !Array.isArray(data.manifest.hidden_job_ids) || !Array.isArray(data.jobs)) {
    throw new ApiError('对话记录格式无效，未覆盖已有记录');
  }
  return data;
}

export async function getHistory() {
  return readHistory(await call('/workbench/history'));
}

export async function saveHistory(baseRevision, manifest) {
  return readHistory(await call('/workbench/history', {
    method: 'PUT', headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ baseRevision, manifest }),
  }));
}

function readCanvas(data) {
  if (!Number.isSafeInteger(data.revision) || data.revision < 0 ||
      (data.manifest !== null && (data.manifest?.version !== 1 || !Array.isArray(data.manifest.projects)))) {
    throw new ApiError('画布数据格式无效，未覆盖已有画布');
  }
  return data;
}

export async function getCanvas() {
  return readCanvas(await call('/workbench/canvas'));
}

export async function saveCanvas(baseRevision, manifest) {
  return readCanvas(await call('/workbench/canvas', {
    method: 'PUT', headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ baseRevision, manifest }),
  }));
}

export async function putCanvasFile(key, file, sha256) {
  return call(`/workbench/files/${encodeURIComponent(key)}`, {
    method: 'PUT',
    headers: { 'content-type': file.type || 'application/octet-stream', 'X-Content-SHA256': sha256 },
    body: file,
  });
}

export async function getCanvasFile(key) {
  return call(`/workbench/files/${encodeURIComponent(key)}`, { raw: true });
}

export async function translatePrompt(catalog, prompt, signal) {
  const translation = prepareMediaPromptTranslation(prompt);
  if (!translation) return prompt;
  const group = catalog?.groups.find(item => item.id === studioTranslationGroup && item.ratio === 0 &&
    item.models.some(model => model.id === studioTranslationModel && model.capabilities.includes('text')));
  if (!group) throw new ApiError('免费翻译暂不可用，已保留原提示词。');
  let payload;
  try {
    payload = await call('/v1/chat/completions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-New-Api-Group': encodeURIComponent(group.id), 'X-Studio-Free-Translation': '1' },
      envelope: false, signal, body: JSON.stringify(translation.body),
    });
  } catch (error) {
    if (signal.aborted) throw error;
    if ([403, 429, 503].includes(error.status)) throw new ApiError('免费翻译暂不可用，已保留原提示词。', error.status);
    throw error;
  }
  const translated = translation.complete(payload);
  if (translated === null) throw new ApiError('译文不完整，已保留原提示词。');
  return translated;
}
