import { knownVideoInput } from "./studio-video-flow-f2e6bb1be2c24f1a2d30048bc628055c46f5df38e23a48d7397449c388bc0b7a.js";
// 生成错误的中文说明：Workbench（视频创作）与 Canvas（画布 / 生图）共用同一份规则。
//
// 原始报错仅保留在可展开的详情中，主视图展示安全的双语说明。
//
// 该文件同时被以下构建使用，改动后需重新发布前端：
//   - js/app.js（Workbench 入口，import './error-i18n.js'）
//   - Canvas 的 studio-jobs 模块（发布时内联同一份文件）

const HAN = /[\u3400-\u9fff]/;

const RULES = [
    {
        id: 'submission-unconfirmed',
        re: /upstream submission could not be confirmed/i,
        zh: '任务提交异常，请联系站长处理，请勿重复提交。',
    },
    {
        id: 'upstream-task-failed',
        re: /upstream task failed\s*[（(]\s*(\d+)\s*[)）][:：]?\s*([\s\S]*)/i,
        zh: match => /model is currently being loaded/i.test(match[2])
            ? `上游任务失败（错误码 ${match[1]}）：模型正在加载中，请稍后重试。`
            : `上游任务失败（错误码 ${match[1]}）：${match[2].trim() || '上游未给出具体原因。'}`,
    },
    {
        id: 'upstream-quota',
        re: /upstream account has insufficient quota|insufficient[ _]quota|quota (?:exceeded|exhausted)|exceeded your current quota|billing hard limit/i,
        zh: '上游账号额度不足，本次生成未完成。请稍后重试，或联系站长补充额度。',
    },
    {
        id: 'video-model-unavailable',
        re: /selected video model is unavailable upstream|video model .* (?:is )?unavailable/i,
        zh: '所选视频模型在上游暂不可用，请更换模型后重试。',
    },
    {
        id: 'video-duration-unsupported',
        re: /selected video model does not support the requested duration/i,
        zh: '所选视频模型不支持当前时长，请缩短时长或更换模型。',
    },
    {
        id: 'video-timeout',
        re: /video generation timed out/i,
        zh: '视频生成超时（上游未在时限内完成），请稍后重新生成。',
    },
    {
        id: 'image-content-policy',
        re: /image generation was rejected by upstream content policy/i,
        zh: '图片被上游内容安全策略拦截，提示词或参考图可能触发违规。本次不计费，请修改后重试。',
    },
    {
        id: 'mj-submission-rejected',
        re: /^MJ submission rejected(?:\s*[（(]HTTP\s*(\d{3})[)）])?/i,
        zh: match => `Midjourney 提交被拒绝${match[1] ? `（HTTP ${match[1]}）` : ''}，通常是提示词或参数不符合上游规则，请调整后重试。`,
    },
    {
        id: 'mj-generation-failed',
        re: /^MJ generation failed$/i,
        zh: 'Midjourney 生成失败，上游没有返回具体原因。',
    },
    {
        id: 'request-rejected',
        re: /generation request was rejected/i,
        zh: '生成请求被上游拒绝，提示词、参考素材或参数可能不符合上游规则。本次未提交成功。',
    },
    {
        id: 'upstream-unrecognized-message',
        re: /upstream returned unrecognized message/i,
        zh: '上游返回了无法识别的响应，请稍后重试。',
    },
    {
        id: 'reference-duration',
        re: /reference videos? total (\d+(?:\.\d+)?)s?,?\s*longer than the (\d+)s output video/i,
        zh: match => `参考视频总时长 ${match[1]} 秒，超过 ${match[2]} 秒的输出上限，请缩短或减少参考素材。`,
    },
    {
        id: 'video-generation-failed',
        re: /^video generation failed$/i,
        zh: '视频生成失败，上游没有返回具体原因。',
    },
    {
        id: 'video-task-failed',
        re: /^video task failed$/i,
        zh: '视频任务失败，上游没有返回具体原因。',
    },
    {
        id: 'status-451-policy',
        allowHan: true,
        re: /(?:status[ _]?code|状态码)\s*[:=：]?\s*451|(?:generative ai )?prohibited use policy|generative ai prohibited/i,
        zh: '状态码 451：内容被上游安全策略拦截（违反 Google 生成式 AI 禁止使用政策）。被拦截的结果不计费，请修改提示词后重试。',
    },
    {
        id: 'content-policy',
        re: /content[ _-]?policy[ _-]?violation|rejected by the safety system|safety system|flagged by (?:our )?(?:moderation|safety)|content management policy|sensitive content/i,
        zh: '内容未通过上游安全审核，请修改提示词或参考素材后重试。',
    },
    {
        id: 'rate-limit',
        re: /rate[ _-]?limit|too many requests|\b429\b/i,
        zh: '请求过于频繁（429 限流），请稍等片刻再试。',
    },
    {
        id: 'auth',
        re: /invalid[ _-]?api[ _-]?key|incorrect api key|unauthorized|\b401\b|authentication (?:failed|error)/i,
        zh: '上游鉴权失败（401）：密钥无效或权限不足，已通知站长处理。',
    },
    {
        id: 'forbidden',
        re: /permission denied|forbidden|\b403\b/i,
        zh: '上游拒绝访问（403）：当前密钥或账号没有该模型或素材的权限。',
    },
    {
        id: 'model-not-found',
        re: /model[ _-]?not[ _-]?found|unknown model|\b404\b|does not exist/i,
        zh: '模型不存在或已下线（404），请更换模型。',
    },
    {
        id: 'upstream-timeout',
        re: /timed?[ _-]?out|ETIMEDOUT|deadline exceeded/i,
        zh: '请求超时（上游未在时限内响应），请稍后重试。',
    },
    {
        id: 'upstream-server-error',
        re: /bad gateway|\b50[0234]\b|service (?:unavailable|temporarily unavailable)|internal server error|upstream (?:error|failed)/i,
        zh: '上游服务异常（5xx），本次没有生成结果，请稍后重试。',
    },
    {
        id: 'image-generation-failed',
        re: /image generation failed|failed to generate (?:the )?image/i,
        zh: '图片生成失败，上游没有返回具体原因。',
    },
    {
        id: 'no-image-returned',
        re: /no images? (?:were )?returned|returned no images?|empty (?:image )?result/i,
        zh: '上游没有返回任何图片，请调整提示词或参数后重试。',
    },
    {
        id: 'invalid-request',
        re: /invalid[ _-]?(?:request|parameter|value|argument|input)|\b400\b/i,
        zh: '请求参数不合法（400），请检查提示词、尺寸、时长等参数后重试。',
    },
];

