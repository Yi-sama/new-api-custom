import { videoFamilies } from './video-families-9b18cd0b399db6911be1d9299c5146604181aca7ec15955a9d6f7f66786e1098.js';
const validPrice = value => typeof value === 'number' && Number.isFinite(value) && value >= 0;
const dash = '\u2014';

export function syncedCatalog(model, rate) {
  const marker = '\n[video-sync-catalog] ';
  const description = rate?.description || model.description || '';
  const offset = description.lastIndexOf(marker);
  if (offset < 0) return null;
  try {
    const data = JSON.parse(description.slice(offset + marker.length));
    return data.version === 1 && data.model === model.id && typeof data.listed === 'boolean' ? data : null;
  } catch { return null; }
}

function referenceSupport(model, rate, profile) {
  const limit = model.parameters?.reference_limits?.videos ??
    syncedCatalog(model, rate)?.reference_limits?.videos ?? profile.reference_upload?.videos;
  if (typeof limit === 'number') return limit > 0;
  const description = rate?.description || model.description || '';
  if (/不支持(?:参考视频|视频参考)|无参考视频|(?:^|[、，/；\s])0\s*(?:段)?(?:参考)?视频/.test(description)) return false;
  // The catalog can omit upload metadata; use only explicit video counts in the published description.
  const counts = [...description.matchAll(/(\d+)\s*(?:段)?(?:参考)?视(?:频)?|(\d+)\s+videos?\b/gi)];
  if (counts.length) return counts.some(match => Number(match[1] ?? match[2]) > 0);
  return null;
}

export function priceCellText(rate, reference, currency, unit) {
  if (!rate || rate.upstreamUnlisted) return dash;
  const value = rate[reference ? 'reference' : 'base'];
  if (validPrice(value)) return money(value, currency, unit);
  return dash;
}

export function buildRows(catalog, pricing, groupId, helpers) {
  const group = helpers.videoGroups(catalog).find(item => item.id === groupId);
  if (!group) return [];
  const rates = new Map(pricing.data.map(rate => [rate.model_name, rate]));
  const unitOrder = { request: 0, second: 1 };
  const rows = [...new Map(group.models.map(model => [model.id, model])).values()].map(model => {
    const rate = rates.get(model.id);
    const video = rate?.video_pricing;
    const profile = helpers.parameterProfile(model, group.id);
    const synced = syncedCatalog(model, rate);
    const available = profile.resolutions?.length ? profile.resolutions : video?.prices?.map(item => item.resolution) || [];
    const unit = video?.unit;
    const usable = rate?.enable_groups?.some(id => id === group.id || id === 'all') &&
      validPrice(group.ratio) && ['second', 'request'].includes(unit) && rate.billing_mode !== 'tiered_expr';
    const field = unit === 'second' ? 'price_per_second' : 'price_per_request';
    const prices = new Map();
    for (const item of video?.prices || []) {
      if (!usable || !available.includes(item.resolution)) continue;
      const multiply = value => validPrice(value) && validPrice(value * group.ratio) ? value * group.ratio : null;
      const base = multiply(item[field]);
      const reference = multiply(item[`${field}_with_reference_video`]);
      const extra = multiply(item.reference_price_per_second);
      const support = referenceSupport(model, rate, profile);
      const hasReferencePrice = reference !== null || extra > 0;
      const referenceAvailable = support === false ? false : hasReferencePrice || support;
      const listed = synced?.listed !== false;
      const referencePriced = synced?.reference_pricing !== 'unverified';
      prices.set(item.resolution, {
        modelId: model.id,
        base: listed ? base : null,
        reference: listed && referencePriced && referenceAvailable === true ? reference ?? base : null,
        referenceSupport: referenceAvailable,
        extra: referenceAvailable === false ? null : extra,
        upstreamUnlisted: !listed,
      });
    }
    return {
      id: model.id, vendor: helpers.modelVendor(model, pricing), unit,
      currency: video?.currency || '', prices,
      upstreamUnlisted: synced?.listed === false,
      durations: profile.durations?.length ? profile.durations : video?.duration_seconds || [],
    };
  });
  const rowMap = new Map(rows.map(row => [row.id, row]));
  const families = videoFamilies(group.models, pricing, groupId, helpers.parameterProfile);
  return families.map(family => {
    const row = rowMap.get(family.id);
    return { ...row, id: family.name, modelIds: family.models.map(model => model.id),
      prices: new Map(family.models.flatMap(model => [...rowMap.get(model.id).prices])) };
  }).map(row => ({
    ...row, startingPrice: Math.min(...[...row.prices.values()].map(rate => rate.base).filter(validPrice)),
  })).sort((a, b) => (unitOrder[a.unit] ?? 2) - (unitOrder[b.unit] ?? 2) ||
    a.startingPrice - b.startingPrice ||
    a.vendor.name.localeCompare(b.vendor.name, 'zh-CN') || a.id.localeCompare(b.id, 'zh-CN'));
}

