import { mergePlazaVideos } from "/site/pricing/main-video-families-b4188a73574d03e103ef70ded6d20516f02f312d1c7579ca1ff38cfe6abbf539.js";
import{getVideoRequirements as getVideoRequirements20261109}from"/site/pricing/video-requirements-20261109-r3.js";
import { linearPrices, tokenPriceTiers } from "/site/pricing/token-prices-20261209.js";
import { pointProfile, routeRatio, pointTiers, orderedPricingGroups } from "/site/pricing/point-tariff-20261210-r2.mjs";
// Yisama 模型广场 — live prices, 24h success rates, and permanent result history.
(() => {
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => [...el.querySelectorAll(s)];
  const BASE = "https://api.yisama.asia";
  const MJ_MODEL = "Midjourney-全系列";
  const isMJ = (name) => name === MJ_MODEL || name === "Midjourney-v8.2";

  async function getJSON(...urls) {
    for (const url of urls) {
      try {
        const r = await fetch(url, { cache: "no-store", headers: { Accept: "application/json" } });
        if (r.ok && (r.headers.get("content-type") || "").includes("json")) return await r.json();
      } catch {}
    }
    return null;
  }

  const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const num = (v) => {
    if (v == null || !isFinite(v)) return "—";
    if (v === 0) return "0";
    if (v >= 100) return v.toFixed(0);
    if (v >= 1) return v.toFixed(2).replace(/\.?0+$/, "");
    return v.toPrecision(2).replace(/\.?0+$/, "");
  };
  const usd = (v) => (v == null ? "—" : `$${num(v)}`);
  const money = (v) => v == null || !isFinite(v) ? "—" : `$${Number(v).toFixed(6).replace(/\.?0+$/, "")}`;
  const imageUSD = (v) => `$${Number(v).toFixed(3).replace(/\.?0+$/, "")}`;
  const pct = (r) => (r >= 0.995 ? `${Math.round(r * 100)}%` : r >= 0.1 ? `${Math.round(r * 100)}%` : `${(r * 100).toFixed(1).replace(/\.0$/, "")}%`);
  const ratePct = (v) => {
    const n = Math.max(0, Math.min(100, Number(v)));
    return `${n.toFixed(n >= 99.95 ? 0 : 1).replace(/\.0$/, "")}%`;
  };
  const count = new Intl.NumberFormat("en-US");

  /* ---------- vendors ---------- */
  const VENDORS = [
    ["OpenAI", "#f3efe8", /^(gpt|codex|o\d)/i],
    ["Anthropic", "#d97757", /^claude/i],
    ["Google", "#5b93ff", /^(gemini|gemma|nano-banana|google\/)/i],
    ["Midjourney", "#67c6b5", /^(midjourney|mj-)/i],
    ["xAI", "#c9c9d1", /^(grok|gcli\/grok|composer)/i],
    ["DeepSeek", "#5b78ff", /deepseek/i],
    ["Moonshot", "#a597ff", /kimi/i],
    ["智谱", "#4d7cff", /glm|z-ai\//i],
    ["MiniMax", "#ff5a7e", /minimax/i],
    ["阿里", "#ff8a2a", /^(qwen|wan)/i],
    ["小米", "#ff6a1a", /mimo/i],
    ["腾讯", "#2aa8ff", /^(hy\d|tencent\/)/i],
    ["字节", "#20c0e0", /seedance|seedream/i],
  ];
  const OTHER = ["其他", "#77778a"];
  const vendorOf = (name) => VENDORS.find(([, , re]) => re.test(name.replace(/^x5m5x-request\//, ""))) || OTHER;

  /* ---------- official alias: relay name → key in official-prices.json ---------- */
  function officialKey(name, official) {
    if (/^x5m5x-request\//.test(name)) return null; // upstream request channels are billed differently; no fair comparison
    if (official[name]) return name;
    let n = name.replace(/-(官转|超限)$/, "").replace(/-\d{8}$/, "");
    const tries = [
      n,
      n.replace(/^claude-(\w+)-(\d)\.(\d)$/, "claude-$1-$2-$3"),
      n.replace(/-(high|low|medium)$/, ""),
      n.replace(/^gpt-6-astra-bas$/, "gpt-6-astra"),
      n.replace(/^gemini-3-flash-preview$/, "gemini-3-flash"),
      n.replace(/-\d{4}$/, ""),
      n.replace(/^gpt-image-2\.5-.*/, "gpt-image-2.5"),
      n.replace(/^seedance-?2\.5.*/i, "seedance-2.5"),
      n.replace(/^seedance-?2\.0-fast.*/i, "seedance-2.0-fast"),
      n.replace(/^seedance-?2\.0(?!-fast).*/i, "seedance-2.0"),
      n.replace(/^gemini-3\.1-flash-image$/, "nano-banana-2"),
      n.replace(/^gemini-3-pro-image$/, "nano-banana-pro"),
    ];
    return tries.find((k) => official[k]) || null;
  }

  /* ---------- pricing model ---------- */
  let P, OFF, groups, gdesc, models, pointTariff, ratesFresh = false;
  const MIX = { in: 0.75, out: 0.25 }; // blended token mix used for one-number comparisons

  function kindOf(m) {
    if (m.enable_groups?.includes("video")) return "video";
    if (m.supported_endpoint_types?.includes("image-generation")
      || /image|banana|imagine|midjourney|seedream|^mj-/i.test(m.model_name)) return "image";
    return "text";
  }

  // Upstream numeric quotes are billed as USD 1:1, without market FX conversion.
  // Expression-billed models ignore model_ratio: the first tier's "p * X + c * Y" is $ per 1M input / output.
  function exprRates(m) {
    if (m.billing_mode !== "tiered_expr" || !m.billing_expr) return null;
    const first = m.billing_expr.match(/tier\([^,]*,([^)]*)\)/)?.[1] || "";
    const k = (v) => +(first.match(new RegExp(`\\b${v}\\s*\\*\\s*([\\d.]+)`))?.[1] ?? NaN);
    const inp = k("p"), out = k("c");
    return Number.isFinite(inp) ? { in: inp, out: Number.isFinite(out) ? out : inp, ...linearPrices(first) } : null;
  }

  function ourPrice(m, g) {
    const r = routeRatio(m, g, groups, pointTariff);
    if (m.video_pricing) {
      const vp = m.video_pricing;
      const p = vp.prices.find((x) => x.resolution === vp.default_resolution) || vp.prices[0];
      return p.price_per_second != null
        ? { unit: "秒", per: p.price_per_second * r, res: p.resolution, perSecond: p.price_per_second * r, currency: "USD" }
        : { unit: "条", per: p.price_per_request * r, res: p.resolution, perClip: p.price_per_request * r, currency: "USD" };
    }
    const ex = exprRates(m);
    if (ex) return { unit: "token", in: ex.in * r, out: ex.out * r,
      read: ex.read == null ? undefined : ex.read * r,
      write: ex.write == null ? undefined : ex.write * r };
    if (m.quota_type === 1) return { unit: kindOf(m) === "image" ? "张" : "次", per: m.model_price * r, batchSize: isMJ(m.model_name) ? 4 : 1, currency: "USD" };
    const inp = m.model_ratio * 2 * r;
    return { unit: "token", in: inp, out: inp * (m.completion_ratio || 1),
      read: m.cache_ratio == null ? undefined : inp * m.cache_ratio,
      write: m.create_cache_ratio == null ? undefined : inp * m.create_cache_ratio };
  }

  function cacheSummary(price) {
    const entries = [["read", "缓存读取"], ["write", "缓存写入"]]
      .filter(([key]) => price[key] != null && Number.isFinite(price[key]));
    return entries.length ? `<small class="price__cache">${entries.map(([key, label]) =>
      `${label} ${money(price[key])}`).join(" · ")}</small>` : "";
  }

  function tokenGroupPrices(x) {
    const fields = [["in", "输入"], ["out", "输出"], ["read", "缓存读取"], ["write", "缓存写入"]];
    return `<h4>所有分组 · 每百万 token（USD）</h4>${orderedPricingGroups(x.m, groups, pointTariff).map((g) => {
        const profile = pointProfile(x.m, g, pointTariff);
        if (profile) {
          const tiers = pointTiers(x.m, profile);
          const current = tiers.find((tier) => tier.active);
          return `<section class="dr__token-group dr__time-pricing" aria-label="${esc(g)}分时价格">
            <div class="dr__time-heading"><h5>${esc(g)} · 点动</h5><span class="dr__time-current">当前${current.label} ×${current.ratio}</span></div>
            <p>动态计费 · 北京时间（UTC+8）</p>
            <div class="dr__time-scroll" tabindex="0" role="region" aria-label="峰谷价格表">
              <table class="dr__time-table"><caption>本站实收 · 每百万 token（USD）</caption>
                <thead><tr><th scope="col">档位 / 倍率</th><th scope="col">输入</th><th scope="col">输出</th><th scope="col">缓存读取</th></tr></thead>
                <tbody>${tiers.map((tier) => `<tr${tier.active ? ' class="is-active" aria-current="true"' : ""}>
                  <th scope="row">${tier.label}<small>×${tier.ratio}${tier.active ? " · 当前" : ""}</small></th>
                  <td>${money(tier.input)}</td><td>${money(tier.output)}</td><td>${money(tier.read)}</td>
                </tr>`).join("")}</tbody>
              </table>
            </div>
            <dl class="dr__time-hours">${tiers.map((tier) => `<div><dt>${tier.label}</dt><dd>${tier.hours}</dd></div>`).join("")}</dl>
            <p>以上为已含倍率的实收单价，无需再次乘倍率。按自然周划分，节假日不另作调整；午间仍为峰时。</p>
            <p>仅适用于本分组的此模型；FoxRouter 分组不参与峰谷切换。</p>
          </section>`;
        }
        const ratio = routeRatio(x.m, g, groups, pointTariff);
        const tiers = tokenPriceTiers(x.m, ratio);
        return `<section class="dr__token-group" aria-label="${esc(g)}价格">
          <h5>${esc(g)}${g === "各种国模" && pointTariff.models.includes(x.name) ? " · FoxRouter" : ""} <span>×${ratio} · 固定倍率${g === x.best ? " · 最便宜" : ""}</span></h5>
          ${gdesc[g] ? `<p>${esc(gdesc[g])}</p>` : ""}
          ${x.m.pricing_pending ? "<p>待核价</p>" : tiers.map((tier) => `
            ${tier.label ? `<h6>${esc(tier.label)}</h6>` : ""}
            <dl class="dr__token-prices">${fields.filter(([key]) => tier[key] != null).map(([key, label]) =>
              `<div><dt>${label}</dt><dd>${money(tier[key])}</dd></div>`).join("")}</dl>`).join("")}
        </section>`;
      }).join("")}`;
  }

  // One number per side for the bar: blended $/1M for text, $/image, $/second (clip prices spread over 5 s).
  function compare(m, ours, off) {
    if (!off) return null;
    if (off.tiers?.length || off.per_image_min != null) return null;
    let a, b;
    if (ours.unit === "token") {
      if (off.input == null || off.output == null) return null;
      a = ours.in * MIX.in + ours.out * MIX.out;
      b = off.input * MIX.in + off.output * MIX.out;
    } else if (ours.unit === "张") {
      a = ours.per;
      b = off.per_image;
    } else if (m.video_pricing) {
      a = ours.perSecond ?? ours.perClip / 5;
      b = off.per_second;
    }
    if (!b || a == null) return null;
    return { ratio: a / b, ours: a, off: b };
  }

  function build(m) {
    // The API can list groups without publishing their ratios to this visitor.
    const kind = kindOf(m);
    m = { ...m, enable_groups: m.enable_groups.filter((g) => Number.isFinite(groups[g]) && groups[g] >= 0) };
    const paid = m.enable_groups.filter((g) => groups[g] > 0);
    const freeGroups = m.enable_groups.filter((g) => groups[g] === 0);
    const zeroPrice = !exprRates(m) && (m.quota_type === 1 ? !m.model_price && !m.video_pricing : !m.model_ratio);
    const free = !paid.length || zeroPrice;
    const best = paid.slice().sort((a, b) => routeRatio(m, a, groups, pointTariff) - routeRatio(m, b, groups, pointTariff))[0];
    const ours = best && !zeroPrice && !m.pricing_pending ? ourPrice(m, best) : null;
    // Video channel variants and billing examples have no reliable official comparison.
    const key = OFF && kind !== "video" ? officialKey(m.model_name, OFF.models) : null;
    const off = key ? OFF.models[key] : null;
    // Fixed image quotes omit size, quality or input charges; retain explicitly scoped estimates only.
    const usable = off && !(kind === "image" && off.per_image != null) && (off.input != null || off.per_image_min != null) ? off : null;
    const [vendor, color] = vendorOf(m.model_name);
    return { m, name: m.model_name, kind, free, freeGroups, best, ours, off: usable, cmp: ours && compare(m, ours, usable), rate: null, sample: null, vendor, color };
  }

  /* ---------- render ---------- */
  const KINDS = [["all", "全部"], ["text", "对话"], ["image", "生图"], ["video", "生视频"], ["free", "免费"]];
  const KIND_LABEL = { text: "对话", image: "生图", video: "生视频" };
  const state = { kind: "all", vendor: null, q: "", open: new Set() };
  const listEl = $("[data-list]");
  const hasFreeOption = (x) => x.m.enable_groups.length > 0 && (x.free || x.freeGroups.length > 0);

  function priceCells(x) {
    const o = x.ours;
    let us = `<span class="price price--us" data-label="本站"><b>—</b></span>`;
    if (x.m.pricing_pending) {
      us = `<span class="price price--us" data-label="本站"><b>待核价</b></span>`;
    } else if (hasFreeOption(x) && (x.free || state.kind === "free")) {
      us = `<span class="price price--us price--free" data-label="本站"><b>免费</b><small>${(x.freeGroups.length ? x.freeGroups : x.m.enable_groups).map(esc).join(" / ")}</small></span>`;
    } else if (o) {
      if (o.unit === "token") us = `<span class="price price--us" data-label="本站 · 每百万 token"><b>${(pointProfile(x.m, x.best, pointTariff) ? money : usd)(o.in)} <span class="dim">/</span> ${(pointProfile(x.m, x.best, pointTariff) ? money : usd)(o.out)}</b><small>输入 / 输出 · ${esc(x.best)}${tokenPriceTiers(x.m, groups[x.best]).length > 1 ? " · 基础档" : ""}</small>${cacheSummary(o)}</span>`;
      else if (x.m.video_pricing) us = `<span class="price price--us" data-label="本站"><b>${money(o.per)}<span class="dim"> /${o.unit}</span></b><small>${o.res} · ${getVideoRequirements20261109(x.name)?.fixedDuration ? "每次 " + getVideoRequirements20261109(x.name).fixedDuration + " 秒" : durRange(x.m.video_pricing)}${o.unit === "条" ? " 同价" : ""}</small></span>`;
      else us = `<span class="price price--us" data-label="本站"><b>${money(o.per * (o.batchSize || 1))}<span class="dim"> /${o.batchSize > 1 ? o.batchSize : ""}${o.unit}</span></b><small>${esc(x.best)}</small></span>`;
    }
    let off = `<span class="price price--off price--empty" aria-hidden="true"></span>`;
    if (x.off) {
      const f = x.off;
      if (f.tiers?.length) off = `<span class="price price--off price--tiers" data-label="官方 · 每百万 token">${f.tiers.map((t) => `<span><em>${esc(t.label)}</em><b>${usd(t.input)} / ${usd(t.output)}</b></span>`).join("")}<small>输入（缓存未命中）/ 输出</small></span>`;
      else if (f.per_image_min != null && f.per_image_max != null) off = `<span class="price price--off price--range" data-label="官方 · 预估"><b>${imageUSD(f.per_image_min)}–${imageUSD(f.per_image_max)} /张</b><small>预估 · ${esc(f.unit_note)}</small></span>`;
      else if (f.per_image != null && x.kind === "image") off = `<span class="price price--off" data-label="官方"><b>${usd(f.per_image)} /张</b><small>${esc(f.official)}</small></span>`;
      else if (f.input != null) off = `<span class="price price--off" data-label="${esc(f.reference_label || "官方")} · 每百万 token"><b>${usd(f.input)} / ${usd(f.output)}</b><small>${esc(f.official)}</small></span>`;
      else if (f.per_image != null) off = `<span class="price price--off" data-label="官方"><b>${usd(f.per_image)} /张</b><small>${esc(f.official)}</small></span>`;
      else if (f.per_second != null) off = `<span class="price price--off" data-label="官方"><b>${usd(f.per_second)} /秒</b><small>${esc(f.official)}</small></span>`;
    }
    if (x.variants && o && !x.free && state.kind !== "free" && !x.m.pricing_pending) {
      const prices = x.variants.map(v => v.ours?.per).filter(Number.isFinite);
      const lo = Math.min(...prices), hi = Math.max(...prices);
      const resolutions = [...new Set(x.variants.flatMap(v => v.m.video_pricing.prices.map(p => p.resolution)))];
      us = `<span class="price price--us" data-label="本站"><b>${money(lo)}${lo === hi ? "" : "–" + money(hi)}<span class="dim"> /${o.unit}</span></b><small>${resolutions.map(esc).join(" / ")} · ${durRange(x.m.video_pricing)}</small></span>`;
    }
    return off + us;
  }

  function rateCell(x) {
    if (x.rate == null || !Number.isFinite(x.rate)) {
      return `<span class="model-rate model-rate--none">${ratesFresh ? (x.kind === "video" ? "近24小时暂无已结束请求" : "近24小时暂无调用") : "成功率数据暂不可用"}</span>`;
    }
    const rate = Math.max(0, Math.min(100, x.rate));
    const tone = rate >= 95 ? "good" : rate >= 80 ? "warn" : "bad";
    const sample = x.sample
      ? `${count.format(x.sample.successes)} / ${count.format(x.sample.requests)} 次成功`
      : "调用量暂不可用";
    return `<span class="model-rate model-rate--${tone}">
      <span class="model-rate__main"><b class="model-rate__value">${ratePct(rate)}</b><span class="model-rate__label">成功率</span></span>
      <small class="model-rate__sample">近24小时 · ${sample}</small>
    </span>`;
  }

  function historyCell(x) {
    const values = x.history;
    if (x.variants) return '<span class="model-history"><small class="model-history__label">分辨率记录见详情</small></span>';
    const label = values.length ? `近 ${values.length} 次记录` : "暂无记录";
    const empty = '<span class="model-history__bar is-empty" aria-hidden="true"></span>'.repeat(60 - values.length);
    return `<span class="model-history">
      <small class="model-history__label">${label}</small>
      <span class="model-history__bars">${empty}${values.map((ok) =>
        `<span class="model-history__bar ${ok ? "is-ok" : "is-fail"}" title="${ok ? "成功" : "失败"}"></span>`
      ).join("")}</span>
    </span>`;
  }

  function rowHTML(x) {
    const tags = [`<span class="tag tag--kind">${KIND_LABEL[x.kind]}</span>`];
    if (x.m.enable_groups.some((g) => pointProfile(x.m, g, pointTariff))) {
      tags.push(`<span class="tag tag--time">点动 · ${pointTariff.current_ratio === pointTariff.peak_ratio ? "峰时" : "谷时"} ×${pointTariff.current_ratio}</span>`);
    }
    if (x.m.enable_groups.length > 1) tags.push(`<span class="tag">${x.m.enable_groups.length} 个分组</span>`);
    if (x.listed) tags.push(`<span class="tag tag--new">${esc(x.listed.slice(5))} 新上架</span>`);
    if (x.chg) tags.push(`<span class="tag tag--chg ${x.chg.change > 0 ? "is-up" : "is-down"}">${esc(x.chg.at.slice(5))} ${x.chg.change > 0 ? "↑" : "↓"}${Math.abs(Math.round(x.chg.change * 100))}%</span>`);
    if (x.freeGroups.length) tags.push(`<span class="tag tag--free">${x.freeGroups.includes("每日共享") ? "每日共享可免费" : "也能免费用"}</span>`);
    else if (x.free) tags.push(`<span class="tag tag--free">免费</span>`);
    return `<button class="row" data-open="${esc(x.name)}">
      <span class="row__name"><b>${esc(x.name)}</b><span class="row__tags">${tags.join("")}</span>${x.kind === "video" && getVideoRequirements20261109(x.name) ? `<span class="row__requirements">${esc(getVideoRequirements20261109(x.name).summary)}</span>` : ""}</span>
      ${priceCells(x)}
      ${rateCell(x)}
      ${historyCell(x)}
      <svg class="row__go" viewBox="0 0 24 24"><path d="m9 6 6 6-6 6" /></svg>
    </button>`;
  }

  // Priciest first: the expensive models are usually the ones people come to look at.
  const KIND_ORDER = { text: 0, image: 1, video: 2 };
  // Rank by official price when there is one (that's what makes a model a flagship), else by ours.
  const sortVal = (x) => { const o = x.ours; if (!o) return 0; return o.unit === "token" ? o.in * MIX.in + o.out * MIX.out : o.perSecond != null ? o.perSecond * 5 : o.per; };
  const offVal = (x) => (x.cmp ? x.cmp.off : -1);

  // Each vendor shows its first few rows until expanded; searching or picking a vendor shows everything.
  const FOLD = 6;
  const cap = (v, rows) => (state.kind === "free" || state.q || state.vendor || state.open.has(v) || rows.length <= FOLD + 2 ? rows.length : FOLD);

  function matches(x) {
    const searchName = [x.name, ...(x.variants || []).map(v => v.name), ...(x.vendor === "Midjourney" ? ["mj"] : [])].join(" ");
    if (state.q && !searchName.toLowerCase().includes(state.q)) return false;
    if (state.vendor && x.vendor !== state.vendor) return false;
    if (state.kind === "free") return hasFreeOption(x);
    if (x.free) return false;
    return state.kind === "all" || x.kind === state.kind;
  }

  function render() {
    if (!models) return;
    const shown = models.filter(matches);
    $("[data-empty]").hidden = shown.length > 0;
    let html = "";
    if (state.kind === "free") {
      const notes = [...new Set(shown.flatMap((x) => x.freeGroups))].filter((g) => gdesc[g]).map((g) => `${esc(g)}：${esc(gdesc[g])}`);
      if (notes.length) html = `<p class="ledger__note">${notes.join("；")}</p>`;
    }
    const order = [...VENDORS.map((v) => v[0]), OTHER[0]];
    for (const v of order) {
      const rows = shown.filter((x) => x.vendor === v);
      if (!rows.length) continue;
      // Keep a model family together and put the ones with an official comparison first.
      rows.sort((a, b) => KIND_ORDER[a.kind] - KIND_ORDER[b.kind] || (!!b.cmp - !!a.cmp) || offVal(b) - offVal(a) || sortVal(b) - sortVal(a) || a.name.localeCompare(b.name, "en", { numeric: true }));
      const ratios = rows.filter((x) => x.cmp).map((x) => x.cmp.ratio);
      const color = rows[0].color;
      const summary = state.kind !== "free" && ratios.length ? `<em>有官方对照的 ${ratios.length} 个，最低是官方的 <b>${pct(Math.min(...ratios))}</b></em>` : "";
      html += `<div class="vgroup" style="--c:${color}">
        <div class="vgroup__head"><i>${esc(v.slice(0, 1))}</i><h3>${esc(v)}</h3><span>${rows.length}</span>${summary}</div>
        <div class="vgroup__rows">${rows.slice(0, cap(v, rows)).map(rowHTML).join("")}</div>
        ${rows.length > cap(v, rows) ? `<button class="vgroup__more" data-expand="${esc(v)}">展开其余 ${rows.length - cap(v, rows)} 个 ${esc(v)} 模型</button>` : ""}
      </div>`;
    }
    const freeCount = models.filter((x) => hasFreeOption(x) && matches({ ...x, free: false })).length;
    if (state.kind === "all" && freeCount) html += `<div class="free"><div class="free__head"><h3>${freeCount} 个模型可免费调用</h3><p>调用次数有限，适合先试试手。</p></div><div class="free__list"><button data-kind-jump="free">去免费区看看 →</button></div></div>`;
    listEl.innerHTML = html;
    const io = new IntersectionObserver((es) => es.forEach((e) => e.isIntersecting && (e.target.classList.add("is-shown"), io.unobserve(e.target))), { rootMargin: "0px 0px -10% 0px" });
    $$(".vgroup", listEl).forEach((g) => io.observe(g));
  }

  function renderBar() {
    const count = { all: models.filter((x) => !x.free).length, free: models.filter(hasFreeOption).length };
    for (const k of ["text", "image", "video"]) count[k] = models.filter((x) => !x.free && x.kind === k).length;
    const kinds = $("[data-kinds]");
    kinds.innerHTML = `<span class="bar__thumb"></span>` + KINDS.map(([k, l]) => `<button role="tab" data-kind="${k}" aria-selected="${state.kind === k}">${l}<small>${count[k]}</small></button>`).join("");
    const vs = [...VENDORS.map((v) => [v[0], v[1]]), OTHER].filter(([v]) => models.some((x) => x.vendor === v));
    $("[data-vendors]").innerHTML = vs.map(([v, c]) => `<button class="vchip" style="--c:${c}" data-vendor="${esc(v)}" aria-pressed="${state.vendor === v}"><i>${esc(v.slice(0, 1))}</i>${esc(v)}</button>`).join("");
    moveThumb();
    requestAnimationFrame(revealVendor);
  }

  const vendorTrack = $("[data-vendors]");
  const vendorArrows = $$("[data-vendor-scroll]");
  const vendorScrollBehavior = () => matchMedia("(prefers-reduced-motion: reduce)").matches ? "instant" : "smooth";

  function updateVendorArrows() {
    const max = vendorTrack.scrollWidth - vendorTrack.clientWidth;
    vendorArrows.forEach((button) => {
      button.disabled = Number(button.dataset.vendorScroll) < 0
        ? vendorTrack.scrollLeft <= 1
        : vendorTrack.scrollLeft >= max - 1;
    });
  }

  function revealVendor() {
    const selected = $('[data-vendor][aria-pressed="true"]');
    if (selected) {
      const track = vendorTrack.getBoundingClientRect();
      const chip = selected.getBoundingClientRect();
      const left = chip.left < track.left ? chip.left - track.left
        : chip.right > track.right ? chip.right - track.right : 0;
      if (left) vendorTrack.scrollBy({ left, behavior: vendorScrollBehavior() });
    }
    updateVendorArrows();
  }

  vendorArrows.forEach((button) => button.addEventListener("click", () => {
    vendorTrack.scrollBy({
      left: Number(button.dataset.vendorScroll) * Math.max(100, vendorTrack.clientWidth * 0.75),
      behavior: vendorScrollBehavior(),
    });
  }));
  vendorTrack.addEventListener("scroll", updateVendorArrows, { passive: true });
  new ResizeObserver(revealVendor).observe(vendorTrack);

  function moveThumb() {
    const on = $(`[data-kind="${state.kind}"]`);
    const t = $(".bar__thumb");
    if (!on || !t) return;
    t.style.left = `${on.offsetLeft}px`;
    t.style.width = `${on.offsetWidth}px`;
    $$("[data-kind]").forEach((b) => b.setAttribute("aria-selected", b === on));
  }

  function setKind(k) {
    state.kind = k;
    moveThumb();
    render();
  }

  /* ---------- video billing ---------- */
  const durs = (vp) => vp.duration_seconds.slice().sort((a, b) => a - b);
  const durRange = (vp) => { const d = durs(vp); return !d.length ? "时长待确认" : d.length > 1 ? `${d[0]}–${d[d.length - 1]} 秒` : `${d[0]} 秒`; };

  // Spell out every resolution × a few durations, plus what happens when the request leaves them out.
  function videoBilling(x) {
    const vp = x.m.video_pricing, r = groups[x.best], d = durs(vp);
    const cash = (v) => money(v);
    const perSec = vp.prices[0].price_per_second != null;
    const cols = [...new Set([5, 10, d[d.length - 1]].filter((n) => d.includes(n)))];
    const res = vp.prices.slice().sort((a, b) => parseInt(a.resolution) - parseInt(b.resolution));
    const head = perSec ? cols.map((n) => `<th>${n} 秒</th>`).join("") : `<th>每条</th>`;
    const body = res.map((p) => {
      const cells = perSec ? cols.map((n) => `<td>${cash(p.price_per_second * r * n)}</td>`).join("") : `<td>${cash(p.price_per_request * r)}</td>`;
      return `<tr class="${p.resolution === vp.default_resolution ? "is-def" : ""}"><td>${esc(p.resolution)}${perSec ? `<small>${cash(p.price_per_second * r)} /秒</small>` : ""}</td>${cells}</tr>`;
    }).join("");
    const def = vp.duration_seconds[0];
    if (!d.length) return '<div class="vb"><p>按条计费，生成时长待确认。</p><table class="dr__groups vb__table"><thead><tr><th>分辨率</th><th>每条</th></tr></thead><tbody>' + body + "</tbody></table></div>";
    return `<div class="vb">
      <p class="vb__mode"><b>${perSec ? "按秒计费" : "按条计费"}</b>${perSec ? "：时长越长越贵，下表是常用时长的总价。" : "：同一分辨率每条同价，不乘以秒数；实际支持时长请看生成要求。"}</p>
      <table class="dr__groups vb__table"><thead><tr><th>分辨率</th>${head}</tr></thead><tbody>${body}</tbody></table>
${getVideoRequirements20261109(x.name)?.fixedDuration ? `<ul class="vb__notes"><li>每次生成 ${getVideoRequirements20261109(x.name).fixedDuration} 秒，默认分辨率 ${esc(vp.default_resolution)}。</li></ul>` : `      <ul class="vb__notes">
        <li>本站计费时长范围 <b>${durRange(vp)}</b>，计费分辨率 <b>${res.map((p) => esc(p.resolution)).join(" / ")}</b>。</li>
        <li>请求里不写 <code>resolution</code> 时默认 <b>${esc(vp.default_resolution)}</b>；${getVideoRequirements20261109(x.name)?.explicitDuration ? "本站要求明确填写 <code>duration</code>，不提供省略时长的默认值。" : `本站计费默认时长为 <b class="${perSec && def > 10 ? "vb__warn" : ""}">${def} 秒</b>${perSec && def > 10 ? `，按秒计费会扣 ${cash(res.find((p) => p.resolution === vp.default_resolution)?.price_per_second * r * def)}，建议明确写上时长` : ""}。`}</li>
      </ul>`}
    </div>`;
  }

  function videoRequirementsHTML(name) {
    const requirements = getVideoRequirements20261109(name);
    if (!requirements) return "";
    return `<section class="vr" aria-label="生成要求" data-video-requirements="${esc(requirements.model)}">
      <h4>生成要求</h4>
      <dl class="vr__facts">${requirements.facts.map(([label, value]) => `<div><dt>${esc(label)}</dt><dd>${esc(value)}</dd></div>`).join("")}</dl>
      ${requirements.warnings.length ? `<ul class="vr__warnings">${requirements.warnings.map(text => `<li>${esc(text)}</li>`).join("")}</ul>` : ""}
      ${requirements.notes.length ? `<ul class="vr__notes">${requirements.notes.map(text => `<li>${esc(text)}</li>`).join("")}</ul>` : ""}
    </section>`;
  }

  /* ---------- drawer ---------- */
  const drawer = $("[data-drawer]");
  let activeModel = null, activeVideoVariant = null;
  function openDrawer(name, variant = activeVideoVariant) {
    const family = models.find(y => y.name === name || y.variants?.some(v => v.name === name));
    if (!family) return;
    const x = family.variants?.find(v => v.name === name) || family.variants?.find(v => v.name === variant) || family.variants?.[0] || family;
    activeModel = family.name;
    activeVideoVariant = x.name;
    const m = x.m;
    const freeView = hasFreeOption(x) && (x.free || state.kind === "free");
    const freeGroups = x.freeGroups.length ? x.freeGroups : m.enable_groups;
    const rows = orderedPricingGroups(m, groups, pointTariff)
      .map((g) => {
        const p = ourPrice(m, g);
        const val = m.pricing_pending ? "待核价" : groups[g] === 0 ? "免费" : priceTxt(p);
        return `<tr class="${(freeView ? freeGroups.includes(g) : g === x.best) ? "is-best" : ""}"><td>${esc(g)}${gdesc[g] ? `<small>${esc(gdesc[g])}</small>` : ""}</td><td>×${groups[g]}</td><td>${val}</td></tr>`;
      })
      .join("");

    let vs = freeView ? `<dl class="dr__vs"><div><dt>本站 · 免费分组</dt><dd>免费<small>${freeGroups.map(esc).join(" / ")}</small></dd></div><div class="dr__pct dr__rate">${rateCell(x)}</div></dl>` : "";
    if (x.ours && !freeView) {
      const o = x.ours;
      const displayMoney = pointProfile(m, x.best, pointTariff) ? money : usd;
      const usTxt = o.unit === "token" ? `${displayMoney(o.in)} / ${displayMoney(o.out)}<small>每百万 token，输入 / 输出${tokenPriceTiers(m, groups[x.best]).length > 1 ? " · 基础档" : ""}</small>${cacheSummary(o)}` : `${priceTxt(o)}<small>${o.res ? o.res + "，" : ""}${esc(x.best)} 分组</small>`;
      let offTxt = "";
      if (x.off) {
        const f = x.off;
        if (f.tiers?.length) offTxt = f.tiers.map((t) => `<span class="dr__tier">${esc(t.label)} ${usd(t.input)} / ${usd(t.output)}<small>缓存命中输入 ${usd(t.cached_input)} /百万 token</small></span>`).join("") + `<small>每百万 token，输入（缓存未命中）/ 输出</small>`;
        else if (f.per_image_min != null && f.per_image_max != null) offTxt = `${imageUSD(f.per_image_min)}–${imageUSD(f.per_image_max)} /张<small>预估 · ${esc(f.unit_note)}</small>`;
        else if (f.per_image != null && x.kind === "image") offTxt = `${usd(f.per_image)} /张<small>每张</small>`;
        else if (f.input != null) offTxt = `${usd(f.input)} / ${usd(f.output)}<small>每百万 token</small>`;
        else if (f.per_image != null) offTxt = `${usd(f.per_image)} /张<small>每张</small>`;
        else if (f.per_second != null) offTxt = `${usd(f.per_second)} /秒<small>720p 按秒</small>`;
      }
      vs = `<dl class="dr__vs">
        ${x.off ? `<div class="dr__off"><dt>${esc(x.off.reference_label || "官方")} · ${esc(x.off.official)}</dt><dd>${offTxt}</dd></div>` : ""}
        <div><dt>本站 · 最便宜的分组</dt><dd>${usTxt}</dd></div>
        ${x.cmp ? `<div class="dr__pct"><span>按美元数值直接比较${x.ours.perClip != null ? "（一条按 5 秒折算，时长越长越划算）" : x.kind === "video" ? "（同为 720p 每秒）" : ""}，相当于${esc(x.off.reference_label || "官方")}的</span><b class="grad">${pct(x.cmp.ratio)}</b></div>` : ""}
        <div class="dr__pct dr__rate">${rateCell(x)}</div>
      </dl>
      ${x.off ? `<p class="dr__src">${esc(x.off.reference_label || "官方")}价来源：<a href="${esc(x.off.source)}" target="_blank" rel="noopener">${x.off.reference_label ? "查看来源" : esc(new URL(x.off.source).hostname)}</a> · 核对于 ${esc(x.off.checked || OFF.checked)}</p>` : ""}
      ${x.off?.unit_note ? `<p class="dr__price-note">${esc(x.off.unit_note)}</p>` : ""}
      ${x.off?.tiers?.length ? `<p class="dr__price-note">${esc(x.off.note)}</p>` : ""}
      ${x.off?.display_note ? `<p class="dr__price-note">${esc(x.off.display_note)}</p>` : ""}`;
    }

    let eg = "";
    if (x.ours && !freeView) {
      const o = x.ours;
      if (o.unit === "token") {
        const us = (o.in * 2000 + o.out * 500) / 1e6;
        const of = x.off && x.off.input != null ? (x.off.input * 2000 + x.off.output * 500) / 1e6 : null;
        const officialCost = x.off?.tiers?.length
          ? `，官方${x.off.tiers.map((t) => `${esc(t.label)}约 <b>${usd((t.input * 2000 + t.output * 500) / 1e6)}</b>`).join("、")}`
          : of != null ? `，${esc(x.off.reference_label || "官方")}大约 <b>${usd(of)}</b>` : "";
        eg = `一次普通对话（输入约 2000 token、输出约 500 token，差不多一千多字）大约 <b>${usd(us)}</b>${officialCost}。`;
      } else if (isMJ(x.name)) eg = `「${esc(x.best)}」分组每次返回 <b>4 张</b>，共 <b>${money(o.per * 4)}</b>，折合每张 <b>${money(o.per)}</b>。按实际返回张数结算。`;
      else if (o.unit === "张") eg = `生成一张图 <b>${money(o.per)}</b>，生成 4 张共 <b>${money(o.per * 4)}</b>。按实际返回张数结算。`;
      else eg = videoBilling(x);
    } else if (m.pricing_pending) eg = "价格待核实，暂不提供报价。";
    else eg = `通过「${freeGroups.map(esc).join(" / ")}」分组免费调用。${freeGroups.filter((g) => gdesc[g]).map((g) => esc(gdesc[g])).join("；") || "调用次数有限。"}`;

    const ep = x.kind === "video" ? "/v1/videos" : x.kind === "image" ? "/v1/images/generations" : "/v1/chat/completions";
    const requirementExample = getVideoRequirements20261109(x.name)?.example;
    const body = x.kind === "video" ? `"prompt": <span class="s">"一头发光的鲸游过深海"</span>, "duration": ${requirementExample?.duration || 5}${requirementExample?.ratio ? `, "ratio": <span class="s">"${esc(requirementExample.ratio)}"</span>` : ""}, "resolution": <span class="s">"${esc(x.ours?.res || "720p")}"</span>` : x.kind === "image" ? `"prompt": <span class="s">"雨夜的霓虹山城"</span>${isMJ(x.name) ? "" : ', "size": <span class="s">"1536x1024"</span>'}` : `"messages": [{"role": <span class="s">"user"</span>, "content": <span class="s">"你好"</span>}]`;
    const code = `<span class="k">curl</span> ${BASE}${ep} \\
  -H <span class="s">"Authorization: Bearer $YISAMA_KEY"</span> \\
  -H <span class="s">"Content-Type: application/json"</span> \\
  -d '{"model": <span class="s">"${esc(x.name)}"</span>, ${body}}'`;

    const familyHTML = family.variants ? `<section class="dr__video-family">
      <label>分辨率<select aria-label="视频分辨率" data-video-variant>${family.variants.map(v =>
        `<option value="${esc(v.name)}"${v.name === x.name ? " selected" : ""}>${esc(v.m.video_pricing.prices.map(p => p.resolution).join(" / "))}</option>`).join("")}</select></label>
      <table class="dr__groups"><thead><tr><th>分辨率</th><th>本站价</th><th>调用模型</th></tr></thead><tbody>${family.variants.map(v =>
        `<tr${v.name === x.name ? ' class="is-selected" aria-current="true"' : ""}><td>${esc(v.m.video_pricing.prices.map(p => p.resolution).join(" / "))}</td><td>${v.m.pricing_pending ? "待核价" : v.free ? "免费" : v.ours ? priceTxt(v.ours) : "—"}</td><td><code>${esc(v.name)}</code></td></tr>`).join("")}</tbody></table>
    </section>` : "";
    $("[data-drawer-body]").innerHTML = `<div class="dr" style="--c:${x.color}">
      <div class="dr__vendor"><i>${esc(x.vendor.slice(0, 1))}</i>${esc(x.vendor)} · ${KIND_LABEL[x.kind]}</div>
      <h2 class="dr__name" id="dr-name">${esc(family.name)}</h2>
      ${familyHTML}
      ${pointTariff.models.includes(x.name) ? `<p class="dr__price-note">点动按峰谷时段计价，其他分组按固定倍率计费。</p>` : m.description && !getVideoRequirements20261109(x.name) ? `<p class="dr__price-note">${esc(m.description)}</p>` : ""}
      ${m.enable_groups.some((g) => pointProfile(m, g, pointTariff)) ? tokenGroupPrices(x) : ""}
      ${x.kind === "video" ? videoRequirementsHTML(x.name) : ""}
      ${vs}
      ${family.variants ? historyCell(x) : ""}
      <h4>${x.kind === "video" ? "分辨率和时长怎么算钱" : "大概花多少"}</h4>${x.kind === "video" ? eg : `<p class="dr__eg">${eg}</p>`}
      ${m.enable_groups.some((g) => pointProfile(m, g, pointTariff)) ? "" : x.kind === "text" && tokenPriceTiers(m, 1).length
        ? tokenGroupPrices(x)
        : `<h4>所有分组</h4><table class="dr__groups"><thead><tr><th>分组</th><th>倍率</th><th>${x.kind === "text" ? "输入 / 输出（每百万）" : "价格"}</th></tr></thead><tbody>${rows}</tbody></table>`}
      <h4>直接调用</h4><pre class="dr__code">${code}</pre>
      <div class="dr__cta"><a class="btn btn--primary btn--sm" href="/console/token"><span>去拿 Key</span></a><a class="btn btn--ghost btn--sm" href="/console"><span>在控制台试</span></a></div>
    </div>`;
    drawer.hidden = false;
    requestAnimationFrame(() => requestAnimationFrame(() => drawer.classList.add("is-open")));
    document.documentElement.style.overflow = "hidden";
  }
  function closeDrawer() {
    activeModel = null;
    activeVideoVariant = null;
    drawer.classList.remove("is-open");
    document.documentElement.style.overflow = "";
    setTimeout(() => (drawer.hidden = true), 450);
  }

  /* ---------- price changes (published by price-history.service) ---------- */
  const chgBadge = (c) => {
    if (!c) return "";
    const up = c > 0;
    return `<span class="chg__pct ${up ? "is-up" : "is-down"}">${up ? "↑" : "↓"} ${Math.abs(Math.round(c * 100))}%</span>`;
  };
  const priceTxt = (p) => (p.unit === "token" ? `${usd(p.in)} / ${usd(p.out)}` : `${money(p.per * (p.batchSize || 1))} /${p.batchSize > 1 ? p.batchSize : ""}${p.unit}`);
  const names = (xs, n = 3) => xs.slice(0, n).map(esc).join("、") + (xs.length > n ? ` 等 ${xs.length} 个` : "");

  // A model's net change across the log: its own price changes times its cheapest group's ratio changes.
  function changeOf(x, log) {
    let total = 1, at = null;
    for (const e of log) {
      if (e.kind === "model" && e.model === x.name) (total *= 1 + e.change), (at = at || e.at);
      if (e.kind === "group" && e.group === x.best && e.models.includes(x.name)) (total *= e.to / e.from), (at = at || e.at);
    }
    return at && Math.abs(total - 1) > 0.001 ? { at, change: total - 1 } : null;
  }

  let chgLog = null, chgDays = 7;
  function quoteSummary(q, scope) {
    if (!q) return "未提供";
    if (scope === "group") return `×${q.ratio}${q.range.min !== q.range.max ? `（范围 ×${q.range.min}–×${q.range.max}）` : ""}`;
    if (scope === "tariff") return `峰时 ×${q.peak_ratio}，谷时 ×${q.off_peak_ratio}；${q.time_zone}，周 ${q.peak_weekdays.join("/")}，${q.peak_start}:00–${q.peak_end}:00`;
    if (scope === "fast") return `默认 ×${q.default_ratio ?? "未设置"}${Object.entries(q.model_ratios || {}).map(([name, ratio]) => `；${name} ×${ratio}`).join("")}`;
    let value;
    if (q.video_pricing) value = q.video_pricing.prices.map((p) => `${p.resolution} ${money(p.price_per_second ?? p.price_per_request)}/${p.price_per_second != null ? "秒" : "次"}`).join("；");
    else if (q.quota_type === 1) value = `${money(q.model_price)}/次`;
    else {
      const tiers = tokenPriceTiers(q, 1);
      value = tiers.length ? tiers.map((t) => `${t.label ? `${t.label}：` : ""}输入 ${money(t.in)} / 输出 ${money(t.out)}${t.read == null ? "" : ` / 缓存读取 ${money(t.read)}`}${t.write == null ? "" : ` / 缓存写入 ${money(t.write)}`}`).join("；") : `计费公式：${q.billing_expr || "待核实"}`;
    }
    return `${value}；分组：${q.enable_groups.join(" / ") || "无公开分组"}`;
  }

  function renderChanges(log, days = chgDays) {
    const box = $("[data-chg]");
    chgLog = log;
    chgDays = days;
    const all = log?.events || [];
    box.hidden = false;
    $$("[data-range]").forEach((b) => b.setAttribute("aria-pressed", String(+b.dataset.range === days)));
    const cut = days ? new Date(Date.now() - days * 864e5).toISOString().slice(0, 10) : "";
    const ev = all.filter((e) => e.at >= cut).slice().sort((a, b) => (b.observed_at || b.at).localeCompare(a.observed_at || a.at));
    const priced = ev.filter((e) => ["group", "model", "quote"].includes(e.kind));
    const switches = ev.filter((e) => e.kind === "schedule").length;
    $("[data-chg-sum]").textContent = `${new Set(ev.filter((e) => e.kind !== "schedule").map((e) => e.observed_at || e.at)).size} 次更新 · ${priced.length} 项价格${switches ? ` · ${switches} 次峰谷切换` : ""}`;
    const checked = Date.parse(log?.checked_at);
    const fresh = Number.isFinite(checked) && Date.now() - checked < 300000;
    const status = $("[data-chg-status]");
    status.textContent = `${fresh ? `最近核对：${new Date(checked).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai", hour12: false })}（北京时间）。` : "调价记录暂未更新，不能据此判断价格未变。"}${log?.recording_started_at ? `自动记录始于 ${log.recording_started_at.slice(0, 10)}，此前记录不完整。` : ""}`;
    const byDay = {};
    for (const e of ev) (byDay[e.at] ||= []).push(e);
    let html = ev.length ? "" : `<li class="chg__empty">${fresh ? "这段时间暂无已记录的变更。" : "暂时没有可用的新记录。"}</li>`;
    let n = 0;
    const li = (cls, attrs, inner) => `<li class="chg__item ${cls}" style="--i:${n++}" ${attrs}>${inner}</li>`;
    for (const [day, list] of Object.entries(byDay)) {
      const items = [];
      for (const e of list.filter((e) => e.kind === "group").sort((a, b) => Math.abs(b.to / b.from - 1) - Math.abs(a.to / a.from - 1))) {
        items.push(li("", "", `<span class="chg__what">「${esc(e.group)}」分组倍率</span>${chgBadge(e.to / e.from - 1)}<span class="chg__val mono">×${e.from} → ×${e.to}</span><small>影响 ${e.models.length} 个模型</small>`));
      }
      // Big moves get their own line; small ones fold into one so the list stays readable.
      const models = list.filter((e) => e.kind === "model").sort((a, b) => Math.abs(b.change) - Math.abs(a.change));
      const big = models.filter((e) => Math.abs(e.change) >= 0.1);
      const small = models.filter((e) => Math.abs(e.change) < 0.1);
      for (const e of big) {
        items.push(li("", `data-open="${esc(e.model)}"`, `<span class="chg__what mono">${esc(e.model)}</span>${chgBadge(e.change)}<span class="chg__val mono">${priceTxt(e.from)} → ${priceTxt(e.to)}</span><small>${e.to.unit === "token" ? "每百万 token 输入 / 输出 · " : ""}「${esc(e.group)}」分组</small>`));
      }
      if (small.length) {
        const lo = Math.min(...small.map((e) => e.change)), hi = Math.max(...small.map((e) => e.change));
        const dir = hi < 0 ? "小幅下调" : lo > 0 ? "小幅上调" : "小幅调整";
        const span = Math.round(lo * 100) === Math.round(hi * 100) ? `约 ${Math.abs(Math.round(lo * 100))}%` : `${Math.round(lo * 100)}% ~ ${Math.round(hi * 100)}%`;
        items.push(li("chg__item--fold", "", `<span class="chg__what">另有 ${small.length} 个模型${dir}</span><span class="chg__pct ${hi < 0 ? "is-down" : lo > 0 ? "is-up" : ""}">${span}</span><small>${names(small.map((e) => e.model), 4)}</small>`));
      }
      for (const e of list.filter((e) => e.kind === "quote")) {
        const title = e.scope === "model" ? e.model : e.scope === "group" ? `「${e.group}」分组倍率` : e.scope === "tariff" ? "峰谷计价规则" : "Fast 模式倍率";
        const time = e.observed_at ? `${e.observed_at.slice(11, 19)} · ` : "";
        items.push(li("chg__item--quote", e.model ? `data-open="${esc(e.model)}"` : "", `<span class="chg__what">${esc(title)}</span><span class="chg__val"><b>原</b> ${esc(quoteSummary(e.from, e.scope))}<br><b>现</b> ${esc(quoteSummary(e.to, e.scope))}</span><small>${time}${e.scope === "model" ? "原价；token 按每百万计，实收另乘分组倍率" : e.models ? `影响 ${e.models.length} 个模型` : "规则调整"}</small>`));
      }
      for (const e of list.filter((e) => e.kind === "schedule")) items.push(li("", "", `<span class="chg__what">「${esc(e.group)}」峰谷切换</span><span class="chg__val">×${esc(e.from)} → ×${esc(e.to)}</span><small>${esc(e.observed_at?.slice(11, 19) || "")} · 按既定时段切换，不计入调价</small>`));
      for (const e of list.filter((e) => e.kind === "listed")) items.push(li("chg__item--list", "", `<span class="chg__what">上架 <b>${e.models.length}</b> 个模型</span><small>${names(e.models, 4)}</small>`));
      for (const e of list.filter((e) => e.kind === "delisted")) items.push(li("chg__item--list is-off", "", `<span class="chg__what">下架 <b>${e.models.length}</b> 个模型</span><small>${names(e.models, 4)}</small>`));
      html += `<li class="chg__day"><time class="mono">${esc(day)}</time><ol>${items.join("")}</ol></li>`;
    }
    $("[data-chg-list]").innerHTML = html;
  }

  /* ---------- boot ---------- */
  let loading = false, lastData = "";
  function applyData(data) {
    const [p, off, log, rates, annotations, tariff] = data;
    renderChanges(log);
    const error = $("[data-sync-error]");
    error.hidden = !!(p?.success && Array.isArray(p.data) && tariff?.models?.length
      && [tariff.peak_ratio, tariff.off_peak_ratio].includes(tariff.current_ratio));
    if (!error.hidden) return;
    const signature = JSON.stringify(data);
    if (signature === lastData) return;
    P = p;
    OFF = off;
    pointTariff = tariff;
    groups = p.group_ratio || {};
    gdesc = p.usable_group || {};
    // Preserve price-review markers only while the reviewed base quote is unchanged.
    const pending = new Map((annotations?.data || []).filter((m) => m.pricing_pending).map((m) => [m.model_name, m]));
    models = p.data.map((m) => {
      const reviewed = pending.get(m.model_name);
      const unchanged = reviewed && ["quota_type", "model_ratio", "model_price", "billing_mode", "billing_expr"].every((k) => m[k] === reviewed[k]);
      return build({ ...m, pricing_pending: m.pricing_pending || !!unchanged });
    });
    ratesFresh = !!(rates && Date.now() / 1000 - rates.updated_at < 900);
    const rateMap = ratesFresh ? rates.models || {} : {};
    models.forEach((x) => {
      x.rate = typeof rateMap[x.name] === "number" && Number.isFinite(rateMap[x.name]) ? rateMap[x.name] : null;
      const sample = ratesFresh ? rates.samples?.[x.name] : null;
      x.sample = sample && Number.isSafeInteger(sample.requests) && sample.requests > 0
        && Number.isSafeInteger(sample.successes) && sample.successes >= 0
        && sample.successes <= sample.requests ? sample : null;
      const history = ratesFresh ? rates.history?.[x.name] : null;
      x.history = Array.isArray(history) ? history.filter((value) => typeof value === "boolean").slice(-60) : [];
      x.chg = changeOf(x, log?.events || []);
      x.listed = (log?.events || []).find((e) => e.kind === "listed" && e.models.includes(x.name))?.at;
    });
    models = mergePlazaVideos(models);
    $("[data-total]").textContent = models.length;
    $("[data-checked]").textContent = off?.updated || off?.checked || "—";
    renderBar();
    render();
    if (activeModel) {
      if (models.some((x) => x.name === activeModel)) openDrawer(activeModel);
      else closeDrawer();
    }
    lastData = signature;
  }

  async function refresh() {
    if (loading) return;
    loading = true;
    try {
      const requests = [
        getJSON("/api/pricing"),
        getJSON("/site/pricing/official-prices.json"),
        getJSON("/site/pricing/price-changes.json"),
        getJSON("/site/data/model-success-rates.json"),
        getJSON("/site/data/pricing.json"),
        getJSON("/site/pricing/point-tariff-20261210.json"),
      ];
      applyData(await Promise.all(requests));
    } finally {
      loading = false;
    }
  }
  refresh();

  document.addEventListener("click", (e) => {
    const r = e.target.closest("[data-range]");
    if (r) return renderChanges(chgLog, +r.dataset.range);
    const t = e.target.closest("[data-kind],[data-vendor],[data-open],[data-close],[data-kind-jump],[data-expand]");
    if (!t) return;
    if (t.dataset.expand) {
      state.open.add(t.dataset.expand);
      render();
    } else if (t.dataset.kind) setKind(t.dataset.kind);
    else if (t.dataset.kindJump) setKind(t.dataset.kindJump);
    else if (t.dataset.vendor) {
      state.vendor = state.vendor === t.dataset.vendor ? null : t.dataset.vendor;
      $$("[data-vendor]").forEach((b) => b.setAttribute("aria-pressed", b.dataset.vendor === state.vendor));
      render();
      revealVendor();
    } else if (t.dataset.open) openDrawer(t.dataset.open);
    else if ("close" in t.dataset) closeDrawer();
  });
  document.addEventListener("change", (e) => {
    if (e.target.matches("[data-video-variant]") && activeModel) openDrawer(activeModel, e.target.value);
  });
  $("[data-search]").addEventListener("input", (e) => {
    state.q = e.target.value.trim().toLowerCase();
    render();
  });
  addEventListener("keydown", (e) => e.key === "Escape" && !drawer.hidden && closeDrawer());
  addEventListener("resize", moveThumb);
})();
