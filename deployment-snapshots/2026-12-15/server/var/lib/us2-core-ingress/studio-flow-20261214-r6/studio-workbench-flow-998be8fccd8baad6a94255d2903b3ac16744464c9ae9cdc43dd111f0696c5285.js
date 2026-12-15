import { knownVideoInput, displayProgress, recoveryDelay, isTransient } from "./studio-video-flow-f2e6bb1be2c24f1a2d30048bc628055c46f5df38e23a48d7397449c388bc0b7a.js";
import { videoFamilies, findVideoFamily, resolveVideoFamily } from "./video-families-9b18cd0b399db6911be1d9299c5146604181aca7ec15955a9d6f7f66786e1098.js";
import { mountVideoPlaza } from '/video-canvas/history-source-dist-20261124-r1/studio-video-plaza-eede03e82a36ce6df3e62154661af6c8dadc4010b4b0313d3f0f0b2b5e670427.js';
import * as plazaHelpers from '/video-canvas/history-source-dist-20261124-r1/workbench-catalog-prompt-tools-f5e2f47538c9e10071114b39c0cd217e09522d445af1872952e8cd65b02a2ab7.js';
import { prepareStudioMjRequest } from "./studio-image-contract-shared-08f3d5b03e68b2a74d19fba8f5037f966363796a40f32811dd1baf744e80865d.js";
import * as api from '/video-canvas/history-source-dist-20261124-r1/workbench-api-notices-6116fb68ad5ea683ded93ceada5af9080cb862314320dd86d6eb05c2b0ec81a9.js';
import { videoGroups, parameterProfile, videoParameters, collectParameters, jobProgress, sortParameterValues, modelVendor, videoPrice, videoCost, sortVideoModels, imageGroups, imageControls, imageParameters, imagePrice, imageCost, imageVendorKey, isMidjourney, appendMidjourneyNoText, midjourneyNoTextSuffix } from '/video-canvas/history-source-dist-20261124-r1/workbench-catalog-prompt-tools-f5e2f47538c9e10071114b39c0cd217e09522d445af1872952e8cd65b02a2ab7.js';
import { describeStudioError, classifyStudioIssue, reviewStudioIssue, configureStudioIssueReviewer } from './studio-notice-agent-a2002e2bc3908e4dddb04b531c0553534e669bf6522186667176ef7c1b2ae101.js';
configureStudioIssueReviewer(input => api.reviewGenerationError(input), 'workbench');
window.addEventListener('studio-session-invalid', () => configureStudioIssueReviewer(null, null));

const q = id => document.getElementById(id);
let canvasFrame = null, canvasIntent = null, canvasSaving = false, canvasReady = false;
let accountForCanvas = null;
let workspace = 'create', lastProject = '', replaceAfterSave = null;
let plazaWorkspace = null;
const canvasDialog = q('canvasRoot');
const pane = q('canvasPane');
const canvasSwitcher = q('canvasSwitcher');
let canvasTabSnapshot = null;
let parkTicket = 0, parkDestination = null;
const canvasPageKey = userId => `studio:canvas-page:${userId}`;
function rememberCanvasPage() {
  if (!session) return;
  try {
    const key = canvasPageKey(session.user_id);
    if (workspace === 'canvas') sessionStorage.setItem(key, lastProject);
    else sessionStorage.removeItem(key);
  } catch { /* Navigation still works if tab storage is unavailable. */ }
}
function goToWorkspace(next) {
  if (canvasSaving) return;
  if (next === 'assets') {
    if (canvasIntent?.assets) {
      showWorkspace('assets');
      if(trustedCanvas(canvasFrame?.contentWindow)) canvasFrame.contentWindow.postMessage({type:'studio-library-refresh'},window.location.origin);
    }
    else openCanvas({assets:true});
    return;
  }
  if (workspace !== 'canvas' || !canvasReady || !trustedCanvas(canvasFrame?.contentWindow)) {
    switchView(next); return;
  }
  parkDestination=next;
  canvasFrame.contentWindow.postMessage({type:'studio-canvas-park',ticket:++parkTicket},window.location.origin);
}
function updateWorkspaceNav() {
  for (const [id,key] of [['createNav','create'],['canvasNav','canvas'],['assetsNav','assets'],['plazaNav','plaza']]) {
    const link = q(id);
    const active = key === workspace && !(key === 'canvas' && canvasTabSnapshot?.current);
    link.classList.toggle('active', active);
    if (active) link.setAttribute('aria-current','page'); else link.removeAttribute('aria-current');
  }
}
function showWorkspace(next) {
  if (workspace === 'assets' && next !== 'assets' && canvasIntent?.assets && trustedCanvas(canvasFrame?.contentWindow)) {
    canvasFrame.contentWindow.postMessage({type:'studio-library-park'},window.location.origin);
  }
  workspace = next;
  rememberCanvasPage();
  const canvas = next === 'canvas';
  canvasSwitcher.dataset.active = String(canvas);
  const framed = canvas || next === 'assets';
  pane.inert = !framed;
  pane.setAttribute('aria-hidden', String(!framed));
  pane.setAttribute('aria-label', next === 'assets' ? '资产库' : '无限画布');
  q('workbenchPane').hidden = framed || next === 'plaza';
  plazaWorkspace?.show(next === 'plaza');
  if (next === 'plaza' || window.location.hash === '#video-models') {
    const url = new URL(window.location.href);
    url.hash = next === 'plaza' ? 'video-models' : '';
    window.history.replaceState(null, '', url);
  }
  updateWorkspaceNav();
  closeSidebar();
}
function closeCanvas() {
  parkDestination=null;
  if (canvasFrame && !canvasIntent?.pick && !canvasIntent?.assets && trustedCanvas(canvasFrame.contentWindow)) {
    const match = /^\/video-canvas\/canvas\/([^/]+)\/?$/.exec(canvasFrame.contentWindow.location.pathname);
    lastProject = match ? decodeURIComponent(match[1]) : '';
  }
  canvasFrame?.remove();
  canvasTabSnapshot = null;
  canvasSwitcher.park?.();
  canvasFrame = null;
  canvasIntent = null;
  canvasSaving = canvasReady = false;
  q('canvasFrameClose').disabled = false;
  if (canvasDialog.open) canvasDialog.close();
}
function openCanvas(intent = {}) {
  if (!session || canvasSaving) return;
  const picker = Boolean(intent.pick);
  if (canvasFrame && canvasIntent?.assets) closeCanvas();
  if (canvasFrame) {
    if (canvasIntent?.pick) return;
    if (!picker && !intent.assets && !intent.projectId && !intent.library) { showWorkspace('canvas'); return; }
    if (canvasReady) {
      replaceAfterSave = intent;
      canvasFrame.contentWindow.postMessage({type:'studio-canvas-close-request'},window.location.origin);
      return;
    }
    closeCanvas();
  }
  const project = intent.projectId || (!intent.library && lastProject);
  const path = picker ? 'workbench-pick' : intent.assets ? 'assets' : project ? `canvas/${encodeURIComponent(project)}` : 'canvas';
  const url = new URL(`/video-canvas/${path}`, window.location.origin);
  if (picker) {
    url.searchParams.set('job', intent.jobId);
    url.searchParams.set('conversation', intent.conversationId);
  } else if (intent.nodeId) url.searchParams.set('focus', intent.nodeId);
  canvasIntent = intent;
  const status = q(picker ? 'canvasFrameStatus' : 'canvasPaneStatus');
  status.textContent = picker ? '选择目标' : intent.assets ? '正在打开资产库…' : '正在打开画布…';
  canvasFrame = document.createElement('iframe');
  canvasFrame.title = picker ? '选择目标画布' : intent.assets ? '素材资产库' : 'V5 无限画布';
  canvasFrame.setAttribute('sandbox','allow-scripts allow-same-origin allow-forms allow-downloads allow-modals');
  canvasFrame.src = url.href;
  (picker ? canvasDialog : pane).append(canvasFrame);
  if (picker) canvasDialog.showModal();
  else {
    if (!intent.assets) lastProject = project || '';
    showWorkspace(intent.assets ? 'assets' : 'canvas');
  }
}
function requestCanvasClose() {
  if (canvasSaving) return;
  if (canvasReady && !canvasIntent?.pick) {
    canvasFrame.contentWindow.postMessage({type:'studio-canvas-close-request'}, window.location.origin);
  } else closeCanvas();
}
q('canvasFrameClose').addEventListener('click', requestCanvasClose);
canvasDialog.addEventListener('cancel', event => { event.preventDefault(); requestCanvasClose(); });
function trustedCanvas(target) {
  if (!target || target !== canvasFrame?.contentWindow) return false;
  try {
    return target.location.origin === window.location.origin && /^\/video-canvas\/(?:workbench-pick|canvas(?:\/[^/]+)?|assets|config|prompts|image|video)?\/?$/.test(target.location.pathname);
  } catch { return false; }
}
async function prewarmCanvas(owner) {
  if (session !== owner || workspace !== 'create' || canvasFrame || window.navigator.connection?.saveData) return;
  // Warm the HTTP cache without mounting a canvas or taking its editor lock.
  try {
    const options = {priority:'low', redirect:'error'};
    const response = await fetch('/video-canvas/canvas', {...options, cache:'no-store'});
    if (!response.ok) return;
    const html = await response.text();
    if (session !== owner || workspace !== 'create' || canvasFrame) return;
    const template = document.createElement('template');
    template.innerHTML = html;
    const entry = template.content.querySelector('script[type="module"][src]')?.getAttribute('src');
    if (!entry || !/^\/video-canvas\/[\w-]+\/[\w-]+\.js$/.test(entry)) return;
    const base = entry.slice(0, entry.lastIndexOf('/') + 1);
    const hints = template.content.querySelector('meta[name="studio-canvas-prewarm"]')?.content || '';
    const urls = new Set([entry, ...hints.split(/\s+/).filter(name => /^[\w-]+\.(js|css)$/.test(name)).map(name => base + name)]);
    await Promise.all([...urls].map(async url => {
      const asset = await fetch(url, options);
      if (asset.ok) await asset.arrayBuffer();
    }));
  } catch { /* Normal navigation still loads the canvas on demand. */ }
}
window.addEventListener('message', async event => {
  const child = event.source, data = event.data, owner = session;
  if (!owner || !canvasFrame || event.origin !== window.location.origin || !trustedCanvas(child) || !data) return;
  const send = message => { if (session === owner && trustedCanvas(child)) child.postMessage(message, window.location.origin); };
  if (data.type === 'new-api-video-request-session' || data.type === 'new-api-video-renew-session') {
    try {
      const login = await api.sessionForCanvas(data.type === 'new-api-video-renew-session');
      if (login.user_id !== owner.user_id || login.username !== owner.username) throw new Error('账号已变更');
      const catalog = data.type === 'new-api-video-request-session' && !canvasIntent?.pick && canvasCatalog?.owner === owner
        ? {user_id:login.user_id, groups:canvasCatalog.groups} : undefined;
      send({type:'new-api-video-session',session:login,catalog});
    } catch { send({type:'new-api-video-session-error',message:'画布登录已失效，请重新打开工作台。'}); }
  } else if (data.type === 'new-api-video-account-changed' || data.type === 'new-api-video-ready') {
    if (accountForCanvas?.user_id === owner.user_id) send({type:'new-api-video-account',account:accountForCanvas});
    if (data.type === 'new-api-video-ready') { canvasReady=true; q(canvasIntent?.pick?'canvasFrameStatus':'canvasPaneStatus').textContent=canvasIntent?.pick?'选择目标':''; }
    else api.notifyParent(data.type);
  } else if (data.type === 'new-api-video-error') {
    const error = typeof data.message === 'string' ? data.message : '画布打开失败。';
    if (replaceAfterSave) { replaceAfterSave=null; setNotice(error); }
    else q(canvasIntent?.pick?'canvasFrameStatus':'canvasPaneStatus').textContent=error;
  } else if (data.type === 'studio-canvas-route') {
    if (!canvasIntent?.pick && data.account === owner.user_id && Array.isArray(data.projects)) {
      canvasTabSnapshot = data;
      canvasSwitcher.sync?.(data);
      updateWorkspaceNav();
      if (!canvasIntent?.assets) {
        lastProject = data.current || '';
        if (workspace === 'canvas') rememberCanvasPage();
      }
    }
  } else if (canvasIntent?.assets && data.userId === owner.user_id && data.type === 'studio-library-busy') {
    canvasSaving = data.busy === true;
  } else if (canvasIntent?.assets && workspace === 'assets' && data.userId === owner.user_id && data.type === 'studio-library-open-project' && typeof data.projectId === 'string') {
    openCanvas({projectId:data.projectId,nodeId:typeof data.nodeId === 'string' ? data.nodeId : undefined});
  } else if (canvasIntent?.assets && workspace === 'assets' && data.userId === owner.user_id && data.type === 'studio-library-reference' && event.ports[0]) {
    const port = event.ports[0];
    try {
      if (historySource !== 'workbench') throw new Error('请先返回工作台任务，再使用参考图。');
      if (!(data.file instanceof Blob) || !data.file.type.startsWith('image/')) throw new Error('这不是可以使用的参考图。');
      const mode = els.parameterFields.querySelector('[data-field="mode"]');
      if (!['reference','frames'].includes(referenceMode())) {
        const available = [...(mode?.options || [])].map(o=>o.value);
        const next = ['reference','frames'].find(value=>available.includes(value));
        if (!next) throw new Error('当前模型不支持参考图。请先在工作台选择支持参考图的模型。');
        mode.value=next; mode.dispatchEvent(new Event('change',{bubbles:true}));
      }
      const file = new File([data.file], String(data.name || '参考图'), {type:data.file.type});
      if (!addReferenceFiles([file])) throw new Error(els.noticeText.textContent || '参考图未加入。');
      switchView('create'); els.promptInput.focus(); port.postMessage({ok:true});
    } catch (e) { port.postMessage({error:e.message}); }
    finally { port.close(); }
  } else if (data.type === 'studio-canvas-navigation-error' && !canvasIntent?.pick) {
    parkDestination=null;
    canvasSwitcher.warn?.(data.message);
  } else if (data.type === 'studio-canvas-parked' && !canvasIntent?.pick && data.ticket===parkTicket && parkDestination) {
    const next=parkDestination; parkDestination=null;
    switchView(next);
  } else if (data.type === 'studio-canvas-read-result' && event.ports[0]) {
    const match = canvasIntent?.pick && data.userId === owner.user_id && data.jobId === canvasIntent.jobId;
    event.ports[0].postMessage(match ? resultURLs.get(data.jobId)?.blob || null : null);
    event.ports[0].close();
  } else if (data.type === 'studio-canvas-saving' && canvasIntent?.pick && data.jobId === canvasIntent.jobId && data.userId === owner.user_id) {
    canvasSaving = data.busy === true; q('canvasFrameClose').disabled = canvasSaving;
  } else if (data.type === 'studio-canvas-added' && canvasIntent?.pick && data.jobId === canvasIntent.jobId &&
      data.userId === owner.user_id && typeof data.projectId === 'string' && typeof data.nodeId === 'string' && typeof data.title === 'string') {
    const action = canvasIntent.added;
    closeCanvas();
    action(data);
  } else if (data.type === 'studio-canvas-return' && !canvasIntent?.pick) {
    if (replaceAfterSave) {
      const next = replaceAfterSave;
      replaceAfterSave=null; closeCanvas(); openCanvas(next);
    } else {
      switchView('create');
      if (typeof data.jobId === 'string' && typeof data.conversationId === 'string') await revealSource(data.jobId, data.conversationId);
      else q('createNav').focus({preventScroll:true});
    }
  }
});
canvasSwitcher.addEventListener('canvas-tabs-mounted', () => {
  if (canvasTabSnapshot) canvasSwitcher.sync?.(canvasTabSnapshot);
});
function selectCanvasProject(id, background = false) {
  if (!session || canvasIntent?.pick || canvasSaving) return;
  parkDestination=null;
  if (canvasIntent?.assets) {
    if (!background) openCanvas(id ? {projectId:id} : {library:true});
    return;
  }
  if (canvasReady && trustedCanvas(canvasFrame?.contentWindow)) {
    if (!background) showWorkspace('canvas');
    canvasFrame.contentWindow.postMessage({type:'studio-canvas-switch-project', id}, window.location.origin);
  } else if (!background) openCanvas(id ? {projectId:id} : {library:true});
}
canvasSwitcher.addEventListener('canvas-tab-select', event => selectCanvasProject(event.detail.id, event.detail.background));
q('canvasNav').addEventListener('click', event => {
  event.preventDefault();
  selectCanvasProject(null);
});
const els = Object.fromEntries([
  'promptInput', 'mjPromptSuffix', 'translatePromptBtn', 'modelSelect', 'parameterFields', 'refInput', 'refStrip',
  'refPreviewImg', 'refName', 'refRemove', 'submitBtn', 'charCount', 'threadInner', 'threadEmpty',
  'threadScroll', 'threadTitle', 'historyList', 'historyMore', 'historyRefresh', 'loginStatus',
  'loginText', 'modeTag', 'loginDot', 'notice', 'noticeText', 'noticeRetry',
  'createNav', 'assetsNav',
  'composerWrap', 'sidebarToggle', 'sidebarClose', 'pendingRequest', 'pendingCheck',
  'accountName', 'accountBalance', 'balanceValue',
  'modelPop', 'modelBtn', 'modelBtnText', 'modelMenu', 'refThumbs', 'refStack',
  'estimatedCost', 'estimatedCostValue',
  'typePop', 'typeBtn', 'vendorPop', 'vendorBtn', 'vendorBtnText', 'vendorIcon', 'vendorMenu',
  'frameReferences', 'frameStartInput', 'frameEndInput',
].map(id => [id, q(id)]));

