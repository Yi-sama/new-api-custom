// 生成错误的中文说明：Workbench（视频创作）与 Canvas（画布 / 生图）共用同一份规则。
//
// 设计约定（不要改成"用中文盖掉原文"）：
//   1. 规则先具体后笼统，按顺序匹配，命中即停。
//   2. 命中时返回「中文说明 + 原文」；未命中的英文报错保留原文并附加一行提示，
//      任何情况下都不隐藏或替换上游真实报错文本。
//   3. 已经是中文的报错原样返回，不重复翻译。
//
// 该文件同时被以下构建使用，改动后需重新发布前端：
//   - js/app.js（Workbench 入口，import './error-i18n.js'）
//   - Canvas 的 studio-jobs 模块（发布时内联同一份文件）

const HAN = /[\u3400-\u9fff]/;

const RULES = [
    {
        id: 'submission-unconfirmed',
        re: /upstream submission could not be confirmed/i,
        zh: '上游没有确认收到提交回执，任务状态待核实。请不要重复提交，稍后用「继续查询」核实结果。',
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
 * 展示用文本：中文说明在前，原文始终保留；中文报错原样返回。
 * @param {unknown} raw 上游或后端返回的报错文本
 * @param {string} [fallback] 没有报错文本时显示的兜底文案
 */
export function describeStudioError(raw, fallback = '') {
    const { original, translation, matched } = translateStudioError(raw);
    if (!original) return fallback || '';
    if (matched && translation) {
        if (original === translation) return original;
        // 后端已经给出中文说明时不再重复一遍。
        if (original.includes(translation)) return original;
        // 英文原文在前、中文说明在后，换行分隔；不加“原文：”前缀。
        return `${original}\n${translation}`;
    }
    if (HAN.test(original)) return original;
    return `${original}\n（该报错暂无中文说明，已显示原文，可复制反馈站长核对）`;
}