function normalize(raw) {
    return typeof raw === 'string' ? raw.replace(/\r\n?/g, '\n').trim() : '';
}

/** 返回 { original, translation, matched }，不做展示层拼接。 */
export function translateStudioError(raw) {
    const original = normalize(raw);
    if (!original) return { original: '', translation: '', matched: false };
    const chinese = HAN.test(original);
    for (const rule of RULES) {
        // 中文报错默认不再套英文规则（避免把「画布请求失败（HTTP 502）。」这类站内文案二次改写），
        // 只有显式声明 allowHan 的规则（如 451 长文本）例外。
        if (chinese && !rule.allowHan) continue;
        const match = rule.re.exec(original);
        if (!match) continue;
        return { original, matched: true, translation: typeof rule.zh === 'function' ? rule.zh(match) : rule.zh };
    }
    return { original, translation: '', matched: false };
}

/**
 * 展示用文本：只返回说明；原文由详情视图单独展示。
 * @param {unknown} raw 上游或后端返回的报错文本
 * @param {string} [fallback] 没有报错文本时显示的兜底文案
 */
export function describeStudioError(raw, fallback = '') {
    const result = classifyStudioIssue(raw || fallback);
    return result.message;
}

const SITE_ZH = '生成服务未说明具体原因，请展开原始详情查看。';
const SITE_EN = 'The service did not specify a cause. Check the original details.';
const UNCONFIRMED = /upstream submission could not be confirmed|do not automatically resubmit|状态待核实|提交.*(?:未确认|未核实)|未.*(?:确认.*提交|确认.*回执)|无法确认.*任务|接口暂时无法确认/i;
const reviews = new Map();
const changedOption = /^视频选项已变化：(模型|比例|分辨率|时长|尺寸|模式|帧率|音频|水印)/;
let reviewer, reviewOwner;
function recentReview(key) {
    const entry = reviews.get(key);
    if (entry?.expires && entry.expires <= Date.now()) {
        reviews.delete(key);
        return;
    }
    return entry;
}