function icon(name, className = 'ui-icon') {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', className);
  svg.setAttribute('aria-hidden', 'true');
  const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  use.setAttribute('href', `assets/ui-icons.svg#${name}`);
  svg.append(use);
  return svg;
}

// ── Custom popover menus (replace native <select> dropdowns) ──────────
function closePops(except) {
  document.querySelectorAll('.tool-pill.pop.open').forEach(pop => {
    if (pop === except) return;
    pop.classList.remove('open');
    pop.querySelector('.pop-menu')?.classList.remove('open');
    pop.querySelector('.pop-trigger')?.setAttribute('aria-expanded', 'false');
  });
}

function togglePop(pop) {
  const open = !pop.classList.contains('open');
  closePops(open ? pop : null);
  pop.classList.toggle('open', open);
  const menu = pop.querySelector('.pop-menu');
  menu?.classList.toggle('open', open);
  if (open && menu) {
    const room = pop.getBoundingClientRect().top - 14;
    menu.style.maxHeight = `${menu.classList.contains('image-parameters') ? Math.max(1, room) : Math.max(100, Math.min(320, room - 8))}px`;
    menu.style.left = '0px';
    const bounds = menu.getBoundingClientRect();
    menu.style.left = `${Math.min(0, window.innerWidth - 12 - bounds.right)}px`;
  }
  pop.querySelector('.pop-trigger')?.setAttribute('aria-expanded', String(open));
}

function workbenchVideoFamilies(models = visibleModels()) {
  return videoFamilies(models, pricing, _activeGroupId, parameterProfile);
}

function syncModelMenu() {
  const select = els.modelSelect;
  const selected = select.value;
  const options = new Map([...select.options].map(option => [option.value, option]));
  const models = visibleModels();
  const modelsById = new Map(models.map(model => [model.id, model]));
  const families = mediaKind === 'video' ? workbenchVideoFamilies(models) : [];
  const seenFamilies = new Set();
  for (const model of models) {
    const option = options.get(model.id);
    if (option) select.append(option);
  }
  select.value = selected;
  const scrollTop = els.modelMenu.scrollTop;
  els.modelMenu.replaceChildren();
  for (const option of select.options) {
    if (!option.value) continue;
    const family = findVideoFamily(families, option.value);
    if (family && seenFamilies.has(family)) continue;
    if (family) seenFamilies.add(family);
    const isSelected = family ? family.models.some(model => model.id === selected) : option.value === selected;
    const resolution = els.parameterFields.querySelector('[data-field="resolution"]')?.value;
    const model = family
      ? (family.models.find(model => model.id === selected) || resolveVideoFamily(family, resolution, parameterProfile, _activeGroupId) || family.models[0])
      : modelsById.get(option.value);
    const value = model?.id || option.value;
    const label = family?.name || option.textContent;
    const item = document.createElement('button');
    item.type = 'button';
    item.className = `pop-item${isSelected ? ' selected' : ''}`;
    item.setAttribute('role', 'option');
    item.setAttribute('aria-selected', String(isSelected));
    item.setAttribute('aria-label', label);
    const name = document.createElement('span');
    name.className = 'model-option-name';
    name.textContent = label;
    const quote = modelQuote(model);
    item.setAttribute('aria-description', [quote.label, quote.resolution].filter(Boolean).join(' · '));
    const rate = document.createElement('span');
    rate.className = 'model-option-rate';
    rate.setAttribute('aria-hidden', 'true');
    const amount = document.createElement('span');
    amount.className = 'model-option-amount';
    amount.textContent = quote.label;
    rate.append(amount);
    if (quote.resolution) {
      const resolution = document.createElement('small');
      resolution.textContent = quote.resolution;
      rate.append(resolution);
    }
    item.append(name, rate);
    item.addEventListener('click', () => {
      const fields = mediaKind === 'video' ? fieldValues() : undefined;
      select.value = value;
      select.dispatchEvent(new Event('change', { bubbles: true }));
      if (fields) { updateParameters(fields); syncModelMenu(); }
      closePops();
    });
    els.modelMenu.append(item);
  }
  els.modelMenu.scrollTop = scrollTop;
  els.modelBtnText.textContent = findVideoFamily(families, selected)?.name || select.selectedOptions[0]?.textContent || `无可用${kindName()}模型`;
  els.modelBtnText.title = select.value;
  const quote = modelQuote(selectedModel(), mediaKind === 'video' && !!profile?.reference_upload &&
    activeReferenceFiles().some(file => file.type.startsWith('video/')));
  els.modelBtn.disabled = select.disabled;
  const cost = mediaKind === 'image' ? imageCost(quote, readParameters(), selectedModel())
    : videoCost(quote, Number(els.parameterFields.querySelector('[data-field="seconds"]')?.value));
  els.estimatedCostValue.textContent = cost.label;
  els.estimatedCost.hidden = select.disabled;
  const description = `预计费用：${cost.label}${cost.detail ? ` · ${cost.detail}` : ''}`;
  els.estimatedCost.title = description;
  els.estimatedCost.setAttribute('aria-label', description);
}

els.modelBtn.addEventListener('click', event => {
  event.stopPropagation();
  togglePop(els.modelPop);
});
for (const name of ['type', 'vendor']) {
  els[`${name}Btn`].addEventListener('click', event => {
    event.stopPropagation();
    togglePop(els[`${name}Pop`]);
  });
}
for (const option of els.typePop.querySelectorAll('[data-type]:not([disabled])')) {
  option.addEventListener('click', () => void switchKind(option.dataset.type));
}
document.addEventListener('click', event => {
  if (!event.target.closest('.tool-pill.pop')) closePops();
});

let session = null;
let environment = null;
let groups = [];
const imageRoutes = new Map();
const imageChoices = new Map();
const imageVendors = [
  { id: 'gpt', name: 'GPT', icon: 'sparkles' },
  { id: 'seedance', name: 'Seedance', icon: 'bytedance' },
  { id: 'other', name: '其他', icon: 'cpu' },
];
let canvasCatalog = null;
let mediaKind = 'video';
let historySource = new URLSearchParams(window.location.search).get('source') === 'legacy' ? 'legacy' : 'workbench';
const kindName = () => mediaKind === 'image' ? '图片' : '视频';
const drafts = new Map();
const draftKey = (kind = mediaKind, source = historySource) => `${source}:${kind}`;
const kindKey = () => `workbench-media-kind:${session.user_id}`;
const videoChips = [...q('promptChips').children].map(el => el.textContent);
const imageChips = ['城市夜景摄影', '复古电影海报', '建筑线稿', '水彩风景', '产品静物'];
let historyEpoch = 0;
let pricing = null;
let pricingError = '';
let vendorId = 'all';
let profile = {};
let _activeGroupId = '';
let jobs = [];
let historyPage = 0;
let historyTotal = 0;
let historySeenIds = new Set();
let historyExhausted = false;
let historyReady = false;
let historyLoading = false;
let historyTimer = null;
let historyPolling = false;
let historyClosed = false;
let historyState = null;
let historyRevision = 0;
let historySaving = false;
let historyLinkedJobs = new Map();
let submitting = false;
let translation = null;
let mjNoText = false;
let pendingRequest = null;
const recoveredPendingJobs = new Set();
let selectedJob = null;
let view = 'create';
let viewVersion = 0;
let refURL = null;
const resultURLs = new Map();
const canvasReturns = new Map();
const imageURLs = new Set();
const pollers = new Map();
const statusText = {
  queued: '排队中', submitted: '生成中', running: '生成中',
  succeeded: '已完成', failed: '生成失败', uncertain: '正在同步结果',
};
const pendingStatuses = new Set(['queued', 'submitted', 'running', 'uncertain']);
let receiptTimer, activeReceipt, receiptAttempt = 0;
const historyCheckedAt = new Map();
function historyDue(job) {
  return pendingStatuses.has(job.status) && !pollers.has(job.id) &&
    (job.status!=="uncertain" || Date.now()-(historyCheckedAt.get(job.id)||0)>=60000);
}
function scheduleReceipt(pending, msgId) {
  clearTimeout(receiptTimer);
  if (!session || historyClosed || pending !== pendingRequest || historySource !== 'workbench') return;
  receiptTimer=setTimeout(()=>{
    if (pending === pendingRequest && !historyClosed && historySource === 'workbench') void resolvePending(msgId);
  },recoveryDelay(receiptAttempt++));
}
const historyMenu = document.createElement('div');
historyMenu.id = 'historyMenu';
historyMenu.className = 'hist-menu';
historyMenu.setAttribute('role', 'menu');
historyMenu.setAttribute('aria-label', '历史记录操作');
historyMenu.hidden = true;
const copyHistoryButton = document.createElement('button');
copyHistoryButton.type = 'button';
copyHistoryButton.className = 'hist-menu-item';
copyHistoryButton.setAttribute('role', 'menuitem');
copyHistoryButton.append(icon('copy'), document.createTextNode('复制对话'));
const renameHistoryButton = document.createElement('button');
renameHistoryButton.type = 'button';
renameHistoryButton.className = 'hist-menu-item';
renameHistoryButton.setAttribute('role', 'menuitem');
renameHistoryButton.append(icon('pencil'), document.createTextNode('重命名'));
const deleteHistoryButton = document.createElement('button');
deleteHistoryButton.type = 'button';
deleteHistoryButton.className = 'hist-menu-item danger';
deleteHistoryButton.setAttribute('role', 'menuitem');
deleteHistoryButton.append(icon('trash'), document.createTextNode('删除对话'));
historyMenu.append(copyHistoryButton, renameHistoryButton, deleteHistoryButton);
document.body.append(historyMenu);
let historyMenuJob = null;
let historyMenuTrigger = null;
const historyDialog = document.createElement('dialog');
historyDialog.id = 'historyDialog';
historyDialog.className = 'history-dialog';
historyDialog.setAttribute('aria-labelledby', 'historyDialogTitle');
historyDialog.innerHTML = `<form>
  <h2 id="historyDialogTitle"></h2>
  <p id="historyDialogDescription"></p>
  <input id="historyDialogName" aria-label="对话名称" autocomplete="off" required>
  <p id="historyDialogError" class="history-dialog-error" role="alert" hidden></p>
  <div class="history-dialog-actions">
    <button type="button" class="btn btn-ghost" id="historyDialogCancel">取消</button>
    <button type="submit" class="btn btn-primary" id="historyDialogSave"></button>
  </div>
</form>`;
document.body.append(historyDialog);
let historyDialogAction = null;

function closeHistoryMenu(restoreFocus = false) {
  historyMenu.hidden = true;
  historyMenuTrigger?.setAttribute('aria-expanded', 'false');
  if (restoreFocus && historyMenuTrigger?.isConnected) historyMenuTrigger.focus();
  historyMenuJob = null;
  historyMenuTrigger = null;
}

function openHistoryMenu(job, trigger, x, y) {
  if (historySource !== 'workbench') return;
  closeHistoryMenu();
  closePops();
  historyMenuJob = job.id;
  historyMenuTrigger = trigger;
  trigger.setAttribute('aria-expanded', 'true');
  historyMenu.hidden = false;
  for (const button of historyMenu.querySelectorAll('button')) button.disabled = historySaving || !historyState;
  const bounds = historyMenu.getBoundingClientRect();
  historyMenu.style.left = `${Math.max(8, Math.min(x, window.innerWidth - bounds.width - 8))}px`;
  historyMenu.style.top = `${Math.max(8, Math.min(y, window.innerHeight - bounds.height - 8))}px`;
  copyHistoryButton.focus();
}

copyHistoryButton.addEventListener('click', async () => {
  const source = historyConversations().find(item => item.id === historyMenuJob);
  closeHistoryMenu(true);
  if (!source || historySource !== 'workbench' || historySaving || !historyState) return;
  try {
    const next = copyHistoryState();
    const original = saveConversationIn(next, source);
    const base = original.title.replace(/[（(]\d+[）)]$/, '').trim();
    const names = new Set(historyConversations().map(item => historyTitle(item)));
    let number = 2;
    while (names.has(`${base}（${number}）`)) number++;
    const copy = { ...original, id: crypto.randomUUID(), title: `${base}（${number}）`,
      job_ids: [...original.job_ids], created_at: Math.floor(Date.now() / 1000), updated_at: Math.floor(Date.now() / 1000) };
    next.conversations.push(copy);
    await persistHistory(next);
    await openConversation(copy.id);
    setNotice('对话已复制', false, 'info');
  } catch (error) {
    setNotice(`对话复制未完成：${error.message}`);
  }
});
for (const [button, action] of [[renameHistoryButton, 'rename'], [deleteHistoryButton, 'delete']]) {
  button.addEventListener('click', () => {
    const source = historyConversations().find(item => item.id === historyMenuJob);
    closeHistoryMenu();
    if (!source || historySource !== 'workbench' || historySaving || !historyState) return;
    historyDialogAction = { id: source.id, action };
    q('historyDialogTitle').textContent = action === 'rename' ? '重命名对话' : '删除对话？';
    q('historyDialogDescription').textContent = action === 'rename' ? '' : `“${historyTitle(source)}”将从历史记录移除，已有视频和账单不受影响。`;
    q('historyDialogDescription').hidden = action === 'rename';
    q('historyDialogName').hidden = action !== 'rename';
    q('historyDialogName').required = action === 'rename';
    q('historyDialogName').value = historyTitle(source);
    q('historyDialogError').hidden = true;
    q('historyDialogSave').textContent = action === 'rename' ? '保存' : '删除';
    historyDialog.showModal();
    if (action === 'rename') q('historyDialogName').select();
    else q('historyDialogCancel').focus();
  });
}
q('historyDialogCancel').addEventListener('click', () => { if (!historySaving) historyDialog.close(); });
historyDialog.addEventListener('cancel', event => { if (historySaving) event.preventDefault(); });
historyDialog.querySelector('form').addEventListener('submit', async event => {
  event.preventDefault();
  if (!historyDialogAction || historySource !== 'workbench' || historySaving) return;
  const { id, action } = historyDialogAction;
  const source = historyConversations().find(item => item.id === id);
  if (!source) return historyDialog.close();
  const title = q('historyDialogName').value.trim();
  if (action === 'rename' && !title) return q('historyDialogName').focus();
  q('historyDialogSave').disabled = true;
  q('historyDialogCancel').disabled = true;
  try {
    const next = copyHistoryState();
    const original = saveConversationIn(next, source);
    if (action === 'rename') {
      original.title = title;
      original.updated_at = Math.floor(Date.now() / 1000);
    } else next.conversations = next.conversations.filter(item => item.id !== id);
    await persistHistory(next);
    historyDialog.close();
    if (action === 'delete' && selectedJob === id) resetToNew();
    else if (selectedJob === id) els.threadTitle.textContent = title;
    setNotice(action === 'rename' ? '对话已重命名' : '对话已删除', false, 'info');
  } catch (error) {
    q('historyDialogError').textContent = error.message;
    q('historyDialogError').hidden = false;
  } finally {
    q('historyDialogSave').disabled = false;
    q('historyDialogCancel').disabled = false;
  }
});
historyMenu.addEventListener('keydown', event => {
  if (event.key === 'Escape') {
    event.preventDefault();
    event.stopPropagation();
    closeHistoryMenu(true);
  } else if (event.key === 'Tab') closeHistoryMenu();
  else if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
    event.preventDefault();
    const buttons = [...historyMenu.querySelectorAll('button:not(:disabled)')];
    const index = buttons.indexOf(document.activeElement);
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1
      : (index + (event.key === 'ArrowDown' ? 1 : -1) + buttons.length) % buttons.length;
    buttons[next]?.focus();
  }
});
document.addEventListener('pointerdown', event => {
  if (!event.target.closest('#historyMenu, .hist-menu-trigger')) closeHistoryMenu();
});
document.addEventListener('click', event => {
  if (event.target.closest('.tool-pill.pop')) closeHistoryMenu();
});
els.historyList.closest('.sidebar-history').addEventListener('scroll', () => closeHistoryMenu());

