// Preserve the original SPA wallet route.
(() => {
  "use strict";
  let checkedAuth = null;
  let bound = false;
  let rechargeURL = "";
  const auth = () => {
    const item = document.cookie.split("; ").find((value) => value.startsWith("Authorization="));
    return item ? decodeURIComponent(item.substring(14)) : "";
  };
  async function checkAccount() {
    const token = auth();
    if (token === checkedAuth) return;
    checkedAuth = token;
    bound = false;
    if (!token) return;
    try {
      const response = await fetch("/wallet/api/status", {
        headers: { Authorization: token }, credentials: "same-origin", cache: "no-store"
      });
      const result = await response.json();
      if (auth() !== token) return;
      bound = response.ok && result.success && result.data.bound;
      if (bound) rechargeURL = result.data.newapi_origin + "/wallet";
      addLink();
    } catch { /* Native financial endpoints still enforce binding policy. */ }
  }
  function walletURL(anchor) {
    const target = new URL(anchor.href, location.href);
    if (target.origin !== location.origin) return null;
    const hashPath = target.hash.replace(/^#!?/, "").split("?")[0].replace(/\/+$/, "");
    return hashPath === "/wallet" ? target : null;
  }
  function addLink() {
    void checkAccount();
    const host = document.querySelector("header nav, header [role='navigation']") ||
      document.querySelector("header, nav, [role='navigation'], main");
    if (!host) return;
    const signedIn = document.cookie.split("; ").some((item) => item.startsWith("Authorization=") && item.length > 14);
    const login = host.querySelector("[data-newapi-login]");
    if (!signedIn && !login) {
      const anchor = document.createElement("a");
      anchor.href = "/wallet/login";
      anchor.textContent = "NewAPI 登录";
      anchor.setAttribute("data-newapi-login", "");
      anchor.style.cssText = "display:inline-flex;align-items:center;white-space:nowrap;margin-inline:12px;color:inherit;text-decoration:none;font-size:14px";
      host.append(anchor);
    } else if (signedIn && login) login.remove();
    const existing = [...host.querySelectorAll("a[href]")].find((anchor) => walletURL(anchor));
    if (existing) {
      if (existing.textContent.trim() === "共享钱包") existing.textContent = "余额管理";
    }
    const walletPage = location.hash.replace(/^#!?/, "").split("?")[0].replace(/\/+$/, "") === "/wallet";
    if (!walletPage) return;
    const recharge = [...document.querySelectorAll("main button")].find((button) =>
      ["充值", "Recharge"].includes(button.textContent.trim()));
    if (recharge && !document.querySelector("[data-wallet-details]")) {
      const details = document.createElement("a");
      details.href = "/wallet";
      details.textContent = bound ? "消费明细" : "绑定 NewAPI";
      details.setAttribute("data-wallet-details", "");
      details.style.cssText = "margin-inline:12px;font-size:14px;text-decoration:underline;white-space:nowrap";
      recharge.parentElement.append(details);
    }
    const details = document.querySelector("[data-wallet-details]");
    const label = bound ? "消费明细" : "绑定 NewAPI";
    if (details && details.textContent !== label) details.textContent = label;
    // Native historical balances describe its internal billing credit, not the
    // shared account. Keep the real amount/date/type and hide that one column.
    for (const item of document.querySelectorAll("main li")) {
      const label = item.querySelector(":scope > span");
      if (label && ["余额", "Balance"].includes(label.textContent.trim())) {
        item.style.display = bound ? "none" : "";
      }
    }
  }
  let scheduled = false;
  const observer = new MutationObserver(() => {
    if (scheduled) return;
    scheduled = true;
    requestAnimationFrame(() => { scheduled = false; addLink(); });
  });
  observer.observe(document.documentElement, { childList: true, subtree: true });
  addLink();
  document.addEventListener("click", (event) => {
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const anchor = event.target.closest && event.target.closest("a[href]");
    if (!anchor || anchor.target === "_blank" || anchor.hasAttribute("download")) return;
    if (anchor.hasAttribute("data-newapi-login")) {
      event.preventDefault();
      event.stopImmediatePropagation();
      location.assign("/wallet/login");
      return;
    }
  }, true);
  document.addEventListener("click", (event) => {
    if (!bound || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const button = event.target.closest && event.target.closest("button");
    if (!button || !["充值", "Recharge"].includes(button.textContent.trim())) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    location.assign(rechargeURL);
  }, true);
  addEventListener("hashchange", addLink);
})();