function issue(id, action, zh, en, original, source = 'fallback') {
    return { id, level: 'error', title: '生成处理异常 / Generation issue',
        message: `${zh}\n${en}`, original, action, source };
}

// Immediate classification also keeps errors usable during review-model downtime.
export function classifyStudioIssue(raw, status = '') {
    const original = normalize(raw);
    const validation = knownVideoInput(original);
    if (validation && status !== "uncertain" && status !== "interrupted")
        return issue("reference-input", "edit", validation, "Check the reference media and generation mode.", original, "local");
    const cached = recentReview(JSON.stringify([status, original]))?.result;
    if (cached) return cached;
    if (/upstream response exceeded the studio response limit|返回内容超过站点处理上限/i.test(original))
        return issue('response-limit', 'contact', '生成结果返回内容超过站点处理上限，请联系站长处理，请勿重复提交。',
            "The generation response exceeded the site's processing limit. Please contact the site administrator and do not resubmit.", original);
    if (/upstream response could not be read|未能完整读取生成结果/i.test(original))
        return issue('response-read', 'contact', '站点未能完整读取生成结果，请联系站长处理，请勿重复提交。',
            'The site could not fully read the generation response. Please contact the site administrator and do not resubmit.', original);
    if (/upstream response could not be decoded|返回格式异常/i.test(original))
        return issue('response-format', 'contact', '生成结果的返回格式异常，请联系站长处理，请勿重复提交。',
            'The generation response had an invalid format. Please contact the site administrator and do not resubmit.', original);
    if (/studio could not store the generation response|保存生成结果时出现异常/i.test(original))
        return issue('response-storage', 'contact', '站点保存生成结果时出现异常，请联系站长处理，请勿重复提交。',
            'The site could not save the generation response. Please contact the site administrator and do not resubmit.', original);
    if (changedOption.test(original) && status !== 'uncertain' && status !== 'interrupted') {
        const field=original.match(changedOption)[1];
        return issue('selection-changed','edit','视频'+field+'选项已变更，本次未提交。请重新确认参数。',
            'Video options changed. Review the settings before submitting. No request was sent.',original,'local');
    }
    if (status === 'uncertain' || status === 'interrupted' || UNCONFIRMED.test(original) || /任务提交异常，请联系站长处理/.test(original))
        return issue('submission', 'check', '尚未确认上游是否受理，请查询原任务状态，请勿重复提交。', 'Submission is unconfirmed. Check the existing task status and do not resubmit.', original);
    if (/模型要求用 @image1|requires referencing uploaded images in prompt/i.test(original))
        return issue('reference-tags', 'edit', '上游拒绝了提交：提示词中缺少 @image1 等参考图标记。', 'The provider rejected the request because reference tags such as @image1 were missing.', original);
    if (/模型要求在提示词中用 @video1/.test(original))
        return issue('reference-tags', 'edit', '提示词中缺少对应的 @video1 或 @audio1 引用标记。', 'The prompt is missing @video1 or @audio1 reference tags.', original);
    if (/参考文件提交方式不受支持/.test(original))
        return issue('reference-format', 'edit', '上游不接受原来的参考文件提交方式，视频任务未被受理。', 'The provider rejected the original reference upload format.', original);
    if (/模型不接受所选画幅比例|unsupported (?:video )?aspect[_ ]ratio/i.test(original))
        return issue('input-ratio', 'edit', '该模型不接受所选比例，请改用自动比例或切换模型。', 'This model rejected the selected ratio. Choose Auto or another model.', original);
    const rejectedResolution = original.match(/^上游不支持本次选择的分辨率 (\d{1,4}[pPkK])/);
    if (rejectedResolution)
        return issue('input-resolution', 'edit', `该模型不支持 ${rejectedResolution[1]}，请切换分辨率或模型。`, `Choose a different resolution or model. ${rejectedResolution[1]} was rejected.`, original);
    if (/^余额不足，请充值/.test(original))
        return issue('balance', 'fund', '可用余额不足，请检查余额或充值。', 'Check your available balance or add funds.', original);
    if (/上游渠道余额不足|上游账户余额或可用额度不足|upstream account has insufficient quota/i.test(original))
        return issue('quota', 'contact', '上游渠道额度不足，请更换渠道或联系站长。', 'The provider has insufficient quota. Switch channels or contact the administrator.', original);
    if (/content[ _-]?(?:policy|filter)|safety|moderation|sensitive content|prohibited use|\b451\b|内容审核|不符合平台规范|敏感|违规/i.test(original))
        return issue('content-policy', 'edit', '内容未通过审核。', 'Content did not pass moderation.', original);
    if (/invalid.*api.*key|unauthorized|\b40[13]\b|鉴权|密钥|权限/i.test(original))
        return issue('auth', 'contact', '生成服务鉴权或权限异常，请联系站长检查渠道配置。', 'Check provider permissions with the site administrator.', original);
    if (/selected video model is unavailable|视频模型.*不可用|所选模型在上游不可用|所选视频模型.*不在上游分组/i.test(original))
        return issue('unavailable', 'edit', '所选模型当前不可用，请切换模型。', 'The selected model is unavailable. Choose another model.', original);
    if (/没有.*可用.*容量|当前没有兼容/.test(original))
        return issue('capacity', 'wait', '当前渠道没有可用容量，请稍后再试或更换模型。', 'The channel has no capacity. Try later or choose another model.', original);
    const specificLimit = original.match(/提示词[^。\n]{0,44}?(\d{2,6})\s*个?字符/);
    if (specificLimit && /上限|不能超过/.test(original)) {
        const limit = original.match(/(?:上限为|不能超过)\s*(\d{2,6})/)?.[1] || specificLimit[1];
        return issue('input-length', 'edit', `提示词不能超过 ${limit} 个字符，请缩短后提交。`, `Shorten the prompt to at most ${limit} characters.`, original);
    }
    if (/(?:prompt|text|字符|提示词).*(?:too long|length|limit|maximum|exceed|过长|字数|超出|超过)|(?:too many|maximum|at most).*(?:characters|tokens)|context_length_exceeded/i.test(original))
        return issue('input-length', 'edit', '提示词长度超出模型限制。', 'The prompt exceeds the model length limit.', original);
    if (/(?:size|resolution|dimension|aspect.?ratio|width|height|尺寸|分辨率|宽高比).*(?:invalid|unsupported|not supported|must|limit|exceed|不支持|不正确|超|限制)|invalid.*(?:size|resolution|dimension)/i.test(original))
        return issue('input-size', 'edit', '图片尺寸或比例不符合模型要求。', 'The image size or aspect ratio does not meet the model requirements.', original);
    if (/does not support the requested duration|reference videos? total .*longer than|(?:duration|时长).*(?:exceed|unsupported|not supported|must|limit|不支持|超|限制)/i.test(original))
        return issue('input-duration', 'edit', '视频时长不符合模型要求。', 'The video duration does not meet the model requirements.', original);
    if (/(?:file|image|video|audio|文件|素材).*(?:too large|unsupported format|invalid format|过大|格式不支持)|too many (?:images|videos|references)/i.test(original))
        return issue('input-media', 'edit', '参考素材大小、数量或格式不符合模型要求。', 'Reference media size, count or format does not meet the model requirements.', original);
    if (/rate[ _-]?limit|too many requests|\b429\b|timed?[ _-]?out|ETIMEDOUT|deadline exceeded|bad gateway|\b50[0234]\b|service unavailable|超时|限流/i.test(original))
        return issue('temporary', 'wait', '生成服务暂时异常，请稍后再试。', 'The generation service is temporarily unavailable. Please try again later.', original);
    return issue('site', 'contact', SITE_ZH, SITE_EN, original);
}