function setNotice(message = '', retry = false, tone = 'error', reviewed = null) {
  els.notice.hidden = !message;
  const key = JSON.stringify([message, retry, tone]);
  els.notice.dataset.reviewKey = key;
  const local=knownVideoInput(message);
  const issue = !local && message && tone === 'error' && session ? reviewed || classifyStudioIssue(message) : null;
  els.noticeText.textContent = local || (issue ? issue.message.split("\n")[0] : message);
  if (issue && !reviewed) {
    const owner = session;
    reviewStudioIssue(message).then(result => {
      if (owner === session && els.notice.dataset.reviewKey === key) setNotice(message, retry, tone, result);
    });
  }
  els.noticeRetry.hidden = !retry;
  els.notice.dataset.tone = tone;
  els.notice.setAttribute('role', tone === 'info' ? 'status' : 'alert');
}

function setLoginStatus(message, state) {
  els.loginStatus.className = `account-profile ${state || ''}`;
  els.loginText.textContent = message;
  els.loginDot.classList.toggle('pulse', !state);
  if (state !== 'ok') setAccountName(message);
}

function setAccountName(name) {
  els.accountName.textContent = name;
  els.accountName.title = name;
}

function setBalance(balance, loading = false) {
  const value = loading ? '更新中' : !session ? '未连接' :
    typeof balance === 'string' && balance.trim() ? balance : '暂不可用';
  els.balanceValue.textContent = value;
  const description = `余额 ${value}`;
  els.accountBalance.title = description;
  els.accountBalance.setAttribute('aria-label', description);
  els.accountBalance.setAttribute('aria-busy', String(loading));
}

function pendingStorageKey() {
  return `video-workbench-pending:${session.user_id}`;
}

function rememberPending(value) {
  clearTimeout(receiptTimer);
  receiptAttempt=0;
  pendingRequest = value;
  try {
    if (value) sessionStorage.setItem(pendingStorageKey(), JSON.stringify(value));
    else sessionStorage.removeItem(pendingStorageKey());
  } catch {
    setNotice('浏览器无法保存请求编号，请勿在提交过程中刷新页面');
  }
  els.pendingRequest.hidden = true;
  updateSubmitState();
}

function activeGroup() {
  return groups.find(group => group.id === _activeGroupId);
}

function setKind(kind) {
  mediaKind = kind;
  const name = kindName(), catalog = { groups: canvasCatalog?.groups || [] };
  groups = kind === 'image' ? imageGroups(catalog) : videoGroups(catalog);
  els.typeBtn.querySelector('span').textContent = name;
  els.typeBtn.querySelector('use').setAttribute('href', `assets/ui-icons.svg#${kind}`);
  for (const option of els.typePop.querySelectorAll('[data-type]')) {
    const active = option.dataset.type === kind;
    option.classList.toggle('selected', active);
    option.setAttribute('aria-selected', String(active));
  }
  q('historyKind').textContent = historySource === 'legacy' ? '未标记的旧记录' : `${name}任务`;
  q('legacyKind').value = kind;
  els.promptInput.setAttribute('aria-label', `${name}描述`);
  els.modelMenu.setAttribute('aria-label', `${name}模型`);
  els.submitBtn.setAttribute('aria-label', `生成${name}`);
  els.threadEmpty.querySelector('.thread-empty-icon').replaceChildren(icon(kind));
  [...q('promptChips').children].forEach((node, i) => { node.textContent = (kind === 'image' ? imageChips : videoChips)[i]; });
}

function fieldValues() {
  return Object.fromEntries([...els.parameterFields.querySelectorAll('[data-field]')].map(input =>
    [input.dataset.field, input.type === 'checkbox' ? input.checked : input.value]));
}

function syncHistorySource() {
  const legacy = historySource === 'legacy';
  q('historySourceSwitch').textContent = legacy ? '返回工作台任务' : '未标记的旧记录';
  q('legacyKind').hidden = !legacy;
  q('legacyKind').value = mediaKind;
  q('historyKind').textContent = legacy ? '未标记的旧记录' : `${kindName()}任务`;
  els.composerWrap.hidden = view !== 'create' || legacy;
  els.promptInput.readOnly = legacy;
  q('newCreationTitle').hidden = legacy;
  q('legacyEmptyTitle').hidden = !legacy;
  q('promptChips').hidden = legacy;
  if (!selectedJob) els.threadTitle.textContent = legacy ? '未标记的旧记录' : '新创作';
  els.pendingRequest.hidden = legacy || !pendingRequest || submitting;
  updateSubmitState();
}

async function switchKind(kind, source = historySource) {
  closePops();
  if (!['video','image'].includes(kind) || !['workbench','legacy'].includes(source) ||
      (kind === mediaKind && source === historySource) || !session || submitting || historySaving ||
      (pendingRequest && !(historySource === 'legacy' && source === 'workbench' && kind === (pendingRequest.kind || 'video')))) return;
  const current = { prompt: els.promptInput.value, model: els.modelSelect.value, group: _activeGroupId,
    vendor: vendorId, fields: fieldValues(), files: [...refCache], frames: [...frameFiles], thread: selectedJob, mjNoText };
  drafts.set(draftKey(), current);
  const saved = drafts.get(draftKey(kind, source));
  closeHistoryMenu();
  historyDialog.close();
  clearThread();
  clearTimeout(historyTimer);
  historyEpoch++;
  historyLoading = false;
  historyReady = false;
  historySeenIds = new Set();
  historyExhausted = false;
  jobs = []; historyState = null; historyLinkedJobs = new Map(); historyPage = historyTotal = 0;
  selectedJob = null;
  historySource = source;
  const url = new URL(window.location.href);
  if (source === 'legacy') url.searchParams.set('source', source);
  else url.searchParams.delete('source');
  window.history.replaceState(null, '', url);
  setKind(kind);
  try { sessionStorage.setItem(kindKey(), kind); } catch { /* The current tab still works without storage. */ }
  vendorId = saved?.vendor || 'all';
  mjNoText = saved?.mjNoText === true;
  populateGroups(saved);
  els.promptInput.value = saved?.prompt ?? current.prompt;
  setReferenceFiles(saved?.files || []);
  frameFiles = saved?.frames || [null,null];
  renderFrames();
  resizePrompt();
  els.threadTitle.textContent = '新创作';
  syncHistorySource();
  setNotice(groups.length ? '' : `当前账号没有可用的${kindName()}模型`);
  renderHistory();
  const version = viewVersion, epoch = historyEpoch;
  await refreshHistory();
  if (epoch === historyEpoch && version === viewVersion && saved?.thread && historyConversations().some(item => item.id === saved.thread)) {
    await openConversation(saved.thread);
  }
  if (epoch === historyEpoch && pendingRequest && historySource === 'workbench') await resolvePending();
}

function modelQuote(model, hasReferenceVideo = false) {
  if (!pricing) return { label: pricingError ? '报价暂不可用' : '报价加载中', detail: pricingError };
  if (mediaKind === 'image') return imagePrice(model, pricing, imageRoutes.get(model?.id)?.group);
  return videoPrice(model, pricing, activeGroup(), els.parameterFields.querySelector('[data-field="resolution"]')?.value, hasReferenceVideo);
}

function quotedGroups(catalog, rateCard) {
  return catalog.groups.map(group => ({ ...group, models: group.models.flatMap(model => {
    if (!model.capabilities?.includes('video') ||
        Number.isFinite(videoPrice(model, rateCard, group).amount)) return [model];
    const capabilities = model.capabilities.filter(capability => capability !== 'video');
    return capabilities.length ? [{ ...model, capabilities }] : [];
  }) }));
}

function pickerModels() {
  return mediaKind === 'image' ? Array.from(imageRoutes.values(), route => route.model) : activeGroup()?.models || [];
}

function visibleModels() {
  const models = pickerModels().filter(model => vendorId === 'all' ||
    (mediaKind === 'image' ? imageVendorKey(model) : modelVendor(model, pricing).id) === vendorId);
  if (mediaKind === 'image') return models;
  return sortVideoModels(models, pricing, activeGroup(), els.parameterFields.querySelector('[data-field="resolution"]')?.value);
}

function populateVendors() {
  const vendors = mediaKind === 'image' ? imageVendors : [...new Map(pickerModels().map(model => {
    const vendor = modelVendor(model, pricing);
    return [vendor.id, vendor];
  })).values()];
  if (!vendors.some(vendor => vendor.id === vendorId)) vendorId = 'all';
  const options = [{ id: 'all', name: '全部厂商', icon: 'grid' }, ...vendors];
  els.vendorMenu.replaceChildren();
  for (const vendor of options) {
    const item = document.createElement('button');
    item.type = 'button';
    item.className = `pop-item${vendorId === vendor.id ? ' selected' : ''}`;
    item.setAttribute('role', 'option');
    item.setAttribute('aria-selected', String(vendorId === vendor.id));
    item.dataset.vendor = vendor.id;
    const label = document.createElement('span');
    label.className = 'vendor-option';
    label.append(icon(vendor.icon, 'brand-icon'), document.createTextNode(vendor.name));
    item.append(label);
    item.addEventListener('click', () => {
      vendorId = vendor.id;
      populateVendors();
      populateModels();
      closePops();
    });
    els.vendorMenu.append(item);
  }
  const selected = options.find(vendor => vendor.id === vendorId);
  els.vendorIcon.replaceChildren(icon(selected.icon, 'brand-icon'));
  els.vendorBtnText.textContent = selected.name;
  els.vendorBtn.disabled = mediaKind === 'image' ? !pickerModels().length : !vendors.length;
}

async function connect() {
  setLoginStatus('连接中', '');
  setBalance(null, true);
  els.modeTag.hidden = true;
  els.noticeRetry.disabled = true;
  try {
    const owner = session = await api.login();
    configureStudioIssueReviewer(input => api.reviewGenerationError(input), owner);
    canvasCatalog = null;
    canvasSwitcher.dataset.account = String(session.user_id);
    const [config, context, catalog, rates] = await Promise.all([
      api.getEnvironment(), api.getContext(), api.getCatalog(),
      api.getPricing().then(data => ({ data }), error => ({ error: error.message })),
    ]);
    if (session !== owner) return;
    environment = config;
    pricing = rates.data || null;
    pricingError = rates.error || '';
    canvasCatalog = {owner, groups:quotedGroups(catalog, pricing)};
    let savedPending, savedKind, savedCanvas = null;
    try {
      savedPending = JSON.parse(sessionStorage.getItem(pendingStorageKey()) || 'null');
      savedKind = sessionStorage.getItem(kindKey());
      savedCanvas = sessionStorage.getItem(canvasPageKey(owner.user_id));
    } catch { setNotice('未能读取上次创作状态'); }
    const initialKind = savedPending?.requestId ? savedPending.kind || 'video' : savedKind;
    setKind(initialKind === 'image' || (!initialKind && !videoGroups(canvasCatalog).length && imageGroups(canvasCatalog).length) ? 'image' : 'video');
    els.modeTag.textContent = config.label;
    els.modeTag.hidden = !config.label || config.label === 'LIVE';
    setLoginStatus('账号已连接', 'ok');
    setAccountName(context.username);
    populateGroups();
    setNotice(pricingError || (groups.length ? '' : `当前账号没有可用的${kindName()}模型`));
    if (savedPending?.requestId) {
      rememberPending(savedPending);
    }
    syncHistorySource();
    const source = new URLSearchParams(window.location.search);
    if (source.get('canvasProject')) lastProject=source.get('canvasProject');
    const entryView = window.location.hash;
    const resumeCanvas = savedCanvas !== null && !entryView && !source.has('canvasProject') && !source.has('sourceJob');
    const restoring = (!resumeCanvas && pendingRequest) || source.has('sourceJob') || entryView === '#canvas' || entryView === '#assets';
    const historyLoaded = refreshHistory();
    if (restoring) await historyLoaded;
    if (session !== owner) return;
    if (resumeCanvas && workspace === 'create' && !canvasFrame) {
      openCanvas(/^[\w-]+$/.test(savedCanvas) ? {projectId:savedCanvas} : {library:true});
    }
    api.notifyParent('new-api-video-ready');
    api.notifyParent('new-api-video-account-changed');
    if (pendingRequest && historySource === 'workbench') await resolvePending();
    await historyLoaded;
    if (session !== owner) return;
    if (source.get('sourceJob')) await revealSource(source.get('sourceJob'), source.get('conversation'));
    if (window.location.hash === '#canvas') openCanvas();
    else if (window.location.hash === '#assets') goToWorkspace('assets');
    else if (window.location.hash === '#video-models') goToWorkspace('plaza');
    else if (window.requestIdleCallback) window.requestIdleCallback(() => prewarmCanvas(owner));
    else window.requestAnimationFrame(() => window.requestAnimationFrame(() => prewarmCanvas(owner)));
  } catch (error) {
    groups = [];
    canvasCatalog = null;
    environment = null;
    populateGroups();
    setLoginStatus('连接失败', 'err');
    setBalance(null);
    els.modeTag.hidden = true;
    setNotice(error.message, true);
    api.notifyParent('new-api-video-error', { message: error.message });
  } finally {
    els.noticeRetry.disabled = false;
    updateSubmitState();
  }
}

function populateGroups(saved) {
  const preferred = groups.find(g => g.id === (mediaKind === 'image' ? 'images' : 'video')) || groups[0];
  const savedGroup = groups.find(g => g.id === saved?.group);
  _activeGroupId = (savedGroup || preferred)?.id || '';
  imageRoutes.clear();
  if (mediaKind === 'image' && preferred) {
    for (const group of [preferred, ...groups.filter(g => g !== preferred)]) {
      for (const model of group.models) {
        if (!imageRoutes.has(model.id) || (group === savedGroup && model.id === saved?.model)) imageRoutes.set(model.id, { group, model });
      }
    }
  }
  populateVendors();
  populateModels(saved);
}

