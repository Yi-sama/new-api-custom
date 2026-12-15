(() => {
  "use strict";
  const $ = (id) => document.getElementById(id);
  const request = new URLSearchParams(location.search).get("request");
  if (request && request.length === 43) {
    $("login").href = "/sign-in?redirect=" + encodeURIComponent("/vpn-connect?request=" + encodeURIComponent(request));
  }
  let bearer = "";
  const csrf = () => {
    const item = document.cookie.split("; ").find((value) => value.startsWith("__Host-wallet-csrf="));
    return item ? decodeURIComponent(item.substring(item.indexOf("=") + 1)) : "";
  };
  const message = (text, error = false) => {
    $("message").textContent = text;
    $("message").classList.toggle("error", error);
  };
  async function json(url, options) {
    const response = await fetch(url, { credentials: "same-origin", cache: "no-store", ...options });
    const result = await response.json();
    if (!response.ok || !result.success) {
      const error = new Error(response.status === 401 ? "请先登录 NewAPI 账户。" : (result.message || "请先登录 NewAPI 账户。"));
      error.status = response.status;
      throw error;
    }
    return result.data;
  }
  async function ready() {
    if (!request || request.length !== 43) throw new Error("请从 VPN 共享钱包页面重新发起绑定。");
    const pending = await json("/vpn-connect/request?request=" + encodeURIComponent(request));
    $("ppanel").textContent = pending.ppanel_id ? "#" + pending.ppanel_id : "首次授权自动开通";
    if (pending.kind === "login") {
      $("title").textContent = "登录 Yisama VPN";
      $("authorize").textContent = "确认授权并登录";
    }
    if (!navigator.locks) throw new Error("当前浏览器不支持安全绑定，请使用最新版 Chrome 或 Edge。");
    const auth = await navigator.locks.request("new-api:auth-refresh", () =>
      json("/api/user/auth/refresh", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" })
    );
    if (!auth.access_token || !auth.session || !auth.session.current || !auth.user || !auth.user.id) {
      throw new Error("请重新登录 NewAPI 账户。");
    }
    bearer = auth.access_token;
    $("account").textContent = (auth.user.username || "NewAPI") + " (#" + auth.user.id + ")";
    $("authorize").disabled = false;
    message("");
  }
  $("authorize").onclick = async () => {
    $("authorize").disabled = true;
    try {
      const result = await json("/vpn-connect/authorize", {
        method: "POST",
        headers: { "Content-Type": "application/json", Authorization: "Bearer " + bearer, "X-Wallet-CSRF": csrf() },
        body: JSON.stringify({ request })
      });
      bearer = "";
      location.assign(result.return_url);
    } catch (error) {
      message(error instanceof TypeError ? "网络请求失败，请重新打开绑定页面。" : error.message, true);
      $("authorize").disabled = false;
    }
  };
  ready().catch((error) => {
    if (error.status === 401 && request && request.length === 43) {
      location.assign($("login").href);
      return;
    }
    message(error instanceof TypeError ? "登录验证失败，请重新打开绑定页面。" : error.message, true);
  });
  addEventListener("pagehide", () => { bearer = ""; });
})();
