(() => {
  "use strict";
  const $ = (id) => document.getElementById(id);
  const cookie = (name) => {
    const part = document.cookie.split("; ").find((item) => item.startsWith(name + "="));
    return part ? decodeURIComponent(part.substring(name.length + 1)) : "";
  };
  const notice = (text, error = false) => {
    $("message").textContent = text;
    $("message").classList.toggle("error", error);
  };
  let page = 0;
  async function api(route, body) {
    const auth = cookie("Authorization");
    if (!auth) throw new Error("请先登录。");
    const response = await fetch("/wallet/api/" + route, {
      method: body === undefined ? "GET" : "POST", credentials: "same-origin", cache: "no-store",
      headers: { Authorization: auth, "Content-Type": "application/json", "X-Wallet-CSRF": cookie("__Host-wallet-csrf") },
      body: body === undefined ? undefined : JSON.stringify(body)
    });
    const result = await response.json();
    if (!response.ok || !result.success) throw new Error(result.message || "钱包请求未完成，请刷新查看最新状态。");
    return result.data;
  }
  function date(value) {
    return new Date(typeof value === "number" ? value * 1000 : value).toLocaleString();
  }
  function row(parent, values, requestIndex = -1) {
    const tr = document.createElement("tr");
    values.forEach((value, index) => {
      const td = document.createElement("td");
      td.textContent = String(value);
      if (index === requestIndex) td.className = "request";
      tr.append(td);
    });
    parent.append(tr);
  }
  async function history(reset) {
    const result = await api("history?page=" + page);
    if (reset) $("usage").replaceChildren();
    result.payg.forEach((item) => row($("usage"), [
      date(item.created_at), ({ payg: "按量付费", subscription: "订阅付费" })[item.billing_mode] || "历史规则",
      (item.upload_delta / 1073741824).toFixed(3) + " GiB",
      (item.download_delta / 1073741824).toFixed(3) + " GiB",
      (item.package_bytes / 1073741824).toFixed(3) + " GiB",
      (item.wallet_bytes / 1073741824).toFixed(3) + " GiB",
      ((item.uncovered_bytes || 0) / 1073741824).toFixed(3) + " GiB",
      (item.charged_minor / 100).toFixed(2), "VPN-" + item.id
    ]));
    if (!$("usage").children.length) row($("usage"), ["暂无 VPN 消费记录。", "", "", "", ""]);
    $("more").hidden = !result.has_more;
  }
  async function refresh() {
    const state = await api("status");
    $("identity").textContent = "VPN 账户编号 #" + state.ppanel_id;
    $("unbound").hidden = state.bound;
    $("bound").hidden = !state.bound;
    if (state.bound) {
      $("phase").textContent = state.balance ? "已绑定 NewAPI" : "正在核对余额";
      $("available").textContent = state.balance ? (state.balance.quota / 500000).toFixed(2) : "-";
      $("topup").href = state.newapi_origin + "/wallet";
      if (state.escrow.last_error) notice("存在尚未确认的钱包操作，原记录已保留；请联系管理员核对。", true);
    }
    page = 0;
    await history(true);
  }
  async function action(button, work) {
    button.disabled = true;
    notice("");
    try { await work(); } catch (error) {
      notice(error instanceof TypeError ? "网络请求失败，请刷新查看最新状态，勿重复付款。" : error.message, true);
    }
    finally { button.disabled = false; }
  }
  $("link").onclick = () => action($("link"), async () => {
    const result = await api("link/start", {});
    location.assign(result.authorize_url);
  });
  $("refresh").onclick = () => action($("refresh"), refresh);
  $("more").onclick = () => action($("more"), async () => { page++; await history(false); });
  const query = new URLSearchParams(location.search);
  const request = query.get("request");
  const code = query.get("code");
  // The one-time code is retained only in this closure, never browser storage.
  if (location.search) historyReplace();
  function historyReplace() { window.history.replaceState(null, "", "/wallet"); }
  action($("refresh"), async () => {
    if (!cookie("Authorization")) {
      $("identity").textContent = "尚未登录";
      $("signed-out").hidden = false;
      $("usage").replaceChildren();
      row($("usage"), ["登录后查看消费记录。", "", "", "", ""]);
      return;
    }
    if (request && code) await api("link/complete", { request, code });
    await refresh();
  });
})();