function selectedModel() {
  return groups.find(g => g.id === _activeGroupId)?.models
    .find(model => model.id === els.modelSelect.value);
}

function populateModels(saved) {
  const models = visibleModels();
  const previous = saved?.model ?? els.modelSelect.value;
  els.modelSelect.replaceChildren();
  for (const model of models) els.modelSelect.add(new Option(model.id, model.id));
  if (models.some(model => model.id === previous)) els.modelSelect.value = previous;
  if (!models.length) els.modelSelect.add(new Option(`无可用${kindName()}模型`, ''));
  if (mediaKind === 'image') _activeGroupId = imageRoutes.get(els.modelSelect.value)?.group.id || '';
  els.modelSelect.disabled = !models.length;
  updateParameters(saved?.model === els.modelSelect.value ? saved?.fields : undefined);
  syncModelMenu();
}

function placeTranslateButton() {
  const settings = els.parameterFields.lastElementChild;
  const row = document.createElement('div');
  row.className = 'parameter-actions';
  if (settings) row.append(settings);
  row.append(els.translatePromptBtn);
  els.parameterFields.append(row);
}

function updateImageFields(saved) {
  const model = selectedModel();
  els.parameterFields.replaceChildren();
  if (!model) { placeTranslateButton(); return; }
  const editing = refCache.length > 0;
  const key = JSON.stringify([session.user_id, _activeGroupId, model.id, editing]);
  const pop = document.createElement('div'); pop.className = 'tool-pill pop';
  const trigger = document.createElement('button'); trigger.type='button'; trigger.className='pop-trigger';
  trigger.setAttribute('aria-haspopup','dialog'); trigger.setAttribute('aria-expanded','false');
  trigger.append(document.createTextNode('图像设置'),icon('chevron-down','ui-icon pop-caret'));
  const menu = document.createElement('div'); menu.className='pop-menu image-parameters';
  menu.setAttribute('role','dialog'); menu.setAttribute('aria-label','图像设置');
  const mainLabels = { quality: '生成质量', resolution: '分辨率', aspect_ratio: '比例' };
  function render(values, focusKey) {
    const top = menu.scrollTop;
    const specs = imageControls(model, _activeGroupId, values, { editing });
    menu.replaceChildren();
    let focusTarget;
    const effective = {};
    for (const spec of specs) {
      const enabled = spec.options.filter(o => !o.disabled);
      if (!enabled.length) continue;
      const selected = spec.value !== undefined ? spec.value :
        (enabled.find(o => String(o.value) === String(values[spec.key])) ||
          (spec.key === 'n' && enabled.find(o => String(o.value) === '1')) || enabled[0])?.value;
      if (selected != null && selected !== '') effective[spec.key] = String(selected);
      const change = (value, patch) => {
        render({ ...effective, [spec.key]: value, ...patch }, spec.key);
        syncModelMenu();
      };
      if (!mainLabels[spec.key]) {
        const label = document.createElement('label'), field = document.createElement('select');
        field.dataset.field = spec.key; field.setAttribute('aria-label', spec.label);
        for (const o of enabled) {
          field.add(new Option(o.label, String(o.value)));
        }
        if (selected != null) field.value = String(selected);
        field.disabled = !!spec.fixed || enabled.length < 2;
        field.addEventListener('change', () => change(field.value));
        label.append(document.createTextNode(spec.label),field); menu.append(label);
        if (focusKey === spec.key) focusTarget = field;
        continue;
      }
      const section = document.createElement('div'), title = document.createElement('div');
      section.dataset.imageField = spec.key;
      title.className = 'image-option-heading'; title.textContent = mainLabels[spec.key];
      const group = document.createElement('div');
      group.className = 'image-choice-grid' + (spec.key === 'aspect_ratio' ? ' ratios' : '');
      group.setAttribute('role','radiogroup'); group.setAttribute('aria-label', title.textContent);
      if (effective[spec.key] !== undefined) {
        const field = document.createElement('input');
        field.type = 'hidden'; field.dataset.field = spec.key; field.value = effective[spec.key]; section.append(field);
      }
      let firstAvailable;
      for (const o of enabled) {
        const value = String(o.value), active = value === effective[spec.key];
        const button = document.createElement('button'); button.type='button'; button.className='image-choice';
        button.setAttribute('role','radio'); button.setAttribute('aria-label',o.label);
        button.setAttribute('aria-checked',String(active));
        button.tabIndex = active ? 0 : -1;
        if (o.reason) button.title=o.reason;
        if (spec.key === 'aspect_ratio') {
          const [w,h] = value === 'auto' ? [4,5] : value.split(':').map(Number);
          if (w > 0 && h > 0) {
            const frame = document.createElement('span'); frame.className='image-ratio-frame';
            frame.setAttribute('aria-hidden','true');
            frame.style.width=`${Math.round(20*w/Math.max(w,h))}px`;
            frame.style.height=`${Math.round(20*h/Math.max(w,h))}px`; button.append(frame);
          }
        }
        button.append(document.createTextNode(o.label)); group.append(button);
        button.addEventListener('click',e=>{e.stopPropagation();change(value,o.patch);});
        firstAvailable ??= button;
        if (active && focusKey === spec.key) focusTarget = button;
      }
      if (!group.querySelector('[tabindex="0"]') && firstAvailable) firstAvailable.tabIndex = 0;
      group.addEventListener('keydown',e=>{
        const choices = [...group.querySelectorAll('button')], i=choices.indexOf(e.target);
        if (i<0) return;
        let next;
        if (e.key==='Home') next=0;
        else if (e.key==='End') next=choices.length-1;
        else if (['ArrowRight','ArrowDown','ArrowLeft','ArrowUp'].includes(e.key)) next=(i+(['ArrowRight','ArrowDown'].includes(e.key)?1:-1)+choices.length)%choices.length;
        else return;
        e.preventDefault(); choices[next].click();
      });
      section.append(title,group);
      if (spec.reason) {
        const note = document.createElement('p'); note.className='image-option-note'; note.textContent=spec.reason; section.append(note);
      }
      menu.append(section);
    }
    if (!menu.childElementCount) {
      const note = document.createElement('p');
      note.className = 'image-option-note';
      note.textContent = '使用模型默认设置';
      menu.append(note);
    }
    if (isMidjourney(model)) {
      const label = document.createElement('label');
      label.className = 'mj-no-text-option';
      const caption = document.createElement('span'), note = document.createElement('small');
      note.textContent = '（如出现水印，使用该参数有概率减少水印出现）';
      caption.append('加无文字参数', note);
      const addNoText = document.createElement('input');
      addNoText.type = 'checkbox';
      addNoText.setAttribute('role', 'switch');
      addNoText.setAttribute('aria-label', '加无文字参数');
      addNoText.setAttribute('aria-description', note.textContent);
      addNoText.dataset.addMjNoText = '';
      addNoText.checked = mjNoText;
      addNoText.addEventListener('change', () => { mjNoText = addNoText.checked; resizePrompt(); });
      label.append(caption, addNoText);
      menu.append(label);
    }
    imageChoices.set(key,effective);
    menu.scrollTop=top; focusTarget?.focus({preventScroll:true});
  }
  trigger.addEventListener('click',event=>{event.stopPropagation();togglePop(pop);});
  menu.addEventListener('keydown',event=>{
    if(event.key==='Escape') {event.preventDefault();event.stopPropagation();closePops();trigger.focus();}
  });
  const remembered = { ...(saved || {}), ...(imageChoices.get(key) || {}) };
  if (editing && model.id === 'grok-imagine-image-2.0') delete remembered.quality;
  render(remembered);
  pop.append(trigger,menu); els.parameterFields.append(pop);
  placeTranslateButton();
}

function updateParameters(saved) {
  if (mediaKind === 'image') {
    updateImageFields(saved); updateReferenceMode(); updateSubmitState(); return;
  }
  const previousMode = els.parameterFields.querySelector('[data-field="mode"]')?.value;
  profile = parameterProfile(selectedModel(), _activeGroupId);
  const family = findVideoFamily(workbenchVideoFamilies(), els.modelSelect.value);
  const rawResolutions = videoFamilies([selectedModel()].filter(Boolean), pricing, _activeGroupId, parameterProfile)[0]?.resolutions || [];
  const currentResolution = rawResolutions.includes(saved?.resolution) ? saved.resolution
    : (profile.reference_upload ? rawResolutions[0] : sortParameterValues(rawResolutions, 'resolution')[0]);
  els.parameterFields.replaceChildren();
  const groupedFields = ['aspect_ratio', 'resolution', 'seconds'];
  const grouped = [];
  for (const spec of [...videoParameters.filter(spec => spec.field === 'mode'), ...videoParameters.filter(spec => spec.field !== 'mode')]) {
    const values = spec.field === 'resolution' && family?.resolutions.length
      ? family.resolutions : profile[spec.key];
    if (!Array.isArray(values) || !values.length) continue;
    if (groupedFields.includes(spec.field)) {
      const select = document.createElement('select');
      select.hidden = true;
      select.tabIndex = -1;
      select.dataset.field = spec.field;
      select.setAttribute('aria-hidden', 'true');
      for (const value of sortParameterValues(values, spec.field)) select.add(new Option(`${value}${spec.suffix || ''}`, String(value)));
      if (profile.reference_upload) select.value = String(values[0]);
      if (spec.field === 'resolution') {
        const current = currentResolution;
        if ([...select.options].some(option => option.value === current)) select.value = current;
      } else if ([...select.options].some(option => option.value === saved?.[spec.field])) select.value = saved[spec.field];
      grouped.push({ spec, select });
      continue;
    }
    if (spec.boolean) {
      const label = document.createElement('label');
      label.className = 'tool-pill';
      const text = document.createElement('span');
      text.textContent = spec.label;
      const input = document.createElement('input');
      input.type = 'checkbox';
      input.dataset.field = spec.field;
      input.title = spec.label;
      input.setAttribute('aria-label', spec.label);
      input.checked = values.includes(saved?.[spec.field]) ? saved[spec.field] : values[0];
      input.disabled = values.length === 1;
      label.append(text, input);
      els.parameterFields.append(label);
      continue;
    }
    // Hidden native select keeps data-field so readParameters/onReferenceChange stay unchanged.
    const pop = document.createElement('div');
    pop.className = 'tool-pill pop';
    const input = document.createElement('select');
    input.hidden = true;
    input.tabIndex = -1;
    input.dataset.field = spec.field;
    input.setAttribute('aria-hidden', 'true');
    for (const value of sortParameterValues(values, spec.field)) {
      const translated = spec.field === 'mode'
        ? ({ text: '文生视频', reference: '全能参考', frames: '首尾帧' }[value] || value) : value;
      input.add(new Option(`${translated}${spec.suffix || ''}`, String(value)));
    }
    if (spec.field === 'mode') {
      input.value = !profile.reference_upload && values.includes(previousMode) ? previousMode
        : values.includes('reference') ? 'reference' : values.includes('text') ? 'text' : values[0];
    }
    if ([...input.options].some(option => option.value === saved?.[spec.field])) input.value = saved[spec.field];
    const trigger = document.createElement('button');
    trigger.type = 'button';
    trigger.className = 'pop-trigger';
    trigger.title = spec.label;
    trigger.setAttribute('aria-haspopup', 'listbox');
    trigger.setAttribute('aria-expanded', 'false');
    const caption = document.createElement('span');
    caption.className = 'pop-caption';
    caption.textContent = spec.field === 'mode' ? '' : spec.label;
    caption.style.color = 'var(--text-mid)';
    const current = document.createElement('span');
    const caret = icon('chevron-down', 'ui-icon pop-caret');
    trigger.append(caption, current, caret);
    const menu = document.createElement('div');
    menu.className = 'pop-menu';
    menu.setAttribute('role', 'listbox');
    const renderMenu = () => {
      current.textContent = input.selectedOptions[0]?.textContent || '';
      menu.replaceChildren();
      for (const option of input.options) {
        const item = document.createElement('button');
        item.type = 'button';
        item.className = `pop-item${option.value === input.value ? ' selected' : ''}`;
        item.setAttribute('role', 'option');
        item.setAttribute('aria-selected', String(option.value === input.value));
        item.textContent = option.textContent;
        item.addEventListener('click', () => {
          input.value = option.value;
          input.dispatchEvent(new Event('change', { bubbles: true }));
          closePops();
        });
        menu.append(item);
      }
    };
    input.addEventListener('change', renderMenu);
    if (spec.field === 'mode') input.addEventListener('change', updateReferenceMode);
    trigger.addEventListener('click', event => {
      event.stopPropagation();
      renderMenu();
      togglePop(pop);
    });
    renderMenu();
    pop.append(input, trigger, menu);
    els.parameterFields.append(pop);
  }
  if (grouped.length) {
    const order = ['aspect_ratio', 'resolution', 'seconds'];
    grouped.sort((a, b) => order.indexOf(a.spec.field) - order.indexOf(b.spec.field));
    const pop = document.createElement('div');
    pop.className = 'tool-pill pop';
    const trigger = document.createElement('button');
    trigger.type = 'button';
    trigger.className = 'pop-trigger';
    trigger.title = '画幅 · 分辨率 · 时长';
    trigger.setAttribute('aria-haspopup', 'dialog');
    trigger.setAttribute('aria-expanded', 'false');
    const summary = document.createElement('span');
    const caret = icon('chevron-down', 'ui-icon pop-caret');
    trigger.append(summary, caret);
    const menu = document.createElement('div');
    menu.className = 'pop-menu wide';
    menu.setAttribute('role', 'dialog');
    menu.setAttribute('aria-label', '视频参数');
    const ratioBox = value => {
      const [w, h] = String(value).split(':').map(Number);
      const box = document.createElement('i');
      box.className = 'ratio-box';
      if (w > 0 && h > 0) {
        const k = 14 / Math.max(w, h);
        box.style.width = `${Math.round(w * k)}px`;
        box.style.height = `${Math.round(h * k)}px`;
      }
      return box;
    };
    const updateSummary = () => {
      summary.textContent = grouped.map(({ spec, select }) => spec.field === 'aspect_ratio' && followFirstFrame()
        ? '跟随首帧' : select.selectedOptions[0]?.textContent || '').filter(Boolean).join(' · ');
    };
    const renderPanel = () => {
      updateSummary();
      menu.replaceChildren();
      for (const { spec, select } of grouped) {
        const label = document.createElement('div');
        label.className = 'pop-label';
        label.textContent = spec.label;
        if (spec.field === 'aspect_ratio' && followFirstFrame()) {
          const value = document.createElement('p');
          value.className = 'image-option-note';
          value.textContent = '跟随首帧';
          menu.append(label, value);
          continue;
        }
        if (spec.field === 'seconds') {
          const values = [...select.options].map(option => Number(option.value));
          const row = document.createElement('div');
          row.className = 'duration-control';
          const track = document.createElement('div');
          track.className = 'duration-track';
          const slider = document.createElement('input');
          slider.type = 'range';
          slider.className = 'duration-slider';
          slider.min = '0';
          slider.max = String(values.length - 1);
          slider.step = '1';
          slider.disabled = values.length === 1;
          slider.setAttribute('aria-label', '时长滑块');
          const limits = document.createElement('div');
          limits.className = 'duration-limits';
          for (const value of values.length === 1 ? values : [values[0], values.at(-1)]) {
            const limit = document.createElement('span');
            limit.textContent = `${value}s`;
            limits.append(limit);
          }
          track.append(slider, limits);
          const field = document.createElement('label');
          field.className = 'duration-value';
          const number = document.createElement('input');
          number.type = 'number';
          number.min = String(values[0]);
          number.max = String(values.at(-1));
          number.step = 'any';
          number.inputMode = 'decimal';
          number.disabled = values.length === 1;
          number.setAttribute('aria-label', '时长（秒）');
          const unit = document.createElement('span');
          unit.textContent = '秒';
          field.append(number, unit);
          const syncDuration = () => {
            slider.value = String(select.selectedIndex);
            slider.setAttribute('aria-valuetext', `${select.value} 秒`);
            slider.style.setProperty('--duration-progress', `${values.length > 1 ? select.selectedIndex / (values.length - 1) * 100 : 0}%`);
            number.value = select.value;
            updateSummary();
          };
          const chooseDuration = index => {
            const value = select.options[index].value;
            if (select.value !== value) {
              select.value = value;
              select.dispatchEvent(new Event('change', { bubbles: true }));
            }
            syncDuration();
          };
          // Slider positions follow supported options, including gaps between durations.
          slider.addEventListener('input', () => chooseDuration(Number(slider.value)));
          const commitNumber = () => {
            const value = number.valueAsNumber;
            const index = Number.isFinite(value) ? values.reduce((best, candidate, index) =>
              Math.abs(candidate - value) < Math.abs(values[best] - value) ? index : best, 0) : select.selectedIndex;
            chooseDuration(index);
          };
          number.addEventListener('input', () => {
            const index = values.indexOf(number.valueAsNumber);
            if (index >= 0) chooseDuration(index);
          });
          number.addEventListener('change', commitNumber);
          number.addEventListener('blur', commitNumber);
          number.addEventListener('keydown', event => {
            if (event.key === 'Enter') {
              event.preventDefault();
              commitNumber();
            } else if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
              event.preventDefault();
              chooseDuration(Math.max(0, Math.min(values.length - 1, select.selectedIndex + (event.key === 'ArrowUp' ? 1 : -1))));
            }
          });
          syncDuration();
          row.append(track, field);
          menu.append(label, row);
          continue;
        }
        const row = document.createElement('div');
        row.className = 'pop-row';
        for (const option of select.options) {
          const chip = document.createElement('button');
          chip.type = 'button';
          chip.className = `pop-chip${option.value === select.value ? ' selected' : ''}`;
          if (spec.field === 'aspect_ratio') chip.append(ratioBox(option.value));
          chip.append(document.createTextNode(option.textContent));
          chip.addEventListener('click', event => {
            event.stopPropagation();
            select.value = option.value;
            select.dispatchEvent(new Event('change', { bubbles: true }));
            renderPanel();
          });
          row.append(chip);
        }
        menu.append(label, row);
      }
    };
    trigger.addEventListener('click', event => {
      event.stopPropagation();
      renderPanel();
      togglePop(pop);
    });
    els.parameterFields.querySelector('[data-field="mode"]')?.addEventListener('change', renderPanel);
    renderPanel();
    pop.append(...grouped.map(item => item.select), trigger, menu);
    els.parameterFields.append(pop);
  }
  placeTranslateButton();
  els.modelSelect.title = els.modelSelect.value || '选择模型';
  updateReferenceMode();
  updateSubmitState();
}

