module.exports = imports => (once,section)=>{
    once(`queued: '排队中', submitted: '已提交，等待处理', running: '生成中',
  succeeded: '已完成', failed: '生成失败', uncertain: '提交异常，请联系站长',`,
    `queued: '排队中', submitted: '生成中', running: '生成中',
  succeeded: '已完成', failed: '生成失败', uncertain: '正在同步结果',`);
    once(`const pendingStatuses = new Set(['queued', 'submitted', 'running']);`,
    `const pendingStatuses = new Set(['queued', 'submitted', 'running', 'uncertain']);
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
}`);
    once('function rememberPending(value) {\n  pendingRequest = value;',`function rememberPending(value) {
  clearTimeout(receiptTimer);
  receiptAttempt=0;
  pendingRequest = value;`);
    once('  els.pendingRequest.hidden = !value;',`  els.pendingRequest.hidden = true;`);
    once(`if (restoring && pendingRequest && historySource === 'workbench') await resolvePending();`,
         `if (pendingRequest && historySource === 'workbench') await resolvePending();`);
    once('for (const job of [...allJobs.values()].filter(job => pendingStatuses.has(job.status) && !pollers.has(job.id))) {',
         `for (const job of [...allJobs.values()].filter(historyDue)) {
        if(session!==currentSession || epoch!==historyEpoch || historyClosed) return;
        if(job.status==='uncertain')historyCheckedAt.set(job.id,Date.now());
        else historyCheckedAt.delete(job.id);`);
    once('  pendingRequest = null;\n  els.pendingRequest.hidden = true;', '  historyCheckedAt.clear();\n  clearTimeout(receiptTimer);\n  pendingRequest = null;\n  els.pendingRequest.hidden = true;');
    once("els.pendingRequest.hidden = legacy || !pendingRequest;", "els.pendingRequest.hidden = legacy || !pendingRequest || submitting;");
    once(`if (api.jobSource(job) !== 'workbench') throw new Error('提交回执未确认工作台来源，请查询原请求');`,
         `if (api.jobSource(job) !== 'workbench' || (job.request_id && job.request_id !== requestId))
      throw new Error('提交回执与原请求不匹配');`);
    once('if (error instanceof api.ApiError && error.status >= 400 && error.status < 500) {',
         'if (error instanceof api.ApiError && [400,401,402,403,404,413,415,422,429].includes(error.status)) {');
    once("updateAiCard(msgId, `提交被拒绝：${describeStudioError(error.message, '上游未说明具体原因')}`, -1);",
         "updateAiCard(msgId, error.message || '生成请求未被受理', -1, false, 'failed');");
    once("updateAiCard(msgId, error.message || '提交异常', -1, false, 'uncertain');","updateAiCard(msgId, '正在同步结果', null);");
    once(`if (!pendingRequest) return;
  const pending = pendingRequest, owner = session, kind = pending.kind || 'video', epoch = historyEpoch;
  els.pendingCheck.disabled = true;`,
    `if (!pendingRequest || activeReceipt === pendingRequest || historyClosed) return;
  const pending = pendingRequest, owner = session, kind = pending.kind || 'video', epoch = historyEpoch;
  activeReceipt=pending;
  clearTimeout(receiptTimer);
  els.pendingRequest.hidden = Boolean(msgId && q(msgId));
  els.pendingCheck.disabled = true;`);
    once("setNotice('任务提交异常，请联系站长处理。 / Task submission error. Please contact the site administrator.');",
         "scheduleReceipt(pending,msgId);");
    once('if (msgId) watchJob(job, msgId);','if (msgId && q(msgId)) await watchJob(job, msgId);');
    once('if (session === owner && pendingRequest === pending && epoch === historyEpoch) setNotice(`原请求查询失败：${error.message}`);',`if (session === owner && pendingRequest === pending && epoch === historyEpoch) {
      if (isTransient(error)) scheduleReceipt(pending,msgId);
      else {
        els.pendingRequest.hidden=true;
        setNotice(error.status===401?'请重新登录以恢复原任务。':'无法读取原任务记录，请勿重复提交。',false,'info');
      }
    }`);
    once('    els.pendingCheck.disabled = false;','    if(activeReceipt===pending)activeReceipt=null;\n    els.pendingCheck.disabled = false;');
    once('  historyClosed = true;\n  clearTimeout(historyTimer);','  historyClosed = true;\n  clearTimeout(receiptTimer);\n  clearTimeout(historyTimer);');
    once("window.addEventListener('pageshow', () => { historyClosed = false; scheduleHistoryPolling(); });",`window.addEventListener('pageshow', event => {
  historyClosed = false;
  if(event.persisted && pendingRequest) void resolvePending();
  else if(event.persisted && selectedJob && workspace==='create') void openConversation(selectedJob);
  scheduleHistoryPolling();
});`);
    section('function temporaryStatusError(error) {','async function resumeJob(id, msgId, kind) {',`const temporaryStatusError=isTransient;

`);
    once(`const terminal = ['succeeded', 'failed', 'uncertain'].includes(current.status);
    updateAiCard(msgId, statusText[current.status] || current.status, jobProgress(current), current.status === 'failed');`,
    `const terminal = current.status === 'succeeded' || current.status === 'failed';
    const meter=displayProgress(current.status,current.progress_source==='upstream'?current.progress:null);
    if(current.status!=='failed') updateAiCard(msgId, meter.label, meter.percent);
    if(current.status!=='uncertain') state.misses=0;`);
    once("updateAiCard(msgId, '暂时查不到进度，正在重新查询原任务', jobProgress(current));\n          state.timer = setTimeout(check, 5000);",
        `state.misses=(state.misses||0)+1;
          state.timer = setTimeout(check, recoveryDelay(state.misses-1));`);
    once('    state.timer = setTimeout(check, 2000);',`    const delay=current.status==='uncertain'?recoveryDelay(state.misses||0):2000;
    if(current.status==='uncertain')state.misses=(state.misses||0)+1;
    state.timer = setTimeout(check, delay);`);
    once(`if (temporaryStatusError(error)) {
      updateAiCard(msgId, '生成已完成，正在读取结果', jobProgress(job));`,`if (temporaryStatusError(error) || error.status===409) {
      updateAiCard(msgId, '正在保存结果', null);`);
    once('if (version === viewVersion && epoch === historyEpoch && owner === session && q(msgId)) showResult(msgId, job);',
        `if (version === viewVersion && epoch === historyEpoch && owner === session && q(msgId)) {
          if(error.status===409)void resumeJob(job.id,msgId,job.kind);
          else void showResult(msgId,job);
        }`);
    once('if (version === viewVersion && epoch === historyEpoch && owner === session) setNotice(`任务查询失败：${error.message}`);',
        `if (version !== viewVersion || epoch !== historyEpoch || owner !== session || !q(msgId) || historyClosed)return;
    if(isTransient(error)){
      const state={timer:null};
      pollers.set(id,state);
      state.timer=setTimeout(()=>{
        if(pollers.get(id)===state && version===viewVersion && epoch===historyEpoch && owner===session && !historyClosed)
          void resumeJob(id,msgId,kind);
      },5000);
    } else {
      updateAiCard(msgId,"原任务记录无法读取，请检查登录状态。",-1);
    }`);
    once("updateAiCard(msgId, '此条记录暂时无法读取', -1);",`const transient=temporaryStatusError(turn.reason);
      if(transient)updateAiCard(msgId,'正在同步结果',null);
      else updateAiCard(msgId,'此条记录无法读取',-1);
      let attempt=0;
      const active=()=>version===viewVersion && epoch===historyEpoch && owner===session && !historyClosed && q(msgId);`);
    once('      const retry = async () => {\n        try {\n          const job = await getTypedJob(jobIds[i],kind);',
         `      const retry = async () => {
        if(!active())return;
        try {
          const job = await getTypedJob(jobIds[i],kind);`);
    once("          updateAiCard(msgId, `任务查询失败：${error.message}`, -1);",
        `          if(temporaryStatusError(error)) {
            if(active())setTimeout(retry,recoveryDelay(attempt++));
            return;
          }
          updateAiCard(msgId, \`任务查询失败：\${error.message}\`, -1);`);
    once("      addCardAction(msgId,'重新读取此条',retry);\n      return [];",
         "      if(transient)setTimeout(retry,recoveryDelay(attempt++));\n      else addCardAction(msgId,'重新读取此条',retry);\n      return [];");
    once(`  const issue = message && tone === 'error' && session ? reviewed || classifyStudioIssue(message) : null;`,
         `  const local=knownVideoInput(message);
  const issue = !local && message && tone === 'error' && session ? reviewed || classifyStudioIssue(message) : null;`);
    once('  els.noticeText.textContent = issue ? issue.message : message;',`  els.noticeText.textContent = local || (issue ? issue.message.split("\\n")[0] : message);`);
    once('  textEl.textContent = issue ? `${issue.title}：${issue.message}` : text;',`  textEl.textContent = issue ? issue.message.split("\\n")[0] : text;
  body.toggleAttribute("data-studio-progress",!issue);
  const track=q(msgId+"-fill").closest(".gen-track");
  track.setAttribute("role","progressbar");
  track.setAttribute("aria-label",textEl.textContent);
  if(pct!=null && pct>=0)track.setAttribute("aria-valuenow",String(pct));
  else track.removeAttribute("aria-valuenow");`);
    once('q(`${msgId}-spinner`).hidden = Boolean(issue) || pct === 100;', 'q(`${msgId}-spinner`).hidden = Boolean(issue) || pct != null;');
    once('  body.querySelector(\'.card-action\')?.remove();\n  card.dataset.issueLevel',`  if(!reviewed)body.querySelector('.card-action')?.remove();
  card.dataset.issueLevel`);
    once("    } catch (error) {\n      setNotice(`任务已提交，但对话保存未确认：${error.message}。请刷新核对，勿重复生成`);",
        `    } catch (error) {
      if(owner===session && version===viewVersion) {
        if(isTransient(error))void refreshHistory();
        else setNotice("原任务已提交，对话记录未保存。",false,"info");
      }`);
    return imports('knownVideoInput, displayProgress, recoveryDelay, isTransient');
};