export function configureStudioIssueReviewer(call, owner) {
    reviewer = call;
    reviewOwner = owner;
    reviews.clear();
}

export async function reviewStudioIssue(raw, status = '') {
    const original = normalize(raw);
    const key = JSON.stringify([status, original]);
    const previous = recentReview(key);
    if (previous) return previous.promise;
    const fallback = classifyStudioIssue(original, status);
    if (!reviewer || fallback.source === 'local' ||
        ['reference-tags','reference-format','input-ratio','input-resolution','selection-changed'].includes(fallback.id)) return fallback;
    const owner = reviewOwner, entry = {};
    entry.promise = (async () => {
        try {
            const result = await reviewer({ error: original.slice(0, 3000), status });
            if (owner !== reviewOwner) return fallback;
            if (result?.source === 'fallback') return entry.result = fallback;
            const category = result?.category;
            const zh = normalize(result?.message_zh), en = normalize(result?.message_en);
            if (!['user_input', 'content_policy', 'site', 'temporary'].includes(category) ||
                !zh || !en || zh.length > 600 || en.length > 600 ||
                !HAN.test(zh) || !/[a-z]/i.test(en) ||
                /待核实|继续查询|未知错误|无法识别|unknown error|unrecognized|已通知|不计费|refunded|not charged|https?:\/\/|\bBearer\s+\S+|\bsk-[a-z0-9_-]{12,}/i.test(zh + en))
                return entry.result = fallback;
            if ((status === 'uncertain' || status === 'interrupted' || fallback.id === 'submission' || fallback.id.startsWith('response-')) &&
                (category !== 'site' || /请.*(?:重试|再试)|重新提交|(?:please|can|should)\s+(?:try again|retry|resubmit)|task (?:has )?(?:failed|completed|succeeded)|任务已|生成成功|生成失败/i.test(zh + en)))
                return entry.result = fallback;
            if (['reference-tags','reference-format','input-ratio','input-resolution','quota','balance','auth'].includes(fallback.id) ||
                (fallback.id === 'submission' && (!zh.includes('勿重复提交') || zh.includes('联系站长'))) ||
                (category === 'site' && fallback.action === 'edit') ||
                (fallback.id !== 'site' && /^(?:生成服务|任务提交)异常，请联系站长/.test(zh)))
                return entry.result = fallback;
            return entry.result = issue(category, category === 'site' ? 'contact' : category === 'temporary' ? 'wait' : 'edit',
                zh, en, original, result.source || 'model');
        } catch {
            return entry.result = fallback;
        }
    })().finally(() => {
        if (entry.result?.source !== 'model') entry.expires = Date.now() + 30000;
    });
    reviews.set(key, entry);
    if (reviews.size > 128) reviews.delete(reviews.keys().next().value);
    return entry.promise;
}

export class StudioJobUncertainError extends Error {
    constructor(job) {
        const result = classifyStudioIssue(job.error, 'uncertain');
        super(result.message);
        this.name = 'StudioJobUncertainError';
        this.jobId = job.id;
        this.originalError = job.error || '';
    }
}