function readParameters() {
  if (mediaKind === 'image') return selectedModel() ? imageParameters(selectedModel(), _activeGroupId, fieldValues(), { editing: refCache.length > 0 }) : {};
  const values = {};
  for (const input of els.parameterFields.querySelectorAll('[data-field]')) {
    const spec = videoParameters.find(item => item.field === input.dataset.field);
    values[spec.field] = spec.boolean ? input.checked : spec.numeric ? Number(input.value) : input.value;
  }
  return collectParameters(profile, values);
}

function updateSubmitState() {
  if (translation && !translation.current()) {
    translation.controller.abort();
    translation = null;
  }
  const translating = translation !== null;
  const genEnabled = environment?.generation_enabled;
  const genMsg = environment?.generation_message || '生成不可用';
  const textOnlyConflict = mediaKind === 'image' && selectedModel()?.id === 'grok-imagine-image-2.0-文生' && refCache.length > 0;
  const unquotedVideo = mediaKind === 'video' && !Number.isFinite(modelQuote(selectedModel()).amount);
  els.submitBtn.disabled = historySource !== 'workbench' || !historyReady || !session || !genEnabled || !selectedModel() || unquotedVideo || textOnlyConflict ||
    !els.promptInput.value.trim() || translating || submitting || historySaving || (mediaKind === 'video' && !historyState) || Boolean(pendingRequest);
  const translateDisabled = !translating && (historySource !== 'workbench' || !session || !genEnabled || !els.promptInput.value.trim());
  els.translatePromptBtn.setAttribute('aria-disabled', String(translateDisabled));
  els.translatePromptBtn.setAttribute('aria-busy', String(translating));
  els.translatePromptBtn.setAttribute('aria-label', translating ? '停止翻译' : '中译英');
  els.translatePromptBtn.dataset.tip = translating ? '停止翻译' : '免费中译英';
  const suffix = mediaKind === 'image' && mjNoText && isMidjourney(selectedModel()) ? midjourneyNoTextSuffix(els.promptInput.value) : '';
  if (els.mjPromptSuffix.textContent !== suffix) els.mjPromptSuffix.textContent = suffix;
  els.mjPromptSuffix.hidden = !suffix;
  const noText = els.parameterFields.querySelector('[data-add-mj-no-text]');
  if (noText) noText.checked = mjNoText;
  els.typeBtn.disabled = !session || submitting || historySaving || Boolean(pendingRequest);
  q('historySourceSwitch').disabled = !session || submitting || historySaving ||
    (Boolean(pendingRequest) && historySource !== 'legacy');
  q('legacyKind').disabled = els.typeBtn.disabled;
  q('newConversation').disabled = historySource === 'legacy' || !session || submitting || historySaving || Boolean(pendingRequest);
  els.submitBtn.title = !genEnabled ? genMsg : textOnlyConflict ? '这个模型只支持文生图，请移除参考图或切换模型' : `生成${kindName()}（Ctrl+Enter）`;
  // Hide old generationState element if it still exists in DOM
  const genStateEl = q('generationState');
  if (genStateEl) genStateEl.hidden = true;
}

let refCache = [];
let refThumbURLs = [];
let frameFiles = [null, null];
let frameURLs = [];

function referenceMode() {
  return mediaKind === 'image' ? 'reference' : els.parameterFields.querySelector('[data-field="mode"]')?.value || '';
}

function followFirstFrame() {
  return referenceMode() === 'frames' && profile?.reference_upload?.frame_ratio === 'adaptive';
}

function activeReferenceFiles() {
  if (referenceMode() === 'reference') return refCache;
  if (referenceMode() === 'frames') return frameFiles.filter(Boolean);
  return [];
}

function updateReferenceMode() {
  const mode = referenceMode();
  const textOnly = mediaKind === 'image' && selectedModel()?.id === 'grok-imagine-image-2.0-文生';
  const upload = mediaKind === 'video' && profile?.reference_upload;
  const types = upload ? ['image', 'video', 'audio'].filter(kind => upload[kind + 's']) : ['image'];
  els.refInput.accept = types.map(kind => `${kind}/*`).join(',');
  els.refInput.setAttribute('aria-label', types.length > 1 || types[0] !== 'image' ? '上传参考素材' : '上传参考图');
  els.refStack.hidden = mode !== 'reference' || (textOnly && !refCache.length);
  els.refInput.disabled = mode !== 'reference' || textOnly;
  els.refInput.closest('label').hidden = textOnly;
  els.frameReferences.hidden = mode !== 'frames';
  els.frameStartInput.disabled = mode !== 'frames';
  els.frameEndInput.disabled = mode !== 'frames';
  els.promptInput.placeholder = mediaKind === 'image' ? '描述你想创作的图片…' : mode === 'reference' ? '描述你的创意…'
    : mode === 'frames' ? '描述首尾帧之间的变化…' : '描述你想生成的视频…';
}

function validReferenceFiles(files) {
  if (files.some(file => !file.type.startsWith('image/')) ||
      files.reduce((sum, file) => sum + file.size, 0) > 60 * 1024 * 1024) {
    setNotice('参考图必须是图片，合计不能超过 60 MB');
    return false;
  }
  return true;
}

function renderFrames() {
  for (const url of frameURLs) URL.revokeObjectURL(url);
  frameURLs = [];
  frameFiles.forEach((file, index) => {
    const slot = els.frameReferences.querySelector(`[data-frame-slot="${index}"]`);
    const pick = slot.querySelector('.frame-pick');
    const img = slot.querySelector('img');
    const remove = slot.querySelector('.frame-remove');
    const name = index ? '尾帧' : '首帧';
    img.hidden = !file;
    remove.hidden = !file;
    slot.classList.toggle('has-image', Boolean(file));
    pick.setAttribute('aria-label', `${file ? '替换' : '上传'}${name}`);
    pick.title = file ? `替换${name}：${file.name}` : `上传${name}`;
    if (file) {
      const url = URL.createObjectURL(file);
      frameURLs.push(url);
      img.src = url;
      img.alt = file.name;
    } else {
      img.removeAttribute('src');
      img.alt = '';
    }
  });
}

function setFrameFile(index, file) {
  const next = [...frameFiles];
  next[index] = file;
  if (!validReferenceFiles(next.filter(Boolean))) return;
  frameFiles = next;
  renderFrames();
}

function clearReferenceFiles() {
  setReferenceFiles([]);
  frameFiles = [null, null];
  els.frameStartInput.value = '';
  els.frameEndInput.value = '';
  renderFrames();
}

function setReferenceFiles(list) {
  const transfer = new DataTransfer();
  for (const file of list) transfer.items.add(file);
  els.refInput.files = transfer.files;
  onReferenceChange();
}

// Picking or dropping more images appends to the current set instead of replacing it.
function addReferenceFiles(incoming) {
  if (historySource !== 'workbench') { setNotice('请先返回工作台任务，再使用参考图。'); return; }
  const mode = referenceMode();
  const files = Array.from(incoming);
  if (!files.length) return;
  if (mediaKind === 'image') {
    try { api.validateImageRequest({ model: selectedModel()?.id, referenceFiles: [...refCache,...files] }); }
    catch (error) { setNotice(error.message); setReferenceFiles(refCache); return; }
  }
  if (mode === 'frames') {
    const slots = frameFiles.map((file, index) => file ? -1 : index).filter(index => index >= 0);
    if (files.length > slots.length) {
      setNotice('首尾帧最多两张图片，请替换或移除已有图片');
      return;
    }
    const next = [...frameFiles];
    files.forEach((file, index) => { next[slots[index]] = file; });
    if (!validReferenceFiles(next.filter(Boolean))) return;
    frameFiles = next;
    renderFrames();
    return true;
  }
  if (mode !== 'reference') {
    setNotice(mode === 'text' ? '文生视频不支持上传图片' : '当前模型未提供参考图模式');
    setReferenceFiles(refCache);
    return;
  }
  const next = [...refCache, ...files];
  const upload = mediaKind === 'video' && profile?.reference_upload;
  try {
    if (upload) api.validateVideoReferences({ mode }, next, upload);
  } catch (error) {
    setNotice(error.message);
    setReferenceFiles(refCache);
    return;
  }
  const exceedsTotal = upload && next.reduce((sum, file) => sum + file.size, 0) > 60 * 1024 * 1024;
  if (exceedsTotal || (!upload && !validReferenceFiles(next))) {
    if (exceedsTotal) setNotice('参考素材合计不能超过 60 MB');
    setReferenceFiles(refCache);
    return;
  }
  setReferenceFiles(next);
  return true;
}

function onReferenceChange() {
  if (refURL) URL.revokeObjectURL(refURL);
  refURL = null;
  const files = Array.from(els.refInput.files);
  const modeChanged = Boolean(refCache.length) !== Boolean(files.length);
  refCache = files;
  for (const url of refThumbURLs) URL.revokeObjectURL(url);
  refThumbURLs = [];
  els.refThumbs.replaceChildren();
  files.forEach((file, index) => {
    const url = URL.createObjectURL(file);
    refThumbURLs.push(url);
    const thumb = document.createElement('div');
    thumb.className = 'ref-thumb';
    thumb.title = file.name;
    const kind = file.type.split('/')[0];
    const img = document.createElement(kind === 'video' ? 'video' : kind === 'audio' ? 'span' : 'img');
    if (kind === 'audio') img.textContent = '音频';
    else {
      img.src = url;
      img.setAttribute('aria-label', file.name);
      if (kind === 'image') img.alt = file.name;
      else img.muted = true;
      if (kind === 'video') img.style.cssText = 'display:block;width:100%;height:100%;object-fit:cover;border-radius:inherit';
    }
    const remove = document.createElement('button');
    remove.type = 'button';
    remove.className = 'ref-thumb-remove';
    remove.setAttribute('aria-label', `移除 ${file.name}`);
    remove.title = `移除 ${file.name}`;
    remove.append(icon('x'));
    remove.addEventListener('click', event => {
      event.preventDefault();
      setReferenceFiles(files.filter((_, i) => i !== index));
    });
    thumb.append(img, remove);
    els.refThumbs.append(thumb);
  });
  if (mediaKind === 'image') {
    if (modeChanged) updateImageFields(fieldValues());
    updateReferenceMode();
  }
  syncModelMenu();
  updateSubmitState();
}

async function onSubmit() {
  if (historySource !== 'workbench' || !historyReady || els.submitBtn.disabled || submitting) return;
  if (mediaKind === 'video' && !Number.isFinite(modelQuote(selectedModel()).amount)) return;
  const prompt = els.promptInput.value.trim();
  let requestPrompt = mediaKind === 'image' && mjNoText && isMidjourney(selectedModel()) ? appendMidjourneyNoText(prompt) : prompt;
  let parameters;
  try {
    parameters = readParameters();
    const count = activeReferenceFiles().length;
    if (mediaKind === 'image') api.validateImageRequest({
      prompt: requestPrompt, model: els.modelSelect.value, referenceFiles: activeReferenceFiles(),
    });
    if (parameters.mode === 'text' && count) throw new Error('文生视频模式不能携带参考图');
    const upload = mediaKind === 'video' && profile?.reference_upload;
    if (mediaKind === 'video') api.validateVideoReferences(parameters, activeReferenceFiles(), upload);
    if (!upload && parameters.mode === 'reference' && !count) throw new Error('全能参考需要至少一张图片');
    if (!upload && parameters.mode === 'frames' && !frameFiles[0]) throw new Error('请上传首帧图片，尾帧可选');
  } catch (error) {
    setNotice(error.message);
    return;
  }
  if (mediaKind === 'image')
    ({ prompt: requestPrompt, parameters } = prepareStudioMjRequest(els.modelSelect.value, requestPrompt, parameters));
  const version = viewVersion;
  const kind = mediaKind, owner = session;
  const conversation = historyConversations().find(item => item.id === selectedJob);
  const requestId = crypto.randomUUID();
  const request = {
    prompt: requestPrompt, model: els.modelSelect.value, group: _activeGroupId, parameters,
    referenceFiles: activeReferenceFiles(), videoUpload: kind === 'video' ? profile?.reference_upload : undefined, idempotencyKey: requestId,
  };
  submitting = true;
  rememberPending({ requestId, prompt, kind, source: 'workbench' });
  setNotice();
  const msgId = appendTaskMessage(prompt, request.referenceFiles.map(file => file.name));
  updateAiCard(msgId, '提交中', null);
  try {
    const job = kind === 'image' ? await api.submitImageJob(request) : await api.submitVideoJob(request);
    if (owner !== session) return;
    if (api.jobSource(job) !== 'workbench' || (job.request_id && job.request_id !== requestId))
      throw new Error('提交回执与原请求不匹配');
    rememberPending(null);
    if (version === viewVersion && els.promptInput.value.trim() === prompt) {
      els.promptInput.value = '';
      resizePrompt();
      clearReferenceFiles();
    }
    upsertJob(job);
    if (kind === 'image') {
      if (version === viewVersion) {
        selectedJob = `job:${job.id}`;
        renderHistory();
      }
    } else try {
      const next = copyHistoryState();
      const target = conversation ? saveConversationIn(next, conversation) : {
        id: crypto.randomUUID(), title: historyTitle(job), job_ids: [],
        created_at: job.created_at || Math.floor(Date.now() / 1000), updated_at: Math.floor(Date.now() / 1000),
      };
      if (!conversation) next.conversations.push(target);
      if (!target.job_ids.includes(job.id)) target.job_ids.push(job.id);
      target.updated_at = Math.floor(Date.now() / 1000);
      next.hidden_job_ids = [...new Set([...next.hidden_job_ids, job.id])];
      await persistHistory(next);
      if (version === viewVersion) {
        selectedJob = target.id;
        els.threadTitle.textContent = target.title;
        renderHistory();
      }
    } catch (error) {
      if(owner===session && version===viewVersion) {
        if(isTransient(error))void refreshHistory();
        else setNotice("原任务已提交，对话记录未保存。",false,"info");
      }
    }
    await watchJob(job, msgId);
  } catch (error) {
    if (owner !== session) return;
    if (error instanceof api.ApiError && [400,401,402,403,404,413,415,422,429].includes(error.status)) {
      rememberPending(null);
      updateAiCard(msgId, error.message || '生成请求未被受理', -1, false, 'failed');
    } else {
      updateAiCard(msgId, '正在同步结果', null);
      await resolvePending(msgId);
    }
  } finally {
    submitting = false;
    updateSubmitState();
    api.notifyParent('new-api-video-account-changed');
  }
}