export function money(value, currency, unit) {
  if (!validPrice(value)) return dash;
  try {
    const code = currency === 'RMB' ? 'CNY' : currency;
    const symbol = code === 'CNY' ? '\uffe5' : new Intl.NumberFormat('zh-CN', {
      style: 'currency', currency: code, currencyDisplay: 'narrowSymbol',
    }).formatToParts(value).find(part => part.type === 'currency').value;
    const amount = new Intl.NumberFormat('en-US', {
      useGrouping: false,
      minimumFractionDigits: 0, maximumFractionDigits: 6,
    }).format(value);
    return `${amount}${symbol}${unit === 'second' ? '/秒' : unit === 'request' ? '/次' : ''}`;
  } catch { return dash; }
}

export function mountVideoPlaza({ getData, helpers, onSelect }) {
  const make = (tag, className, text) => {
    const element = document.createElement(tag);
    if (className) element.className = className;
    if (text != null) element.textContent = text;
    return element;
  };
  function icon(name) {
    if (name === 'refresh-cw') {
      const symbol = make('span', 'vp-refresh-symbol', '\u21bb');
      symbol.setAttribute('aria-hidden', 'true');
      return symbol;
    }
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('class', 'ui-icon');
    svg.setAttribute('aria-hidden', 'true');
    const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
    use.setAttribute('href', `assets/ui-icons.svg#${name}`);
    svg.append(use);
    return svg;
  }
  function button(label, symbol, className = 'vp-icon-button') {
    const element = make('button', className);
    element.type = 'button';
    element.title = label;
    element.setAttribute('aria-label', label);
    element.append(icon(symbol));
    return element;
  }
  const trigger = make('a', 'nav-item vp-entry');
  trigger.id = 'plazaNav';
  trigger.href = '#video-models';
  trigger.title = '视频模型广场';
  trigger.setAttribute('aria-label', '视频模型广场');
  trigger.append(icon('grid'));
  trigger.append(make('span', '', '视频模型广场'));
  trigger.setAttribute('aria-controls', 'videoModelPlaza');
  document.getElementById('accountBalance').before(trigger);
  for (const [id, title] of [['createNav', '工作台'], ['assetsNav', '资产库']]) {
    document.getElementById(id).title = title;
  }

  const panel = make('section', 'vp-panel');
  panel.id = 'videoModelPlaza';
  panel.hidden = true;
  panel.setAttribute('aria-labelledby', 'videoPlazaTitle');
  const heading = make('div', 'vp-heading');
  const title = make('h2', '', '视频模型广场');
  title.id = 'videoPlazaTitle';
  const count = make('span', 'vp-count');
  heading.append(title, count);
  const toolbar = make('div', 'vp-toolbar');
  const search = make('input', 'vp-search');
  search.type = 'search';
  search.placeholder = '搜索视频模型';
  search.setAttribute('aria-label', '搜索视频模型');
  function select(label) {
    const field = make('select', 'vp-select');
    field.setAttribute('aria-label', label);
    toolbar.append(field);
    return field;
  }
  toolbar.append(search);
  const groups = select('计费分组');
  const vendors = select('模型厂商');
  const units = select('计费方式');
  for (const [value, label] of [['all', '全部计费'], ['second', '按秒计费'], ['request', '按次计费']]) {
    units.add(new Option(label, value));
  }
  const refresh = button('刷新模型和价格', 'refresh-cw');
  toolbar.append(refresh);
  const status = make('p', 'vp-status');
  status.setAttribute('role', 'status');
  status.hidden = true;
  const scroller = make('div', 'vp-table-scroll');
  scroller.tabIndex = 0;
  scroller.setAttribute('role', 'region');
  scroller.setAttribute('aria-label', '视频模型价格表');
  const table = make('table', 'vp-table');
  const caption = make('caption', 'sr-only', '视频模型价格，按当前计费分组计算');
  const thead = make('thead');
  const tbody = make('tbody');
  table.append(caption, thead, tbody);
  const empty = make('div', 'vp-empty');
  empty.hidden = true;
  scroller.append(table, empty);
  panel.append(heading, toolbar, status, scroller);
  document.getElementById('workbenchPane').after(panel);

  let data = null, loading = false, attempted = false, epoch = 0;
  function message(text) { status.textContent = text; status.hidden = !text; }
  function options(field, entries, fallback) {
    const selected = field.value;
    field.replaceChildren(...entries.map(([value, label]) => new Option(label, value)));
    field.value = entries.some(([id]) => id === selected) ? selected : fallback;
  }
  function render() {
    if (!data) { count.textContent = ''; return; }
    const rows = buildRows(data.catalog, data.pricing, groups.value, helpers);
    options(vendors, [['all', '全部厂商'], ...new Map(rows.map(row => [row.vendor.id, row.vendor.name])).entries()], 'all');
    const query = search.value.trim().toLowerCase();
    const filtered = rows.filter(row => (!query || [row.id, ...row.modelIds, row.vendor.name].some(name => name.toLowerCase().includes(query))) &&
      (vendors.value === 'all' || row.vendor.id === vendors.value) && (units.value === 'all' || row.unit === units.value));
    const resolutions = helpers.sortParameterValues(
      [...new Set(['4k', ...rows.flatMap(row => [...row.prices.keys()])])], 'resolution');
    const first = make('tr'), second = make('tr');
    for (const [label, className] of [['视频模型', 'vp-model'], ['计费方式', 'vp-unit']]) {
      const th = make('th', className, label);
      th.rowSpan = 2; th.scope = 'col'; first.append(th);
    }
    for (const label of ['无参考视频', '有参考视频']) {
      const th = make('th', 'vp-band', label);
      th.colSpan = Math.max(1, resolutions.length); th.scope = 'colgroup'; first.append(th);
      for (const resolution of resolutions.length ? resolutions : [dash]) {
        const cell = make('th', '', resolution);
        cell.scope = 'col'; second.append(cell);
      }
    }
    const duration = make('th', '', '生成时长');
    duration.rowSpan = 2; duration.scope = 'col'; first.append(duration);
    thead.replaceChildren(first, second);
    const fragment = document.createDocumentFragment();
    for (const row of filtered) {
      const tr = make('tr');
      const name = make('th', 'vp-model');
      name.scope = 'row';
      const brand = make('span', 'vp-brand');
      brand.append(icon(row.vendor.icon), make('span', '', row.vendor.name));
      const modelName = make('span', 'vp-model-name', row.id);
      modelName.title = row.modelIds.join('\n');
      name.append(modelName, brand);
      if (row.upstreamUnlisted) name.append(make('small', 'vp-spec-note', '上游未列出'));
      const unit = make('td', 'vp-unit', row.unit === 'second' ? '按秒' : row.unit === 'request' ? '按次' : dash);
      tr.append(name, unit);
      for (const reference of [false, true]) for (const resolution of resolutions.length ? resolutions : ['']) {
        const cell = make('td');
        const rate = row.prices.get(resolution);
        if (rate) cell.title = rate.modelId;
        const value = rate?.[reference ? 'reference' : 'base'];
        cell.append(make('span', 'vp-price', priceCellText(rate, reference, row.currency, row.unit)));
        if (reference && validPrice(value) && validPrice(rate.extra) && rate.extra > 0) {
          cell.append(make('small', 'vp-extra', `参考视频 +${money(rate.extra, row.currency)}/秒`));
          cell.title += row.unit === 'second'
            ? '\n生成时长 × 生成秒单价 + 参考视频总时长 × 参考秒单价'
            : '\n每次生成费用 + 参考视频总时长 × 参考秒单价';
        }
        if (!validPrice(value)) cell.classList.add('vp-unavailable');
        tr.append(cell);
      }
      const seconds = row.durations.filter(value => Number.isFinite(value) && value > 0);
      tr.append(make('td', 'vp-duration', seconds.length ? (
        Math.min(...seconds) === Math.max(...seconds) ? `${seconds[0]}秒` : `${Math.min(...seconds)}–${Math.max(...seconds)}秒`
      ) : '未公布'));
      fragment.append(tr);
    }
    tbody.replaceChildren(fragment);
    table.hidden = !filtered.length;
    empty.hidden = !!filtered.length;
    empty.textContent = rows.length ? '没有匹配的视频模型' : '当前分组没有可用的视频模型';
    count.textContent = filtered.length === rows.length ? `${rows.length} 个模型` : `${filtered.length} / ${rows.length} 个模型`;
  }
  async function load() {
    if (loading) return;
    attempted = true;
    loading = true;
    refresh.disabled = true;
    panel.setAttribute('aria-busy', 'true');
    message(data ? '正在更新模型和价格…' : '正在加载视频模型…');
    const ticket = ++epoch;
    try {
      const next = await getData();
      if (ticket !== epoch) return;
      data = next;
      const available = helpers.videoGroups(data.catalog);
      const preferred = available.find(group => group.id === data.groupId) || available.find(group => group.id === 'video') || available[0];
      options(groups, available.map(group => [group.id, group.description || group.id]), preferred?.id || '');
      groups.hidden = available.length <= 1;
      render();
      message('');
    } catch (error) {
      if (ticket === epoch) message(`${data ? '更新失败，当前显示上次价格。' : ''}${error.message || '加载失败，请点击刷新。'}`);
    } finally {
      if (ticket === epoch) {
        loading = false;
        refresh.disabled = false;
        panel.setAttribute('aria-busy', 'false');
      }
    }
  }
  trigger.addEventListener('click', event => {
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    onSelect();
  });
  window.addEventListener('studio-session-invalid', () => {
    ++epoch;
    panel.hidden = true;
    data = null; attempted = false; loading = false;
    tbody.replaceChildren(); thead.replaceChildren();
    groups.replaceChildren(); vendors.replaceChildren();
    search.value = ''; units.value = 'all'; count.textContent = '';
    refresh.disabled = false;
    message('');
  });
  refresh.addEventListener('click', load);
  search.addEventListener('input', render);
  for (const field of [groups, vendors, units]) field.addEventListener('change', render);
  return {
    show(active) {
      const entering = active && panel.hidden;
      panel.hidden = !active;
      if (entering) {
        if (!attempted) load();
        search.focus({ preventScroll: true });
      }
    },
  };
}