async function resolvePending(msgId) {
  if (!pendingRequest || activeReceipt === pendingRequest || historyClosed) return;
  const pending = pendingRequest, owner = session, kind = pending.kind || 'video', epoch = historyEpoch;
  activeReceipt=pending;
  clearTimeout(receiptTimer);
  els.pendingRequest.hidden = Boolean(msgId && q(msgId));
  els.pendingCheck.disabled = true;
  try {
    const data = await api.listJobs({ requestId: pending.requestId, kind, source: 'workbench' });
    let job = data.items.find(item => item.request_id === pending.requestId && item.kind === kind && api.jobSource(item) === 'workbench');
    // Only pre-source pending receipts may reconcile against unmarked jobs, by exact request id.
    if (!job && pending.source == null) {
      const legacy = await api.listJobs({ requestId: pending.requestId, kind, source: 'legacy' });
      job = legacy.items.find(item => item.request_id === pending.requestId && item.kind === kind && api.jobSource(item) === 'legacy');
    }
    if (session !== owner || pendingRequest !== pending || epoch !== historyEpoch) return;
    if (!job) {
      scheduleReceipt(pending,msgId);
      return;
    }
    if (api.jobSource(job) === 'legacy') recoveredPendingJobs.add(job.id);
    rememberPending(null);
    upsertJob(job);
    if (msgId && q(msgId)) await watchJob(job, msgId);
    else await openJob(job.id);
    setNotice();
  } catch (error) {
    if (session === owner && pendingRequest === pending && epoch === historyEpoch) {
      if (isTransient(error)) scheduleReceipt(pending,msgId);
      else {
        els.pendingRequest.hidden=true;
        setNotice(error.status===401?'请重新登录以恢复原任务。':'无法读取原任务记录，请勿重复提交。',false,'info');
      }
    }
  } finally {
    if(activeReceipt===pending)activeReceipt=null;
    els.pendingCheck.disabled = false;
  }
}

function stopPolling() {
  for (const state of pollers.values()) clearTimeout(state.timer);
  pollers.clear();
}

function getTypedJob(id, kind) {
  return kind === 'image' ? api.getImageJob(id) : api.getJob(id);
}

const temporaryStatusError=isTransient;

async function resumeJob(id, msgId, kind) {
  const version = viewVersion, epoch = historyEpoch, owner = session;
  try {
    const job = await getTypedJob(id,kind);
    if (version === viewVersion && epoch === historyEpoch && owner === session) await watchJob(job, msgId);
  } catch (error) {
    if (version !== viewVersion || epoch !== historyEpoch || owner !== session || !q(msgId) || historyClosed)return;
    if(isTransient(error)){
      const state={timer:null};
      pollers.set(id,state);
      state.timer=setTimeout(()=>{
        if(pollers.get(id)===state && version===viewVersion && epoch===historyEpoch && owner===session && !historyClosed)
          void resumeJob(id,msgId,kind);
      },5000);
    } else {
      updateAiCard(msgId,"原任务记录无法读取，请检查登录状态。",-1);
    }
  }
}

async function watchJob(job, msgId) {
  const version = viewVersion, epoch = historyEpoch, owner = session;
  if (!q(msgId)) return;
  const existing = pollers.get(job.id);
  if (existing) clearTimeout(existing.timer);
  const state = { timer: null };
  pollers.set(job.id, state);
  async function update(current) {
    if (pollers.get(job.id) !== state || version !== viewVersion || epoch !== historyEpoch || owner !== session) return;
    if (!q(msgId)) { pollers.delete(job.id); return; }
    if (current.id !== job.id || !matchesHistory(current)) {
      pollers.delete(job.id);
      updateAiCard(msgId, '任务不属于当前历史来源，未加入工作台', -1);
      return;
    }
    upsertJob(current);
    const terminal = current.status === 'succeeded' || current.status === 'failed';
    const meter=displayProgress(current.status,current.progress_source==='upstream'?current.progress:null);
    if(current.status!=='failed') updateAiCard(msgId, meter.label, meter.percent);
    if(current.status!=='uncertain') state.misses=0;
    if (terminal) {
      pollers.delete(job.id);
      api.notifyParent('new-api-video-account-changed');
      if (current.status === 'succeeded') await showResult(msgId, current);
      else {
        updateAiCard(msgId, current.failure_reason || current.error || '', -1, false, current.status);
      }
      return;
    }
    const check = async () => {
      if (pollers.get(job.id) !== state || version !== viewVersion || epoch !== historyEpoch || owner !== session || !q(msgId)) {
        if (pollers.get(job.id) === state) pollers.delete(job.id);
        return;
      }
      let next;
      try {
        next = await getTypedJob(job.id,job.kind);
      } catch (error) {
        if (pollers.get(job.id) !== state || version !== viewVersion || epoch !== historyEpoch || owner !== session) return;
        if (temporaryStatusError(error)) {
          state.misses=(state.misses||0)+1;
          state.timer = setTimeout(check, recoveryDelay(state.misses-1));
          return;
        }
        pollers.delete(job.id);
        updateAiCard(msgId, `查询中断：${error.message}，未重新提交`, -1);
        return;
      }
      await update(next);
    };
    const delay=current.status==='uncertain'?recoveryDelay(state.misses||0):2000;
    if(current.status==='uncertain')state.misses=(state.misses||0)+1;
    state.timer = setTimeout(check, delay);
  }
  await update(job);
}

async function showResult(msgId, job) {
  if (!matchesHistory(job)) return;
  const version = viewVersion, epoch = historyEpoch, owner = session;
  try {
    if (job.kind === 'image') {
      const blobs = await api.getImageResults(job.id);
      if (version !== viewVersion || !q(msgId)) return;
      const grid = document.createElement('div'); grid.className = 'image-results';
      for (const [i,blob] of blobs.entries()) {
        const url = URL.createObjectURL(blob);
        imageURLs.add(url);
        const figure = document.createElement('figure'), image = document.createElement('img');
        image.className = 'result-image'; image.alt = `生成图片 ${i+1}`; image.src = url;
        const open = document.createElement('button'); open.type='button'; open.className='image-result-open';
        open.setAttribute('aria-label',`查看第 ${i+1} 张大图`);
        open.addEventListener('click',()=>{
          const dialog=q('imagePreview'); dialog.querySelector('img').src=url; dialog.showModal();
        });
        open.append(image);
        const caption=document.createElement('figcaption'), download=document.createElement('a');
        const ext=blob.type.split('/')[1].replace('jpeg','jpg');
        download.className='btn btn-ghost'; download.href=url; download.download=`${job.id}-${i+1}.${ext}`;
        download.textContent='下载'; download.setAttribute('aria-label',`下载第 ${i+1} 张图片`);
        const reuse=document.createElement('button'); reuse.type='button'; reuse.className='btn btn-ghost'; reuse.textContent='用作参考';
        reuse.addEventListener('click',()=>{ if(addReferenceFiles([new File([blob],download.download,{type:blob.type})])) els.promptInput.focus(); });
        if (historySource === 'workbench') caption.append(reuse);
        caption.append(download); figure.append(open,caption); grid.append(figure);
      }
      const body=q(`${msgId}-body`); body.className='msg-result'; body.replaceChildren(grid);
      q(`${msgId}-top`).className='msg-ai-card-top'; scrollThread();
      return;
    }
    let result = resultURLs.get(job.id);
    if (!result) {
      const blob = await api.getJobResult(job.id);
      if (version !== viewVersion || !q(msgId)) return;
      result = { url: URL.createObjectURL(blob), blob };
      resultURLs.set(job.id, result);
    }
    if (!q(msgId)) return;
    const body = q(`${msgId}-body`);
    body.className = 'msg-result';
    body.replaceChildren();
    const video = document.createElement('video');
    video.className = 'result-video';
    video.controls = true;
    video.playsInline = true;
    video.preload = 'metadata';
    video.src = result.url;
    // Apply portrait class for 9:16 videos
    const aspectRatio = job.parameters?.aspect_ratio || '';
    const resolution = job.parameters?.resolution || '';
    if (aspectRatio === '9:16' || resolution.startsWith('9:')) {
      video.classList.add('portrait');
    }
    video.addEventListener('error', () => setNotice('视频无法播放，仍可下载原文件'));
    const footer = document.createElement('div');
    footer.className = 'result-footer';
    const meta = document.createElement('div');
    meta.className = 'result-meta';
    const title = document.createElement('div');
    title.className = 'result-meta-title';
    title.textContent = job.prompt || job.id;
    const sub = document.createElement('div');
    sub.className = 'result-meta-sub';
    const seconds = job.parameters?.seconds || job.parameters?.duration;
    sub.textContent = [job.group, job.model, seconds && `${seconds}s`, job.parameters?.resolution].filter(Boolean).join(' · ');
    meta.append(title, sub);
    const download = document.createElement('a');
    download.className = 'btn btn-primary';
    download.textContent = '下载';
    download.href = result.url;
    download.download = `${job.id}.mp4`;
    download.setAttribute('aria-label', `下载视频 ${job.id}`);
    const add = document.createElement('button');
    add.type = 'button'; add.className = 'btn btn-ghost'; add.textContent = '加入画布';
    const receipt = document.createElement('div');
    receipt.setAttribute('role','status');
    const source = historySource, conversationId = selectedJob || `job:${job.id}`;
    add.addEventListener('click', () => openCanvas({
      pick:true, jobId:job.id, conversationId,
      added: ({title, projectId, nodeId}) => {
        canvasReturns.set(job.id, { source, conversationId });
        const jump = document.createElement('button');
        jump.type='button'; jump.className='btn btn-ghost'; jump.textContent='查看节点';
        jump.addEventListener('click', () => openCanvas({projectId,nodeId}));
        receipt.className='canvas-add-status';
        receipt.replaceChildren(document.createTextNode(`已加入「${title}」`),jump);
        jump.focus({preventScroll:true});
      },
    }));
    footer.append(meta, add, download);
    body.append(video, footer);
    body.append(receipt);
    q(msgId).dataset.sourceJob = job.id;
    resultTakeStrip();
    q(`${msgId}-top`).className = 'msg-ai-card-top';
    scrollThread();
  } catch (error) {
    if (version !== viewVersion || epoch !== historyEpoch || owner !== session || !q(msgId)) return;
    if (temporaryStatusError(error) || error.status===409) {
      updateAiCard(msgId, '正在保存结果', null);
      const existing = pollers.get(job.id);
      if (existing) clearTimeout(existing.timer);
      const state = { timer: null };
      pollers.set(job.id, state);
      state.timer = setTimeout(() => {
        if (pollers.get(job.id) !== state) return;
        pollers.delete(job.id);
        if (version === viewVersion && epoch === historyEpoch && owner === session && q(msgId)) {
          if(error.status===409)void resumeJob(job.id,msgId,job.kind);
          else void showResult(msgId,job);
        }
      }, 5000);
      return;
    }
    updateAiCard(msgId, `结果读取失败：${error.message}`, -1);
    addCardAction(msgId, '重新读取结果', () => showResult(msgId, job));
  }
}

function sourceCards() { return [...els.threadInner.querySelectorAll('.msg-ai-card[data-source-job]')]; }
function selectResult(jobId) {
  const card = sourceCards().find(item => item.dataset.sourceJob === jobId);
  if (!card) return false;
  card.tabIndex = -1;
  card.focus({preventScroll:true});
  card.scrollIntoView?.({block:'center',behavior:'instant'});
  document.querySelectorAll('.take-strip button').forEach(b => b.setAttribute('aria-pressed',String(b.dataset.job === jobId)));
  return true;
}
async function revealSource(jobId, conversationId) {
  const target = canvasReturns.get(jobId);
  const source = target?.conversationId === conversationId ? target.source : 'workbench';
  if (mediaKind !== 'video' || historySource !== source) {
    await switchKind('video', source);
    if (mediaKind !== 'video' || historySource !== source) { setNotice('当前请求尚待确认，暂时无法返回来源视频。'); return; }
  }
  let group = historyConversations().find(c => c.id === conversationId && c.job_ids.includes(jobId)) ||
    historyConversations().find(c => c.job_ids.includes(jobId));
  if ((!group || selectedJob === group.id) && sourceCards().some(c => c.dataset.sourceJob === jobId)) {
    if (view !== 'create') {
      switchView('create');
      els.threadTitle.textContent = group ? historyTitle(group) : '创作';
    }
    if (selectResult(jobId)) return;
  }
  if (!group && historySource === 'workbench') {
    const epoch = historyEpoch, version = viewVersion, owner = session;
    let job;
    try { job = await api.getJob(jobId); }
    catch (error) {
      if (epoch === historyEpoch && version === viewVersion && owner === session) setNotice(`来源任务读取失败：${error.message}`);
      return;
    }
    if (epoch !== historyEpoch || version !== viewVersion || owner !== session) return;
    const origin = api.jobSource(job);
    if (job.id !== jobId || origin === 'canvas' || origin === null) {
      setNotice('任务不属于当前历史来源，未加入工作台');
      return;
    }
    if (origin === 'legacy' && !recoveredPendingJobs.has(jobId)) {
      await switchKind('video', 'legacy');
      if (historySource !== 'legacy' || mediaKind !== 'video') return;
      group = historyConversations().find(c => c.job_ids.includes(jobId));
    }
  }
  if (!await openConversation(group?.id || `job:${jobId}`, group?.job_ids || [jobId])) return;
  if (!selectResult(jobId)) setNotice('未能定位来源版本，请检查原任务是否仍可读取。');
}
function resultTakeStrip() {
  const cards = sourceCards();
  let strip = q('resultTakeStrip');
  if (cards.length < 2) { strip?.remove(); return; }
  if (!strip) { strip = document.createElement('div'); strip.id='resultTakeStrip'; strip.className='take-strip'; strip.setAttribute('role','group'); strip.setAttribute('aria-label','本会话成片版本'); els.threadScroll.before(strip); }
  strip.hidden = view !== 'create';
  const active = strip.querySelector('[aria-pressed="true"]')?.dataset.job;
  strip.replaceChildren(...cards.map((card,i) => {
    const b=document.createElement('button'), v=document.createElement('video'), label=document.createElement('span');
    b.type='button'; b.dataset.job=card.dataset.sourceJob; b.setAttribute('aria-pressed',String(b.dataset.job===active));
    b.setAttribute('aria-label',`定位第 ${i+1} 版`); label.textContent=`第 ${i+1} 版`;
    v.muted=true; v.playsInline=true; v.preload='metadata'; v.src=card.querySelector('.result-video').src;
    b.append(v,label); b.addEventListener('click',()=>selectResult(b.dataset.job)); return b;
  }));
}

async function refreshHistory(more = false) {
  if (historyLoading || historySaving) return;
  const epoch = historyEpoch, kind = mediaKind, source = historySource, currentSession = session;
  historyLoading = true;
  els.historyRefresh.disabled = true;
  els.historyMore.disabled = true;
  try {
    const page = more ? historyPage + 1 : 1;
    const [listing, snapshot] = await Promise.allSettled([
      api.listJobs({ page, kind, source }), kind === 'video' && source === 'workbench' ? api.getHistory() : null,
    ]);
    if (session !== currentSession || epoch !== historyEpoch) return;
    if (snapshot.status === 'rejected') throw snapshot.reason;
    const history = snapshot.value;
    historyState = history?.manifest || null;
    historyRevision = history?.revision ?? 0;
    historyLinkedJobs = readLinkedHistoryJobs(history);
    if (listing.status === 'rejected') {
      historyReady = false;
      renderHistory();
      throw listing.reason;
    }
    const data = listing.value;
    jobs = more ? [...new Map([...jobs, ...data.items].map(job => [job.id, job])).values()] : data.items;
    historySeenIds = new Set([...(more ? historySeenIds : []), ...data.items.map(job => job.id)]);
    historyExhausted = data.items.length === 0;
    historyReady = true;
    historyPage = page;
    historyTotal = data.total;
    renderHistory();
    scheduleHistoryPolling();
  } catch (error) {
    if (session !== currentSession || epoch !== historyEpoch) return;
    setNotice(`历史加载失败：${error.message}`);
    if (!historyConversations().length) els.historyList.textContent = '历史加载失败';
  } finally {
    if (epoch === historyEpoch) {
      historyLoading = false;
      els.historyRefresh.disabled = false;
      els.historyMore.disabled = false;
      updateSubmitState();
    }
  }
}

function copyHistoryState() {
  if (historySource !== 'workbench') throw new Error('旧记录为只读，请先返回工作台任务');
  if (!historyState) throw new Error('对话记录尚未加载，请刷新后重试');
  return JSON.parse(JSON.stringify(historyState));
}

function saveConversationIn(state, source) {
  let conversation = state.conversations.find(item => item.id === source.id);
  if (!conversation) {
    conversation = { id: source.id, title: historyTitle(source), job_ids: [...source.job_ids],
      created_at: source.created_at || 0, updated_at: Math.floor(Date.now() / 1000) };
    state.conversations.push(conversation);
  }
  state.hidden_job_ids = [...new Set([...state.hidden_job_ids, ...source.job_ids])];
  return conversation;
}

async function persistHistory(manifest) {
  if (historySource !== 'workbench') throw new Error('旧记录为只读，未修改对话');
  if (historySaving) throw new Error('对话正在保存，请稍候');
  const currentSession = session;
  historySaving = true;
  updateSubmitState();
  try {
    const data = await api.saveHistory(historyRevision, manifest);
    if (session !== currentSession) throw new Error('账号已切换，请重新打开工作台');
    historyState = data.manifest;
    historyRevision = data.revision;
    historyLinkedJobs = readLinkedHistoryJobs(data);
    renderHistory();
    return data;
  } catch (error) {
    if (error.status === 409) throw new Error('对话已在其他窗口更新，请刷新历史后再操作');
    throw error;
  } finally {
    historySaving = false;
    updateSubmitState();
  }
}

function readLinkedHistoryJobs(history) {
  const ids = new Set((history?.manifest.conversations || []).flatMap(item => item.job_ids));
  return new Map((history?.jobs || []).filter(job => ids.has(job.id) && job.kind === 'video' &&
    ['workbench', 'legacy'].includes(api.jobSource(job))).map(job => [job.id, job]));
}

function matchesHistory(job) {
  if (job.kind !== mediaKind) return false;
  const source = api.jobSource(job);
  if (source === historySource) return true;
  return historySource === 'workbench' && source === 'legacy' &&
    (historyLinkedJobs.has(job.id) || recoveredPendingJobs.has(job.id));
}

function historyConversations() {
  const stored = historyState?.conversations || [];
  const hidden = new Set(historyState?.hidden_job_ids || []);
  const byId = new Map([...historyLinkedJobs, ...jobs.map(job => [job.id, job])]);
  for (const item of stored) for (const id of item.job_ids) hidden.add(id);
  return [
    ...stored.map(item => {
      const job_ids = item.job_ids.filter(id => byId.has(id) && matchesHistory(byId.get(id)));
      const turns = job_ids.map(id => byId.get(id));
      const state = turns.find(job => pendingStatuses.has(job.status)) ||
        turns.find(job => job.status === 'failed') || turns.find(job => job.status === 'uncertain') || turns.at(-1);
      return { ...item, job_ids, prompt: turns[0]?.prompt || item.title,
        model: [...new Set(turns.map(job => job.model).filter(Boolean))].join(' · '),
        status: state?.status || 'uncertain' };
    }).filter(item => item.job_ids.length),
    ...jobs.filter(job => matchesHistory(job) && !hidden.has(job.id)).map(job => ({
      ...job, id: `job:${job.id}`, job_ids: [job.id],
    })),
  ];
}

function upsertJob(job) {
  if (!matchesHistory(job)) return;
  if (historyLinkedJobs.has(job.id)) historyLinkedJobs.set(job.id, job);
  const index = jobs.findIndex(item => item.id === job.id);
  if (index < 0) {
    jobs.unshift(job);
  } else jobs[index] = job;
  renderHistory();
  scheduleHistoryPolling();
}

function scheduleHistoryPolling() {
  clearTimeout(historyTimer);
  historyTimer = null;
  const allJobs = new Map([...historyLinkedJobs, ...jobs.map(job => [job.id, job])]);
  if (!session || historyClosed || historyPolling || ![...allJobs.values()].some(job => pendingStatuses.has(job.status))) return;
  historyTimer = setTimeout(async () => {
    const currentSession = session;
    const epoch = historyEpoch;
    let failed = false;
    historyPolling = true;
    try {
      for (const job of [...allJobs.values()].filter(historyDue)) {
        if(session!==currentSession || epoch!==historyEpoch || historyClosed) return;
        if(job.status==='uncertain')historyCheckedAt.set(job.id,Date.now());
        else historyCheckedAt.delete(job.id);
        let current;
        try {
          current = await getTypedJob(job.id, job.kind);
        } catch (error) {
          if (!temporaryStatusError(error)) throw error;
          if (session !== currentSession || epoch !== historyEpoch) return;
          continue;
        }
        if (session !== currentSession || epoch !== historyEpoch) return;
        if ((jobs.some(item => item.id === current.id) || historyLinkedJobs.has(current.id)) &&
            (current.status !== job.status || current.progress !== job.progress)) upsertJob(current);
      }
    } catch (error) {
      failed = true;
      if (session === currentSession && epoch === historyEpoch) setNotice(`任务状态更新失败：${error.message}。请刷新历史重试`);
    } finally {
      historyPolling = false;
      if ((!failed || epoch !== historyEpoch) && session === currentSession) scheduleHistoryPolling();
    }
  }, 5000);
}

function historyTitle(job) {
  if (job.title) return job.title;
  const original = job.prompt?.trim() || job.id;
  const compact = original.replace(/\s+/g, ' ');
  const content = compact.replace(/^(?:请(?:帮我|为我)?|帮我|为我)?\s*(?:生成|制作|创作)\s*(?:一[支段个条部]\s*(?:视频)?|视频|(?=\d+(?:\.\d+)?\s*秒))[\s:：,，、]*/, '');
  if (content === compact) return compact;
  const title = content.replace(/^(?:(?:(?:总时长|时长)?(?:固定为|为)?\s*\d+(?:\.\d+)?\s*秒(?:钟)?|\d+\s*[:：]\s*\d+\s*(?:竖屏|横屏)?|竖屏|横屏)[\s,，、:：]*(?:的)?)+/, '');
  return title || compact;
}

function renderHistory() {
  const conversations = historyConversations();
  if (historyMenuJob && !conversations.some(job => job.id === historyMenuJob)) closeHistoryMenu();
  els.historyList.replaceChildren();
  if (!conversations.length) {
    const empty = document.createElement('div');
    empty.className = 'hist-empty';
    empty.textContent = '暂无对话';
    els.historyList.append(empty);
    els.historyMore.hidden = historyExhausted || historySeenIds.size >= historyTotal;
    return;
  }
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const yesterday = new Date(today);
  yesterday.setDate(today.getDate() - 1);
  const week = new Date(today);
  week.setDate(today.getDate() - 6);
  const sections = new Map();
  const entries = conversations.map(job => {
    const value = job.created_at;
    const parsed = value == null || value === '' ? null : new Date(typeof value === 'number' ? value * 1000 : value);
    return { job, date: parsed && !Number.isNaN(parsed.getTime()) ? parsed : null };
  }).sort((a, b) => (b.date?.getTime() ?? 0) - (a.date?.getTime() ?? 0));
  for (const { job, date } of entries) {
    const group = !date ? '日期未知' : date >= today ? '今天' : date >= yesterday ? '昨天' : date >= week ? '近七天' : '更早';
    if (!sections.has(group)) {
      const section = document.createElement('section');
      section.className = 'hist-group';
      section.setAttribute('aria-label', group);
      const heading = document.createElement('h3');
      heading.className = 'hist-group-label';
      heading.textContent = group;
      const items = document.createElement('div');
      items.className = 'hist-group-items';
      section.append(heading, items);
      els.historyList.append(section);
      sections.set(group, items);
    }
    const statusClass = { succeeded: 'status-succeeded', running: 'status-running',
      submitted: 'status-running', queued: 'status-running',
      failed: 'status-failed', uncertain: 'status-uncertain' }[job.status] || '';
    const row = document.createElement('div');
    row.className = `hist-row ${statusClass}`;
    const button = document.createElement('button');
    button.type = 'button';
    button.className = `hist-item${job.id === selectedJob ? ' active' : ''} ${statusClass}`;
    button.setAttribute('aria-label', `${statusText[job.status] || job.status}：${job.title || job.prompt || job.id}`);
    button.setAttribute('aria-current', String(job.id === selectedJob));
    button.title = job.prompt || job.id;

    const info = document.createElement('div');
    info.className = 'hist-info';
    const title = document.createElement('div');
    title.className = 'hist-title';
    title.textContent = historyTitle(job);
    const branch = job.title?.match(/（\d+）$/);
    if (branch) {
      title.classList.add('has-branch');
      const name = document.createElement('span');
      name.className = 'hist-title-text';
      name.textContent = job.title.slice(0, -branch[0].length);
      const suffix = document.createElement('span');
      suffix.className = 'hist-title-suffix';
      suffix.textContent = branch[0];
      title.replaceChildren(name, suffix);
    }
    const meta = document.createElement('div');
    meta.className = 'hist-meta';
    if (job.model) {
      const model = document.createElement('span');
      model.className = 'hist-model';
      model.textContent = job.model;
      model.title = job.model;
      meta.append(model);
    }
    if (date) {
      const part = document.createElement('span');
      part.className = 'hist-detail';
      part.textContent = date >= yesterday ? date.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false }) : fmtTime(job.created_at);
      meta.append(part);
      meta.title = date.toLocaleString('zh-CN');
    }
    info.append(title, meta);

    button.append(info);
    button.addEventListener('click', () => openConversation(job.id));
    const menuButton = document.createElement('button');
    menuButton.type = 'button';
    menuButton.className = 'hist-menu-trigger';
    menuButton.title = '更多操作';
    menuButton.setAttribute('aria-label', `更多操作：${historyTitle(job)}`);
    menuButton.setAttribute('aria-haspopup', 'menu');
    menuButton.setAttribute('aria-expanded', String(historyMenuJob === job.id));
    menuButton.setAttribute('aria-controls', 'historyMenu');
    if (historyMenuJob === job.id) historyMenuTrigger = menuButton;
    menuButton.append(icon('ellipsis'));
    menuButton.addEventListener('click', () => {
      if (historyMenuJob === job.id) return closeHistoryMenu(true);
      const bounds = menuButton.getBoundingClientRect();
      openHistoryMenu(job, menuButton, bounds.right, bounds.bottom + 4);
    });
    if (mediaKind === 'video' && historySource === 'workbench') row.addEventListener('contextmenu', event => {
      event.preventDefault();
      openHistoryMenu(job, menuButton, event.clientX, event.clientY);
    });
    if (mediaKind === 'video' && historySource === 'workbench') button.addEventListener('keydown', event => {
      if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) {
        event.preventDefault();
        const bounds = menuButton.getBoundingClientRect();
        openHistoryMenu(job, menuButton, bounds.right, bounds.bottom + 4);
      }
    });
    row.append(button);
    if (mediaKind === 'video' && historySource === 'workbench') row.append(menuButton);
    if (job.status !== 'succeeded') {
      const slot = document.createElement('span');
      slot.className = 'hist-indicator';
      slot.title = statusText[job.status] || job.status || '状态未知';
      const indicator = pendingStatuses.has(job.status) ? icon('hourglass', 'hist-hourglass') : document.createElement('span');
      if (!pendingStatuses.has(job.status)) indicator.className = 'hist-status-dot';
      indicator.setAttribute('aria-hidden', 'true');
      slot.append(indicator);
      row.append(slot);
    }
    sections.get(group).append(row);
  }
  els.historyMore.hidden = historyExhausted || historySeenIds.size >= historyTotal;
}

async function openJob(id) {
  const conversation = historyConversations().find(item => item.job_ids.includes(id));
  if (conversation) return openConversation(conversation.id);
  return openConversation(`job:${id}`, [id]);
}

async function openConversation(id, jobIds) {
  const conversation = historyConversations().find(item => item.id === id);
  jobIds = conversation?.job_ids || jobIds;
  if (!jobIds?.length) return;
  switchView('create');
  clearThread();
  const version = viewVersion, epoch = historyEpoch, owner = session, kind = mediaKind;
  selectedJob = id;
  renderHistory();
  setNotice();
  try {
    const turns = await Promise.allSettled(jobIds.map(jobId => getTypedJob(jobId,kind)));
    if (version !== viewVersion || epoch !== historyEpoch || owner !== session) return;
    if (turns.some((turn,i) => turn.status === 'fulfilled' && (turn.value.id !== jobIds[i] || !matchesHistory(turn.value)))) {
      selectedJob = null;
      renderHistory();
      throw new Error('任务不属于当前历史来源，未加入工作台');
    }
    const messages = turns.flatMap((turn,i) => {
      if (turn.status === 'fulfilled') {
        const job = turn.value;
        return [{ job, msgId: appendTaskMessage(job.prompt || job.id) }];
      }
      const msgId = appendTaskMessage(jobIds[i]);
      const transient=temporaryStatusError(turn.reason);
      if(transient)updateAiCard(msgId,'正在同步结果',null);
      else updateAiCard(msgId,'此条记录无法读取',-1);
      let attempt=0;
      const active=()=>version===viewVersion && epoch===historyEpoch && owner===session && !historyClosed && q(msgId);
      const retry = async () => {
        if(!active())return;
        try {
          const job = await getTypedJob(jobIds[i],kind);
          if (version !== viewVersion || epoch !== historyEpoch || owner !== session) return;
          if (job.id !== jobIds[i] || !matchesHistory(job)) throw new Error('任务来源不匹配');
          await watchJob(job,msgId);
        } catch (error) {
          if (version !== viewVersion || epoch !== historyEpoch || owner !== session) return;
          if(temporaryStatusError(error)) {
            if(active())setTimeout(retry,recoveryDelay(attempt++));
            return;
          }
          updateAiCard(msgId, `任务查询失败：${error.message}`, -1);
          addCardAction(msgId,'重新读取此条',retry);
        }
      };
      if(transient)setTimeout(retry,recoveryDelay(attempt++));
      else addCardAction(msgId,'重新读取此条',retry);
      return [];
    });
    els.threadTitle.textContent = conversation ? historyTitle(conversation) : messages[0]?.job.prompt || '任务记录';
    closeSidebar();
    await Promise.all(messages.map(({ job, msgId }) => watchJob(job, msgId)));
    return true;
  } catch (error) {
    if (version === viewVersion && epoch === historyEpoch && owner === session) setNotice(`任务加载失败：${error.message}`);
  }
}

function appendTaskMessage(prompt, files = []) {
  els.threadEmpty.hidden = true;
  els.threadEmpty.closest('.thread-wrap')?.classList.remove('is-empty');
  const user = document.createElement('div');
  user.className = 'msg-row user';
  const bubble = document.createElement('div');
  bubble.className = 'msg-user-bubble';
  bubble.textContent = files.length ? `${files.join('、')}\n${prompt}` : prompt;
  user.append(bubble);
  const msgId = `msg-${crypto.randomUUID()}`;
  const row = document.createElement('div');
  row.className = 'msg-row ai';
  row.innerHTML = `<div class="msg-ai-card" id="${msgId}">
    <div class="msg-ai-card-top pending" id="${msgId}-top"></div>
    <div class="msg-generating" id="${msgId}-body">
      <div class="msg-gen-label"><div class="gen-spinner" id="${msgId}-spinner"></div>
        <span id="${msgId}-text"></span></div>
      <div class="gen-track"><div class="gen-fill" id="${msgId}-fill"></div></div>
      <div class="gen-pct" id="${msgId}-pct"></div>
    </div></div>`;
  els.threadInner.append(user, row);
  els.threadTitle.textContent = prompt;
  scrollThread();
  return msgId;
}

function updateAiCard(msgId, text, pct, stopped = false, status = '', reviewed = null) {
  const textEl = q(`${msgId}-text`);
  if (!textEl) return;
  const issue = pct === -1 || stopped ? reviewed || classifyStudioIssue(text, status) : null;
  const error = issue?.level === 'error';
  const card = q(msgId);
  const reviewKey = JSON.stringify([text, pct, stopped, status]);
  card.dataset.reviewKey = reviewKey;
  if (issue && !reviewed) {
    const owner = session;
    reviewStudioIssue(text, status).then(result => {
      if (owner === session && q(msgId) === card && card.dataset.reviewKey === reviewKey)
        updateAiCard(msgId, text, pct, stopped, status, result);
    });
  }
  const body = q(`${msgId}-body`);
  body.querySelector('.studio-issue-details')?.remove();
  if(!reviewed)body.querySelector('.card-action')?.remove();
  card.dataset.issueLevel = issue?.level || '';
  card.setAttribute('role', issue ? error ? 'alert' : 'status' : 'group');
  textEl.textContent = issue ? issue.message.split("\n")[0] : text;
  body.toggleAttribute("data-studio-progress",!issue);
  const track=q(msgId+"-fill").closest(".gen-track");
  track.setAttribute("role","progressbar");
  track.setAttribute("aria-label",textEl.textContent);
  if(pct!=null && pct>=0)track.setAttribute("aria-valuenow",String(pct));
  else track.removeAttribute("aria-valuenow");
  q(`${msgId}-spinner`).hidden = Boolean(issue) || pct != null;
  q(`${msgId}-top`).className = `msg-ai-card-top${issue ? error ? ' error' : ' warning' : pct === 100 ? '' : ' pending'}`;
  const fill = q(`${msgId}-fill`);
  fill.closest('.gen-track').hidden = Boolean(issue);
  fill.className = `gen-fill${pct == null && !issue ? ' indeterminate' : ''}`;
  fill.style.width = pct == null ? '' : `${Math.max(0, pct)}%`;
  q(`${msgId}-pct`).textContent = pct != null && pct >= 0 ? `${Math.round(pct)}%` : '';
  if (issue?.original) {
    const details = document.createElement('details');
    details.className = 'studio-issue-details';
    const summary = document.createElement('summary');
    summary.textContent = '原始详情 / Original details';
    const pre = document.createElement('pre');
    pre.textContent = issue.original;
    details.append(summary, pre);
    body.append(details);
  }
}

function addCardAction(msgId, label, action) {
  const body = q(`${msgId}-body`);
  if (!body) return;
  body.querySelector('.card-action')?.remove();
  const button = document.createElement('button');
  button.className = 'btn btn-ghost card-action';
  button.textContent = label;
  button.addEventListener('click', async () => {
    button.disabled = true;
    try { await action(); }
    finally { button.disabled = false; }
  });
  body.append(button);
}

function clearThread() {
  viewVersion++;
  if (q('imagePreview').open) q('imagePreview').close();
  q('imagePreview').querySelector('img').removeAttribute('src');
  for (const url of imageURLs) URL.revokeObjectURL(url);
  imageURLs.clear();
  q('resultTakeStrip')?.remove();
  stopPolling();
  for (const result of resultURLs.values()) URL.revokeObjectURL(result.url);
  resultURLs.clear();
  els.threadInner.querySelectorAll('.msg-row').forEach(row => row.remove());
  els.threadEmpty.hidden = false;
  els.threadEmpty.closest('.thread-wrap')?.classList.add('is-empty');
}

function resetToNew() {
  if (historySource !== 'workbench') return;
  switchView('create');
  clearThread();
  selectedJob = null;
  els.threadTitle.textContent = '新创作';
  mjNoText = false;
  els.promptInput.value = '';
  resizePrompt();
  clearReferenceFiles();
  renderHistory();
  closeSidebar();
}

function switchView(next) {
  view = next;
  showWorkspace(next);
  if (q('resultTakeStrip')) q('resultTakeStrip').hidden = next !== 'create';
  els.threadScroll.hidden = next !== 'create';
  els.composerWrap.hidden = next !== 'create' || historySource === 'legacy';
  const current=selectedJob && historyConversations().find(item=>item.id===selectedJob);
  els.threadTitle.textContent = current ? historyTitle(current) : historySource === 'legacy' ? '未标记的旧记录' : '新创作';
  closeSidebar();
}

function closeSidebar() {
  closeHistoryMenu();
  document.body.classList.remove('sidebar-open');
  els.sidebarToggle.setAttribute('aria-expanded', 'false');
}

function resizePrompt() {
  els.promptInput.style.height = 'auto';
  els.promptInput.style.height = `${Math.min(els.promptInput.scrollHeight, 160)}px`;
  els.charCount.textContent = els.promptInput.value.length ? `${els.promptInput.value.length} 字` : '';
  updateSubmitState();
}

async function translateCurrentPrompt() {
  if (translation) {
    translation.controller.abort();
    translation = null;
    updateSubmitState();
    return;
  }
  if (els.translatePromptBtn.getAttribute('aria-disabled') === 'true') return;
  const source = els.promptInput.value, owner = session, version = viewVersion;
  const scope = draftKey(), model = els.modelSelect.value;
  const controller = new AbortController();
  const current = () => workspace === 'create' && session === owner && viewVersion === version && draftKey() === scope
    && els.modelSelect.value === model && els.promptInput.value === source;
  const attempt = { controller, current };
  translation = attempt;
  updateSubmitState();
  try {
    const translated = await api.translatePrompt(source, controller.signal);
    if (translation === attempt && current()) {
      translation = null;
      els.promptInput.value = translated;
      resizePrompt();
    }
  } catch (error) {
    if (translation === attempt && current() && !controller.signal.aborted) setNotice(error.message || '翻译失败，已保留原提示词。');
  } finally {
    if (translation === attempt) {
      translation = null;
      updateSubmitState();
    }
  }
}

function scrollThread() {
  const el = els.threadScroll;
  // Only auto-scroll when user is near the bottom (within 120px)
  const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 120;
  if (nearBottom) {
    requestAnimationFrame(() => { el.scrollTop = el.scrollHeight; });
  }
}

function fmtTime(value) {
  const date = new Date(typeof value === 'number' ? value * 1000 : value);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleString('zh-CN', { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

els.submitBtn.addEventListener('click', onSubmit);
els.translatePromptBtn.addEventListener('click', translateCurrentPrompt);
els.modelSelect.addEventListener('change', () => {
  if (mediaKind === 'image') _activeGroupId = imageRoutes.get(els.modelSelect.value)?.group.id || '';
  updateParameters();
  syncModelMenu();
});
els.promptInput.addEventListener('input', resizePrompt);
els.refInput.addEventListener('change', () => addReferenceFiles(els.refInput.files));
els.refRemove.addEventListener('click', () => { els.refInput.value = ''; onReferenceChange(); });
els.parameterFields.addEventListener('change', event => {
  if (mediaKind === 'video' && event.target.dataset.field === 'resolution') {
    const family = findVideoFamily(workbenchVideoFamilies(), els.modelSelect.value);
    const model = resolveVideoFamily(family, event.target.value, parameterProfile, _activeGroupId);
    if (!model) { updateParameters(fieldValues()); syncModelMenu(); return; }
    if (model.id !== els.modelSelect.value) {
      const fields = fieldValues();
      els.modelSelect.value = model.id;
      updateParameters(fields);
    }
  }
  syncModelMenu();
});
for (const [index, input] of [els.frameStartInput, els.frameEndInput].entries()) {
  const slot = els.frameReferences.querySelector(`[data-frame-slot="${index}"]`);
  slot.querySelector('.frame-pick').addEventListener('click', () => input.click());
  slot.querySelector('.frame-remove').addEventListener('click', () => {
    input.value = '';
    setFrameFile(index, null);
  });
  input.addEventListener('change', () => {
    if (referenceMode() === 'frames' && input.files[0]) setFrameFile(index, input.files[0]);
    input.value = '';
  });
}
els.historyRefresh.addEventListener('click', () => refreshHistory());
els.historyMore.addEventListener('click', () => refreshHistory(true));
q('historySourceSwitch').addEventListener('click', () => switchKind(mediaKind, historySource === 'legacy' ? 'workbench' : 'legacy'));
q('legacyKind').addEventListener('change', event => switchKind(event.target.value));
els.noticeRetry.addEventListener('click', connect);
els.pendingCheck.addEventListener('click', () => resolvePending());
els.createNav.addEventListener('click', event => { event.preventDefault(); goToWorkspace('create'); });
q('studioHome').addEventListener('click', event => { event.preventDefault(); goToWorkspace('create'); });
q('newConversation').addEventListener('click', resetToNew);
els.assetsNav.addEventListener('click', event => { event.preventDefault(); goToWorkspace('assets'); });
els.sidebarToggle.addEventListener('click', () => {
  const opened = document.body.classList.toggle('sidebar-open');
  els.sidebarToggle.setAttribute('aria-expanded', String(opened));
});
els.sidebarClose.addEventListener('click', closeSidebar);
document.addEventListener('keydown', event => {
  if (workspace === 'create' && !canvasDialog.open && (event.ctrlKey || event.metaKey) && event.key === 'Enter' && !els.submitBtn.disabled) {
    event.preventDefault();
    onSubmit();
  }
  if (event.key === 'Escape') { closePops(); closeSidebar(); }
});
q('composerEl').addEventListener('dragover', event => event.preventDefault());
q('composerEl').addEventListener('drop', event => {
  event.preventDefault();
  if (!event.dataTransfer.files.length) return;
  addReferenceFiles(event.dataTransfer.files);
});
document.querySelectorAll('.thread-chip').forEach(chip => {
  chip.addEventListener('click', () => {
    if (historySource !== 'workbench') return;
    els.promptInput.value += `${els.promptInput.value.trim() ? '，' : ''}${chip.textContent}`;
    resizePrompt();
    els.promptInput.focus();
  });
});
window.addEventListener('message', event => {
  if (!api.trustedParentMessage(event) || event.data?.type !== 'new-api-video-account') return;
  const account = event.data.account;
  if (!session || account?.user_id !== session.user_id) return;
  accountForCanvas = account;
  if (trustedCanvas(canvasFrame?.contentWindow)) canvasFrame.contentWindow.postMessage({type:'new-api-video-account',account},window.location.origin);
  setAccountName(account.username || session.username);
  setBalance(account.balance, account.loading === true);
});
window.addEventListener('studio-session-invalid', () => {
  closeCanvas();
  delete canvasSwitcher.dataset.account;
  replaceAfterSave = null; lastProject = ''; showWorkspace('create');
  accountForCanvas = null;
  clearTimeout(historyTimer);
  historyTimer = null;
  session = null;
  drafts.clear();
  mjNoText = false;
  recoveredPendingJobs.clear();
  canvasReturns.clear();
  imageChoices.clear();
  mediaKind = 'video';
  historySource = 'workbench';
  historyEpoch++;
  historyLoading = false;
  canvasCatalog = null;
  environment = null;
  groups = [];
  pricing = null;
  pricingError = '';
  vendorId = 'all';
  _activeGroupId = '';
  populateGroups();
  clearReferenceFiles();
  clearThread();
  jobs = [];
  historyState = null;
  historyRevision = 0;
  historyLinkedJobs.clear();
  historySaving = false;
  historyDialog.close();
  historyTotal = 0;
  historyPage = 0;
  historySeenIds.clear();
  historyReady = false;
  historyExhausted = false;
  selectedJob = null;
  historyCheckedAt.clear();
  clearTimeout(receiptTimer);
  pendingRequest = null;
  els.pendingRequest.hidden = true;
  renderHistory();
  syncHistorySource();
  setBalance(null);
  els.modeTag.textContent = '';
  els.modeTag.hidden = true;
  setLoginStatus('账号已失效', 'err');
  setNotice('账号已切换，请重新打开工作台');
  updateSubmitState();
});
window.addEventListener('resize', () => { closePops(); closeHistoryMenu(); });
window.addEventListener('pagehide', () => {
  historyClosed = true;
  clearTimeout(receiptTimer);
  clearTimeout(historyTimer);
  historyTimer = null;
  stopPolling();
  for (const result of resultURLs.values()) URL.revokeObjectURL(result.url);
  for (const url of imageURLs) URL.revokeObjectURL(url);
  for (const url of refThumbURLs) URL.revokeObjectURL(url);
  for (const url of frameURLs) URL.revokeObjectURL(url);
  refThumbURLs = [];
  if (refURL) URL.revokeObjectURL(refURL);
});
window.addEventListener('pageshow', event => {
  historyClosed = false;
  if(event.persisted && pendingRequest) void resolvePending();
  else if(event.persisted && selectedJob && workspace==='create') void openConversation(selectedJob);
  scheduleHistoryPolling();
});

plazaWorkspace = mountVideoPlaza({
  helpers: plazaHelpers,
  onSelect: () => goToWorkspace('plaza'),
  getData: async () => {
    const owner = session;
    if (!owner || !canvasCatalog) throw new Error('账号尚未连接，请连接成功后点击刷新。');
    const [catalog, rates] = await Promise.all([api.getCatalog(), api.getPricing()]);
    if (session !== owner) throw new Error('账号已变更，请重新打开工作台。');
    return { catalog, pricing: rates, groupId: _activeGroupId };
  },
});
if (window.parent === window) window.location.replace('/video-studio/');
else connect();
